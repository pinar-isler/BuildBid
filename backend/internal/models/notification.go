package models

import "time"

// Notification represents a per-user in-app alert for workflow events.
type Notification struct {
	ID        uint      `gorm:"primarykey" json:"id"`
	CreatedAt time.Time `json:"created_at"`
	UserID    uint      `gorm:"not null;index" json:"user_id"`
	Title     string    `gorm:"type:varchar(160);not null" json:"title"`
	Message   string    `gorm:"type:text;not null" json:"message"`
	Type      string    `gorm:"type:varchar(40);not null;default:'info'" json:"type"`
	LinkPath  string    `gorm:"type:varchar(255)" json:"link_path,omitempty"`
	IsRead    bool      `gorm:"not null;default:false;index" json:"is_read"`
}
