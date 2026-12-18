package models

import (
	"time"

	"gorm.io/gorm"
)

// ReconciliationRecord represents a match between a vendor quotation item (QuotationItem) and a master BOQ item (MasterBOQItem).
type ReconciliationRecord struct {
	ID        uint           `gorm:"primarykey" json:"id"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`

	QuotationItemID uint `gorm:"not null;uniqueIndex" json:"quotation_item_id"`
	MasterBOQItemID uint `gorm:"not null;index" json:"master_boq_item_id"`

	ReconciliationID string  `gorm:"type:varchar(100);uniqueIndex;not null" json:"reconciliation_id"`
	ConfidenceScore  float64 `gorm:"type:decimal(5,2);not null" json:"confidence_score"`
	MatchStatus      string  `gorm:"type:varchar(50);not null;index" json:"match_status"`
	IsHumanVerified  bool    `gorm:"default:false" json:"is_human_verified"`

	// Relationships
	QuotationItem QuotationItem `gorm:"foreignKey:QuotationItemID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE" json:"-"`
	MasterBOQItem MasterBOQItem `gorm:"foreignKey:MasterBOQItemID;constraint:OnUpdate:CASCADE,OnDelete:RESTRICT" json:"-"`
}
