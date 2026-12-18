package models

import "time"

const (
	OTPPurposeSignup        = "SIGNUP"
	OTPPurposeLogin         = "LOGIN"
	OTPPurposePasswordReset = "PASSWORD_RESET"
)

// EmailVerificationCode stores a hashed 6-digit one-time verification code for signup or login.
type EmailVerificationCode struct {
	ID         uint       `gorm:"primarykey" json:"id"`
	Email      string     `gorm:"type:varchar(255);not null;index:idx_otp_email_purpose_created,priority:1" json:"email"`
	Purpose    string     `gorm:"type:varchar(20);not null;index:idx_otp_email_purpose_created,priority:2" json:"purpose"`
	CodeHash   string     `gorm:"type:varchar(64);not null" json:"-"`
	Attempts   int        `gorm:"not null;default:0" json:"attempts"`
	ExpiresAt  time.Time  `gorm:"not null;index" json:"expires_at"`
	ConsumedAt *time.Time `json:"consumed_at,omitempty"`
	CreatedAt  time.Time  `gorm:"index:idx_otp_email_purpose_created,priority:3" json:"created_at"`
}
