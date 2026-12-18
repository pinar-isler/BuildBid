package models

import (
	"time"

	"gorm.io/gorm"
)

// VendorQuotation stores metadata and status for a submitted vendor quotation.
type VendorQuotation struct {
	ID        uint           `gorm:"primarykey" json:"id"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`

	ProcurementProjectID uint      `gorm:"not null;uniqueIndex:idx_project_doc_hash" json:"procurement_project_id"`
	ContractorID         *uint     `gorm:"index" json:"contractor_id,omitempty"`
	SubmittedByUserID    *uint     `gorm:"index" json:"submitted_by_user_id,omitempty"`
	SubmittedByRole      string    `gorm:"type:varchar(20);default:''" json:"submitted_by_role"`
	SubmittedByUsername  string    `gorm:"type:varchar(255);default:''" json:"submitted_by_username,omitempty"`
	QuotationID          string    `gorm:"type:varchar(100);uniqueIndex;not null" json:"quotation_id"`
	VendorName           string    `gorm:"type:varchar(255);not null" json:"vendor_name"`
	VendorLogoURL        string    `gorm:"-" json:"vendor_logo_url,omitempty"`
	DocumentHashSHA256   string    `gorm:"type:varchar(64);uniqueIndex:idx_project_doc_hash;not null" json:"document_hash_sha256"`
	SubmissionDate       time.Time `json:"submission_date"`
	TotalQuotedAmount    int64     `gorm:"not null;default:0" json:"total_quoted_amount"`
	ExtractionStatus     string    `gorm:"type:varchar(50);default:'Pending'" json:"extraction_status"`
	Version              int       `gorm:"not null;default:1" json:"version"`
	BidStatus            string    `gorm:"type:varchar(30);not null;default:'SUBMITTED'" json:"bid_status"`
	ValidityDays         int       `gorm:"not null;default:30" json:"validity_days"`
	DeliveryDays         int       `gorm:"not null;default:0" json:"delivery_days"`
	ReceiptSHA256        string    `gorm:"type:varchar(64);default:''" json:"receipt_sha256,omitempty"`

	// Associations
	ProcurementProject ProcurementProject `gorm:"foreignKey:ProcurementProjectID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE" json:"-"`
	QuotationItems     []QuotationItem    `gorm:"foreignKey:VendorQuotationID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE" json:"quotation_items,omitempty"`
}
