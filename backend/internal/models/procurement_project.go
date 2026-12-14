package models

import (
	"strings"
	"time"

	"gorm.io/gorm"
)

const (
	ProjectStatusDraft             = "DRAFT"
	ProjectStatusOpen              = "OPEN"
	ProjectStatusNeedsVerification = "NEEDS_VERIFICATION"
	ProjectStatusReady             = "READY"
	ProjectStatusClosed            = "CLOSED"
	ProjectStatusAwarded           = "AWARDED"
)

// NormalizeProjectStatus returns an upper-cased, trimmed project status string.
func NormalizeProjectStatus(raw string) string {
	return strings.ToUpper(strings.TrimSpace(raw))
}

// IsValidProjectStatus reports whether status is one of the allowed project lifecycle states.
func IsValidProjectStatus(status string) bool {
	switch NormalizeProjectStatus(status) {
	case ProjectStatusDraft,
		ProjectStatusOpen,
		ProjectStatusNeedsVerification,
		ProjectStatusReady,
		ProjectStatusClosed,
		ProjectStatusAwarded:
		return true
	default:
		return false
	}
}

// ProcurementProject represents a tender workspace and its core metadata.
type ProcurementProject struct {
	ID        uint           `gorm:"primarykey" json:"id"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`

	OwnerID    *uint  `gorm:"index" json:"owner_id,omitempty"`
	ProjectID  string `gorm:"type:varchar(100);uniqueIndex;not null" json:"project_id"`
	Title      string `gorm:"type:varchar(255);not null" json:"title"`
	ClientName string `gorm:"type:varchar(255);not null" json:"client_name"`
	Location   string `gorm:"type:varchar(255)" json:"location"`
	Currency   string `gorm:"type:varchar(10);not null" json:"currency"`
	Status     string `gorm:"type:varchar(30);not null;default:'DRAFT'" json:"status"`

	SubmissionDeadline     *time.Time `gorm:"index" json:"submission_deadline,omitempty"`
	PublishedAt            *time.Time `json:"published_at,omitempty"`
	ClosedAt               *time.Time `json:"closed_at,omitempty"`
	AwardedQuotationID     *uint      `gorm:"index" json:"awarded_quotation_id,omitempty"`
	AwardedAt              *time.Time `json:"awarded_at,omitempty"`
	AwardNote              string     `gorm:"type:varchar(500);default:''" json:"award_note,omitempty"`
	DeadlineReminderSentAt *time.Time `json:"deadline_reminder_sent_at,omitempty"`

	// Associations
	MasterBOQItems   []MasterBOQItem   `gorm:"foreignKey:ProcurementProjectID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE" json:"master_boq_items,omitempty"`
	VendorQuotations []VendorQuotation `gorm:"foreignKey:ProcurementProjectID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE" json:"vendor_quotations,omitempty"`
	TitleDeedRecord  *TitleDeedRecord  `gorm:"foreignKey:ProcurementProjectID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE" json:"title_deed_record,omitempty"`
}
