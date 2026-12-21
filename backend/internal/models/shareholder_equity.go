package models

import (
	"time"

	"gorm.io/gorm"
)

// ShareholderEquity represents an individual shareholder's ownership fraction on a title deed (TitleDeedRecord).
type ShareholderEquity struct {
	ID        uint           `gorm:"primarykey" json:"id"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`

	TitleDeedRecordID uint    `gorm:"not null;index" json:"title_deed_record_id"`
	ShareholderID     string  `gorm:"type:varchar(100);not null;uniqueIndex:idx_deed_shareholder" json:"shareholder_id"`
	FullName          string  `gorm:"type:varchar(255);not null" json:"full_name"`
	MaskedNationalID  string  `gorm:"type:varchar(50)" json:"masked_national_id"`
	ShareFraction     string  `gorm:"type:varchar(50);not null" json:"share_fraction"`
	ComputedAreaM2    float64 `gorm:"type:decimal(15,2);not null" json:"computed_area_m2"`

	// Relationship (Belongs To)
	TitleDeedRecord TitleDeedRecord `gorm:"foreignKey:TitleDeedRecordID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE" json:"-"`
}
