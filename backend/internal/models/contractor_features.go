package models

import "time"

// Quotation lifecycle status constants (backward-compatible default: SUBMITTED).
const (
	QuotationStatusSubmitted  = "SUBMITTED"
	QuotationStatusWithdrawn  = "WITHDRAWN"
	QuotationStatusSuperseded = "SUPERSEDED"
)

// TenderWatch records a contractor's saved/watchlisted tender for discovery and 24h reminders.
type TenderWatch struct {
	ID             uint       `gorm:"primaryKey" json:"id"`
	UserID         uint       `gorm:"uniqueIndex:idx_tender_watch_user_proj;not null" json:"user_id"`
	ProjectID      uint       `gorm:"uniqueIndex:idx_tender_watch_user_proj;index;not null" json:"project_id"`
	ReminderSentAt *time.Time `json:"reminder_sent_at,omitempty"`
	CreatedAt      time.Time  `json:"created_at"`
}

// BidDraft stores a contractor's private, auto-saved quotation draft before submission.
// Drafts never notify the landowner and do not count against per-tender quotation caps.
type BidDraft struct {
	ID           uint      `gorm:"primaryKey" json:"id"`
	ProjectID    uint      `gorm:"uniqueIndex:idx_bid_draft_proj_con;not null" json:"project_id"`
	ContractorID uint      `gorm:"uniqueIndex:idx_bid_draft_proj_con;index;not null" json:"contractor_id"`
	VendorName   string    `gorm:"type:varchar(255);default:''" json:"vendor_name"`
	Currency     string    `gorm:"type:varchar(10);default:'TRY'" json:"currency"`
	TaxIncluded  bool      `gorm:"not null;default:false" json:"tax_included"`
	ValidityDays int       `gorm:"not null;default:30" json:"validity_days"`
	DeliveryDays int       `gorm:"not null;default:0" json:"delivery_days"`
	Notes        string    `gorm:"type:text;default:''" json:"notes"`
	ItemsJSON    string    `gorm:"type:text;default:'[]'" json:"items_json"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}
