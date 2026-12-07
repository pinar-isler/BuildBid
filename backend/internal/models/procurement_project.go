package models

import (
	"time"

	"gorm.io/gorm"
)

// ProcurementProject, ihale çalışma alanını (tender workspace) temsil eder ve
// projeye ait temel meta verileri barındırır.
type ProcurementProject struct {
	ID        uint           `gorm:"primarykey" json:"-"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`

	ProjectID  string `gorm:"type:varchar(100);uniqueIndex;not null" json:"project_id"`
	Title      string `gorm:"type:varchar(255);not null" json:"title"`
	ClientName string `gorm:"type:varchar(255);not null" json:"client_name"`
	Location   string `gorm:"type:varchar(255)" json:"location"`
	Currency   string `gorm:"type:varchar(10);not null" json:"currency"`
	Status     string `gorm:"type:varchar(30);not null;default:'Open'" json:"status"`

	// Bire-Çok (1-to-N) ve Bire-Bir (1-to-1) İlişkiler
	MasterBOQItems   []MasterBOQItem   `gorm:"foreignKey:ProcurementProjectID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE" json:"master_boq_items,omitempty"`
	VendorQuotations []VendorQuotation `gorm:"foreignKey:ProcurementProjectID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE" json:"vendor_quotations,omitempty"`
	TitleDeedRecord  *TitleDeedRecord  `gorm:"foreignKey:ProcurementProjectID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE" json:"title_deed_record,omitempty"`
}
