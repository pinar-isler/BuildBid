package models

import (
	"time"

	"gorm.io/gorm"
)

// MasterBOQItem, temel metraj cetvelindeki (baseline BOQ) referans kalemleri temsil eder.
type MasterBOQItem struct {
	ID        uint           `gorm:"primarykey" json:"id"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`

	ProcurementProjectID uint    `gorm:"not null;index;uniqueIndex:idx_project_item_code" json:"procurement_project_id"`
	ItemCode             string  `gorm:"type:varchar(50);not null;uniqueIndex:idx_project_item_code" json:"item_code"`
	Description          string  `gorm:"type:text;not null" json:"description"`
	UnitOfMeasure        string  `gorm:"type:varchar(20);not null" json:"unit_of_measure"`
	EstimatedQuantity    float64 `gorm:"type:decimal(15,2);not null" json:"estimated_quantity"`
	EstimatedUnitPrice   float64 `gorm:"type:decimal(15,2);not null" json:"estimated_unit_price"`

	// İlişki (Belongs To)
	ProcurementProject ProcurementProject `gorm:"foreignKey:ProcurementProjectID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE;" json:"-"`
}