package models

import "time"

// NotificationFeedState tracks per-user read and dismissed state for items in
// the extensible Notification Center feed (including account recommendations
// as well as future billing, event, and announcement alerts).
type NotificationFeedState struct {
	ID             string     `gorm:"primaryKey;type:varchar(255)" json:"id"`
	UserID         string     `gorm:"type:varchar(255);uniqueIndex:idx_notif_feed_user_item;not null" json:"user_id"`
	NotificationID string     `gorm:"type:varchar(128);uniqueIndex:idx_notif_feed_user_item;not null" json:"notification_id"`
	ReadAt         *time.Time `json:"read_at,omitempty"`
	DismissedAt    *time.Time `json:"dismissed_at,omitempty"`
	UpdatedAt      time.Time  `json:"updated_at"`
}
