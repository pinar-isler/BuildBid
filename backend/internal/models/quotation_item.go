package models

import (
	"time"

	"gorm.io/gorm"
)

// QuotationItem, tedarikçi teklifinden (VendorQuotation) çıkarılan ham satır kalemlerini temsil eder.
type QuotationItem struct {
	ID        uint           `gorm:"primarykey" json:"id"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`

	VendorQuotationID uint    `gorm:"not null;index:idx_quote_item" json:"vendor_quotation_id"`
	QuoteItemID       string  `gorm:"type:varchar(100);not null;uniqueIndex:idx_quote_item" json:"quote_item_id"`
	RawDescription    string  `gorm:"type:text;not null" json:"raw_description"`
	Quantity          float64 `gorm:"type:decimal(15,2);not null" json:"quantity"`
	UnitOfMeasure     string  `gorm:"type:varchar(20);not null" json:"unit_of_measure"`
	QuotedUnitPrice   float64 `gorm:"type:decimal(15,2);not null" json:"quoted_unit_price"`
	IsTaxIncluded     bool    `gorm:"default:false" json:"is_tax_included"`

	// İlişkiler
	VendorQuotation      VendorQuotation       `gorm:"foreignKey:VendorQuotationID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE" json:"-"`
	ReconciliationRecord *ReconciliationRecord `gorm:"foreignKey:QuotationItemID" json:"reconciliation_record,omitempty"`
}