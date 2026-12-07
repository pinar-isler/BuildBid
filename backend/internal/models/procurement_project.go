package models

import (
	"time"

	"gorm.io/gorm"
)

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
	Status     string `gorm:"type:varchar(30);not null;default:'Open'" json:"status"`

	// Associations
	MasterBOQItems   []MasterBOQItem   `gorm:"foreignKey:ProcurementProjectID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE" json:"master_boq_items,omitempty"`
	VendorQuotations []VendorQuotation `gorm:"foreignKey:ProcurementProjectID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE" json:"vendor_quotations,omitempty"`
	TitleDeedRecord  *TitleDeedRecord  `gorm:"foreignKey:ProcurementProjectID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE" json:"title_deed_record,omitempty"`
}
