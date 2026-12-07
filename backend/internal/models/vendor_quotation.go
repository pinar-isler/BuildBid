package models

import (
	"time"

	"gorm.io/gorm"
)

// VendorQuotation, tedarikçiden gelen PDF/Excel teklif meta verilerini tutar.
type VendorQuotation struct {
	ID        uint           `gorm:"primarykey" json:"-"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`

	ProcurementProjectID uint      `gorm:"not null;uniqueIndex:idx_project_doc_hash" json:"procurement_project_id"`
	QuotationID          string    `gorm:"type:varchar(100);uniqueIndex;not null" json:"quotation_id"`
	VendorName           string    `gorm:"type:varchar(255);not null" json:"vendor_name"`
	DocumentHashSHA256   string    `gorm:"type:varchar(64);uniqueIndex:idx_project_doc_hash;not null" json:"document_hash_sha256"`
	SubmissionDate       time.Time `gorm:"type:timestamptz" json:"submission_date"`
	TotalQuotedAmount    int64     `gorm:"not null;default:0" json:"total_quoted_amount"`
	ExtractionStatus     string    `gorm:"type:varchar(50);default:'Pending'" json:"extraction_status"`

	// İlişkiler
	ProcurementProject ProcurementProject `gorm:"foreignKey:ProcurementProjectID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE" json:"-"`
	QuotationItems     []QuotationItem    `gorm:"foreignKey:VendorQuotationID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE" json:"quotation_items,omitempty"`
}
