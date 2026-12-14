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

// NotificationEvent records a persisted account, security, household, or billing
// alert dispatched to a user so it can be displayed in the Notification Bell and
// the Recent Notification Activity log even when external email/SMS toggles vary.
type NotificationEvent struct {
	ID                string     `gorm:"primaryKey;type:varchar(255)" json:"id"`
	UserID            string     `gorm:"type:varchar(255);index:idx_notif_events_user_created,priority:1;not null" json:"user_id"`
	Category          string     `gorm:"type:varchar(32);not null" json:"category"`
	Priority          string     `gorm:"type:varchar(16);not null;default:'medium'" json:"priority"`
	Title             string     `gorm:"type:varchar(255);not null" json:"title"`
	Summary           string     `gorm:"type:text;not null" json:"summary"`
	ActionLabel       string     `gorm:"type:varchar(128);default:''" json:"action_label,omitempty"`
	ActionHref        string     `gorm:"type:varchar(255);default:''" json:"action_href,omitempty"`
	ChannelsDelivered string     `gorm:"type:varchar(128);not null;default:''" json:"channels_delivered"`
	ShowInBell        bool       `gorm:"not null" json:"show_in_bell"`
	ReadAt            *time.Time `json:"read_at,omitempty"`
	DismissedAt       *time.Time `json:"dismissed_at,omitempty"`
	CreatedAt         time.Time  `gorm:"index:idx_notif_events_user_created,priority:2,sort:desc;not null" json:"created_at"`
}
