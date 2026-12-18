package models

import "time"

// ChatMessage stores a single message in a tender-scoped landowner-contractor conversation.
type ChatMessage struct {
	ID                   uint      `gorm:"primaryKey" json:"id"`
	ProcurementProjectID uint      `gorm:"index;index:idx_chat_proj_contractor_created,priority:1;not null" json:"procurement_project_id"`
	ContractorID         uint      `gorm:"index;index:idx_chat_proj_contractor_created,priority:2;not null" json:"contractor_id"`
	SenderID             uint      `gorm:"index;not null" json:"sender_id"`
	SenderName           string    `gorm:"type:varchar(255);not null" json:"sender_name"`
	SenderRole           string    `gorm:"type:varchar(20);not null" json:"sender_role"`
	Body                 string    `gorm:"type:text;not null" json:"body"`
	CreatedAt            time.Time `gorm:"index;index:idx_chat_proj_contractor_created,priority:3" json:"created_at"`
}
