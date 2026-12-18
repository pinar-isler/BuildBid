package models

import "time"

// UserCompany stores one or more registered company names (and optional logo) belonging to a User account.
type UserCompany struct {
	ID            uint      `gorm:"primarykey" json:"id"`
	UserID        uint      `gorm:"index;not null" json:"user_id"`
	Name          string    `gorm:"type:varchar(200);not null" json:"name"`
	TaxNumber     string    `gorm:"type:varchar(60)" json:"tax_number,omitempty"`
	ContactPerson string    `gorm:"type:varchar(150)" json:"contact_person,omitempty"`
	Phone         string    `gorm:"type:varchar(60)" json:"phone,omitempty"`
	Address       string    `gorm:"type:text" json:"address,omitempty"`
	LogoURL       string    `gorm:"type:text" json:"logo_url,omitempty"`
	IsDefault     bool      `gorm:"not null;default:false" json:"is_default"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}
