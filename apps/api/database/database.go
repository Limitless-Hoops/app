package database

import (
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/limitless-hoops/api/models"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var DB *gorm.DB

func ConnectDB() {
	dsn := strings.TrimSpace(os.Getenv("DATABASE_URL"))
	if dsn == "" {
		dsn = fmt.Sprintf(
			"host=%s user=%s password=%s dbname=%s port=%s sslmode=disable TimeZone=UTC",
			os.Getenv("DB_HOST"),
			os.Getenv("DB_USER"),
			os.Getenv("DB_PASSWORD"),
			os.Getenv("DB_NAME"),
			os.Getenv("DB_PORT"),
		)
	}

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Info),
	})

	if err != nil {
		log.Fatal("Failed to connect to database. \n", err)
	}

	log.Println("Connected to PostgreSQL Database!")
	DB = db

	log.Println("Running AutoMigrate...")
	err = DB.AutoMigrate(
		&models.User{},
		&models.UserEmail{},
		&models.UserPhone{},
		&models.ContactVerification{},
		&models.NotificationPreference{},
		&models.Household{},
		&models.HouseholdPlayer{},
		&models.HouseholdContact{},
		&models.HouseholdContactPlayer{},
		&models.PersonRelationship{},
		&models.PlayerEmergencyContact{},
		&models.PlayerContact{},
		&models.Player{},
		&models.Team{},
		&models.Application{},
		&models.Membership{},
		&models.SeatInventory{},
		&models.PaymentLedger{},
		&models.StripeEvent{},
		&models.AuthOTP{},
		&models.RefreshToken{},
		&models.ConnectedAccount{},
		&models.OAuthState{},
		&models.OAuthExchangeCode{},
		&models.OAuthPendingSignup{},
		&models.RecoveryCode{},
		&models.RecoveryChallenge{},
		&models.RecoveryRequest{},
		&models.NotificationFeedState{},
		&models.NotificationEvent{},
	)
	if err != nil {
		log.Fatal("Failed to migrate database. \n", err)
	}

	// Drop deprecated legacy Google Sheets columns from players if present.
	for _, legacyCol := range []string{
		"grade2027_28",
		"grade_2027_28",
		"reference_school_year",
		"public_display_name",
		"referral_code",
		"venmo",
	} {
		if DB.Migrator().HasColumn(&models.Player{}, legacyCol) {
			if err := DB.Migrator().DropColumn(&models.Player{}, legacyCol); err != nil {
				log.Printf("Warning: failed dropping legacy players.%s: %v", legacyCol, err)
			}
		}
	}

	ApplySchemaConstraintsAndBackfill(DB)

	log.Println("AutoMigrate completed successfully!")
}

// MigrateHouseholdSchema ensures household, player, contact, and relationship
// tables, constraints, and backfills exist (used by tests alongside setupHandlerTestDB).
func MigrateHouseholdSchema(db *gorm.DB) error {
	if err := db.AutoMigrate(
		&models.Player{},
		&models.PlayerContact{},
		&models.HouseholdContact{},
		&models.HouseholdContactPlayer{},
		&models.PersonRelationship{},
		&models.PlayerEmergencyContact{},
	); err != nil {
		return err
	}
	ApplySchemaConstraintsAndBackfill(db)
	return nil
}

// ApplySchemaConstraintsAndBackfill enforces partial unique indexes, CHECK
// constraints, and idempotently backfills legacy player_contacts / household_players
// rows into household_contacts, household_contact_players, and person_relationships.
func ApplySchemaConstraintsAndBackfill(db *gorm.DB) {
	// Enforce primary contact uniqueness, referral uniqueness, and binary gender checks.
	ddlStmts := []string{
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_user_emails_primary_unique ON user_emails (LOWER(email)) WHERE is_primary = true`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_user_phones_primary_unique ON user_phones (phone) WHERE is_primary = true`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_users_referral_code_unique ON users (LOWER(referral_code)) WHERE referral_code != ''`,
		`ALTER TABLE users DROP CONSTRAINT IF EXISTS chk_users_gender`,
		`ALTER TABLE users ADD CONSTRAINT chk_users_gender CHECK (gender IN ('male', 'female', ''))`,
		`UPDATE users SET account_status = 'active' WHERE account_status IS NULL OR account_status = ''`,
		`ALTER TABLE users DROP CONSTRAINT IF EXISTS chk_users_account_status`,
		`ALTER TABLE users ADD CONSTRAINT chk_users_account_status CHECK (account_status IN ('active', 'disabled', 'pending_deletion'))`,
		`ALTER TABLE players DROP CONSTRAINT IF EXISTS chk_players_gender`,
		`ALTER TABLE players ADD CONSTRAINT chk_players_gender CHECK (gender IN ('male', 'female', ''))`,
		`ALTER TABLE player_contacts DROP CONSTRAINT IF EXISTS chk_player_contacts_gender`,
		`ALTER TABLE player_contacts ADD CONSTRAINT chk_player_contacts_gender CHECK (gender IN ('male', 'female', ''))`,
		`ALTER TABLE household_contacts DROP CONSTRAINT IF EXISTS chk_household_contacts_gender`,
		`ALTER TABLE household_contacts ADD CONSTRAINT chk_household_contacts_gender CHECK (gender IN ('male', 'female', ''))`,
		`ALTER TABLE person_relationships DROP CONSTRAINT IF EXISTS chk_person_relationships_rel`,
		`ALTER TABLE person_relationships ADD CONSTRAINT chk_person_relationships_rel CHECK (relationship IN ('parent_guardian', 'grandparent', 'aunt_uncle', 'sibling', 'other'))`,
		`ALTER TABLE person_relationships DROP CONSTRAINT IF EXISTS chk_person_relationships_from_type`,
		`ALTER TABLE person_relationships ADD CONSTRAINT chk_person_relationships_from_type CHECK (from_type IN ('user', 'player', 'contact'))`,
		`ALTER TABLE person_relationships DROP CONSTRAINT IF EXISTS chk_person_relationships_to_type`,
		`ALTER TABLE person_relationships ADD CONSTRAINT chk_person_relationships_to_type CHECK (to_type IN ('user', 'player', 'contact'))`,
		`ALTER TABLE person_relationships DROP CONSTRAINT IF EXISTS chk_person_relationships_no_self`,
		`ALTER TABLE person_relationships ADD CONSTRAINT chk_person_relationships_no_self CHECK (from_type <> to_type OR from_id <> to_id)`,
		`ALTER TABLE person_relationships DROP CONSTRAINT IF EXISTS chk_person_relationships_custom_label`,
		`ALTER TABLE person_relationships ADD CONSTRAINT chk_person_relationships_custom_label CHECK (relationship <> 'other' OR LENGTH(TRIM(custom_label)) > 0)`,
		`DELETE FROM person_relationships WHERE (from_type = 'user' AND to_type = 'contact') OR (from_type = 'contact' AND to_type = 'user')`,
		`ALTER TABLE person_relationships DROP CONSTRAINT IF EXISTS chk_person_relationships_no_user_contact`,
		`ALTER TABLE person_relationships ADD CONSTRAINT chk_person_relationships_no_user_contact CHECK (NOT ((from_type = 'user' AND to_type = 'contact') OR (from_type = 'contact' AND to_type = 'user')))`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_person_relationships_pair_unique ON person_relationships (household_id, from_type, from_id, to_type, to_id)`,
		`CREATE INDEX IF NOT EXISTS idx_person_relationships_from ON person_relationships (household_id, from_type, from_id)`,
		`CREATE INDEX IF NOT EXISTS idx_person_relationships_to ON person_relationships (household_id, to_type, to_id)`,
		`ALTER TABLE player_emergency_contacts DROP CONSTRAINT IF EXISTS chk_player_emergency_contacts_type`,
		`ALTER TABLE player_emergency_contacts ADD CONSTRAINT chk_player_emergency_contacts_type CHECK (contact_type IN ('user', 'contact'))`,
		`ALTER TABLE player_emergency_contacts DROP CONSTRAINT IF EXISTS chk_player_emergency_contacts_priority`,
		`ALTER TABLE player_emergency_contacts ADD CONSTRAINT chk_player_emergency_contacts_priority CHECK (priority BETWEEN 1 AND 3)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_player_emergency_contacts_player_priority ON player_emergency_contacts (player_id, priority)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_player_emergency_contacts_player_contact ON player_emergency_contacts (player_id, contact_type, contact_id)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_user_emails_one_primary_per_user ON user_emails (user_id) WHERE is_primary = true`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_user_phones_one_primary_per_user ON user_phones (user_id) WHERE is_primary = true`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_households_owner_unique ON households (owner_id) WHERE owner_id <> ''`,
		`ALTER TABLE user_emails DROP CONSTRAINT IF EXISTS chk_user_emails_nonempty`,
		`ALTER TABLE user_emails ADD CONSTRAINT chk_user_emails_nonempty CHECK (LENGTH(TRIM(email)) > 0)`,
		`ALTER TABLE user_phones DROP CONSTRAINT IF EXISTS chk_user_phones_nonempty`,
		`ALTER TABLE user_phones ADD CONSTRAINT chk_user_phones_nonempty CHECK (LENGTH(TRIM(phone)) > 0)`,
		`DELETE FROM notification_preferences np USING notification_preferences dup WHERE np.ctid < dup.ctid AND np.user_id = dup.user_id AND np.target_type = dup.target_type AND np.target_id = dup.target_id AND np.category = dup.category`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_notif_prefs_unique ON notification_preferences (user_id, target_type, target_id, category)`,
		`ALTER TABLE notification_preferences DROP CONSTRAINT IF EXISTS chk_notif_prefs_category`,
		`ALTER TABLE notification_preferences ADD CONSTRAINT chk_notif_prefs_category CHECK (category IN ('billing', 'events', 'announcements', 'security'))`,
		`ALTER TABLE notification_preferences DROP CONSTRAINT IF EXISTS chk_notif_prefs_target_type`,
		`ALTER TABLE notification_preferences ADD CONSTRAINT chk_notif_prefs_target_type CHECK (target_type IN ('email', 'phone', 'contact_email', 'contact_phone'))`,
		`ALTER TABLE recovery_requests DROP CONSTRAINT IF EXISTS chk_recovery_requests_status`,
		`ALTER TABLE recovery_requests ADD CONSTRAINT chk_recovery_requests_status CHECK (status IN ('pending', 'approved', 'denied', 'completed'))`,
		`ALTER TABLE o_auth_states DROP CONSTRAINT IF EXISTS chk_oauth_states_mode`,
		`ALTER TABLE o_auth_states ADD CONSTRAINT chk_oauth_states_mode CHECK (mode IN ('login', 'link', 'upgrade'))`,
		`ALTER TABLE o_auth_exchange_codes DROP CONSTRAINT IF EXISTS chk_oauth_exchange_codes_mode`,
		`ALTER TABLE o_auth_exchange_codes ADD CONSTRAINT chk_oauth_exchange_codes_mode CHECK (mode IN ('login', 'link', 'upgrade'))`,
		`ALTER TABLE connected_accounts DROP CONSTRAINT IF EXISTS chk_connected_accounts_status`,
		`ALTER TABLE connected_accounts ADD CONSTRAINT chk_connected_accounts_status CHECK (status IN ('active', 'needs_reauth', 'revoked'))`,
		`CREATE OR REPLACE FUNCTION enforce_user_email_limit() RETURNS trigger AS $$
		DECLARE cnt integer;
		BEGIN
			PERFORM 1 FROM users WHERE id = NEW.user_id FOR UPDATE;
			SELECT COUNT(*) INTO cnt FROM user_emails WHERE user_id = NEW.user_id;
			IF cnt >= 2 THEN
				RAISE EXCEPTION 'Maximum of 2 emails allowed per account' USING ERRCODE = 'check_violation';
			END IF;
			RETURN NEW;
		END;
		$$ LANGUAGE plpgsql`,
		`DROP TRIGGER IF EXISTS trg_user_emails_limit ON user_emails`,
		`CREATE TRIGGER trg_user_emails_limit BEFORE INSERT ON user_emails FOR EACH ROW EXECUTE FUNCTION enforce_user_email_limit()`,
		`CREATE OR REPLACE FUNCTION enforce_user_phone_limit() RETURNS trigger AS $$
		DECLARE cnt integer;
		BEGIN
			PERFORM 1 FROM users WHERE id = NEW.user_id FOR UPDATE;
			SELECT COUNT(*) INTO cnt FROM user_phones WHERE user_id = NEW.user_id;
			IF cnt >= 2 THEN
				RAISE EXCEPTION 'Maximum of 2 phone numbers allowed per account' USING ERRCODE = 'check_violation';
			END IF;
			RETURN NEW;
		END;
		$$ LANGUAGE plpgsql`,
		`DROP TRIGGER IF EXISTS trg_user_phones_limit ON user_phones`,
		`CREATE TRIGGER trg_user_phones_limit BEFORE INSERT ON user_phones FOR EACH ROW EXECUTE FUNCTION enforce_user_phone_limit()`,
		`CREATE OR REPLACE FUNCTION enforce_household_contact_limit() RETURNS trigger AS $$
		DECLARE cnt integer;
		BEGIN
			PERFORM 1 FROM households WHERE id = NEW.household_id FOR UPDATE;
			SELECT COUNT(*) INTO cnt FROM household_contacts WHERE household_id = NEW.household_id;
			IF cnt >= 10 THEN
				RAISE EXCEPTION 'Maximum of 10 contacts allowed per household' USING ERRCODE = 'check_violation';
			END IF;
			RETURN NEW;
		END;
		$$ LANGUAGE plpgsql`,
		`DROP TRIGGER IF EXISTS trg_household_contacts_limit ON household_contacts`,
		`CREATE TRIGGER trg_household_contacts_limit BEFORE INSERT ON household_contacts FOR EACH ROW EXECUTE FUNCTION enforce_household_contact_limit()`,
		`CREATE OR REPLACE FUNCTION enforce_user_min_age_18() RETURNS trigger AS $$
		BEGIN
			IF NEW.dob IS NOT NULL AND LENGTH(TRIM(NEW.dob)) > 0 THEN
				IF NEW.dob !~ '^\d{4}-\d{2}-\d{2}$' THEN
					RAISE EXCEPTION 'Invalid user date of birth format' USING ERRCODE = 'check_violation';
				END IF;
				IF NEW.dob::date > (CURRENT_DATE - INTERVAL '18 years')::date THEN
					RAISE EXCEPTION 'Account holders must be at least 18 years old' USING ERRCODE = 'check_violation';
				END IF;
			END IF;
			RETURN NEW;
		END;
		$$ LANGUAGE plpgsql`,
		`DROP TRIGGER IF EXISTS trg_users_min_age_18 ON users`,
		`CREATE TRIGGER trg_users_min_age_18 BEFORE INSERT OR UPDATE OF dob ON users FOR EACH ROW EXECUTE FUNCTION enforce_user_min_age_18()`,
		`CREATE OR REPLACE FUNCTION enforce_household_contact_min_age_17() RETURNS trigger AS $$
		BEGIN
			IF NEW.dob IS NOT NULL AND LENGTH(TRIM(NEW.dob)) > 0 THEN
				IF NEW.dob !~ '^\d{4}-\d{2}-\d{2}$' THEN
					RAISE EXCEPTION 'Invalid contact date of birth format' USING ERRCODE = 'check_violation';
				END IF;
				IF NEW.dob::date > (CURRENT_DATE - INTERVAL '17 years')::date THEN
					RAISE EXCEPTION 'Household contacts must be at least 17 years old' USING ERRCODE = 'check_violation';
				END IF;
			END IF;
			RETURN NEW;
		END;
		$$ LANGUAGE plpgsql`,
		`DROP TRIGGER IF EXISTS trg_household_contacts_min_age_17 ON household_contacts`,
		`CREATE TRIGGER trg_household_contacts_min_age_17 BEFORE INSERT OR UPDATE OF dob ON household_contacts FOR EACH ROW EXECUTE FUNCTION enforce_household_contact_min_age_17()`,
		`CREATE OR REPLACE FUNCTION enforce_recovery_codes_limit() RETURNS trigger AS $$
		DECLARE cnt integer;
		BEGIN
			PERFORM 1 FROM users WHERE id = NEW.user_id FOR UPDATE;
			SELECT COUNT(*) INTO cnt FROM recovery_codes WHERE user_id = NEW.user_id;
			IF cnt >= 8 THEN
				RAISE EXCEPTION 'Maximum of 8 recovery codes allowed per account' USING ERRCODE = 'check_violation';
			END IF;
			RETURN NEW;
		END;
		$$ LANGUAGE plpgsql`,
		`DROP TRIGGER IF EXISTS trg_recovery_codes_limit ON recovery_codes`,
		`CREATE TRIGGER trg_recovery_codes_limit BEFORE INSERT ON recovery_codes FOR EACH ROW EXECUTE FUNCTION enforce_recovery_codes_limit()`,
		`CREATE OR REPLACE FUNCTION enforce_notification_pref_limits() RETURNS trigger AS $$
		DECLARE
			max_cap integer;
			cnt integer;
			is_email boolean;
		BEGIN
			IF NEW.enabled IS NOT TRUE THEN
				RETURN NEW;
			END IF;
			IF NEW.category = 'billing' THEN
				max_cap := 2;
			ELSIF NEW.category IN ('events', 'announcements') THEN
				max_cap := 5;
			ELSE
				RETURN NEW;
			END IF;
			PERFORM 1 FROM users WHERE id = NEW.user_id FOR UPDATE;
			is_email := NEW.target_type IN ('email', 'contact_email');
			SELECT COUNT(*) INTO cnt
			FROM notification_preferences
			WHERE user_id = NEW.user_id
			  AND category = NEW.category
			  AND enabled = true
			  AND id <> NEW.id
			  AND (
				(is_email AND target_type IN ('email', 'contact_email'))
				OR (NOT is_email AND target_type IN ('phone', 'contact_phone'))
			  );
			IF cnt >= max_cap THEN
				RAISE EXCEPTION 'Notification channel cap exceeded for category %', NEW.category USING ERRCODE = 'check_violation';
			END IF;
			RETURN NEW;
		END;
		$$ LANGUAGE plpgsql`,
		`DROP TRIGGER IF EXISTS trg_notif_prefs_limits ON notification_preferences`,
		`CREATE TRIGGER trg_notif_prefs_limits BEFORE INSERT OR UPDATE ON notification_preferences FOR EACH ROW EXECUTE FUNCTION enforce_notification_pref_limits()`,
		`ALTER TABLE notification_events DROP CONSTRAINT IF EXISTS chk_notif_events_category`,
		`ALTER TABLE notification_events ADD CONSTRAINT chk_notif_events_category CHECK (category IN ('security', 'billing', 'account'))`,
		`ALTER TABLE notification_events DROP CONSTRAINT IF EXISTS chk_notif_events_priority`,
		`ALTER TABLE notification_events ADD CONSTRAINT chk_notif_events_priority CHECK (priority IN ('high', 'medium', 'low'))`,
		`UPDATE notification_events SET show_in_bell = false WHERE channels_delivered IN ('Activity Log', 'Audit only')`,
		`CREATE INDEX IF NOT EXISTS idx_notif_events_user_active_created ON notification_events (user_id, created_at DESC) WHERE dismissed_at IS NULL`,
		`CREATE INDEX IF NOT EXISTS idx_notif_events_user_bell_created ON notification_events (user_id, created_at DESC) WHERE dismissed_at IS NULL AND show_in_bell = true`,
	}
	for _, stmt := range ddlStmts {
		if err := db.Exec(stmt).Error; err != nil {
			log.Printf("Warning: failed applying schema constraint/index (%s): %v", stmt, err)
		}
	}

	backfillHouseholdContactsAndRelationships(db)
}

// backfillHouseholdContactsAndRelationships idempotently migrates any legacy
// player_contacts and household_players.relationship values into household_contacts,
// household_contact_players, and person_relationships.
func backfillHouseholdContactsAndRelationships(db *gorm.DB) {
	stmts := []string{
		`INSERT INTO household_contacts (id, household_id, first_name, last_name, gender, phone, email, receive_sms, receive_email, created_at, updated_at)
		 SELECT DISTINCT ON (
			hp.household_id,
			LOWER(TRIM(pc.first_name)),
			LOWER(TRIM(pc.last_name)),
			LOWER(TRIM(pc.email)),
			TRIM(pc.phone)
		 )
			pc.id,
			hp.household_id,
			pc.first_name,
			pc.last_name,
			COALESCE(NULLIF(LOWER(TRIM(pc.gender)), ''), ''),
			pc.phone,
			pc.email,
			pc.receive_sms,
			pc.receive_email,
			pc.created_at,
			pc.updated_at
		 FROM player_contacts pc
		 JOIN household_players hp ON hp.player_id = pc.player_id
		 WHERE NOT EXISTS (
			SELECT 1 FROM household_contacts hc
			WHERE hc.id = pc.id
			   OR (
				   hc.household_id = hp.household_id
				   AND LOWER(TRIM(hc.first_name)) = LOWER(TRIM(pc.first_name))
				   AND LOWER(TRIM(hc.last_name)) = LOWER(TRIM(pc.last_name))
				   AND LOWER(TRIM(hc.email)) = LOWER(TRIM(pc.email))
				   AND TRIM(hc.phone) = TRIM(pc.phone)
			   )
		 )
		 ORDER BY
			hp.household_id,
			LOWER(TRIM(pc.first_name)),
			LOWER(TRIM(pc.last_name)),
			LOWER(TRIM(pc.email)),
			TRIM(pc.phone),
			pc.created_at ASC
		 ON CONFLICT (id) DO NOTHING`,

		`INSERT INTO household_contact_players (household_contact_id, player_id, created_at)
		 SELECT
			hc.id,
			pc.player_id,
			pc.created_at
		 FROM player_contacts pc
		 JOIN household_players hp ON hp.player_id = pc.player_id
		 JOIN household_contacts hc ON hc.household_id = hp.household_id
			AND (
				hc.id = pc.id
				OR (
					LOWER(TRIM(hc.first_name)) = LOWER(TRIM(pc.first_name))
					AND LOWER(TRIM(hc.last_name)) = LOWER(TRIM(pc.last_name))
					AND LOWER(TRIM(hc.email)) = LOWER(TRIM(pc.email))
					AND TRIM(hc.phone) = TRIM(pc.phone)
				)
			)
		 ON CONFLICT (household_contact_id, player_id) DO NOTHING`,

		`INSERT INTO person_relationships (id, household_id, from_type, from_id, to_type, to_id, relationship, custom_label, created_at, updated_at)
		 SELECT
			'rel-mig-' || md5(hp.household_id || ':contact:' || hc.id || ':player:' || pc.player_id),
			hp.household_id,
			'contact',
			hc.id,
			'player',
			pc.player_id,
			CASE
				WHEN LOWER(TRIM(pc.relationship)) IN ('parent', 'guardian', 'parent/guardian', 'parent_guardian', 'mother', 'father', 'mom', 'dad', 'stepmother', 'stepfather') THEN 'parent_guardian'
				WHEN LOWER(TRIM(pc.relationship)) IN ('grandparent', 'grandmother', 'grandfather', 'grandma', 'grandpa', 'nana', 'papa') THEN 'grandparent'
				WHEN LOWER(TRIM(pc.relationship)) IN ('aunt', 'uncle', 'aunt/uncle', 'aunt_uncle') THEN 'aunt_uncle'
				WHEN LOWER(TRIM(pc.relationship)) IN ('sibling', 'brother', 'sister') THEN 'sibling'
				ELSE 'other'
			END,
			CASE
				WHEN LOWER(TRIM(pc.relationship)) IN (
					'parent', 'guardian', 'parent/guardian', 'parent_guardian', 'mother', 'father', 'mom', 'dad', 'stepmother', 'stepfather',
					'grandparent', 'grandmother', 'grandfather', 'grandma', 'grandpa', 'nana', 'papa',
					'aunt', 'uncle', 'aunt/uncle', 'aunt_uncle',
					'sibling', 'brother', 'sister'
				) THEN ''
				ELSE TRIM(pc.relationship)
			END,
			pc.created_at,
			pc.updated_at
		 FROM player_contacts pc
		 JOIN household_players hp ON hp.player_id = pc.player_id
		 JOIN household_contacts hc ON hc.household_id = hp.household_id
			AND (
				hc.id = pc.id
				OR (
					LOWER(TRIM(hc.first_name)) = LOWER(TRIM(pc.first_name))
					AND LOWER(TRIM(hc.last_name)) = LOWER(TRIM(pc.last_name))
					AND LOWER(TRIM(hc.email)) = LOWER(TRIM(pc.email))
					AND TRIM(hc.phone) = TRIM(pc.phone)
				)
			)
		 WHERE LENGTH(TRIM(pc.relationship)) > 0
		 ON CONFLICT (household_id, from_type, from_id, to_type, to_id) DO NOTHING`,

		`INSERT INTO person_relationships (id, household_id, from_type, from_id, to_type, to_id, relationship, custom_label, created_at, updated_at)
		 SELECT
			'rel-mig-' || md5(h.id || ':user:' || h.owner_id || ':player:' || hp.player_id),
			h.id,
			'user',
			h.owner_id,
			'player',
			hp.player_id,
			CASE
				WHEN LOWER(TRIM(hp.relationship)) IN ('parent', 'guardian', 'parent/guardian', 'parent_guardian', 'mother', 'father', 'mom', 'dad', 'stepmother', 'stepfather') THEN 'parent_guardian'
				WHEN LOWER(TRIM(hp.relationship)) IN ('grandparent', 'grandmother', 'grandfather', 'grandma', 'grandpa', 'nana', 'papa') THEN 'grandparent'
				WHEN LOWER(TRIM(hp.relationship)) IN ('aunt', 'uncle', 'aunt/uncle', 'aunt_uncle') THEN 'aunt_uncle'
				WHEN LOWER(TRIM(hp.relationship)) IN ('sibling', 'brother', 'sister') THEN 'sibling'
				ELSE 'other'
			END,
			CASE
				WHEN LOWER(TRIM(hp.relationship)) IN (
					'parent', 'guardian', 'parent/guardian', 'parent_guardian', 'mother', 'father', 'mom', 'dad', 'stepmother', 'stepfather',
					'grandparent', 'grandmother', 'grandfather', 'grandma', 'grandpa', 'nana', 'papa',
					'aunt', 'uncle', 'aunt/uncle', 'aunt_uncle',
					'sibling', 'brother', 'sister'
				) THEN ''
				ELSE TRIM(hp.relationship)
			END,
			NOW(),
			NOW()
		 FROM household_players hp
		 JOIN households h ON h.id = hp.household_id
		 WHERE LENGTH(TRIM(hp.relationship)) > 0
		   AND h.owner_id <> ''
		 ON CONFLICT (household_id, from_type, from_id, to_type, to_id) DO NOTHING`,
	}

	for _, stmt := range stmts {
		if err := db.Exec(stmt).Error; err != nil {
			log.Printf("Warning: household contact/relationship backfill step skipped or failed: %v", err)
		}
	}
}
