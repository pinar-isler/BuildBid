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

	ProcurementProjectID      uint      `gorm:"not null;index:idx_project_doc_hash" json:"procurement_project_id"`
	ContractorID              *uint     `gorm:"index" json:"contractor_id,omitempty"`
	SubmittedByUserID         *uint     `gorm:"index" json:"submitted_by_user_id,omitempty"`
	SubmittedByRole           string    `gorm:"type:varchar(20);default:''" json:"submitted_by_role"`
	SubmittedByUsername       string    `gorm:"type:varchar(255);default:''" json:"submitted_by_username,omitempty"`
	QuotationID               string    `gorm:"type:varchar(100);uniqueIndex;not null" json:"quotation_id"`
	VendorName                string    `gorm:"type:varchar(255);not null" json:"vendor_name"`
	VendorLogoURL             string    `gorm:"-" json:"vendor_logo_url,omitempty"`
	DocumentHashSHA256        string    `gorm:"type:varchar(64);index:idx_project_doc_hash;not null" json:"document_hash_sha256"`
	StoredFilePath            string    `gorm:"type:text;default:''" json:"-"`
	SubmissionDate            time.Time `json:"submission_date"`
	Currency                  string    `gorm:"type:varchar(10);not null;default:''" json:"currency,omitempty"`
	TaxRatePct                *float64  `gorm:"type:decimal(6,2)" json:"tax_rate_pct,omitempty"`
	TotalQuotedAmount         int64     `gorm:"not null;default:0" json:"total_quoted_amount"`
	PrintedSubtotalMinor      *int64    `json:"printed_subtotal_minor,omitempty"`
	CalculatedSubtotalMinor   int64     `gorm:"not null;default:0" json:"calculated_subtotal_minor"`
	DiscountMinor             int64     `gorm:"not null;default:0" json:"discount_minor,omitempty"`
	DiscountPct               *float64  `gorm:"type:decimal(6,2)" json:"discount_pct,omitempty"`
	VATAmountMinor            *int64    `json:"vat_amount_minor,omitempty"`
	PrintedGrandTotalMinor    *int64    `json:"printed_grand_total_minor,omitempty"`
	CalculatedGrandTotalMinor int64     `gorm:"not null;default:0" json:"calculated_grand_total_minor"`
	FinancialDiscrepancyMinor int64     `gorm:"not null;default:0" json:"financial_discrepancy_minor,omitempty"`
	FinancialWarning          string    `gorm:"type:text;default:''" json:"financial_warning,omitempty"`
	ExtractionStatus          string    `gorm:"type:varchar(50);default:'Pending'" json:"extraction_status"`
	Version                   int       `gorm:"not null;default:1" json:"version"`
	BidStatus                 string    `gorm:"type:varchar(30);not null;default:'SUBMITTED'" json:"bid_status"`
	ValidityDays              int       `gorm:"not null;default:30" json:"validity_days"`
	DeliveryDays              int       `gorm:"not null;default:0" json:"delivery_days"`
	ReceiptSHA256             string    `gorm:"type:varchar(64);default:''" json:"receipt_sha256,omitempty"`

	// Aggregated counts populated by GetProjectByID to avoid loading nested quotation items/reconciliations.
	ItemCount       int `gorm:"-" json:"item_count,omitempty"`
	ReconciledCount int `gorm:"-" json:"reconciled_count,omitempty"`
	MatchedCount    int `gorm:"-" json:"matched_count,omitempty"`
	PendingCount    int `gorm:"-" json:"pending_count,omitempty"`
	DiscardedCount  int `gorm:"-" json:"discarded_count,omitempty"`

	// Associations
	ProcurementProject ProcurementProject `gorm:"foreignKey:ProcurementProjectID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE" json:"-"`
	QuotationItems     []QuotationItem    `gorm:"foreignKey:VendorQuotationID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE" json:"quotation_items,omitempty"`
}
