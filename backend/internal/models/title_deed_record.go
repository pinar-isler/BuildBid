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
	BlockNo      string  `gorm:"type:varchar(50);not null" json:"block_no"`  // Ada (string to preserve leading zeros)
	ParcelNo     string  `gorm:"type:varchar(50);not null" json:"parcel_no"` // Parsel (string to preserve leading zeros)
	SheetNo      string  `gorm:"type:varchar(50)" json:"sheet_no"`           // Pafta (string to preserve leading zeros)
	TotalAreaM2  float64 `gorm:"type:decimal(15,2);not null" json:"total_area_m2"`
	LandUseType  string  `gorm:"type:varchar(100)" json:"land_use_type"`

	// TAP-03/04/06 verification, ownership coverage, and provenance metadata.
	ExtractionStatus     string     `gorm:"type:varchar(30);not null;default:'Manual'" json:"extraction_status"`
	OwnershipStatus      string     `gorm:"type:varchar(30);not null;default:'UNALLOCATED'" json:"ownership_status"`
	AllocatedPct         float64    `gorm:"type:decimal(6,2);not null;default:0" json:"allocated_pct"`
	UnallocatedAreaM2    float64    `gorm:"type:decimal(15,2);not null;default:0" json:"unallocated_area_m2"`
	IsHumanVerified      bool       `gorm:"not null;default:false" json:"is_human_verified"`
	VerifiedByUserID     *uint      `json:"verified_by_user_id,omitempty"`
	VerifiedAt           *time.Time `json:"verified_at,omitempty"`
	SourceDocumentSHA256 string     `gorm:"type:varchar(64);default:''" json:"source_document_sha256,omitempty"`
	UnavailableFields    string     `gorm:"type:text;default:''" json:"unavailable_fields,omitempty"`
	ValidationWarnings   string     `gorm:"type:text;default:''" json:"validation_warnings,omitempty"`
	RevisionNumber       int        `gorm:"not null;default:1" json:"revision_number"`

	// Relationships
	ProcurementProject  ProcurementProject  `gorm:"foreignKey:ProcurementProjectID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE" json:"-"`
	ShareholderEquities []ShareholderEquity `gorm:"foreignKey:TitleDeedRecordID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE" json:"shareholder_equities,omitempty"`
}

// TitleDeedRevision preserves an immutable audit snapshot of each Tapu upload or edit (TAP-06).
type TitleDeedRevision struct {
	ID        uint      `gorm:"primarykey" json:"id"`
	CreatedAt time.Time `gorm:"index" json:"created_at"`

	ProcurementProjectID uint   `gorm:"not null;index" json:"procurement_project_id"`
	TitleDeedRecordID    uint   `gorm:"not null;index" json:"title_deed_record_id"`
	RevisionNumber       int    `gorm:"not null" json:"revision_number"`
	ChangeSource         string `gorm:"type:varchar(40);not null" json:"change_source"` // AI_UPLOAD | MANUAL_UPSERT
	ActorUserID          uint   `gorm:"not null" json:"actor_user_id"`
	SourceDocumentSHA256 string `gorm:"type:varchar(64);default:''" json:"source_document_sha256,omitempty"`
	ExtractionStatus     string `gorm:"type:varchar(30);not null" json:"extraction_status"`
	OwnershipStatus      string `gorm:"type:varchar(30);not null" json:"ownership_status"`
	IsHumanVerified      bool   `gorm:"not null;default:false" json:"is_human_verified"`
	SnapshotJSON         string `gorm:"type:text;not null" json:"snapshot_json"`
}
