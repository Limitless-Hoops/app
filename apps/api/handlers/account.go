package handlers

import (
	"fmt"
	"strconv"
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
		DOB                        string `json:"dob"`
		Gender                     string `json:"gender"`
		Email                      string `json:"email"`
		Phone                      string `json:"phone"`
		KeepPulledEmailAsSecondary bool   `json:"keep_pulled_email_as_secondary"`
		KeepPulledPhoneAsSecondary bool   `json:"keep_pulled_phone_as_secondary"`
	} `json:"parent"`
	Players []struct {
		FirstName      string `json:"first_name"`
		LastName       string `json:"last_name"`
		Gender         string `json:"gender"`
		GraduationYear string `json:"graduation_year"`
	} `json:"players"`
}

func normalizeGender(raw string) (string, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "male":
		return "male", true
	case "female":
		return "female", true
	default:
		return "", false
	}
}

func generateReferralCode() string {
	return "LH-" + strings.ToUpper(strings.ReplaceAll(uuid.New().String(), "-", "")[:8])
}

func createDefaultContactNotifPrefs(tx *gorm.DB, userID, targetType, targetID string) error {
	return ensureNotificationPrefsForTargetTx(tx, userID, targetType, targetID)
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

	res := &preparedContactResult{AlreadyVerified: false, ID: staged.ID, Value: staged.Email}
	if isMockEmailPreviewEnabled() {
		// TODO: Remove temporary email dev_code exposure before production launch.
		res.DevCode = otp.Code
	}
	return res, nil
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
	if !validEmail(email) {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Please enter a valid primary email address"})
	}
	req.Parent.Email = email

	jwtPhoneRaw, _ := c.Locals("phone").(string)
	jwtPhone := normalizePhone(jwtPhoneRaw)
	phone := normalizePhone(req.Parent.Phone)
	if phone == "" {
		phone = jwtPhone
	}
	if !validPhoneE164(phone) {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Please enter a valid 10-digit primary phone number"})
	}
	req.Parent.Phone = phone

	var existingHH models.Household
	if err := database.DB.Select("id").Where("owner_id = ?", sub).First(&existingHH).Error; err == nil {
		return c.Status(fiber.StatusConflict).JSON(fiber.Map{"error": "A household already exists for this account"})
	}

	parentGender, ok := normalizeGender(req.Parent.Gender)
	if !ok {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Parent gender is required (male or female)"})
	}
	req.Parent.Gender = parentGender

	for i := range req.Players {
		pGender, ok := normalizeGender(req.Players[i].Gender)
		if !ok {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Gender (male or female) is required for each player"})
		}
		req.Players[i].Gender = pGender
	}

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
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Account holders must be 18+ for legal & billing terms. If you're under 18, a parent or guardian must create the account and add you as a dependent.",
		})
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
			if user.Gender == "" && req.Parent.Gender != "" {
				updates["gender"] = req.Parent.Gender
			}
			if user.ReferralCode == "" {
				updates["referral_code"] = generateReferralCode()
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
				ID:           sub,
				FirstName:    req.Parent.FirstName,
				LastName:     req.Parent.LastName,
				DOB:          req.Parent.DOB,
				Gender:       req.Parent.Gender,
				ReferralCode: generateReferralCode(),
				CreatedAt:    time.Now(),
				UpdatedAt:    time.Now(),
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
				Gender:         pReq.Gender,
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
		Preload("Players.Contacts").
		Preload("Players.EmergencyContacts", func(db *gorm.DB) *gorm.DB { return db.Order("priority ASC") }).
		Preload("Contacts", func(db *gorm.DB) *gorm.DB { return db.Order("created_at ASC") }).
		Preload("Relationships", func(db *gorm.DB) *gorm.DB { return db.Order("created_at ASC") }).
		First(&household, "owner_id = ?", sub).Error; err != nil {
		return c.JSON(nil)
	}

	populateHouseholdRelations(&household)
	return c.JSON(household)
}

func GetHousehold(c *fiber.Ctx) error {
	id := c.Params("id")

	var household models.Household
	if err := database.DB.
		Preload("Owner").
		Preload("Players").
		Preload("Players.EmergencyContacts", func(db *gorm.DB) *gorm.DB { return db.Order("priority ASC") }).
		Preload("Contacts", func(db *gorm.DB) *gorm.DB { return db.Order("created_at ASC") }).
		Preload("Relationships", func(db *gorm.DB) *gorm.DB { return db.Order("created_at ASC") }).
		First(&household, "id = ?", id).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"error": "Household not found",
		})
	}

	populateHouseholdRelations(&household)
	return c.JSON(household)
}

type RelationshipInput struct {
	FromType     string `json:"from_type"`
	FromID       string `json:"from_id"`
	ToType       string `json:"to_type"`
	ToID         string `json:"to_id"`
	Relationship string `json:"relationship"`
	CustomLabel  string `json:"custom_label"`
}

type EmergencyContactInput struct {
	ContactType string `json:"contact_type"` // "user" | "contact"
	ContactID   string `json:"contact_id"`
	Priority    int    `json:"priority"`
}

type AddPlayerRequest struct {
	FirstName         string                  `json:"first_name"`
	LastName          string                  `json:"last_name"`
	DOB               string                  `json:"dob"`
	Gender            string                  `json:"gender"`
	GraduationYear    string                  `json:"graduation_year"`
	Email             string                  `json:"email"`
	Phone             string                  `json:"phone"`
	Relationship      string                  `json:"relationship"`
	Relationships     []RelationshipInput     `json:"relationships"`
	EmergencyContacts []EmergencyContactInput `json:"emergency_contacts"`
}

func AddPlayer(c *fiber.Ctx) error {
	householdID := c.Params("id")
	if err := verifyHouseholdOwner(c, householdID); err != nil {
		return respondFiberError(c, err)
	}

	var req AddPlayerRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}

	gender, ok := normalizeGender(req.Gender)
	if !ok {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Player gender is required (male or female)"})
	}

	if req.DOB != "" {
		dobTime, err := time.Parse("2006-01-02", req.DOB)
		if err == nil && dobTime.After(time.Now()) {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Date of birth cannot be in the future"})
		}
	}

	gradYear, gradErr := validateGraduationYear(req.GraduationYear, req.DOB, time.Now())
	if gradErr != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": gradErr.Error()})
	}

	var hh models.Household
	if err := database.DB.Select("id, owner_id").First(&hh, "id = ?", householdID).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Household not found"})
	}

	relsToCreate := req.Relationships
	if len(relsToCreate) == 0 && strings.TrimSpace(req.Relationship) != "" {
		rel, custom, valid := normalizeRelationship(req.Relationship, req.Relationship)
		if valid {
			relsToCreate = []RelationshipInput{{
				FromType:     "user",
				FromID:       hh.OwnerID,
				ToType:       "player",
				ToID:         "",
				Relationship: rel,
				CustomLabel:  custom,
			}}
		}
	}

	hasOwnerRelationship := false
	for _, r := range relsToCreate {
		fromType := strings.TrimSpace(r.FromType)
		fromID := strings.TrimSpace(r.FromID)
		toType := strings.TrimSpace(r.ToType)
		if fromType == "" {
			fromType = "user"
		}
		if fromType == "user" && fromID == "" {
			fromID = hh.OwnerID
		}
		if toType == "" {
			toType = "player"
		}
		if fromType == "user" && fromID == hh.OwnerID && toType == "player" {
			if _, _, valid := normalizeRelationship(r.Relationship, r.CustomLabel); valid {
				hasOwnerRelationship = true
				break
			}
		}
	}
	if !hasOwnerRelationship {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Relationship to the account owner is required when adding a dependent"})
	}

	playerID := uuid.New().String()
	now := time.Now()
	player := models.Player{
		ID:             playerID,
		FirstName:      strings.TrimSpace(req.FirstName),
		LastName:       strings.TrimSpace(req.LastName),
		DOB:            req.DOB,
		Gender:         gender,
		GraduationYear: gradYear,
		Email:          strings.TrimSpace(req.Email),
		Phone:          normalizePhone(req.Phone),
		CreatedAt:      now,
		UpdatedAt:      now,
	}

	var newlyAddedEmergency []models.HouseholdContact
	err := database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&player).Error; err != nil {
			return err
		}

		hp := models.HouseholdPlayer{
			HouseholdID:  householdID,
			PlayerID:     player.ID,
			Relationship: strings.TrimSpace(req.Relationship),
		}
		if err := tx.Create(&hp).Error; err != nil {
			return err
		}

		if err := syncPlayerRelationshipsTx(tx, householdID, hh.OwnerID, player.ID, relsToCreate, false); err != nil {
			return err
		}
		var emErr error
		newlyAddedEmergency, emErr = syncPlayerEmergencyContactsTx(tx, householdID, hh.OwnerID, player.ID, req.EmergencyContacts)
		return emErr
	})

	if err != nil {
		if fe, isFE := err.(*fiber.Error); isFE {
			return c.Status(fe.Code).JSON(fiber.Map{"error": fe.Message})
		}
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error":   "Failed to create player",
			"details": err.Error(),
		})
	}

	playerName := strings.TrimSpace(player.FirstName + " " + player.LastName)
	notifyNewEmergencyContacts(hh.OwnerID, playerName, newlyAddedEmergency)
	recordAccountActivityEvent(NotificationDispatchInput{
		UserID:   hh.OwnerID,
		Category: "account",
		Priority: "low",
		Title:    "Dependent added: " + playerName,
		Summary:  playerName + " was added to your household.",
	})

	return c.Status(fiber.StatusCreated).JSON(player)
}

type AddPlayerContactRequest struct {
	FirstName    string `json:"first_name"`
	LastName     string `json:"last_name"`
	Gender       string `json:"gender"`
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

	gender, ok := normalizeGender(req.Gender)
	if !ok {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Contact gender is required (male or female)"})
	}

	contact := models.PlayerContact{
		ID:           uuid.New().String(),
		PlayerID:     playerID,
		FirstName:    req.FirstName,
		LastName:     req.LastName,
		Gender:       gender,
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

func verifyHouseholdOwner(c *fiber.Ctx, householdID string) error {
	sub, _ := c.Locals("user_id").(string)
	if sub == "" {
		return fiber.NewError(fiber.StatusUnauthorized, "Unauthorized")
	}
	var hh models.Household
	if err := database.DB.Select("id").Where("id = ? AND owner_id = ?", householdID, sub).First(&hh).Error; err != nil {
		return fiber.NewError(fiber.StatusNotFound, "Household not found")
	}
	return nil
}

func verifyPlayerOwner(c *fiber.Ctx, playerID string) error {
	sub, _ := c.Locals("user_id").(string)
	if sub == "" {
		return fiber.NewError(fiber.StatusUnauthorized, "Unauthorized")
	}
	var count int64
	database.DB.Table("household_players").
		Joins("JOIN households ON households.id = household_players.household_id").
		Where("household_players.player_id = ? AND households.owner_id = ?", playerID, sub).
		Count(&count)
	if count == 0 {
		return fiber.NewError(fiber.StatusNotFound, "Player not found")
	}
	return nil
}

func UpdatePlayer(c *fiber.Ctx) error {
	householdID := c.Params("id")
	playerID := c.Params("playerId")
	if err := verifyHouseholdOwner(c, householdID); err != nil {
		return c.Status(err.(*fiber.Error).Code).JSON(fiber.Map{"error": err.Error()})
	}

	var link models.HouseholdPlayer
	if err := database.DB.Where("household_id = ? AND player_id = ?", householdID, playerID).First(&link).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Player not found in household"})
	}

	var req AddPlayerRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}

	gender, ok := normalizeGender(req.Gender)
	if !ok {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Player gender is required (male or female)"})
	}
	if strings.TrimSpace(req.FirstName) == "" || strings.TrimSpace(req.LastName) == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "First and last name are required"})
	}
	if req.DOB != "" {
		if dobTime, err := time.Parse("2006-01-02", req.DOB); err == nil && dobTime.After(time.Now()) {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Date of birth cannot be in the future"})
		}
	}

	gradYear, gradErr := validateGraduationYear(req.GraduationYear, req.DOB, time.Now())
	if gradErr != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": gradErr.Error()})
	}

	var hh models.Household
	if err := database.DB.Select("id, owner_id").First(&hh, "id = ?", householdID).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Household not found"})
	}

	updates := map[string]interface{}{
		"first_name":      strings.TrimSpace(req.FirstName),
		"last_name":       strings.TrimSpace(req.LastName),
		"dob":             req.DOB,
		"gender":          gender,
		"graduation_year": gradYear,
		"email":           strings.TrimSpace(req.Email),
		"phone":           normalizePhone(req.Phone),
		"updated_at":      time.Now(),
	}
	var newlyAddedEmergency []models.HouseholdContact
	if err := database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&models.Player{}).Where("id = ?", playerID).Updates(updates).Error; err != nil {
			return err
		}
		if req.Relationships != nil {
			if err := syncPlayerRelationshipsTx(tx, householdID, hh.OwnerID, playerID, req.Relationships, true); err != nil {
				return err
			}
		}
		if req.EmergencyContacts != nil {
			var emErr error
			newlyAddedEmergency, emErr = syncPlayerEmergencyContactsTx(tx, householdID, hh.OwnerID, playerID, req.EmergencyContacts)
			if emErr != nil {
				return emErr
			}
		}
		return nil
	}); err != nil {
		return respondFiberError(c, err)
	}

	var updated models.Player
	_ = database.DB.
		Preload("Contacts").
		Preload("EmergencyContacts", func(db *gorm.DB) *gorm.DB { return db.Order("priority ASC") }).
		First(&updated, "id = ?", playerID)
	playerName := strings.TrimSpace(updated.FirstName + " " + updated.LastName)
	notifyNewEmergencyContacts(hh.OwnerID, playerName, newlyAddedEmergency)
	recordAccountActivityEvent(NotificationDispatchInput{
		UserID:   hh.OwnerID,
		Category: "account",
		Priority: "low",
		Title:    "Dependent updated: " + playerName,
		Summary:  "Updated profile details for " + playerName + ".",
	})
	return c.JSON(updated)
}

func RemovePlayer(c *fiber.Ctx) error {
	householdID := c.Params("id")
	playerID := c.Params("playerId")
	if err := verifyHouseholdOwner(c, householdID); err != nil {
		return c.Status(err.(*fiber.Error).Code).JSON(fiber.Map{"error": err.Error()})
	}

	err := database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Delete(&models.PlayerContact{}, "player_id = ?", playerID).Error; err != nil {
			return err
		}
		if err := tx.Delete(&models.PlayerEmergencyContact{}, "player_id = ?", playerID).Error; err != nil {
			return err
		}
		if err := tx.Delete(&models.HouseholdContactPlayer{}, "player_id = ?", playerID).Error; err != nil {
			return err
		}
		if err := tx.Delete(
			&models.PersonRelationship{},
			"household_id = ? AND ((from_type = 'player' AND from_id = ?) OR (to_type = 'player' AND to_id = ?))",
			householdID, playerID, playerID,
		).Error; err != nil {
			return err
		}
		if err := tx.Delete(&models.HouseholdPlayer{}, "household_id = ? AND player_id = ?", householdID, playerID).Error; err != nil {
			return err
		}
		return tx.Delete(&models.Player{}, "id = ?", playerID).Error
	})
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to remove player"})
	}
	if ownerID, ok := c.Locals("user_id").(string); ok && ownerID != "" {
		recordAccountActivityEvent(NotificationDispatchInput{
			UserID:   ownerID,
			Category: "account",
			Priority: "low",
			Title:    "Dependent removed",
			Summary:  "A dependent profile was removed from your household.",
		})
	}
	return c.JSON(fiber.Map{"message": "Player removed"})
}

func UpdatePlayerContact(c *fiber.Ctx) error {
	playerID := c.Params("id")
	contactID := c.Params("contactId")
	if err := verifyPlayerOwner(c, playerID); err != nil {
		return c.Status(err.(*fiber.Error).Code).JSON(fiber.Map{"error": err.Error()})
	}

	var req AddPlayerContactRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}

	gender, ok := normalizeGender(req.Gender)
	if !ok {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Contact gender is required (male or female)"})
	}
	if strings.TrimSpace(req.FirstName) == "" || strings.TrimSpace(req.LastName) == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "First and last name are required"})
	}

	updates := map[string]interface{}{
		"first_name":    strings.TrimSpace(req.FirstName),
		"last_name":     strings.TrimSpace(req.LastName),
		"gender":        gender,
		"phone":         normalizePhone(req.Phone),
		"email":         strings.TrimSpace(req.Email),
		"relationship":  strings.TrimSpace(req.Relationship),
		"receive_sms":   req.ReceiveSMS,
		"receive_email": req.ReceiveEmail,
		"updated_at":    time.Now(),
	}
	res := database.DB.Model(&models.PlayerContact{}).Where("id = ? AND player_id = ?", contactID, playerID).Updates(updates)
	if res.Error != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to update contact"})
	}
	if res.RowsAffected == 0 {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Contact not found"})
	}

	var updated models.PlayerContact
	_ = database.DB.First(&updated, "id = ?", contactID)
	return c.JSON(updated)
}

func RemovePlayerContact(c *fiber.Ctx) error {
	playerID := c.Params("id")
	contactID := c.Params("contactId")
	if err := verifyPlayerOwner(c, playerID); err != nil {
		return c.Status(err.(*fiber.Error).Code).JSON(fiber.Map{"error": err.Error()})
	}
	if err := database.DB.Delete(&models.PlayerContact{}, "id = ? AND player_id = ?", contactID, playerID).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to remove contact"})
	}
	return c.Status(fiber.StatusOK).JSON(fiber.Map{"message": "Contact removed"})
}

type UpdateMyPersonalInfoRequest struct {
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	DOB       string `json:"dob"`
	Gender    string `json:"gender"`
}

func UpdateMyPersonalInfo(c *fiber.Ctx) error {
	sub, _ := c.Locals("user_id").(string)
	
	var req UpdateMyPersonalInfoRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}

	updates := map[string]interface{}{}
	if req.FirstName != "" {
		first := strings.TrimSpace(req.FirstName)
		if first == "" {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "First name cannot be blank"})
		}
		updates["first_name"] = first
	}
	if req.LastName != "" {
		last := strings.TrimSpace(req.LastName)
		if last == "" {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Last name cannot be blank"})
		}
		updates["last_name"] = last
	}
	if req.DOB != "" {
		dob, dobErr := validateMinimumAgeDOB(req.DOB, 18, time.Now())
		if dobErr != nil {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": dobErr.Error()})
		}
		updates["dob"] = dob
	}
	if strings.TrimSpace(req.Gender) != "" {
		gender, ok := normalizeGender(req.Gender)
		if !ok {
			return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Gender must be male or female"})
		}
		updates["gender"] = gender
	}

	if len(updates) > 0 {
		if err := database.DB.Model(&models.User{}).Where("id = ?", sub).Updates(updates).Error; err != nil {
			return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to update profile"})
		}
		recordAccountActivityEvent(NotificationDispatchInput{
			UserID:   sub,
			Category: "account",
			Priority: "low",
			Title:    "Personal information updated",
			Summary:  "Updated your account profile information.",
		})
	}

	return c.JSON(fiber.Map{"message": "Profile updated"})
}

type HouseholdContactRequest struct {
	FirstName     string               `json:"first_name"`
	LastName      string               `json:"last_name"`
	DOB           string               `json:"dob"`
	Gender        string               `json:"gender"`
	Phone         string               `json:"phone"`
	Email         string               `json:"email"`
	ReceiveSMS    *bool                `json:"receive_sms"`
	ReceiveEmail  *bool                `json:"receive_email"`
	AllowRecovery *bool                `json:"allow_recovery"`
	PlayerIDs     *[]string            `json:"player_ids"`
	Relationships *[]RelationshipInput `json:"relationships"`
}

func respondFiberError(c *fiber.Ctx, err error) error {
	if fe, ok := err.(*fiber.Error); ok {
		return c.Status(fe.Code).JSON(fiber.Map{"error": fe.Message})
	}
	return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": err.Error()})
}

func normalizeRelationship(raw, customLabel string) (string, string, bool) {
	v := strings.ToLower(strings.TrimSpace(raw))
	c := strings.TrimSpace(customLabel)

	switch v {
	case "parent_guardian", "parent/guardian", "parent", "guardian":
		return "parent_guardian", "", true
	case "grandparent":
		return "grandparent", "", true
	case "aunt_uncle", "aunt/uncle", "aunt", "uncle":
		return "aunt_uncle", "", true
	case "sibling", "brother", "sister":
		return "sibling", "", true
	case "other", "other (fill in)":
		if c == "" {
			return "other", "", false
		}
		return "other", c, true
	default:
		if v == "" {
			return "", "", false
		}
		// Fallback custom label if caller sent free text directly without "other"
		if c == "" {
			c = strings.TrimSpace(raw)
		}
		return "other", c, true
	}
}

func populateHouseholdRelations(hh *models.Household) {
	if hh == nil || hh.ID == "" {
		return
	}
	if hh.Players == nil {
		hh.Players = []models.Player{}
	}
	if hh.Contacts == nil {
		hh.Contacts = []models.HouseholdContact{}
	}
	if hh.Relationships == nil {
		hh.Relationships = []models.PersonRelationship{}
	}

	for i := range hh.Players {
		if hh.Players[i].EmergencyContacts == nil {
			hh.Players[i].EmergencyContacts = []models.PlayerEmergencyContact{}
		}
	}

	if len(hh.Contacts) == 0 {
		return
	}

	contactIDs := make([]string, 0, len(hh.Contacts))
	for _, ct := range hh.Contacts {
		contactIDs = append(contactIDs, ct.ID)
	}

	var links []models.HouseholdContactPlayer
	_ = database.DB.Where("household_contact_id IN ?", contactIDs).Order("created_at ASC").Find(&links).Error

	playerMap := make(map[string][]string, len(hh.Contacts))
	for _, l := range links {
		playerMap[l.HouseholdContactID] = append(playerMap[l.HouseholdContactID], l.PlayerID)
	}

	for i := range hh.Contacts {
		pids := playerMap[hh.Contacts[i].ID]
		if pids == nil {
			pids = []string{}
		}
		hh.Contacts[i].PlayerIDs = pids
	}
}

func verifyHouseholdPersonTx(tx *gorm.DB, householdID, personType, personID string) bool {
	if householdID == "" || personID == "" {
		return false
	}
	var count int64
	switch personType {
	case "user":
		tx.Model(&models.Household{}).Where("id = ? AND owner_id = ?", householdID, personID).Count(&count)
	case "player":
		tx.Model(&models.HouseholdPlayer{}).Where("household_id = ? AND player_id = ?", householdID, personID).Count(&count)
	case "contact":
		tx.Model(&models.HouseholdContact{}).Where("household_id = ? AND id = ?", householdID, personID).Count(&count)
	default:
		return false
	}
	return count > 0
}

func upsertRelationshipTx(tx *gorm.DB, householdID, fromType, fromID, toType, toID, rawRel, customLabel string) error {
	if fromType == toType && fromID == toID {
		return fiber.NewError(fiber.StatusBadRequest, "Cannot create a relationship to the same person")
	}
	if (fromType == "user" && toType == "contact") || (fromType == "contact" && toType == "user") {
		return fiber.NewError(fiber.StatusBadRequest, "Relationships between account owners and contacts are not supported")
	}
	if !verifyHouseholdPersonTx(tx, householdID, fromType, fromID) {
		return fiber.NewError(fiber.StatusBadRequest, "Source person does not belong to this household")
	}
	if !verifyHouseholdPersonTx(tx, householdID, toType, toID) {
		return fiber.NewError(fiber.StatusBadRequest, "Target person does not belong to this household")
	}
	rel, custom, ok := normalizeRelationship(rawRel, customLabel)
	if !ok {
		return fiber.NewError(fiber.StatusBadRequest, "Relationship type is required (and custom label when Other is selected)")
	}

	var existing []models.PersonRelationship
	if err := tx.Where(
		"household_id = ? AND from_type = ? AND from_id = ? AND to_type = ? AND to_id = ?",
		householdID, fromType, fromID, toType, toID,
	).Limit(1).Find(&existing).Error; err != nil {
		return err
	}
	if len(existing) > 0 {
		return tx.Model(&existing[0]).Updates(map[string]interface{}{
			"relationship": rel,
			"custom_label": custom,
			"updated_at":   time.Now(),
		}).Error
	}

	now := time.Now()
	row := models.PersonRelationship{
		ID:           uuid.New().String(),
		HouseholdID:  householdID,
		FromType:     fromType,
		FromID:       fromID,
		ToType:       toType,
		ToID:         toID,
		Relationship: rel,
		CustomLabel:  custom,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	return tx.Create(&row).Error
}

func syncPlayerRelationshipsTx(tx *gorm.DB, householdID, ownerID, playerID string, rels []RelationshipInput, replaceExisting bool) error {
	if replaceExisting {
		if err := tx.Delete(&models.PersonRelationship{}, "household_id = ? AND to_type = 'player' AND to_id = ?", householdID, playerID).Error; err != nil {
			return err
		}
	}
	for _, r := range rels {
		fromType := strings.TrimSpace(r.FromType)
		fromID := strings.TrimSpace(r.FromID)
		toType := strings.TrimSpace(r.ToType)
		toID := strings.TrimSpace(r.ToID)

		if fromType == "" {
			fromType = "user"
		}
		if fromType == "user" && fromID == "" {
			fromID = ownerID
		}
		if fromType == "player" && fromID == "" {
			fromID = playerID
		}
		if toType == "" {
			toType = "player"
		}
		if toType == "player" && toID == "" {
			toID = playerID
		}
		if toType == "user" && toID == "" {
			toID = ownerID
		}

		if err := upsertRelationshipTx(tx, householdID, fromType, fromID, toType, toID, r.Relationship, r.CustomLabel); err != nil {
			return err
		}
	}
	return nil
}

func syncContactLinksTx(tx *gorm.DB, householdID, contactID string, playerIDs *[]string, rels *[]RelationshipInput) ([]string, error) {
	var resolvedPlayerIDs []string
	if playerIDs != nil {
		if err := tx.Delete(&models.HouseholdContactPlayer{}, "household_contact_id = ?", contactID).Error; err != nil {
			return nil, err
		}
		seen := make(map[string]struct{}, len(*playerIDs))
		for _, pid := range *playerIDs {
			pid = strings.TrimSpace(pid)
			if pid == "" {
				continue
			}
			if _, exists := seen[pid]; exists {
				continue
			}
			if !verifyHouseholdPersonTx(tx, householdID, "player", pid) {
				return nil, fiber.NewError(fiber.StatusBadRequest, "Subscribed dependent does not belong to this household")
			}
			seen[pid] = struct{}{}
			resolvedPlayerIDs = append(resolvedPlayerIDs, pid)
			link := models.HouseholdContactPlayer{
				HouseholdContactID: contactID,
				PlayerID:           pid,
				CreatedAt:          time.Now(),
			}
			if err := tx.Create(&link).Error; err != nil {
				return nil, err
			}
		}
	}

	if rels != nil {
		if err := tx.Delete(&models.PersonRelationship{}, "household_id = ? AND from_type = 'contact' AND from_id = ?", householdID, contactID).Error; err != nil {
			return nil, err
		}
		for _, r := range *rels {
			fromType := strings.TrimSpace(r.FromType)
			fromID := strings.TrimSpace(r.FromID)
			toType := strings.TrimSpace(r.ToType)
			toID := strings.TrimSpace(r.ToID)

			if fromType == "" {
				fromType = "contact"
			}
			if fromType == "contact" && fromID == "" {
				fromID = contactID
			}
			if toType == "contact" && toID == "" {
				toID = contactID
			}
			if err := upsertRelationshipTx(tx, householdID, fromType, fromID, toType, toID, r.Relationship, r.CustomLabel); err != nil {
				return nil, err
			}
		}
	}

	if resolvedPlayerIDs == nil {
		resolvedPlayerIDs = []string{}
	}
	return resolvedPlayerIDs, nil
}

const MaxHouseholdContacts = 10

func syncHouseholdContactNotifPrefsTx(tx *gorm.DB, ownerID, contactID, email, phone string) error {
	if email != "" {
		if err := ensureNotificationPrefsForTargetTx(tx, ownerID, "contact_email", contactID); err != nil {
			return err
		}
	} else {
		if err := tx.Delete(&models.NotificationPreference{}, "target_id = ? AND target_type = ?", contactID, "contact_email").Error; err != nil {
			return err
		}
	}
	if phone != "" {
		if err := ensureNotificationPrefsForTargetTx(tx, ownerID, "contact_phone", contactID); err != nil {
			return err
		}
	} else {
		if err := tx.Delete(&models.NotificationPreference{}, "target_id = ? AND target_type = ?", contactID, "contact_phone").Error; err != nil {
			return err
		}
	}
	return nil
}

func AddHouseholdContact(c *fiber.Ctx) error {
	householdID := c.Params("id")
	if err := verifyHouseholdOwner(c, householdID); err != nil {
		return respondFiberError(c, err)
	}
	ownerID, _ := c.Locals("user_id").(string)

	var existingContactCount int64
	database.DB.Model(&models.HouseholdContact{}).Where("household_id = ?", householdID).Count(&existingContactCount)
	if existingContactCount >= MaxHouseholdContacts {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": fmt.Sprintf("You can add up to %d contacts per household.", MaxHouseholdContacts),
		})
	}

	var req HouseholdContactRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}

	gender, ok := normalizeGender(req.Gender)
	if !ok {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Contact gender is required (male or female)"})
	}
	if strings.TrimSpace(req.FirstName) == "" || strings.TrimSpace(req.LastName) == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "First and last name are required"})
	}
	dob, dobErr := validateMinimumAgeDOB(req.DOB, 17, time.Now())
	if dobErr != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": dobErr.Error()})
	}

	receiveSMS := true
	if req.ReceiveSMS != nil {
		receiveSMS = *req.ReceiveSMS
	}
	receiveEmail := true
	if req.ReceiveEmail != nil {
		receiveEmail = *req.ReceiveEmail
	}
	allowRecovery := false
	if req.AllowRecovery != nil {
		allowRecovery = *req.AllowRecovery
	}

	now := time.Now()
	contact := models.HouseholdContact{
		ID:            uuid.New().String(),
		HouseholdID:   householdID,
		FirstName:     strings.TrimSpace(req.FirstName),
		LastName:      strings.TrimSpace(req.LastName),
		DOB:           dob,
		Gender:        gender,
		Phone:         normalizePhone(req.Phone),
		Email:         strings.TrimSpace(req.Email),
		ReceiveSMS:    receiveSMS,
		ReceiveEmail:  receiveEmail,
		AllowRecovery: allowRecovery,
		PlayerIDs:     []string{},
		CreatedAt:     now,
		UpdatedAt:     now,
	}

	err := database.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&contact).Error; err != nil {
			return err
		}
		pids, err := syncContactLinksTx(tx, householdID, contact.ID, req.PlayerIDs, req.Relationships)
		if err != nil {
			return err
		}
		contact.PlayerIDs = pids
		return syncHouseholdContactNotifPrefsTx(tx, ownerID, contact.ID, contact.Email, contact.Phone)
	})
	if err != nil {
		return respondFiberError(c, err)
	}

	contactName := strings.TrimSpace(contact.FirstName + " " + contact.LastName)
	recordAccountActivityEvent(NotificationDispatchInput{
		UserID:      ownerID,
		Category:    "account",
		Priority:    "low",
		Title:       "Household contact added: " + contactName,
		Summary:     contactName + " was added as an adult contact on your household account.",
		ActionLabel: "View Household & Contacts",
		ActionHref:  "/account?tab=household",
	})
	if contact.AllowRecovery {
		notifyHouseholdContactDesignation(ownerID, contact, "Account Recovery Contact")
	}

	return c.Status(fiber.StatusCreated).JSON(contact)
}

func UpdateHouseholdContact(c *fiber.Ctx) error {
	householdID := c.Params("id")
	contactID := c.Params("contactId")
	if err := verifyHouseholdOwner(c, householdID); err != nil {
		return respondFiberError(c, err)
	}

	var existing models.HouseholdContact
	if err := database.DB.Where("id = ? AND household_id = ?", contactID, householdID).First(&existing).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Contact not found"})
	}

	var req HouseholdContactRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}

	gender, ok := normalizeGender(req.Gender)
	if !ok {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Contact gender is required (male or female)"})
	}
	if strings.TrimSpace(req.FirstName) == "" || strings.TrimSpace(req.LastName) == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "First and last name are required"})
	}
	dob, dobErr := validateMinimumAgeDOB(req.DOB, 17, time.Now())
	if dobErr != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": dobErr.Error()})
	}

	receiveSMS := existing.ReceiveSMS
	if req.ReceiveSMS != nil {
		receiveSMS = *req.ReceiveSMS
	}
	receiveEmail := existing.ReceiveEmail
	if req.ReceiveEmail != nil {
		receiveEmail = *req.ReceiveEmail
	}
	allowRecovery := existing.AllowRecovery
	if req.AllowRecovery != nil {
		allowRecovery = *req.AllowRecovery
	}

	ownerID, _ := c.Locals("user_id").(string)
	newPhone := normalizePhone(req.Phone)
	newEmail := strings.TrimSpace(req.Email)
	phoneChanged := newPhone != existing.Phone

	err := database.DB.Transaction(func(tx *gorm.DB) error {
		if phoneChanged {
			var emCount int64
			tx.Model(&models.PlayerEmergencyContact{}).
				Where("household_id = ? AND contact_type = 'contact' AND contact_id = ?", householdID, contactID).
				Count(&emCount)
			if emCount > 0 {
				return fiber.NewError(
					fiber.StatusBadRequest,
					"This contact is assigned as an emergency contact for a dependent. Update that dependent's emergency contacts before changing this phone number.",
				)
			}
		}

		updates := map[string]interface{}{
			"first_name":     strings.TrimSpace(req.FirstName),
			"last_name":      strings.TrimSpace(req.LastName),
			"dob":            dob,
			"gender":         gender,
			"phone":          newPhone,
			"email":          newEmail,
			"receive_sms":    receiveSMS,
			"receive_email":  receiveEmail,
			"allow_recovery": allowRecovery,
			"updated_at":     time.Now(),
		}
		if phoneChanged {
			updates["phone_verified"] = false
			tx.Where("target_id = ? AND target_type = ?", contactID, "household_contact_phone").Delete(&models.ContactVerification{})
		}
		if err := tx.Model(&models.HouseholdContact{}).Where("id = ? AND household_id = ?", contactID, householdID).Updates(updates).Error; err != nil {
			return err
		}
		if _, err := syncContactLinksTx(tx, householdID, contactID, req.PlayerIDs, req.Relationships); err != nil {
			return err
		}
		return syncHouseholdContactNotifPrefsTx(tx, ownerID, contactID, newEmail, newPhone)
	})
	if err != nil {
		return respondFiberError(c, err)
	}

	var updated models.HouseholdContact
	_ = database.DB.Where("id = ? AND household_id = ?", contactID, householdID).First(&updated)
	var links []models.HouseholdContactPlayer
	_ = database.DB.Where("household_contact_id = ?", contactID).Order("created_at ASC").Find(&links)
	updated.PlayerIDs = make([]string, 0, len(links))
	for _, l := range links {
		updated.PlayerIDs = append(updated.PlayerIDs, l.PlayerID)
	}
	contactName := strings.TrimSpace(updated.FirstName + " " + updated.LastName)
	if !existing.AllowRecovery && updated.AllowRecovery {
		dispatchUserNotification(NotificationDispatchInput{
			UserID:       ownerID,
			Category:     "account",
			PrefCategory: "security",
			Priority:     "medium",
			Title:        "Recovery contact enabled: " + contactName,
			Summary:      contactName + " can now assist with verified backup account recovery.",
			ActionLabel:  "View Household & Contacts",
			ActionHref:   "/account?tab=household",
		})
		notifyHouseholdContactDesignation(ownerID, updated, "Account Recovery Contact")
	} else {
		recordAccountActivityEvent(NotificationDispatchInput{
			UserID:   ownerID,
			Category: "account",
			Priority: "low",
			Title:    "Household contact updated: " + contactName,
			Summary:  "Updated details for household contact " + contactName + ".",
		})
	}
	return c.JSON(updated)
}

func RemoveHouseholdContact(c *fiber.Ctx) error {
	householdID := c.Params("id")
	contactID := c.Params("contactId")
	if err := verifyHouseholdOwner(c, householdID); err != nil {
		return respondFiberError(c, err)
	}

	err := database.DB.Transaction(func(tx *gorm.DB) error {
		var existing models.HouseholdContact
		if err := tx.Where("id = ? AND household_id = ?", contactID, householdID).First(&existing).Error; err != nil {
			return fiber.NewError(fiber.StatusNotFound, "Contact not found")
		}

		var assigned []models.PlayerEmergencyContact
		if err := tx.Where("household_id = ? AND contact_type = 'contact' AND contact_id = ?", householdID, contactID).Find(&assigned).Error; err != nil {
			return err
		}
		for _, em := range assigned {
			var totalForPlayer int64
			tx.Model(&models.PlayerEmergencyContact{}).Where("player_id = ?", em.PlayerID).Count(&totalForPlayer)
			if totalForPlayer <= 1 {
				return fiber.NewError(
					fiber.StatusBadRequest,
					"Cannot remove this contact because they are the only emergency contact for one of your dependents. Assign another emergency contact first.",
				)
			}
		}

		if err := tx.Delete(&models.PlayerEmergencyContact{}, "household_id = ? AND contact_type = 'contact' AND contact_id = ?", householdID, contactID).Error; err != nil {
			return err
		}
		for _, em := range assigned {
			var remaining []models.PlayerEmergencyContact
			if err := tx.Where("player_id = ?", em.PlayerID).Order("priority ASC").Find(&remaining).Error; err != nil {
				return err
			}
			for idx, rem := range remaining {
				if rem.Priority != idx+1 {
					if err := tx.Model(&models.PlayerEmergencyContact{}).Where("id = ?", rem.ID).Update("priority", idx+1).Error; err != nil {
						return err
					}
				}
			}
		}

		tx.Where("target_id = ? AND target_type = ?", contactID, "household_contact_phone").Delete(&models.ContactVerification{})
		tx.Where("target_id = ? AND target_type IN ?", contactID, []string{"contact_email", "contact_phone"}).Delete(&models.NotificationPreference{})
		if err := tx.Delete(&models.HouseholdContactPlayer{}, "household_contact_id = ?", contactID).Error; err != nil {
			return err
		}
		if err := tx.Delete(
			&models.PersonRelationship{},
			"household_id = ? AND ((from_type = 'contact' AND from_id = ?) OR (to_type = 'contact' AND to_id = ?))",
			householdID, contactID, contactID,
		).Error; err != nil {
			return err
		}
		return tx.Delete(&models.HouseholdContact{}, "id = ? AND household_id = ?", contactID, householdID).Error
	})
	if err != nil {
		return respondFiberError(c, err)
	}
	if ownerID, ok := c.Locals("user_id").(string); ok && ownerID != "" {
		recordAccountActivityEvent(NotificationDispatchInput{
			UserID:   ownerID,
			Category: "account",
			Priority: "low",
			Title:    "Household contact removed",
			Summary:  "Removed an adult contact from your household.",
		})
	}
	return c.JSON(fiber.Map{"message": "Contact removed"})
}

func UpsertHouseholdRelationship(c *fiber.Ctx) error {
	householdID := c.Params("id")
	if err := verifyHouseholdOwner(c, householdID); err != nil {
		return respondFiberError(c, err)
	}

	var req RelationshipInput
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}

	fromType := strings.TrimSpace(req.FromType)
	fromID := strings.TrimSpace(req.FromID)
	toType := strings.TrimSpace(req.ToType)
	toID := strings.TrimSpace(req.ToID)

	if err := database.DB.Transaction(func(tx *gorm.DB) error {
		return upsertRelationshipTx(tx, householdID, fromType, fromID, toType, toID, req.Relationship, req.CustomLabel)
	}); err != nil {
		return respondFiberError(c, err)
	}

	var saved models.PersonRelationship
	_ = database.DB.Where(
		"household_id = ? AND from_type = ? AND from_id = ? AND to_type = ? AND to_id = ?",
		householdID, fromType, fromID, toType, toID,
	).First(&saved)
	return c.Status(fiber.StatusOK).JSON(saved)
}

func RemoveHouseholdRelationship(c *fiber.Ctx) error {
	householdID := c.Params("id")
	relID := c.Params("relationshipId")
	if err := verifyHouseholdOwner(c, householdID); err != nil {
		return respondFiberError(c, err)
	}

	res := database.DB.Delete(&models.PersonRelationship{}, "id = ? AND household_id = ?", relID, householdID)
	if res.Error != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to remove relationship"})
	}
	if res.RowsAffected == 0 {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Relationship not found"})
	}
	return c.JSON(fiber.Map{"message": "Relationship removed"})
}

func notifyNewEmergencyContacts(ownerID, playerName string, contacts []models.HouseholdContact) {
	if len(contacts) == 0 {
		return
	}
	role := "Emergency Contact"
	if strings.TrimSpace(playerName) != "" {
		role = "Emergency Contact for " + strings.TrimSpace(playerName)
	}
	for _, ct := range contacts {
		notifyHouseholdContactDesignation(ownerID, ct, role)
	}
}

func syncPlayerEmergencyContactsTx(tx *gorm.DB, householdID, ownerID, playerID string, items []EmergencyContactInput) ([]models.HouseholdContact, error) {
	if len(items) == 0 {
		return nil, fiber.NewError(fiber.StatusBadRequest, "At least 1 emergency contact with a verified phone number is required")
	}
	if len(items) > 3 {
		return nil, fiber.NewError(fiber.StatusBadRequest, "A dependent can have at most 3 emergency contacts")
	}

	var existingRows []models.PlayerEmergencyContact
	_ = tx.Where("player_id = ? AND contact_type = 'contact'", playerID).Find(&existingRows).Error
	alreadyAssigned := make(map[string]struct{}, len(existingRows))
	for _, er := range existingRows {
		alreadyAssigned[er.ContactID] = struct{}{}
	}

	seen := make(map[string]struct{}, len(items))
	rows := make([]models.PlayerEmergencyContact, 0, len(items))
	newlyAddedContacts := make([]models.HouseholdContact, 0, len(items))
	now := time.Now()

	for idx, item := range items {
		cType := strings.TrimSpace(item.ContactType)
		cID := strings.TrimSpace(item.ContactID)
		if cType == "user" && cID == "" {
			cID = ownerID
		}
		if cID == "" {
			return nil, fiber.NewError(fiber.StatusBadRequest, "Emergency contact ID is required")
		}

		key := cType + ":" + cID
		if _, dup := seen[key]; dup {
			return nil, fiber.NewError(fiber.StatusBadRequest, "Duplicate emergency contacts are not allowed for the same dependent")
		}
		seen[key] = struct{}{}

		switch cType {
		case "user":
			if cID != ownerID {
				return nil, fiber.NewError(fiber.StatusBadRequest, "Account holder emergency contact does not belong to this household")
			}
			var verifiedCount int64
			tx.Model(&models.UserPhone{}).Where("user_id = ? AND is_verified = ?", ownerID, true).Count(&verifiedCount)
			if verifiedCount == 0 {
				return nil, fiber.NewError(fiber.StatusBadRequest, "Account owner must have a verified phone number to serve as an emergency contact")
			}
		case "contact":
			var ct models.HouseholdContact
			if err := tx.Where("id = ? AND household_id = ?", cID, householdID).First(&ct).Error; err != nil {
				return nil, fiber.NewError(fiber.StatusBadRequest, "Emergency contact does not belong to this household")
			}
			if strings.TrimSpace(ct.Phone) == "" || !ct.PhoneVerified {
				return nil, fiber.NewError(fiber.StatusBadRequest, "Emergency contact "+ct.FirstName+" "+ct.LastName+" must have a verified phone number")
			}
			if _, ok := alreadyAssigned[ct.ID]; !ok {
				newlyAddedContacts = append(newlyAddedContacts, ct)
			}
		default:
			return nil, fiber.NewError(fiber.StatusBadRequest, "Invalid emergency contact type")
		}

		rows = append(rows, models.PlayerEmergencyContact{
			ID:          uuid.New().String(),
			HouseholdID: householdID,
			PlayerID:    playerID,
			ContactType: cType,
			ContactID:   cID,
			Priority:    idx + 1,
			CreatedAt:   now,
			UpdatedAt:   now,
		})
	}

	if err := tx.Delete(&models.PlayerEmergencyContact{}, "player_id = ?", playerID).Error; err != nil {
		return nil, err
	}
	for i := range rows {
		if err := tx.Create(&rows[i]).Error; err != nil {
			return nil, err
		}
	}
	return newlyAddedContacts, nil
}

func UpdatePlayerEmergencyContacts(c *fiber.Ctx) error {
	householdID := c.Params("id")
	playerID := c.Params("playerId")
	if err := verifyHouseholdOwner(c, householdID); err != nil {
		return respondFiberError(c, err)
	}

	var link models.HouseholdPlayer
	if err := database.DB.Where("household_id = ? AND player_id = ?", householdID, playerID).First(&link).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Player not found in household"})
	}

	var hh models.Household
	if err := database.DB.Select("id, owner_id").First(&hh, "id = ?", householdID).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Household not found"})
	}

	var req struct {
		EmergencyContacts []EmergencyContactInput `json:"emergency_contacts"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}

	var newlyAddedEmergency []models.HouseholdContact
	if err := database.DB.Transaction(func(tx *gorm.DB) error {
		var emErr error
		newlyAddedEmergency, emErr = syncPlayerEmergencyContactsTx(tx, householdID, hh.OwnerID, playerID, req.EmergencyContacts)
		return emErr
	}); err != nil {
		return respondFiberError(c, err)
	}

	var pl models.Player
	playerName := ""
	if err := database.DB.Select("first_name, last_name").First(&pl, "id = ?", playerID).Error; err == nil {
		playerName = strings.TrimSpace(pl.FirstName + " " + pl.LastName)
	}
	notifyNewEmergencyContacts(hh.OwnerID, playerName, newlyAddedEmergency)
	recordAccountActivityEvent(NotificationDispatchInput{
		UserID:   hh.OwnerID,
		Category: "account",
		Priority: "low",
		Title:    "Emergency contacts updated",
		Summary:  "Updated emergency contacts" + func() string { if playerName != "" { return " for " + playerName }; return "" }() + ".",
	})

	var saved []models.PlayerEmergencyContact
	_ = database.DB.Where("player_id = ?", playerID).Order("priority ASC").Find(&saved)
	return c.JSON(saved)
}

func SendHouseholdContactPhoneVerification(c *fiber.Ctx) error {
	householdID := c.Params("id")
	contactID := c.Params("contactId")
	if err := verifyHouseholdOwner(c, householdID); err != nil {
		return respondFiberError(c, err)
	}

	var contact models.HouseholdContact
	if err := database.DB.Where("id = ? AND household_id = ?", contactID, householdID).First(&contact).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Contact not found"})
	}
	if strings.TrimSpace(contact.Phone) == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Add a phone number to this contact before verifying"})
	}

	otp, err := createOTP(contact.ID, "household_contact_phone")
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to generate verification code"})
	}
	if err := sendPhoneOTP(contact.Phone, otp.Code); err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to send SMS verification code"})
	}

	resp := fiber.Map{"message": "Verification code sent."}
	if isMockSMSPreviewEnabled() {
		resp["dev_sms_code"] = otp.Code
	}
	return c.JSON(resp)
}

func VerifyHouseholdContactPhone(c *fiber.Ctx) error {
	householdID := c.Params("id")
	contactID := c.Params("contactId")
	if err := verifyHouseholdOwner(c, householdID); err != nil {
		return respondFiberError(c, err)
	}

	var contact models.HouseholdContact
	if err := database.DB.Where("id = ? AND household_id = ?", contactID, householdID).First(&contact).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Contact not found"})
	}

	var req struct {
		Code string `json:"code"`
	}
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Cannot parse JSON"})
	}
	code := strings.TrimSpace(req.Code)
	if code == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Verification code is required"})
	}

	if _, ok := validateOTPWithPending(contact.ID, "household_contact_phone", code); !ok {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid or expired verification code"})
	}

	if err := database.DB.Model(&contact).Updates(map[string]interface{}{
		"phone_verified": true,
		"updated_at":     time.Now(),
	}).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to verify phone"})
	}
	database.DB.Where("target_id = ? AND target_type = ?", contact.ID, "household_contact_phone").Delete(&models.ContactVerification{})

	contact.PhoneVerified = true
	return c.JSON(contact)
}

func validateGraduationYear(gradYearRaw, _ string, now time.Time) (string, error) {
	gradStr := strings.TrimSpace(gradYearRaw)
	if gradStr == "" {
		return "", nil
	}
	if len(gradStr) != 4 {
		return "", fmt.Errorf("Graduation year must be a 4-digit year")
	}
	gradYear, err := strconv.Atoi(gradStr)
	if err != nil {
		return "", fmt.Errorf("Graduation year must be a valid 4-digit year")
	}

	currentYear := now.Year()
	maxYear := currentYear + 20
	if gradYear > maxYear {
		return "", fmt.Errorf("Graduation year cannot be more than 20 years in the future (%d)", maxYear)
	}
	if gradYear < 1900 {
		return "", fmt.Errorf("Graduation year must be a valid recent or upcoming year")
	}

	return gradStr, nil
}

func validateMinimumAgeDOB(dobRaw string, minAge int, now time.Time) (string, error) {
	dobStr := strings.TrimSpace(dobRaw)
	if dobStr == "" {
		return "", fmt.Errorf("Date of birth is required (contacts must be at least %d years old)", minAge)
	}
	dob, err := time.Parse("2006-01-02", dobStr)
	if err != nil {
		return "", fmt.Errorf("Date of birth must be a valid date (YYYY-MM-DD)")
	}
	if dob.After(now) {
		return "", fmt.Errorf("Date of birth cannot be in the future")
	}
	age := now.Year() - dob.Year()
	if now.Month() < dob.Month() || (now.Month() == dob.Month() && now.Day() < dob.Day()) {
		age--
	}
	if age < minAge {
		if minAge == 18 {
			return "", fmt.Errorf("Account holders must be at least 18 years old for legal and billing terms")
		}
		return "", fmt.Errorf("Contacts must be at least %d years old", minAge)
	}
	return dobStr, nil
}
