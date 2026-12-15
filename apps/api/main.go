package main

import (
	"log"
	"os"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/gofiber/fiber/v2/middleware/cors"
	"github.com/gofiber/fiber/v2/middleware/logger"
	"github.com/gofiber/fiber/v2/middleware/recover"
	"github.com/joho/godotenv"
	"github.com/stripe/stripe-go/v76"

	"github.com/limitless-hoops/api/auth"
	"github.com/limitless-hoops/api/database"
	"github.com/limitless-hoops/api/handlers"
	"github.com/limitless-hoops/api/middleware"
)

func main() {
	// Load .env file if it exists
	if err := godotenv.Load(); err != nil {
		log.Println("No .env file found, relying on environment variables")
	}

	// Initialize self-hosted auth (HS256 secret). Must succeed before serving.
	if err := auth.Init(); err != nil {
		log.Fatal("Failed to initialize auth: ", err)
	}
	log.Println("Auth initialized (self-hosted HS256)")

	database.ConnectDB()

	// Initialize Stripe
	stripe.Key = os.Getenv("STRIPE_SECRET_KEY")

	app := fiber.New(fiber.Config{
		AppName: "Limitless Hoops API",
	})

	// Middleware
	app.Use(recover.New())
	app.Use(logger.New())
	app.Use(cors.New(cors.Config{
		AllowOrigins: "*",
		AllowHeaders: "Origin, Content-Type, Accept, Authorization",
	}))

	// Health check
	app.Get("/health", func(c *fiber.Ctx) error {
		return c.SendString("Limitless Hoops API is healthy!")
	})

	// Stripe Webhooks (Unprotected, uses signature verification)
	app.Post("/api/webhooks/stripe", handlers.HandleStripeWebhook)

	// Self-hosted auth (public — no token required to log in)
	authPublic := app.Group("/api/auth")
	authPublic.Get("/config", handlers.GetAuthConfig)
	authPublic.Post("/otp/request", handlers.RequestAuthOTP)
	authPublic.Post("/otp/verify", handlers.VerifyAuthOTP)
	authPublic.Post("/refresh", handlers.RefreshToken)
	authPublic.Post("/logout", handlers.Logout)
	authPublic.Get("/oauth/providers", handlers.GetOAuthProviders)
	authPublic.Get("/oauth/:provider/start", handlers.StartOAuthLogin)
	authPublic.Get("/oauth/:provider/callback", handlers.OAuthCallback)
	authPublic.Post("/oauth/:provider/callback", handlers.OAuthCallback)
	authPublic.Post("/oauth/exchange", handlers.ExchangeOAuthCode)
	authPublic.Get("/oauth/pending", handlers.GetPendingOAuth)
	authPublic.Post("/oauth/pending/create", handlers.ConfirmPendingOAuthCreate)
	authPublic.Post("/recovery/backup/options", handlers.LookupRecoveryOptions)
	authPublic.Post("/recovery/backup/start", handlers.StartBackupRecovery)
	authPublic.Post("/recovery/backup/verify", handlers.VerifyBackupRecovery)
	authPublic.Post("/recovery/code/verify", handlers.VerifyRecoveryCode)
	authPublic.Post("/recovery/request", handlers.SubmitRecoveryRequest)
	authPublic.Post("/recovery/token/redeem", handlers.RedeemApprovedRecoveryToken)

	// API Routes (Accounts/Households)
	api := app.Group("/api", middleware.Protected())
	api.Get("/auth/me", handlers.GetMe)
	api.Post("/households", handlers.CreateHousehold)
	api.Post("/households/onboarding/prepare", handlers.PrepareOnboardingContacts)
	api.Post("/households/onboarding/prepare-email", handlers.PrepareOnboardingEmail)
	api.Get("/households/me", handlers.GetMyHousehold)
	api.Get("/households/:id", handlers.GetHousehold)
	api.Post("/households/:id/players", handlers.AddPlayer)
	api.Put("/households/:id/players/:playerId", handlers.UpdatePlayer)
	api.Put("/households/:id/players/:playerId/emergency-contacts", handlers.UpdatePlayerEmergencyContacts)
	api.Delete("/households/:id/players/:playerId", handlers.RemovePlayer)
	api.Post("/households/:id/contacts", handlers.AddHouseholdContact)
	api.Put("/households/:id/contacts/:contactId", handlers.UpdateHouseholdContact)
	api.Delete("/households/:id/contacts/:contactId", handlers.RemoveHouseholdContact)
	api.Post("/households/:id/contacts/:contactId/phone/send-verification", handlers.SendHouseholdContactPhoneVerification)
	api.Post("/households/:id/contacts/:contactId/phone/verify", handlers.VerifyHouseholdContactPhone)
	api.Post("/households/:id/relationships", handlers.UpsertHouseholdRelationship)
	api.Delete("/households/:id/relationships/:relationshipId", handlers.RemoveHouseholdRelationship)
	api.Post("/players/:id/contacts", handlers.AddPlayerContact)
	api.Put("/players/:id/contacts/:contactId", handlers.UpdatePlayerContact)
	api.Delete("/players/:id/contacts/:contactId", handlers.RemovePlayerContact)

	// Contact management — personal info & account lifecycle
	api.Put("/users/me", handlers.UpdateMyPersonalInfo)
	api.Post("/users/me/disable", handlers.DisableMyAccount)
	api.Post("/users/me/reactivate", handlers.ReactivateMyAccount)
	api.Post("/users/me/delete", handlers.ScheduleMyAccountDeletion)
	api.Post("/users/me/delete/cancel", handlers.CancelMyAccountDeletion)
	api.Get("/users/me/sessions", handlers.GetMySessions)
	api.Post("/users/me/sessions/revoke-others", handlers.RevokeOtherSessions)
	api.Delete("/users/me/sessions/:id", handlers.RevokeSession)
	api.Get("/users/me/export/pdf", handlers.ExportMyDataPDF)
	api.Get("/users/me/emails", handlers.GetMyEmails)
	api.Post("/users/me/emails", handlers.AddEmail)
	api.Delete("/users/me/emails/:id", handlers.DeleteEmail)
	api.Put("/users/me/emails/:id", handlers.UpdateEmail)
	api.Put("/users/me/emails/:id/set-primary", handlers.SetPrimaryEmail)
	api.Post("/users/me/emails/:id/verify", handlers.VerifyEmail)
	api.Post("/users/me/emails/:id/resend", handlers.ResendEmailVerification)

	// Contact management — phones
	api.Get("/users/me/phones", handlers.GetMyPhones)
	api.Post("/users/me/phones", handlers.AddPhone)
	api.Delete("/users/me/phones/:id", handlers.DeletePhone)
	api.Put("/users/me/phones/:id", handlers.UpdatePhone)
	api.Put("/users/me/phones/:id/set-primary", handlers.SetPrimaryPhone)
	api.Post("/users/me/phones/:id/verify", handlers.VerifyPhone)
	api.Post("/users/me/phones/:id/resend", handlers.ResendPhoneVerification)

	// Notification preferences
	api.Get("/users/me/notifications", handlers.GetMyNotifications)
	api.Put("/users/me/notifications/:id", handlers.UpdateNotificationPreference)
	api.Get("/users/me/notifications/events", handlers.GetNotificationEvents)
	api.Get("/users/me/notifications/center", handlers.GetNotificationCenter)
	api.Post("/users/me/notifications/center/read-all", handlers.MarkAllNotificationCenterRead)
	api.Post("/users/me/notifications/center/restore", handlers.RestoreNotificationCenterItems)
	api.Post("/users/me/notifications/center/:id/read", handlers.MarkNotificationCenterRead)
	api.Post("/users/me/notifications/center/:id/dismiss", handlers.DismissNotificationCenterItem)

	// Provider & connected-account management
	api.Get("/users/me/connections", handlers.GetMyConnections)
	api.Post("/auth/oauth/pending/link", handlers.ConfirmPendingOAuthLink)
	api.Get("/users/me/recovery-codes", handlers.GetRecoveryCodesStatus)
	api.Post("/users/me/recovery-codes/regenerate", handlers.RegenerateRecoveryCodes)
	api.Post("/users/me/recovery/complete", handlers.CompleteAccountRecovery)

	// Internal Admin / Staff Recovery Ticket Review (X-Admin-Secret)
	admin := app.Group("/api/admin", middleware.AdminSecretRequired())
	admin.Get("/recovery-requests", handlers.AdminListRecoveryRequests)
	admin.Post("/recovery-requests/:id/approve", handlers.AdminApproveRecoveryRequest)
	admin.Post("/recovery-requests/:id/deny", handlers.AdminDenyRecoveryRequest)
	api.Get("/users/me/connections/link-result", handlers.GetLinkResult)
	api.Post("/users/me/connections/link-result/dismiss", handlers.DismissLinkResult)
	api.Post("/users/me/connections/:provider/start", handlers.StartProviderConnection)
	api.Post("/users/me/connections/:id/accept-contact", handlers.AcceptConnectionContact)
	api.Delete("/users/me/connections/:id", handlers.DisconnectConnection)
	api.Post("/users/me/providers/:provider/disconnect", handlers.DisconnectProvider)

	// Stripe Checkout
	api.Post("/checkout", handlers.CreateCheckoutSession)

	handlers.StartAccountDeletionSweeper(time.Hour)

	port := os.Getenv("PORT")
	if port == "" {
		port = "3000"
	}

	log.Printf("Starting server on port %s", port)
	log.Fatal(app.Listen(":" + port))
}
