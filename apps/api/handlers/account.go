package handlers

import (
	"strings"
	"time"

	"github.com/gofiber/fiber/v2"
	"github.com/google/uuid"
	"github.com/limitless-hoops/api/database"
	"github.com/limitless-hoops/api/mail"
	"github.com/limitless-hoops/api/models"
	"gorm.io/gorm"
)

// DTOs for the incoming JSON
type CreateHouseholdRequest struct {
	Parent struct {
		FirstName                  string `json:"first_name"`
		LastName                   string `json:"last_name"`
		Email                      string `json:"email"`
		Phone                      string `json:"phone"`
		DOB                        string `json:"dob"`
		KeepPulledEmailAsSecondary bool   `json:"keep_pulled_email_as_secondary"`
		KeepPulledPhoneAsSecondary bool   `json:"keep_pulled_phone_as_secondary"`
	} `json:"parent"`
	Players []struct {
		FirstName      string `json:"first_name"`
		LastName       string `json:"last_name"`
		GraduationYear string `json:"graduation_year"`
	} `json:"players"`
}

func createDefaultContactNotifPrefs(tx *gorm.DB, userID, targetType, targetID string) error {
	for _, cat := range []string{"billing", "events", "announcements", "security"} {
		pref := models.NotificationPreference{
			ID:         uuid.New().String(),
			UserID:     userID,
			TargetType: targetType,
			TargetID:   targetID,
			Category:   cat,
			Enabled:    true,
		}
		if err := tx.Create(&pref).Error; err != nil {
			return err
		}
	}
	return nil
}

func ensureOnboardingPrimaryEmail(tx *gorm.DB, userID, email, jwtEmail, sourceProvider, authMethod string, keepPulledAsSecondary bool) (string, string, error) {
	var conflictingEmail models.UserEmail
	if err := tx.Where("LOWER(email) = ? AND is_primary = ? AND user_id != ?", email, true, userID).First(&conflictingEmail).Error; err == nil {
		return "", "", fiber.NewError(fiber.StatusConflict, "This email is already the primary email on another Limitless Hoops account.")
	}

	var existingPrimary models.UserEmail
	hasPrimary := tx.Where("user_id = ? AND is_primary = ?", userID, true).First(&existingPrimary).Error == nil
	if hasPrimary {
		if normalizeEmail(existingPrimary.Email) == email {
			return "", "", nil
		}
		if keepPulledAsSecondary {
			if err := tx.Model(&existingPrimary).Update("is_primary", false).Error; err != nil {
				return "", "", err
			}
		} else {
			tx.Where("target_id = ? AND target_type = ?", existingPrimary.ID, "email").Delete(&models.NotificationPreference{})
			tx.Where("target_id = ? AND target_type = ?", existingPrimary.ID, "email").Delete(&models.ContactVerification{})
			if err := tx.Delete(&existingPrimary).Error; err != nil {
				return "", "", err
			}
		}
	}

	// Promote an existing secondary email if the user entered one already on their account.
	var existingMatch models.UserEmail
	if err := tx.Where("user_id = ? AND LOWER(email) = ?", userID, email).First(&existingMatch).Error; err == nil {
		if err := tx.Model(&existingMatch).Update("is_primary", true).Error; err != nil {
			return "", "", err
		}
		if !existingMatch.IsVerified {
			return existingMatch.ID, existingMatch.Email, nil
		}
		return "", "", nil
	}

	isVerified := (authMethod == "email" && email == jwtEmail) ||
		((sourceProvider == "google" || sourceProvider == "apple" || sourceProvider == "facebook") && email == jwtEmail)
	emailProvider := "manual"
	if email == jwtEmail && sourceProvider != "" {
		emailProvider = sourceProvider
	}

	newPrimary := models.UserEmail{
		ID:             uuid.New().String(),
		UserID:         userID,
		Email:          email,
		IsPrimary:      true,
		IsVerified:     isVerified,
		SourceProvider: emailProvider,
		CreatedAt:      time.Now(),
	}
	if err := tx.Create(&newPrimary).Error; err != nil {
		return "", "", err
	}
	if err := createDefaultContactNotifPrefs(tx, userID, "email", newPrimary.ID); err != nil {
		return "", "", err
	}

	// If no primary row existed previously (e.g. unverified email skipped at OAuth create)
	// and the user chose to keep the pulled JWT email as secondary, preserve it.
	if !hasPrimary && keepPulledAsSecondary && jwtEmail != "" && jwtEmail != email {
		var pulledMatch models.UserEmail
		if err := tx.Where("user_id = ? AND LOWER(email) = ?", userID, jwtEmail).First(&pulledMatch).Error; err != nil {
			sec := models.UserEmail{
				ID:             uuid.New().String(),
				UserID:         userID,
				Email:          jwtEmail,
				IsPrimary:      false,
				IsVerified:     sourceProvider == "google" || sourceProvider == "apple" || sourceProvider == "facebook",
				SourceProvider: sourceProvider,
				CreatedAt:      time.Now(),
			}
			if err := tx.Create(&sec).Error; err != nil {
				return "", "", err
			}
			if err := createDefaultContactNotifPrefs(tx, userID, "email", sec.ID); err != nil {
				return "", "", err
			}
		}
	}

	if !newPrimary.IsVerified {
		return newPrimary.ID, newPrimary.Email, nil
	}
	return "", "", nil
}

type preparedContactResult struct {
	AlreadyVerified bool   `json:"already_verified"`
	ID              string `json:"id"`
	Value           string `json:"value"`
	DevCode         string `json:"dev_code,omitempty"`
}

func stageOnboardingEmail(userID, email string) (*preparedContactResult, error) {
	email = normalizeEmail(email)
	if email == "" || !strings.Contains(email, "@") || !strings.Contains(email, ".") {
		return nil, fiber.NewError(fiber.StatusBadRequest, "Valid email address is required")
	}

	// Primary emails must remain unique across all accounts.
	var conflicting models.UserEmail
	if err := database.DB.Where("LOWER(email) = ? AND is_primary = ? AND user_id != ?", email, true, userID).First(&conflicting).Error; err == nil {
		return nil, fiber.NewError(fiber.StatusConflict, "This email is already the primary email on another Limitless Hoops account.")
	}

	// Reuse an existing email on this user if present (e.g., reverted to verified pulled email
	// or retrying the same unverified staging email).
	var existing models.UserEmail
	if err := database.DB.Where("user_id = ? AND LOWER(email) = ?", userID, email).First(&existing).Error; err == nil {
		if existing.IsVerified {
			return &preparedContactResult{AlreadyVerified: true, ID: existing.ID, Value: existing.Email}, nil
		}
		otp, otpErr := createOTP(existing.ID, "email")
		if otpErr != nil {
			return nil, fiber.NewError(fiber.StatusInternalServerError, "Failed to generate verification code")
		}
		if sendErr := sendEmailOTPForPurpose(existing.Email, otp.Code, mail.PurposeOnboarding, ""); sendErr != nil {
			return nil, fiber.NewError(fiber.StatusInternalServerError, "Failed to send verification code")
		}
		return &preparedContactResult{AlreadyVerified: false, ID: existing.ID, Value: existing.Email}, nil
	}

	var staged models.UserEmail
	txErr := database.DB.Transaction(func(tx *gorm.DB) error {
		var stale []models.UserEmail
		if err := tx.Where("user_id = ? AND is_primary = ? AND is_verified = ?", userID, false, false).Find(&stale).Error; err == nil {
			for _, s := range stale {
				tx.Where("target_id = ? AND target_type = ?", s.ID, "email").Delete(&models.NotificationPreference{})
				tx.Where("target_id = ? AND target_type = ?", s.ID, "email").Delete(&models.ContactVerification{})
				tx.Delete(&s)
			}
		}

		staged = models.UserEmail{
			ID:             uuid.New().String(),
			UserID:         userID,
			Email:          email,
			IsPrimary:      false,
			IsVerified:     false,
			SourceProvider: "manual",
			CreatedAt:      time.Now(),
		}
		if err := tx.Create(&staged).Error; err != nil {
			return err
		}
		return createDefaultContactNotifPrefs(tx, userID, "email", staged.ID)
	})
	if txErr != nil {
		return nil, fiber.NewError(fiber.StatusInternalServerError, "Failed to prepare email verification")
	}

	otp, otpErr := createOTP(staged.ID, "email")
	if otpErr != nil {
		database.DB.Delete(&staged)
		return nil, fiber.NewError(fiber.StatusInternalServerError, "Failed to generate verification code")
	}
	if sendErr := sendEmailOTPForPurpose(staged.Email, otp.Code, mail.PurposeOnboarding, ""); sendErr != nil {
		database.DB.Where("target_id = ? AND target_type = ?", staged.ID, "email").Delete(&models.NotificationPreference{})
		database.DB.Delete(&staged)
		return nil, fiber.NewError(fiber.StatusInternalServerError, "Failed to send verification email. Check API logs or SMTP configuration.")
	}

	return &preparedContactResult{AlreadyVerified: false, ID: staged.ID, Value: staged.Email}, nil
}

func stageOnboardingPhone(userID, rawPhone string) (*preparedContactResult, error) {
	phone := normalizePhone(rawPhone)
	if phone == "" {
		return nil, fiber.NewError(fiber.StatusBadRequest, "Valid phone number is required")
	}

	var conflicting models.UserPhone
	if err := database.DB.Where("phone = ? AND is_primary = ? AND user_id != ?", phone, true, userID).First(&conflicting).Error; err == nil {
		return nil, fiber.NewError(fiber.StatusConflict, "This phone number is already the primary phone on another Limitless Hoops account.")
	}

	var existing models.UserPhone
	if err := database.DB.Where("user_id = ? AND phone = ?", userID, phone).First(&existing).Error; err == nil {
		if existing.IsVerified {
			return &preparedContactResult{AlreadyVerified: true, ID: existing.ID, Value: existing.Phone}, nil
		}
		otp, otpErr := createOTP(existing.ID, "phone")
		if otpErr != nil {
			return nil, fiber.NewError(fiber.StatusInternalServerError, "Failed to generate verification code")
		}
		if sendErr := sendPhoneOTP(existing.Phone, otp.Code); sendErr != nil {
			return nil, fiber.NewError(fiber.StatusInternalServerError, "Failed to send SMS verification code")
		}
		res := &preparedContactResult{AlreadyVerified: false, ID: existing.ID, Value: existing.Phone}
		if isMockSMSPreviewEnabled() {
			res.DevCode = otp.Code
		}
		return res, nil
	}

	var staged models.UserPhone
	txErr := database.DB.Transaction(func(tx *gorm.DB) error {
		var stale []models.UserPhone
		if err := tx.Where("user_id = ? AND is_primary = ? AND is_verified = ?", userID, false, false).Find(&stale).Error; err == nil {
			for _, s := range stale {
				tx.Where("target_id = ? AND target_type = ?", s.ID, "phone").Delete(&models.NotificationPreference{})
				tx.Where("target_id = ? AND target_type = ?", s.ID, "phone").Delete(&models.ContactVerification{})
				tx.Delete(&s)
			}
		}

		staged = models.UserPhone{
			ID:         uuid.New().String(),
			UserID:     userID,
			Phone:      phone,
			IsPrimary:  false,
			IsVerified: false,
			CreatedAt:  time.Now(),
		}
		if err := tx.Create(&staged).Error; err != nil {
			return err
		}
		return createDefaultContactNotifPrefs(tx, userID, "phone", staged.ID)
	})
	if txErr != nil {
		return nil, fiber.NewError(fiber.StatusInternalServerError, "Failed to prepare phone verification")
	}

	otp, otpErr := createOTP(staged.ID, "phone")
	if otpErr != nil {
		database.DB.Delete(&staged)
		return nil, fiber.NewError(fiber.StatusInternalServerError, "Failed to generate verification code")
	}
	if sendErr := sendPhoneOTP(staged.Phone, otp.Code); sendErr != nil {
		database.DB.Where("target_id = ? AND target_type = ?", staged.ID, "phone").Delete(&models.NotificationPreference{})
		database.DB.Delete(&staged)
		return nil, fiber.NewError(fiber.StatusInternalServerError, "Failed to send SMS verification code")
	}

	res := &preparedContactResult{AlreadyVerified: false, ID: staged.ID, Value: staged.Phone}
	if isMockSMSPreviewEnabled() {
		res.DevCode = otp.Code
	}
	return res, nil
}

// PrepareOnboardingContacts handles POST /api/households/onboarding/prepare (protected).
// Checks uniqueness of both primary email and phone, and stages OTP verification for
// any new or changed contact info before the household is finalized.
func PrepareOnboardingContacts(c *fiber.Ctx) error {
	userID, err := resolveUserID(c)
	if err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Unauthorized"})
	}

	var existingHH models.Household
	if database.DB.Where("owner_id = ?", userID).First(&existingHH).Error == nil {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{
			"error": "Account setup is already completed. Please manage contacts in Account Settings.",
		})
	}

	var req struct {
		Email              string `json:"email"`
		Phone              string `json:"phone"`
		RequireEmailVerify bool   `json:"require_email_verify"`
		RequirePhoneVerify bool   `json:"require_phone_verify"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}

	email := normalizeEmail(req.Email)
	if email == "" || !strings.Contains(email, "@") || !strings.Contains(email, ".") {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Valid email address is required"})
	}
	phone := normalizePhone(req.Phone)
	if phone == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Valid phone number is required"})
	}

	var conflictEmail models.UserEmail
	if err := database.DB.Where("LOWER(email) = ? AND is_primary = ? AND user_id != ?", email, true, userID).First(&conflictEmail).Error; err == nil {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{
			"error": "This email is already the primary email on another Limitless Hoops account.",
		})
	}
	var conflictPhone models.UserPhone
	if err := database.DB.Where("phone = ? AND is_primary = ? AND user_id != ?", phone, true, userID).First(&conflictPhone).Error; err == nil {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{
			"error": "This phone number is already the primary phone on another Limitless Hoops account.",
		})
	}

	var verifyEmail *preparedContactResult
	if req.RequireEmailVerify {
		res, prepErr := stageOnboardingEmail(userID, email)
		if prepErr != nil {
			if fe, ok := prepErr.(*fiber.Error); ok {
				return c.Status(fe.Code).JSON(fiber.Map{"error": fe.Message})
			}
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": prepErr.Error()})
		}
		if !res.AlreadyVerified {
			verifyEmail = res
		}
	}

	var verifyPhone *preparedContactResult
	if req.RequirePhoneVerify {
		res, prepErr := stageOnboardingPhone(userID, phone)
		if prepErr != nil {
			if fe, ok := prepErr.(*fiber.Error); ok {
				return c.Status(fe.Code).JSON(fiber.Map{"error": fe.Message})
			}
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": prepErr.Error()})
		}
		if !res.AlreadyVerified {
			verifyPhone = res
		}
	}

	return c.JSON(fiber.Map{
		"verify_email": verifyEmail,
		"verify_phone": verifyPhone,
	})
}

// PrepareOnboardingEmail handles POST /api/households/onboarding/prepare-email (protected).
// Validates uniqueness and sends an OTP for a new or changed onboarding email so the user
// verifies ownership before the household is finalized.
func PrepareOnboardingEmail(c *fiber.Ctx) error {
	userID, err := resolveUserID(c)
	if err != nil {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Unauthorized"})
	}

	var existingHH models.Household
	if database.DB.Where("owner_id = ?", userID).First(&existingHH).Error == nil {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{
			"error": "Account setup is already completed. Please manage emails in Account Settings.",
		})
	}

	var req struct {
		Email string `json:"email"`
		Phone string `json:"phone"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}

	// Also fail fast on primary phone collisions before sending an email OTP.
	if phone := normalizePhone(req.Phone); phone != "" {
		var conflictingPhone models.UserPhone
		if err := database.DB.Where("phone = ? AND is_primary = ? AND user_id != ?", phone, true, userID).First(&conflictingPhone).Error; err == nil {
			return c.Status(fiber.StatusConflict).JSON(fiber.Map{
				"error": "This phone number is already the primary phone on another Limitless Hoops account.",
			})
		}
	}

	res, prepErr := stageOnboardingEmail(userID, req.Email)
	if prepErr != nil {
		if fe, ok := prepErr.(*fiber.Error); ok {
			return c.Status(fe.Code).JSON(fiber.Map{"error": fe.Message})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": prepErr.Error()})
	}

	return c.JSON(fiber.Map{
		"already_verified": res.AlreadyVerified,
		"verify_email_id":  res.ID,
		"verify_email":     res.Value,
	})
}

func ensureOnboardingPrimaryPhone(tx *gorm.DB, userID, phone, jwtPhone, authMethod string, keepPulledAsSecondary bool) error {
	var conflictingPhone models.UserPhone
	if err := tx.Where("phone = ? AND is_primary = ? AND user_id != ?", phone, true, userID).First(&conflictingPhone).Error; err == nil {
		return fiber.NewError(fiber.StatusConflict, "This phone number is already the primary phone on another Limitless Hoops account.")
	}

	var existingPrimary models.UserPhone
	hasPrimary := tx.Where("user_id = ? AND is_primary = ?", userID, true).First(&existingPrimary).Error == nil
	if hasPrimary {
		if normalizePhone(existingPrimary.Phone) == phone {
			return nil
		}
		if keepPulledAsSecondary {
			if err := tx.Model(&existingPrimary).Update("is_primary", false).Error; err != nil {
				return err
			}
		} else {
			tx.Where("target_id = ? AND target_type = ?", existingPrimary.ID, "phone").Delete(&models.NotificationPreference{})
			tx.Where("target_id = ? AND target_type = ?", existingPrimary.ID, "phone").Delete(&models.ContactVerification{})
			if err := tx.Delete(&existingPrimary).Error; err != nil {
				return err
			}
		}
	}

	var existingMatch models.UserPhone
	if err := tx.Where("user_id = ? AND phone = ?", userID, phone).First(&existingMatch).Error; err == nil {
		return tx.Model(&existingMatch).Update("is_primary", true).Error
	}

	newPrimary := models.UserPhone{
		ID:         uuid.New().String(),
		UserID:     userID,
		Phone:      phone,
		IsPrimary:  true,
		IsVerified: authMethod == "phone" && phone == jwtPhone,
		CreatedAt:  time.Now(),
	}
	if err := tx.Create(&newPrimary).Error; err != nil {
		return err
	}
	if err := createDefaultContactNotifPrefs(tx, userID, "phone", newPrimary.ID); err != nil {
		return err
	}

	if !hasPrimary && keepPulledAsSecondary && jwtPhone != "" && jwtPhone != phone {
		var pulledMatch models.UserPhone
		if err := tx.Where("user_id = ? AND phone = ?", userID, jwtPhone).First(&pulledMatch).Error; err != nil {
			sec := models.UserPhone{
				ID:         uuid.New().String(),
				UserID:     userID,
				Phone:      jwtPhone,
				IsPrimary:  false,
				IsVerified: false,
				CreatedAt:  time.Now(),
			}
			if err := tx.Create(&sec).Error; err != nil {
				return err
			}
			if err := createDefaultContactNotifPrefs(tx, userID, "phone", sec.ID); err != nil {
				return err
			}
		}
	}

	return nil
}

func CreateHousehold(c *fiber.Ctx) error {
	var req CreateHouseholdRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Cannot parse JSON",
		})
	}

	sub, ok := c.Locals("user_id").(string)
	if !ok || sub == "" {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Unauthorized: missing user_id"})
	}

	jwtEmailRaw, _ := c.Locals("email").(string)
	jwtEmail := normalizeEmail(jwtEmailRaw)
	email := normalizeEmail(req.Parent.Email)
	if email == "" {
		email = jwtEmail
	}
	if email == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Primary email address is required"})
	}
	req.Parent.Email = email

	jwtPhoneRaw, _ := c.Locals("phone").(string)
	jwtPhone := normalizePhone(jwtPhoneRaw)
	phone := normalizePhone(req.Parent.Phone)
	if phone == "" {
		phone = jwtPhone
	}
	if phone == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Primary phone number is required"})
	}
	req.Parent.Phone = phone

	// Age validation (18+) — H6: use proper calendar arithmetic, not 18*365 days
	if req.Parent.DOB == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Date of birth is required"})
	}
	dobTime, err := time.Parse("2006-01-02", req.Parent.DOB)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid date format for DOB"})
	}
	now := time.Now()
	minAge := time.Date(now.Year()-18, now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	if dobTime.After(minAge) {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "You must be at least 18 years old to create an account"})
	}

	// Determine source provider and auth method from JWT locals
	sourceProvider := "manual"
	if p, ok := c.Locals("provider").(string); ok && p != "" {
		sourceProvider = p
	}
	authMethod := "email"
	if m, ok := c.Locals("auth_method").(string); ok && m != "" {
		authMethod = m
	}

	var verifyEmailID string
	var verifyEmailAddr string

	err = database.DB.Transaction(func(tx *gorm.DB) error {
		var user models.User

		// 1. Look up user strictly by their account ID (JWT sub)
		if err := tx.First(&user, "id = ?", sub).Error; err == nil {
			// Backfill profile fields collected at onboarding. Accounts are now
			// created at OTP or OAuth login, so name/DOB may be empty here on the
			// first household creation.
			updates := map[string]interface{}{}
			if user.FirstName == "" && req.Parent.FirstName != "" {
				updates["first_name"] = req.Parent.FirstName
			}
			if user.LastName == "" && req.Parent.LastName != "" {
				updates["last_name"] = req.Parent.LastName
			}
			if user.DOB == "" && req.Parent.DOB != "" {
				updates["dob"] = req.Parent.DOB
			}
			if len(updates) > 0 {
				updates["updated_at"] = time.Now()
				if err := tx.Model(&user).Updates(updates).Error; err != nil {
					return err
				}
			}

			// H8: check if they also have a household.
			// If yes, just return (idempotent). If no, continue to ensure primary contacts & create household.
			var existingHousehold models.Household
			if tx.Where("owner_id = ?", user.ID).First(&existingHousehold).Error == nil {
				return nil
			}
		} else {
			// 2. User does not exist yet — create new user with ID = sub
			user = models.User{
				ID:        sub,
				FirstName: req.Parent.FirstName,
				LastName:  req.Parent.LastName,
				DOB:       req.Parent.DOB,
				CreatedAt: time.Now(),
				UpdatedAt: time.Now(),
			}
			if err := tx.Create(&user).Error; err != nil {
				return err
			}
		}

		var err error
		verifyEmailID, verifyEmailAddr, err = ensureOnboardingPrimaryEmail(
			tx, user.ID, email, jwtEmail, sourceProvider, authMethod, req.Parent.KeepPulledEmailAsSecondary,
		)
		if err != nil {
			return err
		}

		if err := ensureOnboardingPrimaryPhone(
			tx, user.ID, phone, jwtPhone, authMethod, req.Parent.KeepPulledPhoneAsSecondary,
		); err != nil {
			return err
		}

		// 1. Create Household linked directly to User
		householdID := uuid.New().String()
		household := models.Household{
			ID:        householdID,
			OwnerID:   user.ID,
			CreatedAt: time.Now(),
			UpdatedAt: time.Now(),
		}
		if err := tx.Create(&household).Error; err != nil {
			return err
		}

		// 3. Create Players
		for _, pReq := range req.Players {
			playerID := uuid.New().String()
			player := models.Player{
				ID:             playerID,
				FirstName:      pReq.FirstName,
				LastName:       pReq.LastName,
				GraduationYear: pReq.GraduationYear,
				CreatedAt:      time.Now(),
				UpdatedAt:      time.Now(),
			}
			if err := tx.Create(&player).Error; err != nil {
				return err
			}
			
			// Link player to household
			hp := models.HouseholdPlayer{
				HouseholdID:  householdID,
				PlayerID:     player.ID,
				Relationship: "Primary",
			}
			if err := tx.Create(&hp).Error; err != nil {
				return err
			}
		}

		return nil
	})

	if err != nil {
		if e, ok := err.(*fiber.Error); ok {
			return c.Status(e.Code).JSON(fiber.Map{
				"error": e.Message,
			})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error":   "Failed to create household",
			"details": err.Error(),
		})
	}

	resp := fiber.Map{
		"message": "Household created successfully",
	}
	if verifyEmailID != "" && verifyEmailAddr != "" {
		if otp, err := createOTP(verifyEmailID, "email"); err == nil {
			_ = sendEmailOTPForPurpose(verifyEmailAddr, otp.Code, mail.PurposeOnboarding, "")
		}
		resp["verify_email_id"] = verifyEmailID
		resp["verify_email"] = verifyEmailAddr
	}

	return c.Status(fiber.StatusCreated).JSON(resp)
}

func GetMyHousehold(c *fiber.Ctx) error {
	sub, ok := c.Locals("user_id").(string)
	if !ok || sub == "" {
		return c.Status(fiber.StatusUnauthorized).JSON(fiber.Map{"error": "Unauthorized"})
	}

	var household models.Household
	if err := database.DB.
		Preload("Owner").
		Preload("Owner.Emails").
		Preload("Owner.Phones").
		Preload("Players").
		First(&household, "owner_id = ?", sub).Error; err != nil {
		return c.JSON(nil)
	}

	return c.JSON(household)
}

func GetHousehold(c *fiber.Ctx) error {
	id := c.Params("id")

	var household models.Household
	// Preload the related Users and Players
	if err := database.DB.Preload("Users").Preload("Players").First(&household, "id = ?", id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"error": "Household not found",
		})
	}

	return c.JSON(household)
}

type AddPlayerRequest struct {
	FirstName      string `json:"first_name"`
	LastName       string `json:"last_name"`
	DOB            string `json:"dob"`
	GraduationYear string `json:"graduation_year"`
	Email          string `json:"email"`
	Phone          string `json:"phone"`
	Relationship   string `json:"relationship"`
}

func AddPlayer(c *fiber.Ctx) error {
	householdID := c.Params("id")
	var req AddPlayerRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}

	if req.DOB != "" {
		dobTime, err := time.Parse("2006-01-02", req.DOB)
		if err == nil && dobTime.After(time.Now()) {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Date of birth cannot be in the future"})
		}
	}

	playerID := uuid.New().String()
	player := models.Player{
		ID:             playerID,
		FirstName:      req.FirstName,
		LastName:       req.LastName,
		DOB:            req.DOB,
		GraduationYear: req.GraduationYear,
		Email:          req.Email,
		Phone:          req.Phone,
		CreatedAt:      time.Now(),
		UpdatedAt:      time.Now(),
	}

	err := database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&player).Error; err != nil {
			return err
		}
		
		hp := models.HouseholdPlayer{
			HouseholdID:  householdID,
			PlayerID:     player.ID,
			Relationship: req.Relationship,
		}
		if err := tx.Create(&hp).Error; err != nil {
			return err
		}
		return nil
	})

	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error":   "Failed to create player",
			"details": err.Error(),
		})
	}

	return c.Status(fiber.StatusCreated).JSON(player)
}

type AddPlayerContactRequest struct {
	FirstName    string `json:"first_name"`
	LastName     string `json:"last_name"`
	Phone        string `json:"phone"`
	Email        string `json:"email"`
	Relationship string `json:"relationship"`
	ReceiveSMS   bool   `json:"receive_sms"`
	ReceiveEmail bool   `json:"receive_email"`
}

func AddPlayerContact(c *fiber.Ctx) error {
	playerID := c.Params("id")
	
	// Ensure player exists
	var player models.Player
	if err := database.DB.First(&player, "id = ?", playerID).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Player not found"})
	}

	var req AddPlayerContactRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}

	contact := models.PlayerContact{
		ID:           uuid.New().String(),
		PlayerID:     playerID,
		FirstName:    req.FirstName,
		LastName:     req.LastName,
		Phone:        req.Phone,
		Email:        req.Email,
		Relationship: req.Relationship,
		ReceiveSMS:   req.ReceiveSMS,
		ReceiveEmail: req.ReceiveEmail,
		CreatedAt:    time.Now(),
		UpdatedAt:    time.Now(),
	}

	if err := database.DB.Create(&contact).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to add contact"})
	}

	return c.Status(fiber.StatusCreated).JSON(contact)
}

func RemovePlayerContact(c *fiber.Ctx) error {
	contactID := c.Params("contactId")
	if err := database.DB.Delete(&models.PlayerContact{}, "id = ?", contactID).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to remove contact"})
	}
	return c.Status(fiber.StatusOK).JSON(fiber.Map{"message": "Contact removed"})
}

type UpdateMyPersonalInfoRequest struct {
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	DOB       string `json:"dob"`
}

func UpdateMyPersonalInfo(c *fiber.Ctx) error {
	sub, _ := c.Locals("user_id").(string)
	
	var req UpdateMyPersonalInfoRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}

	updates := map[string]interface{}{}
	if req.FirstName != "" { updates["first_name"] = req.FirstName }
	if req.LastName != "" { updates["last_name"] = req.LastName }
	if req.DOB != "" { updates["dob"] = req.DOB }

	if len(updates) > 0 {
		if err := database.DB.Model(&models.User{}).Where("id = ?", sub).Updates(updates).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to update profile"})
		}
	}

	return c.JSON(fiber.Map{"message": "Profile updated"})
}
