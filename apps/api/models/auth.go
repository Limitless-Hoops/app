package models

import "time"

// AuthOTP is a one-time passcode issued for passwordless login.
// Unlike ContactVerification (which is tied to an existing contact row),
// an AuthOTP is keyed by the raw identifier (email) the user types at login,
// because the account may not exist yet.
type AuthOTP struct {
	ID         string    `gorm:"primaryKey;type:varchar(255)" json:"id"`
	Identifier string    `gorm:"type:varchar(255);index" json:"identifier"` // lowercased email (phone later)
	Channel    string    `gorm:"type:varchar(50)" json:"channel"`           // "email" (later "sms")
	Code       string    `gorm:"type:varchar(10)" json:"code"`
	ExpiresAt  time.Time `json:"expires_at"`
	Consumed   bool      `gorm:"default:false" json:"consumed"`
	Attempts   int       `gorm:"default:0" json:"attempts"`
	CreatedAt  time.Time `json:"created_at"`
}

// RefreshToken is an opaque, revocable long-lived token used to mint new
// access tokens. Only the SHA-256 hash is stored, so a database leak does
// not expose usable tokens. Logout marks Revoked; /auth/refresh rejects
// revoked or expired tokens.
type RefreshToken struct {
	ID           string     `gorm:"primaryKey;type:varchar(255)" json:"id"`
	UserID       string     `gorm:"type:varchar(255);index" json:"user_id"`
	TokenHash    string     `gorm:"type:varchar(255);uniqueIndex" json:"-"`
	AuthMethod   string     `gorm:"type:varchar(50);default:'email'" json:"auth_method"`
	Provider     string     `gorm:"type:varchar(50);default:'manual'" json:"provider"`
	SessionEmail string     `gorm:"type:varchar(255);default:''" json:"-"`
	SessionPhone string     `gorm:"type:varchar(255);default:''" json:"-"`
	IPAddress    string     `gorm:"type:varchar(64);default:''" json:"ip_address,omitempty"`
	UserAgent    string     `gorm:"type:varchar(512);default:''" json:"-"`
	DeviceLabel  string     `gorm:"type:varchar(128);default:''" json:"device_label,omitempty"`
	Location     string     `gorm:"type:varchar(128);default:''" json:"location,omitempty"`
	LastUsedAt   *time.Time `json:"last_used_at,omitempty"`
	ExpiresAt    time.Time  `json:"expires_at"`
	Revoked      bool       `gorm:"default:false" json:"revoked"`
	CreatedAt    time.Time  `json:"created_at"`
}