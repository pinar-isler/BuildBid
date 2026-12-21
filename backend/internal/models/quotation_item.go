package models

import (
	"time"

	"gorm.io/gorm"
)

// QuotationItem represents a raw line item extracted from a vendor quotation (VendorQuotation).
type QuotationItem struct {
	ID        uint           `gorm:"primarykey" json:"id"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`

	VendorQuotationID       uint     `gorm:"not null;index" json:"vendor_quotation_id"`
	QuoteItemID             string   `gorm:"type:varchar(100);not null;uniqueIndex:idx_quote_item" json:"quote_item_id"`
	RawDescription          string   `gorm:"type:text;not null" json:"raw_description"`
	Quantity                float64  `gorm:"type:decimal(15,2);not null" json:"quantity"`
	UnitOfMeasure           string   `gorm:"type:varchar(20);not null" json:"unit_of_measure"`
	QuotedUnitPrice         int64    `gorm:"not null;default:0" json:"quoted_unit_price"`
	ExtractedLineTotalMinor *int64   `json:"extracted_line_total_minor,omitempty"`
	IsTaxIncluded           bool     `gorm:"default:false" json:"is_tax_included"`
	TaxRatePct              *float64 `gorm:"type:decimal(6,2)" json:"tax_rate_pct,omitempty"`

	// Relationships
	VendorQuotation      VendorQuotation       `gorm:"foreignKey:VendorQuotationID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE" json:"-"`
	ReconciliationRecord *ReconciliationRecord `gorm:"foreignKey:QuotationItemID" json:"reconciliation_record,omitempty"`
}
