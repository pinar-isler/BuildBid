package models

import (
	"time"

	"gorm.io/gorm"
)

// TitleDeedRecord represents land registry (Tapu) details for a project or property.
type TitleDeedRecord struct {
	ID        uint           `gorm:"primarykey" json:"id"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`

	ProcurementProjectID uint `gorm:"not null;uniqueIndex" json:"procurement_project_id"`

	TitleDeedID  string  `gorm:"type:varchar(100);uniqueIndex;not null" json:"title_deed_id"`
	Province     string  `gorm:"type:varchar(100);not null" json:"province"`
	District     string  `gorm:"type:varchar(100);not null" json:"district"`
	Neighborhood string  `gorm:"type:varchar(150)" json:"neighborhood"`
	BlockNo      string  `gorm:"type:varchar(50);not null" json:"block_no"`  // Ada
	ParcelNo     string  `gorm:"type:varchar(50);not null" json:"parcel_no"` // Parsel
	SheetNo      string  `gorm:"type:varchar(50)" json:"sheet_no"`           // Pafta
	TotalAreaM2  float64 `gorm:"type:decimal(15,2);not null" json:"total_area_m2"`
	LandUseType  string  `gorm:"type:varchar(100)" json:"land_use_type"`

	// Relationships
	ProcurementProject  ProcurementProject  `gorm:"foreignKey:ProcurementProjectID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE" json:"-"`
	ShareholderEquities []ShareholderEquity `gorm:"foreignKey:TitleDeedRecordID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE" json:"shareholder_equities,omitempty"`
}
