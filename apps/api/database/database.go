package database

import (
	"fmt"
	"log"
	"os"

	"github.com/limitless-hoops/api/models"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

var DB *gorm.DB

func ConnectDB() {
	dsn := fmt.Sprintf(
		"host=%s user=%s password=%s dbname=%s port=%s sslmode=disable TimeZone=UTC",
		os.Getenv("DB_HOST"),
		os.Getenv("DB_USER"),
		os.Getenv("DB_PASSWORD"),
		os.Getenv("DB_NAME"),
		os.Getenv("DB_PORT"),
	)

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
