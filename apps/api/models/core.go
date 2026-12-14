package models

import (
	"time"
)

type User struct {
	ID                   string      `gorm:"primaryKey;type:varchar(255)" json:"id"`
	FirstName            string      `gorm:"type:varchar(255)" json:"first_name"`
	LastName             string      `gorm:"type:varchar(255)" json:"last_name"`
	DOB                  string      `gorm:"type:varchar(32)" json:"dob"`
	Gender               string      `gorm:"type:varchar(16);default:''" json:"gender"`
	StripeCustomerID     string      `gorm:"type:varchar(64);index" json:"stripe_customer_id,omitempty"`
	ReferralCode         string      `gorm:"type:varchar(64)" json:"referral_code,omitempty"`
	AccountStatus        string      `gorm:"type:varchar(32);not null;default:'active'" json:"account_status"`
	DisabledAt           *time.Time  `json:"disabled_at,omitempty"`
	DeletionRequestedAt  *time.Time  `json:"deletion_requested_at,omitempty"`
	DeletionScheduledFor *time.Time  `gorm:"index" json:"deletion_scheduled_for,omitempty"`
	CreatedAt            time.Time   `json:"created_at"`
	UpdatedAt            time.Time   `json:"updated_at"`
	Emails               []UserEmail `gorm:"foreignKey:UserID" json:"emails,omitempty"`
	Phones               []UserPhone `gorm:"foreignKey:UserID" json:"phones,omitempty"`
}

type UserEmail struct {
	ID             string    `gorm:"primaryKey;type:varchar(255)" json:"id"`
	UserID         string    `gorm:"type:varchar(255);uniqueIndex:idx_user_email_unique;index" json:"user_id"`
	Email          string    `gorm:"type:varchar(255);uniqueIndex:idx_user_email_unique" json:"email"`
	IsPrimary      bool      `gorm:"default:false" json:"is_primary"`
	IsVerified     bool      `gorm:"default:false" json:"is_verified"`
	SourceProvider string    `gorm:"type:varchar(255);default:'manual'" json:"source_provider"` // 'manual', 'google', 'facebook'
	Label          string    `gorm:"type:varchar(255)" json:"label"`
	CreatedAt      time.Time `json:"created_at"`
}

type UserPhone struct {
	ID         string    `gorm:"primaryKey;type:varchar(255)" json:"id"`
	UserID     string    `gorm:"type:varchar(255);uniqueIndex:idx_user_phone_unique;index" json:"user_id"`
	Phone      string    `gorm:"type:varchar(255);uniqueIndex:idx_user_phone_unique" json:"phone"`
	IsPrimary  bool      `gorm:"default:false" json:"is_primary"`
	IsVerified bool      `gorm:"default:false" json:"is_verified"`
	Label      string    `gorm:"type:varchar(255)" json:"label"`
	CreatedAt  time.Time `json:"created_at"`
}

type NotificationPreference struct {
	ID         string `gorm:"primaryKey;type:varchar(255)" json:"id"`
	UserID     string `gorm:"type:varchar(255);index" json:"user_id"`
	TargetType string `gorm:"type:varchar(255)" json:"target_type"` // 'email' or 'phone'
	TargetID   string `gorm:"type:varchar(255)" json:"target_id"`
	Category   string `gorm:"type:varchar(255)" json:"category"` // 'billing', 'events', 'announcements', 'security'
	Enabled    bool   `gorm:"default:true" json:"enabled"`
}

type Household struct {
	ID        string    `gorm:"primaryKey;type:varchar(255)" json:"id"`
	OwnerID   string    `gorm:"type:varchar(255);index" json:"owner_id"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`

	// Relations
	Owner         User                 `gorm:"foreignKey:OwnerID" json:"owner"`
	Players       []Player             `gorm:"many2many:household_players;" json:"players"`
	Contacts      []HouseholdContact   `gorm:"foreignKey:HouseholdID" json:"contacts"`
	Relationships []PersonRelationship `gorm:"foreignKey:HouseholdID" json:"relationships"`
}

type HouseholdPlayer struct {
	HouseholdID  string `gorm:"primaryKey;type:varchar(255)" json:"household_id"`
	PlayerID     string `gorm:"primaryKey;type:varchar(255)" json:"player_id"`
	Relationship string `gorm:"type:varchar(255)" json:"relationship"` // e.g., "Mother", "Father"
}

type HouseholdContact struct {
	ID            string    `gorm:"primaryKey;type:varchar(255)" json:"id"`
	HouseholdID   string    `gorm:"type:varchar(255);index" json:"household_id"`
	FirstName     string    `gorm:"type:varchar(255)" json:"first_name"`
	LastName      string    `gorm:"type:varchar(255)" json:"last_name"`
	DOB           string    `gorm:"type:varchar(32)" json:"dob"`
	Gender        string    `gorm:"type:varchar(16);default:''" json:"gender"`
	Phone         string    `gorm:"type:varchar(255)" json:"phone"`
	PhoneVerified bool      `gorm:"default:false" json:"phone_verified"`
	Email         string    `gorm:"type:varchar(255)" json:"email"`
	ReceiveSMS    bool      `gorm:"default:true" json:"receive_sms"`
	ReceiveEmail  bool      `gorm:"default:true" json:"receive_email"`
	AllowRecovery bool      `gorm:"default:false" json:"allow_recovery"`
	PlayerIDs     []string  `gorm:"-" json:"player_ids"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type HouseholdContactPlayer struct {
	HouseholdContactID string    `gorm:"primaryKey;type:varchar(255)" json:"household_contact_id"`
	PlayerID           string    `gorm:"primaryKey;type:varchar(255);index" json:"player_id"`
	CreatedAt          time.Time `json:"created_at"`
}

type PersonRelationship struct {
	ID           string    `gorm:"primaryKey;type:varchar(255)" json:"id"`
	HouseholdID  string    `gorm:"type:varchar(255);index" json:"household_id"`
	FromType     string    `gorm:"type:varchar(32);not null" json:"from_type"` // "user" | "player" | "contact"
	FromID       string    `gorm:"type:varchar(255);not null" json:"from_id"`
	ToType       string    `gorm:"type:varchar(32);not null" json:"to_type"` // "user" | "player" | "contact"
	ToID         string    `gorm:"type:varchar(255);not null" json:"to_id"`
	Relationship string    `gorm:"type:varchar(64);not null" json:"relationship"` // "parent_guardian" | "grandparent" | "aunt_uncle" | "sibling" | "other"
	CustomLabel  string    `gorm:"type:varchar(255);default:''" json:"custom_label"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type PlayerEmergencyContact struct {
	ID          string    `gorm:"primaryKey;type:varchar(255)" json:"id"`
	HouseholdID string    `gorm:"type:varchar(255);index;not null" json:"household_id"`
	PlayerID    string    `gorm:"type:varchar(255);index;not null" json:"player_id"`
	ContactType string    `gorm:"type:varchar(32);not null" json:"contact_type"` // "user" | "contact"
	ContactID   string    `gorm:"type:varchar(255);not null" json:"contact_id"`
	Priority    int       `gorm:"not null" json:"priority"` // 1..3
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

type Player struct {
	ID             string    `gorm:"primaryKey;type:varchar(255)" json:"id"` // Maps to legacy PersonID
	FirstName      string    `gorm:"type:varchar(255)" json:"first_name"`
	LastName       string    `gorm:"type:varchar(255)" json:"last_name"`
	DOB            string    `gorm:"type:varchar(32)" json:"dob"`
	Gender         string    `gorm:"type:varchar(16);default:''" json:"gender"`
	Email          string    `gorm:"type:varchar(255)" json:"email"` // Optional player email
	Phone          string    `gorm:"type:varchar(255)" json:"phone"` // Optional player phone
	GraduationYear string    `gorm:"type:varchar(16)" json:"graduation_year"`
	Status         string    `gorm:"type:varchar(64)" json:"status"`
	Notes          string    `gorm:"type:text" json:"notes"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`

	// Relations
	Contacts          []PlayerContact          `gorm:"foreignKey:PlayerID" json:"contacts"`
	EmergencyContacts []PlayerEmergencyContact `gorm:"foreignKey:PlayerID" json:"emergency_contacts"`
}

type PlayerContact struct {
	ID           string    `gorm:"primaryKey;type:varchar(255)" json:"id"`
	PlayerID     string    `gorm:"type:varchar(255);index" json:"player_id"`
	FirstName    string    `gorm:"type:varchar(255)" json:"first_name"`
	LastName     string    `gorm:"type:varchar(255)" json:"last_name"`
	Gender       string    `gorm:"type:varchar(16);default:''" json:"gender"`
	Phone        string    `gorm:"type:varchar(255)" json:"phone"`
	Email        string    `gorm:"type:varchar(255)" json:"email"`
	Relationship string    `gorm:"type:varchar(255)" json:"relationship"` // e.g., "Grandmother"
	ReceiveSMS   bool      `gorm:"default:true" json:"receive_sms"`
	ReceiveEmail bool      `gorm:"default:true" json:"receive_email"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}
