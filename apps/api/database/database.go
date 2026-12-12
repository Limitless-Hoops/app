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
	)
	if err != nil {
		log.Fatal("Failed to migrate database. \n", err)
	}

	// Enforce primary contact uniqueness across accounts while allowing the same
	// email/phone to appear as a secondary contact on another account.
	indexStmts := []string{
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_user_emails_primary_unique ON user_emails (LOWER(email)) WHERE is_primary = true`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_user_phones_primary_unique ON user_phones (phone) WHERE is_primary = true`,
	}
	for _, stmt := range indexStmts {
		if err := DB.Exec(stmt).Error; err != nil {
			log.Printf("Warning: failed creating partial index (%s): %v", stmt, err)
		}
	}

	log.Println("AutoMigrate completed successfully!")
}
