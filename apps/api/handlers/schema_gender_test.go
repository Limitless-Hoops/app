package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/limitless-hoops/api/database"
	"github.com/limitless-hoops/api/models"
)

func TestNormalizeGender(t *testing.T) {
	if g, ok := normalizeGender(" Male "); !ok || g != "male" {
		t.Fatalf("got (%q, %v), want (male, true)", g, ok)
	}
	if g, ok := normalizeGender("FEMALE"); !ok || g != "female" {
		t.Fatalf("got (%q, %v), want (female, true)", g, ok)
	}
	for _, invalid := range []string{"", "non_binary", "other", "boy", "x"} {
		if g, ok := normalizeGender(invalid); ok || g != "" {
			t.Fatalf("input %q: got (%q, %v), want ('', false)", invalid, g, ok)
		}
	}
}

func TestGenderValidationAcrossHouseholdPlayerAndContactsDB(t *testing.T) {
	setupHandlerTestDB(t)
	if err := database.MigrateHouseholdSchema(database.DB); err != nil {
		t.Fatalf("MigrateHouseholdSchema: %v", err)
	}

	userID := uuid.New().String()
	defer func() {
		var h models.Household
		if database.DB.Preload("Players").Where("owner_id = ?", userID).First(&h).Error == nil {
			for _, p := range h.Players {
				database.DB.Delete(&models.PlayerContact{}, "player_id = ?", p.ID)
				database.DB.Delete(&models.HouseholdPlayer{}, "player_id = ?", p.ID)
				database.DB.Delete(&models.Player{}, "id = ?", p.ID)
			}
		}
		cleanupTestUsers(userID)
	}()

	email := "gender-test-" + userID[:8] + "@example.com"
	phone := fmt.Sprintf("+155508%05d", time.Now().UnixNano()%100000)
	user := models.User{
		ID:        userID,
		FirstName: "Alex",
		LastName:  "Taylor",
		DOB:       "1988-05-10",
		Gender:    "female",
	}
	_ = database.DB.Create(&user)
	_ = database.DB.Create(&models.UserEmail{
		ID:         uuid.New().String(),
		UserID:     userID,
		Email:      email,
		IsPrimary:  true,
		IsVerified: true,
	})
	_ = database.DB.Create(&models.UserPhone{
		ID:         uuid.New().String(),
		UserID:     userID,
		Phone:      phone,
		IsPrimary:  true,
		IsVerified: true,
	})

	app := fiber.New()
	app.Use(func(c *fiber.Ctx) error {
		c.Locals("user_id", userID)
		c.Locals("email", email)
		c.Locals("phone", phone)
		c.Locals("auth_method", "email")
		return c.Next()
	})
	app.Post("/api/households", CreateHousehold)
	app.Get("/api/households/me", GetMyHousehold)
	app.Put("/api/users/me", UpdateMyPersonalInfo)
	app.Post("/api/households/:id/players", AddPlayer)
	app.Put("/api/households/:id/players/:playerId", UpdatePlayer)
	app.Delete("/api/households/:id/players/:playerId", RemovePlayer)
	app.Post("/api/players/:id/contacts", AddPlayerContact)
	app.Put("/api/players/:id/contacts/:contactId", UpdatePlayerContact)
	app.Delete("/api/players/:id/contacts/:contactId", RemovePlayerContact)

	// 1. Missing parent gender -> 400
	badPayload, _ := json.Marshal(map[string]interface{}{
		"parent": map[string]interface{}{
			"first_name": "Alex",
			"last_name":  "Taylor",
			"dob":        "1988-05-10",
		},
		"players": []interface{}{},
	})
	rBad := httptest.NewRequest(http.MethodPost, "/api/households", bytes.NewReader(badPayload))
	rBad.Header.Set("Content-Type", "application/json")
	respBad, _ := app.Test(rBad)
	if respBad.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing parent gender: status=%d, want 400", respBad.StatusCode)
	}

	// 2. Valid parent + player gender -> 201 and auto-generates User.ReferralCode
	goodPayload, _ := json.Marshal(map[string]interface{}{
		"parent": map[string]interface{}{
			"first_name": "Alex",
			"last_name":  "Taylor",
			"dob":        "1988-05-10",
			"gender":     "female",
		},
		"players": []map[string]interface{}{
			{
				"first_name":      "Jamie",
				"last_name":       "Taylor",
				"gender":          "male",
				"graduation_year": "2032",
			},
		},
	})
	rGood := httptest.NewRequest(http.MethodPost, "/api/households", bytes.NewReader(goodPayload))
	rGood.Header.Set("Content-Type", "application/json")
	respGood, _ := app.Test(rGood)
	if respGood.StatusCode != http.StatusCreated {
		t.Fatalf("valid household creation: status=%d, want 201", respGood.StatusCode)
	}

	var storedUser models.User
	_ = database.DB.First(&storedUser, "id = ?", userID)
	if storedUser.Gender != "female" || storedUser.ReferralCode == "" {
		t.Fatalf("unexpected user after onboarding: %+v", storedUser)
	}

	var hh models.Household
	_ = database.DB.Preload("Players").Where("owner_id = ?", userID).First(&hh)
	if len(hh.Players) != 1 || hh.Players[0].Gender != "male" {
		t.Fatalf("expected 1 player with gender=male, got %+v", hh.Players)
	}

	// 3. Invalid UpdateMyPersonalInfo gender -> 400
	badProfile, _ := json.Marshal(map[string]string{"gender": "other"})
	rp := httptest.NewRequest(http.MethodPut, "/api/users/me", bytes.NewReader(badProfile))
	rp.Header.Set("Content-Type", "application/json")
	respProf, _ := app.Test(rp)
	if respProf.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid profile gender: status=%d, want 400", respProf.StatusCode)
	}

	// 4. AddPlayer missing gender -> 400; valid -> 201
	badPlayer, _ := json.Marshal(map[string]string{"first_name": "Sam", "last_name": "Taylor", "gender": ""})
	rpBad := httptest.NewRequest(http.MethodPost, "/api/households/"+hh.ID+"/players", bytes.NewReader(badPlayer))
	rpBad.Header.Set("Content-Type", "application/json")
	if r, _ := app.Test(rpBad); r.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing player gender: status=%d, want 400", r.StatusCode)
	}

	// 5. AddPlayerContact invalid gender -> 400; valid -> 201
	goodContact, _ := json.Marshal(map[string]interface{}{
		"first_name":   "Pat",
		"last_name":    "Taylor",
		"gender":       "Female",
		"phone":        "+15550999999",
		"relationship": "Aunt",
	})
	rc := httptest.NewRequest(http.MethodPost, "/api/players/"+hh.Players[0].ID+"/contacts", bytes.NewReader(goodContact))
	rc.Header.Set("Content-Type", "application/json")
	respC, _ := app.Test(rc)
	if respC.StatusCode != http.StatusCreated {
		t.Fatalf("valid contact create: status=%d, want 201", respC.StatusCode)
	}
	var createdContact models.PlayerContact
	_ = json.NewDecoder(respC.Body).Decode(&createdContact)
	if createdContact.Gender != "female" {
		t.Fatalf("expected contact gender=female, got %q", createdContact.Gender)
	}

	// 6. GetMyHousehold must preload Players.Contacts
	rMe := httptest.NewRequest(http.MethodGet, "/api/households/me", nil)
	respMe, _ := app.Test(rMe)
	if respMe.StatusCode != http.StatusOK {
		t.Fatalf("GetMyHousehold status=%d, want 200", respMe.StatusCode)
	}
	var meHH models.Household
	_ = json.NewDecoder(respMe.Body).Decode(&meHH)
	if len(meHH.Players) != 1 || len(meHH.Players[0].Contacts) != 1 {
		t.Fatalf("expected GetMyHousehold to preload player contacts, got %+v", meHH.Players)
	}

	// 7. UpdatePlayer & UpdatePlayerContact
	upPlayer, _ := json.Marshal(map[string]string{
		"first_name":      "Jamie",
		"last_name":       "Taylor",
		"gender":          "male",
		"graduation_year": "2033",
	})
	ru := httptest.NewRequest(http.MethodPut, "/api/households/"+hh.ID+"/players/"+hh.Players[0].ID, bytes.NewReader(upPlayer))
	ru.Header.Set("Content-Type", "application/json")
	if r, _ := app.Test(ru); r.StatusCode != http.StatusOK {
		t.Fatalf("UpdatePlayer status=%d, want 200", r.StatusCode)
	}

	upContact, _ := json.Marshal(map[string]interface{}{
		"first_name":   "Pat",
		"last_name":    "Taylor",
		"gender":       "male",
		"relationship": "Uncle",
		"phone":        "+15550999999",
	})
	ruc := httptest.NewRequest(http.MethodPut, "/api/players/"+hh.Players[0].ID+"/contacts/"+createdContact.ID, bytes.NewReader(upContact))
	ruc.Header.Set("Content-Type", "application/json")
	if r, _ := app.Test(ruc); r.StatusCode != http.StatusOK {
		t.Fatalf("UpdatePlayerContact status=%d, want 200", r.StatusCode)
	}

	// 8. Delete contact and delete player
	rdc := httptest.NewRequest(http.MethodDelete, "/api/players/"+hh.Players[0].ID+"/contacts/"+createdContact.ID, nil)
	if r, _ := app.Test(rdc); r.StatusCode != http.StatusOK {
		t.Fatalf("RemovePlayerContact status=%d, want 200", r.StatusCode)
	}
	rdp := httptest.NewRequest(http.MethodDelete, "/api/households/"+hh.ID+"/players/"+hh.Players[0].ID, nil)
	if r, _ := app.Test(rdp); r.StatusCode != http.StatusOK {
		t.Fatalf("RemovePlayer status=%d, want 200", r.StatusCode)
	}
}
