package models

import "time"

// ChatMessage stores a single message in a tender-scoped landowner-contractor conversation.
type ChatMessage struct {
	ID                   uint             `gorm:"primaryKey" json:"id"`
	ProcurementProjectID uint             `gorm:"index;index:idx_chat_proj_contractor_created,priority:1;not null" json:"procurement_project_id"`
	ContractorID         uint             `gorm:"index;index:idx_chat_proj_contractor_created,priority:2;not null" json:"contractor_id"`
	SenderID             uint             `gorm:"index;not null" json:"sender_id"`
	SenderName           string           `gorm:"type:varchar(255);not null" json:"sender_name"`
	SenderRole           string           `gorm:"type:varchar(20);not null" json:"sender_role"`
	Body                 string           `gorm:"type:text;not null" json:"body"`
	ClientID             string           `gorm:"type:varchar(80);index" json:"client_id,omitempty"`
	ReplyToID            *uint            `gorm:"index" json:"reply_to_id,omitempty"`
	IsSystem             bool             `gorm:"not null;default:false" json:"is_system"`
	SystemEventType      string           `gorm:"type:varchar(60)" json:"system_event_type,omitempty"`
	RefType              string           `gorm:"type:varchar(30)" json:"ref_type,omitempty"`
	RefID                *uint            `json:"ref_id,omitempty"`
	RefLabel             string           `gorm:"type:varchar(200)" json:"ref_label,omitempty"`
	EditedAt             *time.Time       `json:"edited_at,omitempty"`
	DeletedAt            *time.Time       `gorm:"index" json:"deleted_at,omitempty"`
	Attachments          []ChatAttachment `gorm:"foreignKey:MessageID" json:"attachments,omitempty"`
	CreatedAt            time.Time        `gorm:"index;index:idx_chat_proj_contractor_created,priority:3" json:"created_at"`
}

// ChatAttachment stores private metadata for a file attached to a ChatMessage.
type ChatAttachment struct {
	ID                   uint      `gorm:"primaryKey" json:"id"`
	MessageID            uint      `gorm:"index;not null" json:"message_id"`
	ProcurementProjectID uint      `gorm:"index;not null" json:"procurement_project_id"`
	ContractorID         uint      `gorm:"index;not null" json:"contractor_id"`
	OriginalName         string    `gorm:"type:varchar(255);not null" json:"original_name"`
	StoredPath           string    `gorm:"type:text;not null" json:"-"`
	ContentType          string    `gorm:"type:varchar(120);not null" json:"content_type"`
	SizeBytes            int64     `gorm:"not null" json:"size_bytes"`
	SHA256               string    `gorm:"type:varchar(64);not null" json:"sha256"`
	CreatedAt            time.Time `json:"created_at"`
}

// ChatReadState tracks the last read timestamp, archive state, and mute state per (project, contractor, reader) thread.
type ChatReadState struct {
	ID                   uint       `gorm:"primaryKey" json:"id"`
	ProcurementProjectID uint       `gorm:"uniqueIndex:idx_chat_read_key;not null" json:"procurement_project_id"`
	ContractorID         uint       `gorm:"uniqueIndex:idx_chat_read_key;not null" json:"contractor_id"`
	ReaderID             uint       `gorm:"uniqueIndex:idx_chat_read_key;not null" json:"reader_id"`
	ChatReadAt           time.Time  `gorm:"not null" json:"chat_read_at"`
	IsArchived           bool       `gorm:"not null;default:false" json:"is_archived"`
	ArchivedAt           *time.Time `json:"archived_at,omitempty"`
	IsMuted              bool       `gorm:"not null;default:false" json:"is_muted"`
}

// TenderAnnouncement stores a landowner broadcast visible read-only to joined contractors.
type TenderAnnouncement struct {
	ID                   uint      `gorm:"primaryKey" json:"id"`
	ProcurementProjectID uint      `gorm:"index;not null" json:"procurement_project_id"`
	AuthorID             uint      `gorm:"not null" json:"author_id"`
	AuthorName           string    `gorm:"type:varchar(255);not null" json:"author_name"`
	Title                string    `gorm:"type:varchar(200);not null" json:"title"`
	Body                 string    `gorm:"type:text;not null" json:"body"`
	AllowQuestions       bool      `gorm:"not null;default:true" json:"allow_questions"`
	CreatedAt            time.Time `gorm:"index" json:"created_at"`
}

// ChatQuickReply stores editable per-user reply templates (e.g., for landowners).
type ChatQuickReply struct {
	ID        uint      `gorm:"primaryKey" json:"id"`
	UserID    uint      `gorm:"index;not null" json:"user_id"`
	Label     string    `gorm:"type:varchar(100);not null" json:"label"`
	Body      string    `gorm:"type:text;not null" json:"body"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// ChatReport records an abuse/issue report on a private thread for admin review.
type ChatReport struct {
	ID                   uint      `gorm:"primaryKey" json:"id"`
	ProcurementProjectID uint      `gorm:"index;not null" json:"procurement_project_id"`
	ContractorID         uint      `gorm:"index;not null" json:"contractor_id"`
	ReporterID           uint      `gorm:"not null" json:"reporter_id"`
	Reason               string    `gorm:"type:varchar(500);not null" json:"reason"`
	Status               string    `gorm:"type:varchar(20);not null;default:'OPEN'" json:"status"`
	CreatedAt            time.Time `json:"created_at"`
}

// NotificationPreference stores per-user in-app and email digest preferences.
type NotificationPreference struct {
	ID          uint      `gorm:"primaryKey" json:"id"`
	UserID      uint      `gorm:"uniqueIndex;not null" json:"user_id"`
	InAppChat   bool      `gorm:"not null;default:true" json:"in_app_chat"`
	InAppTender bool      `gorm:"not null;default:true" json:"in_app_tender"`
	EmailDigest bool      `gorm:"not null;default:false" json:"email_digest"`
	UpdatedAt   time.Time `json:"updated_at"`
}
