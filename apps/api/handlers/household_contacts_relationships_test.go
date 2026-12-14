package handlers

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/limitless-hoops/api/database"
	"github.com/limitless-hoops/api/models"
)

func newTestHouseholdApp(ownerID string) *fiber.App {
	app := fiber.New()
	app.Use(func(c *fiber.Ctx) error {
		c.Locals("user_id", ownerID)
		return c.Next()
	})
	app.Get("/api/households/me", GetMyHousehold)
	app.Post("/api/households/:id/players", AddPlayer)
	app.Put("/api/households/:id/players/:playerId", UpdatePlayer)
	app.Put("/api/households/:id/players/:playerId/emergency-contacts", UpdatePlayerEmergencyContacts)
	app.Delete("/api/households/:id/players/:playerId", RemovePlayer)
	app.Post("/api/households/:id/contacts", AddHouseholdContact)
	app.Put("/api/households/:id/contacts/:contactId", UpdateHouseholdContact)
	app.Delete("/api/households/:id/contacts/:contactId", RemoveHouseholdContact)
	app.Post("/api/households/:id/contacts/:contactId/phone/send-verification", SendHouseholdContactPhoneVerification)
	app.Post("/api/households/:id/contacts/:contactId/phone/verify", VerifyHouseholdContactPhone)
	app.Post("/api/households/:id/relationships", UpsertHouseholdRelationship)
	app.Delete("/api/households/:id/relationships/:relationshipId", RemoveHouseholdRelationship)
	return app
}

func TestHouseholdContactsAndPersonRelationships(t *testing.T) {
	setupHandlerTestDB(t)
	if err := database.MigrateHouseholdSchema(database.DB); err != nil {
		t.Fatalf("MigrateHouseholdSchema: %v", err)
	}

	ownerID := "test-rel-owner-" + uuid.NewString()
	householdID := "test-rel-hh-" + uuid.NewString()
	now := time.Now()

	t.Cleanup(func() {
		database.DB.Exec("DELETE FROM player_emergency_contacts WHERE household_id = ?", householdID)
		database.DB.Exec("DELETE FROM household_contact_players WHERE household_contact_id IN (SELECT id FROM household_contacts WHERE household_id = ?)", householdID)
		database.DB.Delete(&models.PersonRelationship{}, "household_id = ?", householdID)
		database.DB.Delete(&models.HouseholdContact{}, "household_id = ?", householdID)
		database.DB.Exec("DELETE FROM players WHERE id IN (SELECT player_id FROM household_players WHERE household_id = ?)", householdID)
		database.DB.Delete(&models.HouseholdPlayer{}, "household_id = ?", householdID)
		database.DB.Delete(&models.Household{}, "id = ?", householdID)
		database.DB.Delete(&models.UserPhone{}, "user_id = ?", ownerID)
		database.DB.Delete(&models.User{}, "id = ?", ownerID)
	})

	if err := database.DB.Create(&models.User{
		ID:        ownerID,
		FirstName: "Alex",
		LastName:  "Rivera",
		Gender:    "male",
		CreatedAt: now,
		UpdatedAt: now,
	}).Error; err != nil {
		t.Fatalf("failed creating owner user: %v", err)
	}
	if err := database.DB.Create(&models.UserPhone{
		ID:         "test-rel-phone-" + uuid.NewString(),
		UserID:     ownerID,
		Phone:      "3035550199",
		IsPrimary:  true,
		IsVerified: true,
		CreatedAt:  now,
	}).Error; err != nil {
		t.Fatalf("failed creating owner phone: %v", err)
	}
	if err := database.DB.Create(&models.Household{
		ID:        householdID,
		OwnerID:   ownerID,
		CreatedAt: now,
		UpdatedAt: now,
	}).Error; err != nil {
		t.Fatalf("failed creating household: %v", err)
	}

	app := newTestHouseholdApp(ownerID)

	// 0. Verify creating a dependent WITHOUT an emergency contact is rejected (400)
	missingEmergencyBody, _ := json.Marshal(map[string]interface{}{
		"first_name": "Jordan",
		"last_name":  "Rivera",
		"gender":     "male",
		"relationships": []map[string]interface{}{
			{"from_type": "user", "from_id": ownerID, "to_type": "player", "relationship": "parent_guardian"},
		},
	})
	req := httptest.NewRequest("POST", "/api/households/"+householdID+"/players", bytes.NewReader(missingEmergencyBody))
	req.Header.Set("Content-Type", "application/json")
	resp, err := app.Test(req)
	if err != nil || resp.StatusCode != 400 {
		t.Fatalf("expected 400 creating player without emergency contact, got %v (err=%v)", resp.StatusCode, err)
	}

	// 1. Add two dependents via HTTP, with Parent/Guardian relationship and verified Owner as Emergency Contact 1
	addP1Body, _ := json.Marshal(map[string]interface{}{
		"first_name":      "Jordan",
		"last_name":       "Rivera",
		"gender":          "male",
		"graduation_year": "2031",
		"relationships": []map[string]interface{}{
			{
				"from_type":    "user",
				"from_id":      ownerID,
				"to_type":      "player",
				"relationship": "parent_guardian",
			},
		},
		"emergency_contacts": []map[string]interface{}{
			{"contact_type": "user", "contact_id": ownerID},
		},
	})
	req = httptest.NewRequest("POST", "/api/households/"+householdID+"/players", bytes.NewReader(addP1Body))
	req.Header.Set("Content-Type", "application/json")
	resp, err = app.Test(req)
	if err != nil || resp.StatusCode != 201 {
		var bodyBuf bytes.Buffer
		_, _ = bodyBuf.ReadFrom(resp.Body)
		t.Fatalf("expected 201 creating player 1, got %v (err=%v, body=%s)", resp.StatusCode, err, bodyBuf.String())
	}
	var p1 models.Player
	_ = json.NewDecoder(resp.Body).Decode(&p1)

	// 1b. Verify creating a dependent WITHOUT an account owner relationship is rejected (400)
	missingOwnerRelBody, _ := json.Marshal(map[string]interface{}{
		"first_name": "Maya",
		"last_name":  "Rivera",
		"gender":     "female",
	})
	req = httptest.NewRequest("POST", "/api/households/"+householdID+"/players", bytes.NewReader(missingOwnerRelBody))
	req.Header.Set("Content-Type", "application/json")
	resp, err = app.Test(req)
	if err != nil || resp.StatusCode != 400 {
		t.Fatalf("expected 400 creating player without owner relationship, got %v (err=%v)", resp.StatusCode, err)
	}

	addP2Body, _ := json.Marshal(map[string]interface{}{
		"first_name":      "Maya",
		"last_name":       "Rivera",
		"gender":          "female",
		"graduation_year": "2033",
		"relationships": []map[string]interface{}{
			{
				"from_type":    "user",
				"from_id":      ownerID,
				"to_type":      "player",
				"relationship": "parent_guardian",
			},
		},
		"emergency_contacts": []map[string]interface{}{
			{"contact_type": "user", "contact_id": ownerID},
		},
	})
	req = httptest.NewRequest("POST", "/api/households/"+householdID+"/players", bytes.NewReader(addP2Body))
	req.Header.Set("Content-Type", "application/json")
	resp, err = app.Test(req)
	if err != nil || resp.StatusCode != 201 {
		t.Fatalf("expected 201 creating player 2, got %v (err=%v)", resp.StatusCode, err)
	}
	var p2 models.Player
	_ = json.NewDecoder(resp.Body).Decode(&p2)

	// 1c. Verify adding a contact under 17 or without DOB is rejected (400)
	underageContactBody, _ := json.Marshal(map[string]interface{}{
		"first_name": "Teen",
		"last_name":  "User",
		"dob":        "2012-01-01",
		"gender":     "female",
	})
	req = httptest.NewRequest("POST", "/api/households/"+householdID+"/contacts", bytes.NewReader(underageContactBody))
	req.Header.Set("Content-Type", "application/json")
	resp, err = app.Test(req)
	if err != nil || resp.StatusCode != 400 {
		t.Fatalf("expected 400 adding contact under 17, got %v", resp.StatusCode)
	}

	// 2. Add a shared contact once for the household, subscribed to BOTH dependents and related to player 1 & player 2 differently
	addContactBody, _ := json.Marshal(map[string]interface{}{
		"first_name":    "Elena",
		"last_name":     "Gomez",
		"dob":           "1980-04-12",
		"gender":        "female",
		"phone":         "555-010-9999",
		"email":         "elena@example.com",
		"receive_sms":   true,
		"receive_email": true,
		"player_ids":    []string{p1.ID, p2.ID},
		"relationships": []map[string]interface{}{
			{"to_type": "player", "to_id": p1.ID, "relationship": "grandparent"},
			{"to_type": "player", "to_id": p2.ID, "relationship": "other", "custom_label": "Godmother"},
		},
	})
	req = httptest.NewRequest("POST", "/api/households/"+householdID+"/contacts", bytes.NewReader(addContactBody))
	req.Header.Set("Content-Type", "application/json")
	resp, err = app.Test(req)
	if err != nil || resp.StatusCode != 201 {
		t.Fatalf("expected 201 adding household contact, got %v (err=%v)", resp.StatusCode, err)
	}
	var ct models.HouseholdContact
	_ = json.NewDecoder(resp.Body).Decode(&ct)
	if len(ct.PlayerIDs) != 2 {
		t.Fatalf("expected 2 subscribed player_ids on contact, got %v", ct.PlayerIDs)
	}

	// 2b. Verify relationships between account owner and contact are rejected in both directions (400)
	for _, pair := range [][4]string{
		{"contact", ct.ID, "user", ownerID},
		{"user", ownerID, "contact", ct.ID},
	} {
		badOwnerContactBody, _ := json.Marshal(map[string]interface{}{
			"from_type":    pair[0],
			"from_id":      pair[1],
			"to_type":      pair[2],
			"to_id":        pair[3],
			"relationship": "parent_guardian",
		})
		req = httptest.NewRequest("POST", "/api/households/"+householdID+"/relationships", bytes.NewReader(badOwnerContactBody))
		req.Header.Set("Content-Type", "application/json")
		resp, err = app.Test(req)
		if err != nil || resp.StatusCode != 400 {
			t.Fatalf("expected 400 rejecting owner<->contact relationship (%v), got %v", pair, resp.StatusCode)
		}
	}

	// 3. Validate "other" without custom_label is rejected with 400
	invalidOtherBody, _ := json.Marshal(map[string]interface{}{
		"from_type":    "player",
		"from_id":      p1.ID,
		"to_type":      "player",
		"to_id":        p2.ID,
		"relationship": "other",
		"custom_label": "   ",
	})
	req = httptest.NewRequest("POST", "/api/households/"+householdID+"/relationships", bytes.NewReader(invalidOtherBody))
	req.Header.Set("Content-Type", "application/json")
	resp, err = app.Test(req)
	if err != nil || resp.StatusCode != 400 {
		t.Fatalf("expected 400 when custom_label is blank for 'other', got %v", resp.StatusCode)
	}

	// 4. Validate self-link is rejected with 400
	selfLinkBody, _ := json.Marshal(map[string]interface{}{
		"from_type":    "player",
		"from_id":      p1.ID,
		"to_type":      "player",
		"to_id":        p1.ID,
		"relationship": "sibling",
	})
	req = httptest.NewRequest("POST", "/api/households/"+householdID+"/relationships", bytes.NewReader(selfLinkBody))
	req.Header.Set("Content-Type", "application/json")
	resp, err = app.Test(req)
	if err != nil || resp.StatusCode != 400 {
		t.Fatalf("expected 400 for self-relationship, got %v", resp.StatusCode)
	}

	// 5. Add player <-> player sibling relationship
	siblingBody, _ := json.Marshal(map[string]interface{}{
		"from_type":    "player",
		"from_id":      p1.ID,
		"to_type":      "player",
		"to_id":        p2.ID,
		"relationship": "sibling",
	})
	req = httptest.NewRequest("POST", "/api/households/"+householdID+"/relationships", bytes.NewReader(siblingBody))
	req.Header.Set("Content-Type", "application/json")
	resp, err = app.Test(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("expected 200 adding sibling relationship, got %v (err=%v)", resp.StatusCode, err)
	}

	// 6. Update contact: unsubscribe from all dependents (0 player_ids) while keeping contact -> P1 Aunt/Uncle
	updateContactBody, _ := json.Marshal(map[string]interface{}{
		"first_name": "Elena",
		"last_name":  "Gomez",
		"dob":        "1980-04-12",
		"gender":     "female",
		"phone":      "555-010-9999",
		"player_ids": []string{},
		"relationships": []map[string]interface{}{
			{"to_type": "player", "to_id": p1.ID, "relationship": "aunt_uncle"},
		},
	})
	req = httptest.NewRequest("PUT", "/api/households/"+householdID+"/contacts/"+ct.ID, bytes.NewReader(updateContactBody))
	req.Header.Set("Content-Type", "application/json")
	resp, err = app.Test(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("expected 200 updating contact, got %v (err=%v)", resp.StatusCode, err)
	}
	var updatedCt models.HouseholdContact
	_ = json.NewDecoder(resp.Body).Decode(&updatedCt)
	if len(updatedCt.PlayerIDs) != 0 {
		t.Fatalf("expected 0 subscribed player_ids after clearing, got %v", updatedCt.PlayerIDs)
	}

	// 7. Emergency contact verification & prioritized list tests
	// 7a. Unverified contact phone cannot be assigned as emergency contact (400)
	unverifiedEmBody, _ := json.Marshal(map[string]interface{}{
		"emergency_contacts": []map[string]interface{}{
			{"contact_type": "contact", "contact_id": ct.ID},
		},
	})
	req = httptest.NewRequest("PUT", "/api/households/"+householdID+"/players/"+p1.ID+"/emergency-contacts", bytes.NewReader(unverifiedEmBody))
	req.Header.Set("Content-Type", "application/json")
	resp, err = app.Test(req)
	if err != nil || resp.StatusCode != 400 {
		t.Fatalf("expected 400 assigning unverified contact as emergency contact, got %v", resp.StatusCode)
	}

	// 7b. Verify contact phone via send-verification + verify OTP
	req = httptest.NewRequest("POST", "/api/households/"+householdID+"/contacts/"+ct.ID+"/phone/send-verification", nil)
	resp, err = app.Test(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("expected 200 sending contact phone OTP, got %v", resp.StatusCode)
	}
	var otpRow models.ContactVerification
	if err := database.DB.Where("target_id = ? AND target_type = ?", ct.ID, "household_contact_phone").First(&otpRow).Error; err != nil {
		t.Fatalf("expected ContactVerification row for household contact: %v", err)
	}
	verifyBody, _ := json.Marshal(map[string]string{"code": otpRow.Code})
	req = httptest.NewRequest("POST", "/api/households/"+householdID+"/contacts/"+ct.ID+"/phone/verify", bytes.NewReader(verifyBody))
	req.Header.Set("Content-Type", "application/json")
	resp, err = app.Test(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("expected 200 verifying contact phone OTP, got %v", resp.StatusCode)
	}

	// 7c. Assign prioritized emergency contacts (1: Elena, 2: Owner)
	prioritizedEmBody, _ := json.Marshal(map[string]interface{}{
		"emergency_contacts": []map[string]interface{}{
			{"contact_type": "contact", "contact_id": ct.ID},
			{"contact_type": "user", "contact_id": ownerID},
		},
	})
	req = httptest.NewRequest("PUT", "/api/households/"+householdID+"/players/"+p1.ID+"/emergency-contacts", bytes.NewReader(prioritizedEmBody))
	req.Header.Set("Content-Type", "application/json")
	resp, err = app.Test(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("expected 200 updating prioritized emergency contacts, got %v", resp.StatusCode)
	}

	// 7d. Verify GetMyHousehold preloads Contacts, PlayerIDs, Relationships, and EmergencyContacts accurately
	req = httptest.NewRequest("GET", "/api/households/me", nil)
	resp, err = app.Test(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("expected 200 fetching /households/me, got %v", resp.StatusCode)
	}
	var hh models.Household
	_ = json.NewDecoder(resp.Body).Decode(&hh)
	if len(hh.Contacts) != 1 || len(hh.Players) != 2 {
		t.Fatalf("expected 1 contact and 2 players in household, got contacts=%d players=%d", len(hh.Contacts), len(hh.Players))
	}
	if !hh.Contacts[0].PhoneVerified {
		t.Fatalf("expected contact phone_verified=true")
	}
	if len(hh.Players[0].EmergencyContacts) != 2 || hh.Players[0].EmergencyContacts[0].ContactID != ct.ID {
		t.Fatalf("expected 2 prioritized emergency contacts on player 1, got %+v", hh.Players[0].EmergencyContacts)
	}
	// Expected relationships: Owner->P1, Owner->P2, P1->P2, Contact->P1 = 4
	if len(hh.Relationships) != 4 {
		t.Fatalf("expected 4 relationships in household, got %d", len(hh.Relationships))
	}

	// 8. Delete contact and verify cascade cleanup of person_relationships and re-compaction of emergency contacts
	req = httptest.NewRequest("DELETE", "/api/households/"+householdID+"/contacts/"+ct.ID, nil)
	resp, err = app.Test(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("expected 200 removing contact, got %v", resp.StatusCode)
	}

	var remainingEm []models.PlayerEmergencyContact
	database.DB.Where("player_id = ?", p1.ID).Order("priority ASC").Find(&remainingEm)
	if len(remainingEm) != 1 || remainingEm[0].ContactType != "user" || remainingEm[0].Priority != 1 {
		t.Fatalf("expected owner to remain as priority 1 emergency contact, got %+v", remainingEm)
	}

	var remainingRels int64
	database.DB.Model(&models.PersonRelationship{}).Where("household_id = ?", householdID).Count(&remainingRels)
	if remainingRels != 3 {
		t.Fatalf("expected 3 relationships remaining after deleting contact, got %d", remainingRels)
	}
}

func TestBackfillLegacyPlayerContactsAndHouseholdPlayers(t *testing.T) {
	setupHandlerTestDB(t)
	if err := database.MigrateHouseholdSchema(database.DB); err != nil {
		t.Fatalf("MigrateHouseholdSchema: %v", err)
	}

	ownerID := "test-bf-owner-" + uuid.NewString()
	householdID := "test-bf-hh-" + uuid.NewString()
	p1ID := "test-bf-p1-" + uuid.NewString()
	p2ID := "test-bf-p2-" + uuid.NewString()
	pc1ID := "test-bf-pc1-" + uuid.NewString()
	pc2ID := "test-bf-pc2-" + uuid.NewString()
	now := time.Now()

	t.Cleanup(func() {
		database.DB.Exec("DELETE FROM household_contact_players WHERE household_contact_id IN (SELECT id FROM household_contacts WHERE household_id = ?)", householdID)
		database.DB.Delete(&models.PersonRelationship{}, "household_id = ?", householdID)
		database.DB.Delete(&models.HouseholdContact{}, "household_id = ?", householdID)
		database.DB.Delete(&models.PlayerContact{}, "id IN ?", []string{pc1ID, pc2ID})
		database.DB.Delete(&models.HouseholdPlayer{}, "household_id = ?", householdID)
		database.DB.Delete(&models.Player{}, "id IN ?", []string{p1ID, p2ID})
		database.DB.Delete(&models.Household{}, "id = ?", householdID)
		database.DB.Delete(&models.User{}, "id = ?", ownerID)
	})

	database.DB.Create(&models.User{ID: ownerID, FirstName: "Sam", LastName: "Lee", Gender: "female", CreatedAt: now, UpdatedAt: now})
	database.DB.Create(&models.Household{ID: householdID, OwnerID: ownerID, CreatedAt: now, UpdatedAt: now})
	database.DB.Create(&models.Player{ID: p1ID, FirstName: "Leo", LastName: "Lee", Gender: "male", CreatedAt: now, UpdatedAt: now})
	database.DB.Create(&models.Player{ID: p2ID, FirstName: "Mia", LastName: "Lee", Gender: "female", CreatedAt: now, UpdatedAt: now})
	database.DB.Create(&models.HouseholdPlayer{HouseholdID: householdID, PlayerID: p1ID, Relationship: "Mother"})
	database.DB.Create(&models.HouseholdPlayer{HouseholdID: householdID, PlayerID: p2ID, Relationship: "Family Friend"})
	database.DB.Create(&models.PlayerContact{
		ID: pc1ID, PlayerID: p1ID, FirstName: "Rose", LastName: "Kim", Gender: "female",
		Phone: "3035550101", Email: "rose@example.com", Relationship: "Grandmother", CreatedAt: now, UpdatedAt: now,
	})
	database.DB.Create(&models.PlayerContact{
		ID: pc2ID, PlayerID: p2ID, FirstName: "Rose", LastName: "Kim", Gender: "female",
		Phone: "3035550101", Email: "rose@example.com", Relationship: "Aunt", CreatedAt: now.Add(time.Second), UpdatedAt: now,
	})

	// Run twice to verify idempotency
	database.ApplySchemaConstraintsAndBackfill(database.DB)
	database.ApplySchemaConstraintsAndBackfill(database.DB)

	var contacts []models.HouseholdContact
	database.DB.Where("household_id = ?", householdID).Find(&contacts)
	if len(contacts) != 1 {
		t.Fatalf("expected 1 deduplicated household contact, got %d", len(contacts))
	}

	var links []models.HouseholdContactPlayer
	database.DB.Where("household_contact_id = ?", contacts[0].ID).Find(&links)
	if len(links) != 2 {
		t.Fatalf("expected 2 household_contact_players links, got %d", len(links))
	}

	var rels []models.PersonRelationship
	database.DB.Where("household_id = ?", householdID).Find(&rels)
	if len(rels) != 4 {
		t.Fatalf("expected 4 relationships (2 owner->player, 2 contact->player), got %d", len(rels))
	}
}

func TestVerifiedEmailAndPhoneCreateNotificationPreferences(t *testing.T) {
	setupHandlerTestDB(t)
	if err := database.MigrateHouseholdSchema(database.DB); err != nil {
		t.Fatalf("MigrateHouseholdSchema: %v", err)
	}

	userID := "test-notif-user-" + uuid.NewString()
	emailID := "test-notif-email-" + uuid.NewString()
	phoneID := "test-notif-phone-" + uuid.NewString()
	now := time.Now()

	t.Cleanup(func() {
		database.DB.Delete(&models.NotificationPreference{}, "user_id = ?", userID)
		database.DB.Delete(&models.ContactVerification{}, "target_id IN ?", []string{emailID, phoneID})
		database.DB.Delete(&models.UserEmail{}, "user_id = ?", userID)
		database.DB.Delete(&models.UserPhone{}, "user_id = ?", userID)
		database.DB.Delete(&models.User{}, "id = ?", userID)
	})

	database.DB.Create(&models.User{ID: userID, FirstName: "Alex", LastName: "Rivera", Gender: "male", CreatedAt: now, UpdatedAt: now})
	database.DB.Create(&models.UserEmail{ID: emailID, UserID: userID, Email: "alex+" + uuid.NewString()[:8] + "@example.com", IsPrimary: false, IsVerified: false, CreatedAt: now})
	database.DB.Create(&models.UserPhone{ID: phoneID, UserID: userID, Phone: "3035550188", IsPrimary: false, IsVerified: false, CreatedAt: now})
	emailOTP, _ := createOTP(emailID, "email")
	phoneOTP, _ := createOTP(phoneID, "phone")

	app := fiber.New()
	app.Use(func(c *fiber.Ctx) error {
		c.Locals("user_id", userID)
		return c.Next()
	})
	app.Post("/api/users/me/emails/:id/verify", VerifyEmail)
	app.Post("/api/users/me/phones/:id/verify", VerifyPhone)
	app.Get("/api/users/me/notifications", GetMyNotifications)

	// Verify secondary email
	eb, _ := json.Marshal(map[string]string{"code": emailOTP.Code})
	req := httptest.NewRequest("POST", "/api/users/me/emails/"+emailID+"/verify", bytes.NewReader(eb))
	req.Header.Set("Content-Type", "application/json")
	if resp, err := app.Test(req); err != nil || resp.StatusCode != 200 {
		t.Fatalf("expected 200 verifying email, got %v (err=%v)", resp.StatusCode, err)
	}

	// Verify secondary phone
	pb, _ := json.Marshal(map[string]string{"code": phoneOTP.Code})
	req = httptest.NewRequest("POST", "/api/users/me/phones/"+phoneID+"/verify", bytes.NewReader(pb))
	req.Header.Set("Content-Type", "application/json")
	if resp, err := app.Test(req); err != nil || resp.StatusCode != 200 {
		t.Fatalf("expected 200 verifying phone, got %v (err=%v)", resp.StatusCode, err)
	}

	// Fetch notifications and confirm 4 categories for email + 4 for phone = 8
	req = httptest.NewRequest("GET", "/api/users/me/notifications", nil)
	resp, err := app.Test(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("expected 200 fetching notifications, got %v (err=%v)", resp.StatusCode, err)
	}
	var prefs []NotificationPreferenceEnriched
	_ = json.NewDecoder(resp.Body).Decode(&prefs)
	if len(prefs) != 8 {
		t.Fatalf("expected 8 notification preferences (4 email + 4 phone), got %d", len(prefs))
	}
}

func TestValidateGraduationYearRules(t *testing.T) {
	now := time.Date(2026, time.December, 13, 12, 0, 0, 0, time.UTC)

	tests := []struct {
		name     string
		gradYear string
		dob      string
		wantOK   bool
	}{
		{"empty allowed", "", "2015-04-01", true},
		{"newborn 19 years out allowed", "2045", "2026-12-01", true},
		{"newborn 20 years out allowed", "2046", "2026-12-01", true},
		{"more than 20 years out rejected", "2047", "2026-12-01", false},
		{"16yo 2 years out allowed", "2028", "2010-05-01", true},
		{"16yo 4 years out soft-allowed on API", "2030", "2010-05-01", true},
		{"under 18 past year soft-allowed on API", "2025", "2010-05-01", true},
		{"18+ past year allowed", "2025", "2007-03-01", true},
		{"non-4-digit rejected", "26", "", false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := validateGraduationYear(tc.gradYear, tc.dob, now)
			if tc.wantOK && err != nil {
				t.Fatalf("expected valid, got error: %v", err)
			}
			if !tc.wantOK && err == nil {
				t.Fatalf("expected error, got valid")
			}
		})
	}
}

func TestHouseholdContactNotificationCapsAndContactLimit(t *testing.T) {
	setupHandlerTestDB(t)
	if err := database.MigrateHouseholdSchema(database.DB); err != nil {
		t.Fatalf("MigrateHouseholdSchema: %v", err)
	}

	userID := "test-cap-user-" + uuid.NewString()
	hhID := "test-cap-hh-" + uuid.NewString()
	email1ID := "test-cap-e1-" + uuid.NewString()
	now := time.Now()

	t.Cleanup(func() {
		database.DB.Delete(&models.NotificationPreference{}, "user_id = ?", userID)
		database.DB.Delete(&models.HouseholdContact{}, "household_id = ?", hhID)
		database.DB.Delete(&models.Household{}, "id = ?", hhID)
		database.DB.Delete(&models.UserEmail{}, "user_id = ?", userID)
		database.DB.Delete(&models.User{}, "id = ?", userID)
	})

	database.DB.Create(&models.User{ID: userID, FirstName: "Alex", LastName: "Rivera", Gender: "male", CreatedAt: now, UpdatedAt: now})
	database.DB.Create(&models.UserEmail{ID: email1ID, UserID: userID, Email: "owner+" + uuid.NewString()[:8] + "@example.com", IsPrimary: true, IsVerified: true, CreatedAt: now})
	database.DB.Create(&models.Household{ID: hhID, OwnerID: userID, CreatedAt: now, UpdatedAt: now})

	app := newTestHouseholdApp(userID)
	app.Get("/api/users/me/notifications", GetMyNotifications)
	app.Put("/api/users/me/notifications/:id", UpdateNotificationPreference)

	// Add 2 contacts with emails, then test billing cap (max 2 emails: owner + 1 contact allowed, 3rd rejected)
	var contactIDs []string
	for i := 0; i < 2; i++ {
		body, _ := json.Marshal(map[string]interface{}{
			"first_name": "Contact",
			"last_name":  string(rune('A' + i)),
			"dob":        "1985-06-15",
			"gender":     "female",
			"email":      "contact" + uuid.NewString()[:6] + "@example.com",
		})
		req := httptest.NewRequest("POST", "/api/households/"+hhID+"/contacts", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		resp, err := app.Test(req)
		if err != nil || resp.StatusCode != 201 {
			t.Fatalf("expected 201 creating contact %d, got %v", i, resp.StatusCode)
		}
		var ct models.HouseholdContact
		_ = json.NewDecoder(resp.Body).Decode(&ct)
		contactIDs = append(contactIDs, ct.ID)
	}

	req := httptest.NewRequest("GET", "/api/users/me/notifications", nil)
	resp, err := app.Test(req)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("expected 200 fetching notifications, got %v", resp.StatusCode)
	}
	var prefs []NotificationPreferenceEnriched
	_ = json.NewDecoder(resp.Body).Decode(&prefs)

	var contactBillingPrefs []NotificationPreferenceEnriched
	for _, p := range prefs {
		if p.TargetType == "contact_email" && p.Category == "billing" {
			contactBillingPrefs = append(contactBillingPrefs, p)
		}
	}
	if len(contactBillingPrefs) != 2 {
		t.Fatalf("expected 2 contact billing prefs, got %d", len(contactBillingPrefs))
	}

	// Enabling billing on first contact (total = 2: owner + contact 1) -> 200
	enableBody, _ := json.Marshal(map[string]bool{"enabled": true})
	req = httptest.NewRequest("PUT", "/api/users/me/notifications/"+contactBillingPrefs[0].ID, bytes.NewReader(enableBody))
	req.Header.Set("Content-Type", "application/json")
	if resp, err := app.Test(req); err != nil || resp.StatusCode != 200 {
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(resp.Body)
		t.Fatalf("expected 200 enabling 2nd billing email, got %v (body=%s)", resp.StatusCode, buf.String())
	}

	// Enabling billing on second contact (total = 3 > cap 2) -> 400
	req = httptest.NewRequest("PUT", "/api/users/me/notifications/"+contactBillingPrefs[1].ID, bytes.NewReader(enableBody))
	req.Header.Set("Content-Type", "application/json")
	if resp, err := app.Test(req); err != nil || resp.StatusCode != 400 {
		t.Fatalf("expected 400 exceeding billing email cap of 2, got %v", resp.StatusCode)
	}

	// Verify MaxHouseholdContacts (10): add 8 more -> 201, 11th -> 400
	for i := 2; i < MaxHouseholdContacts; i++ {
		body, _ := json.Marshal(map[string]interface{}{
			"first_name": "Extra",
			"last_name":  string(rune('A' + i)),
			"dob":        "1985-06-15",
			"gender":     "male",
		})
		req := httptest.NewRequest("POST", "/api/households/"+hhID+"/contacts", bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if resp, err := app.Test(req); err != nil || resp.StatusCode != 201 {
			t.Fatalf("expected 201 creating contact %d, got %v", i, resp.StatusCode)
		}
	}
	overLimitBody, _ := json.Marshal(map[string]interface{}{
		"first_name": "Over",
		"last_name":  "Limit",
		"gender":     "male",
	})
	req = httptest.NewRequest("POST", "/api/households/"+hhID+"/contacts", bytes.NewReader(overLimitBody))
	req.Header.Set("Content-Type", "application/json")
	if resp, err := app.Test(req); err != nil || resp.StatusCode != 400 {
		t.Fatalf("expected 400 exceeding MaxHouseholdContacts (%d), got %v", MaxHouseholdContacts, resp.StatusCode)
	}
}
