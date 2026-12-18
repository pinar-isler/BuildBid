package models

import (
	"time"

	"gorm.io/gorm"
)

// User role constants.
const (
	RoleAdmin      = "ADMIN"
	RoleLandowner  = "LANDOWNER"
	RoleContractor = "CONTRACTOR"
)

// User represents an authenticated platform account.
type User struct {
	ID              uint           `gorm:"primarykey" json:"id"`
	CreatedAt       time.Time      `json:"created_at"`
	UpdatedAt       time.Time      `json:"updated_at"`
	DeletedAt       gorm.DeletedAt `gorm:"index" json:"-"`
	FullName        string         `gorm:"type:varchar(150);not null" json:"full_name"`
	Email           string         `gorm:"type:varchar(255);uniqueIndex;not null" json:"email"`
	PasswordHash    string         `gorm:"type:varchar(255);not null" json:"-"`
	Role            string         `gorm:"type:varchar(20);not null;default:'LANDOWNER'" json:"role"`
	CompanyName     string         `gorm:"type:varchar(200)" json:"company_name,omitempty"`
	CompanyLogoURL  string         `gorm:"type:text" json:"company_logo_url,omitempty"`
	Companies       []UserCompany  `gorm:"foreignKey:UserID;constraint:OnUpdate:CASCADE,OnDelete:CASCADE" json:"companies,omitempty"`
	IsActive        bool           `gorm:"not null;default:true" json:"is_active"`
	EmailVerifiedAt *time.Time     `json:"email_verified_at,omitempty"`
	LastLoginAt     *time.Time     `json:"last_login_at,omitempty"`
}
