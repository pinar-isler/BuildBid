package models

import "time"

type NotificationType string

const (
	NotificationQuotationSubmitted   NotificationType = "QUOTATION_SUBMITTED"
	NotificationQuotationNeedsReview NotificationType = "QUOTATION_NEEDS_REVIEW"
	NotificationTenderCreated        NotificationType = "TENDER_CREATED"
)

type Notification struct {
	ID          uint             `gorm:"primaryKey" json:"id"`
	UserID      uint             `gorm:"index;not null" json:"user_id"`
	ProjectID   *uint            `gorm:"index" json:"project_id,omitempty"`
	QuotationID *uint            `gorm:"index" json:"quotation_id,omitempty"`
	Type        NotificationType `gorm:"type:varchar(64);index;not null" json:"type"`
	Title       string           `gorm:"not null" json:"title"`
	Body        string           `gorm:"not null" json:"body"`
	Link        string           `json:"link,omitempty"`
	IsRead      bool             `gorm:"index;not null;default:false" json:"is_read"`
	ReadAt      *time.Time       `json:"read_at,omitempty"`
	CreatedAt   time.Time        `json:"created_at"`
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
