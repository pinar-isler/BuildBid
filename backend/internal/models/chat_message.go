package models

import "time"

// ChatMessage stores a single message in a tender-scoped landowner-contractor conversation.
type ChatMessage struct {
	ID                   uint      `gorm:"primaryKey" json:"id"`
	ProcurementProjectID uint      `gorm:"index;not null" json:"procurement_project_id"`
	ContractorID         uint      `gorm:"index;not null" json:"contractor_id"`
	SenderID             uint      `gorm:"index;not null" json:"sender_id"`
	SenderName           string    `gorm:"type:varchar(255);not null" json:"sender_name"`
	SenderRole           string    `gorm:"type:varchar(20);not null" json:"sender_role"`
	Body                 string    `gorm:"type:text;not null" json:"body"`
	CreatedAt            time.Time `gorm:"index" json:"created_at"`
}

// ChatReadState tracks the last read timestamp and archive state per (project, contractor, reader) thread.
type ChatReadState struct {
	ID                   uint       `gorm:"primaryKey" json:"id"`
	ProcurementProjectID uint       `gorm:"uniqueIndex:idx_chat_read_key;not null" json:"procurement_project_id"`
	ContractorID         uint       `gorm:"uniqueIndex:idx_chat_read_key;not null" json:"contractor_id"`
	ReaderID             uint       `gorm:"uniqueIndex:idx_chat_read_key;not null" json:"reader_id"`
	ChatReadAt           time.Time  `gorm:"not null" json:"chat_read_at"`
	IsArchived           bool       `gorm:"not null;default:false" json:"is_archived"`
	ArchivedAt           *time.Time `json:"archived_at,omitempty"`
}
