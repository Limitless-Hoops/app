package handlers

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/limitless-hoops/api/database"
	"github.com/limitless-hoops/api/models"
	"github.com/stripe/stripe-go/v76"
	"github.com/stripe/stripe-go/v76/webhook"
)

func resolveStripeBillingUserID(playerID, stripeCustomerID string) string {
	if database.DB == nil {
		return ""
	}
	if cleanPlayerID := strings.TrimSpace(playerID); cleanPlayerID != "" {
		var hp models.HouseholdPlayer
		if err := database.DB.Where("player_id = ?", cleanPlayerID).First(&hp).Error; err == nil && hp.HouseholdID != "" {
			var hh models.Household
			if err := database.DB.Select("owner_id").First(&hh, "id = ?", hp.HouseholdID).Error; err == nil && hh.OwnerID != "" {
				return hh.OwnerID
			}
		}
	}

	cleanCustomer := strings.TrimSpace(stripeCustomerID)
	if cleanCustomer == "" {
		return ""
	}
	var user models.User
	if err := database.DB.Select("id").Where("stripe_customer_id = ?", cleanCustomer).First(&user).Error; err == nil && user.ID != "" {
		return user.ID
	}
	var membership models.Membership
	if err := database.DB.Select("person_id").Where("stripe_customer_id = ? AND person_id <> ?", cleanCustomer, "").First(&membership).Error; err == nil && membership.PersonID != "" {
		return resolveStripeBillingUserID(membership.PersonID, "")
	}
	return ""
}

func formatCentsUSD(cents int64) string {
	if cents <= 0 {
		return ""
	}
	return fmt.Sprintf("$%d.%02d", cents/100, cents%100)
}

func processStripeEvent(event stripe.Event, objectID string) {
	switch event.Type {
	case "checkout.session.completed":
		log.Println("Handling checkout.session.completed")
		var session struct {
			Metadata map[string]string `json:"metadata"`
			Customer string            `json:"customer"`
			Mode     string            `json:"mode"`
		}
		if err := json.Unmarshal(event.Data.Raw, &session); err == nil {
			playerID := strings.TrimSpace(session.Metadata["player_id"])
			planType := strings.TrimSpace(session.Metadata["plan_type"])
			userID := strings.TrimSpace(session.Metadata["user_id"])

			if playerID != "" {
				membership := models.Membership{
					MembershipID:            "mem_" + uuid.NewString(),
					PersonID:                playerID,
					PlanType:                planType,
					StripeCustomerID:        session.Customer,
					StripeCheckoutSessionID: objectID,
					PaymentStatus:           "paid",
					MembershipStatus:        "active",
					MembershipStart:         time.Now().Format(time.RFC3339),
				}
				database.DB.Create(&membership)
				log.Printf("Created membership for player %s", playerID)
			}

			if userID == "" {
				userID = resolveStripeBillingUserID(playerID, session.Customer)
			}
			if userID != "" {
				summary := "Your checkout completed and membership billing is active."
				if planType != "" {
					summary = fmt.Sprintf("Membership plan %s is now active on your household account.", planType)
				}
				dispatchUserNotification(NotificationDispatchInput{
					UserID:      userID,
					Category:    "billing",
					Priority:    "medium",
					Title:       "Membership activated",
					Summary:     summary,
					ActionLabel: "View Subscription & Billing",
					ActionHref:  "/account?tab=billing",
				})
			}
		}

	case "invoice.paid":
		log.Println("Handling invoice.paid")
		var invoice struct {
			Customer   string `json:"customer"`
			AmountPaid int64  `json:"amount_paid"`
		}
		if err := json.Unmarshal(event.Data.Raw, &invoice); err == nil {
			if userID := resolveStripeBillingUserID("", invoice.Customer); userID != "" {
				amt := formatCentsUSD(invoice.AmountPaid)
				summary := "Your recent Limitless Hoops membership invoice was paid."
				if amt != "" {
					summary = fmt.Sprintf("Payment of %s was received for your Limitless Hoops membership.", amt)
				}
				dispatchUserNotification(NotificationDispatchInput{
					UserID:      userID,
					Category:    "billing",
					Priority:    "low",
					Title:       "Membership payment received",
					Summary:     summary,
					ActionLabel: "View Billing Details",
					ActionHref:  "/account?tab=billing",
				})
			}
		}

	case "invoice.payment_failed":
		log.Println("Handling invoice.payment_failed")
		var invoice struct {
			Customer  string `json:"customer"`
			AmountDue int64  `json:"amount_due"`
		}
		if err := json.Unmarshal(event.Data.Raw, &invoice); err == nil {
			if userID := resolveStripeBillingUserID("", invoice.Customer); userID != "" {
				amt := formatCentsUSD(invoice.AmountDue)
				summary := "A membership renewal payment failed. Please update your payment method to keep coverage active."
				if amt != "" {
					summary = fmt.Sprintf("A membership payment of %s failed. Please update your payment method to keep coverage active.", amt)
				}
				dispatchUserNotification(NotificationDispatchInput{
					UserID:      userID,
					Category:    "billing",
					Priority:    "high",
					Title:       "Action required: Payment failed",
					Summary:     summary,
					ActionLabel: "Update Payment Method",
					ActionHref:  "/account?tab=billing",
					AllowSMS:    true,
				})
			}
		}

	case "customer.subscription.deleted":
		log.Println("Handling customer.subscription.deleted")
		var sub struct {
			Customer string `json:"customer"`
		}
		if err := json.Unmarshal(event.Data.Raw, &sub); err == nil {
			if userID := resolveStripeBillingUserID("", sub.Customer); userID != "" {
				dispatchUserNotification(NotificationDispatchInput{
					UserID:      userID,
					Category:    "billing",
					Priority:    "medium",
					Title:       "Subscription cancelled",
					Summary:     "A membership subscription on your household account was cancelled.",
					ActionLabel: "View Subscription & Billing",
					ActionHref:  "/account?tab=billing",
				})
			}
		}
	}
}

func HandleStripeWebhook(c *fiber.Ctx) error {
	webhookSecret := os.Getenv("STRIPE_WEBHOOK_SECRET")
	signature := c.Get("Stripe-Signature")

	payload := c.Body()

	// Verify signature
	event, err := webhook.ConstructEvent(payload, signature, webhookSecret)
	if err != nil {
		log.Printf("Webhook signature verification failed: %v", err)
		return c.Status(fiber.StatusBadRequest).SendString("Invalid signature")
	}

	log.Printf("Received Stripe Event: %s", event.Type)

	// Persist the event exactly as the client's spreadsheet tracks it
	sum := sha256.Sum256(payload)
	stripeEvent := models.StripeEvent{
		StripeEventID:    event.ID,
		EventType:        string(event.Type),
		CreatedAtStripe:  time.Unix(event.Created, 0).Format(time.RFC3339),
		ReceivedAt:       time.Now(),
		ProcessingStatus: "pending",
		PayloadHash:      fmt.Sprintf("%x", sum),
	}

	// Basic object ID extraction based on standard event types
	var obj map[string]interface{}
	if err := json.Unmarshal(event.Data.Raw, &obj); err == nil {
		if id, ok := obj["id"].(string); ok {
			stripeEvent.ObjectID = id
		}
	}

	// Save to database
	if err := database.DB.Create(&stripeEvent).Error; err != nil {
		log.Printf("Failed to save StripeEvent to DB: %v", err)
		// We still return 200 OK to Stripe so it doesn't endlessly retry if it's a DB issue on our end we can't fix now
	}

	processStripeEvent(event, stripeEvent.ObjectID)

	// Mark processed in our DB
	database.DB.Model(&models.StripeEvent{}).
		Where("stripe_event_id = ?", event.ID).
		Updates(map[string]interface{}{
			"processing_status": "processed",
			"processed_at":      time.Now().Format(time.RFC3339),
		})

	return c.SendStatus(fiber.StatusOK)
}
