package models

import "time"

// ProjectEvent records an auditable lifecycle transition on a procurement tender.
type ProjectEvent struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	ProjectID   uint      `gorm:"index;not null" json:"project_id"`
	ActorUserID *uint     `gorm:"index" json:"actor_user_id,omitempty"`
	Type        string    `gorm:"size:64;not null;index" json:"type"`
	Payload     string    `gorm:"type:text;not null;default:'{}'" json:"payload"`
	CreatedAt   time.Time `gorm:"index" json:"created_at"`
}
