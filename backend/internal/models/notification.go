package models

import "time"

type NotificationType string

const (
	NotificationQuotationSubmitted   = "QUOTATION_SUBMITTED"
	NotificationQuotationNeedsReview = "QUOTATION_NEEDS_REVIEW"
	NotificationTenderCreated        = "TENDER_CREATED"
	NotificationChatMessage          = "CHAT_MESSAGE"
	NotificationTenderClosed         = "TENDER_CLOSED"
	NotificationDeadlineSoon         = "DEADLINE_SOON"
	NotificationDeadlineExtended     = "DEADLINE_EXTENDED"
	NotificationQuotationAwarded     = "QUOTATION_AWARDED"
	NotificationQuotationNotSelected = "QUOTATION_NOT_SELECTED"
)

type Notification struct {
	ID          uint       `gorm:"primaryKey" json:"id"`
	UserID      uint       `gorm:"index;index:idx_notif_user_read_created,priority:1;index:idx_notif_user_proj_read,priority:1;not null" json:"user_id"`
	ProjectID   *uint      `gorm:"index;index:idx_notif_user_proj_read,priority:2" json:"project_id,omitempty"`
	QuotationID *uint      `gorm:"index" json:"quotation_id,omitempty"`
	Type        string     `gorm:"size:64;not null;default:''" json:"type"`
	Title       string     `gorm:"size:200;not null;default:''" json:"title"`
	Body        string     `gorm:"type:text;not null;default:''" json:"body"`
	Link        string     `gorm:"size:255" json:"link,omitempty"`
	IsRead      bool       `gorm:"index;index:idx_notif_user_read_created,priority:2;index:idx_notif_user_proj_read,priority:3;not null;default:false" json:"is_read"`
	ReadAt      *time.Time `json:"read_at,omitempty"`
	CreatedAt   time.Time  `gorm:"index:idx_notif_user_read_created,priority:3" json:"created_at"`
}

func (n *Notification) MarkRead(at time.Time) {
	n.IsRead = true
	t := at.UTC()
	n.ReadAt = &t
}

func (n *Notification) MarkUnread() {
	n.IsRead = false
	n.ReadAt = nil
}
