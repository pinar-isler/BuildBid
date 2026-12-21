package services

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math/big"
	"net/http"
	"net/smtp"
	"os"
	"strings"
	"time"
)

// fixedDevOTPCode returns a configured 6-digit temporary demo/dev OTP when APP_ENV is not production.
func fixedDevOTPCode() string {
	env := strings.ToLower(strings.TrimSpace(os.Getenv("APP_ENV")))
	if env == "production" || env == "prod" {
		return ""
	}
	fixed := strings.TrimSpace(os.Getenv("OTP_FIXED_CODE"))
	if len(fixed) != 6 {
		return ""
	}
	for i := 0; i < 6; i++ {
		if fixed[i] < '0' || fixed[i] > '9' {
			return ""
		}
	}
	return fixed
}

// GenerateOTPCode returns a cryptographically random 6-digit numeric code (e.g. "482910"),
// or OTP_FIXED_CODE when explicitly configured outside production for temporary demos/testing.
func GenerateOTPCode() (string, error) {
	if fixed := fixedDevOTPCode(); fixed != "" {
		return fixed, nil
	}
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

// HashOTPCode computes a salted SHA-256 digest of email + purpose + code using the app JWT secret as pepper.
func HashOTPCode(email, purpose, code string) string {
	pepper := strings.TrimSpace(os.Getenv("JWT_SECRET"))
	normalized := strings.ToLower(strings.TrimSpace(email)) + "|" + strings.ToUpper(strings.TrimSpace(purpose)) + "|" + strings.TrimSpace(code) + "|" + pepper
	sum := sha256.Sum256([]byte(normalized))
	return hex.EncodeToString(sum[:])
}

// VerifyOTPCodeHash compares a candidate 6-digit code against the stored SHA-256 hash in constant time.
func VerifyOTPCodeHash(email, purpose, code, expectedHash string) bool {
	candidate := HashOTPCode(email, purpose, code)
	return subtle.ConstantTimeCompare([]byte(candidate), []byte(expectedHash)) == 1
}

// IsSMTPConfigured reports whether an email provider (Resend HTTPS API or SMTP) is configured.
func IsSMTPConfigured() bool {
	if strings.TrimSpace(os.Getenv("RESEND_API_KEY")) != "" {
		return true
	}
	return strings.TrimSpace(os.Getenv("SMTP_HOST")) != "" &&
		strings.TrimSpace(os.Getenv("SMTP_FROM")) != ""
}

// ValidateSMTPConfig enforces email configuration in production (Resend API key or SMTP).
func ValidateSMTPConfig() error {
	if strings.EqualFold(strings.TrimSpace(os.Getenv("APP_ENV")), "production") && !IsSMTPConfigured() {
		return fmt.Errorf("RESEND_API_KEY or SMTP_HOST/SMTP_FROM must be configured when APP_ENV=production")
	}
	return nil
}

func sendViaResend(apiKey, from, to, subject, htmlBody, plainBody string) error {
	payload, err := json.Marshal(map[string]any{
		"from":    from,
		"to":      []string{to},
		"subject": subject,
		"html":    htmlBody,
		"text":    plainBody,
	})
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, "https://api.resend.com/emails", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+apiKey)
	req.Header.Set("Content-Type", "application/json")

	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("resend API returned HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return nil
}

// SendVerificationCodeEmail sends a branded 6-digit verification code email via SMTP.
// Outside production without SMTP, the code is logged to the server console ONLY when OTP_DEV_LOG=true.
func SendVerificationCodeEmail(toEmail, purpose, code string) (deliveredViaSMTP bool, err error) {
	subject := "BuildBid Verification Code"
	actionLabel := "complete your request"
	if strings.EqualFold(purpose, "SIGNUP") {
		subject = "Verify your email — BuildBid"
		actionLabel = "verify your email address and create your BuildBid account"
	} else if strings.EqualFold(purpose, "LOGIN") {
		subject = "Your BuildBid Sign-In Code"
		actionLabel = "sign in to your BuildBid workspace"
	} else if strings.EqualFold(purpose, "PASSWORD_RESET") {
		subject = "Reset your BuildBid password"
		actionLabel = "reset the password for your BuildBid account"
	}

	if fixedDevOTPCode() != "" {
		log.Printf("[DEV OTP] using configured temporary OTP_FIXED_CODE for purpose=%s (non-production)", purpose)
		return false, nil
	}

	resendKey := strings.TrimSpace(os.Getenv("RESEND_API_KEY"))
	host := strings.TrimSpace(os.Getenv("SMTP_HOST"))
	port := strings.TrimSpace(os.Getenv("SMTP_PORT"))
	if port == "" {
		port = "587"
	}
	user := strings.TrimSpace(os.Getenv("SMTP_USER"))
	pass := os.Getenv("SMTP_PASSWORD")
	from := strings.TrimSpace(os.Getenv("SMTP_FROM"))

	if resendKey == "" && (host == "" || from == "") {
		if strings.EqualFold(strings.TrimSpace(os.Getenv("APP_ENV")), "production") {
			return false, fmt.Errorf("email service is not configured (missing RESEND_API_KEY or SMTP_HOST/SMTP_FROM)")
		}
		if strings.EqualFold(strings.TrimSpace(os.Getenv("OTP_DEV_LOG")), "true") {
			log.Printf("[DEV OTP] to=%s purpose=%s code=%s (OTP_DEV_LOG=true)", toEmail, purpose, code)
		} else {
			log.Printf("Warning: SMTP is not configured; verification code for purpose=%s was not sent or logged (set OTP_DEV_LOG=true in dev)", purpose)
		}
		return false, nil
	}

	plainBody := fmt.Sprintf(
		"Hello,\n\nUse the verification code below to %s:\n\n    %s\n\nThis code expires in 10 minutes. If you did not request this, you can safely ignore this email.\n\n— BuildBid Security Team\n",
		actionLabel, code,
	)

	htmlBody := fmt.Sprintf(`<!DOCTYPE html>
<html>
<body style="margin:0;padding:24px;background:#0f172a;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,sans-serif;color:#e2e8f0;">
  <div style="max-width:480px;margin:0 auto;background:#1e293b;border:1px solid #334155;border-radius:16px;padding:32px;">
    <div style="font-size:20px;font-weight:800;color:#ffffff;margin-bottom:8px;">
      Build<span style="color:#f59e0b;">Bid</span>
    </div>
    <h1 style="font-size:18px;margin:0 0 8px;color:#ffffff;">%s</h1>
    <p style="font-size:14px;line-height:1.5;color:#cbd5e1;margin:0 0 24px;">
      Enter the 6-digit verification code below to %s:
    </p>
    <div style="background:#0f172a;border:1px solid #f59e0b;border-radius:12px;padding:18px;text-align:center;letter-spacing:10px;font-size:32px;font-weight:800;color:#fbbf24;font-family:monospace;">
      %s
    </div>
    <p style="font-size:12px;color:#94a3b8;margin:20px 0 0;">
      This code expires in <strong>10 minutes</strong>. Do not share this code with anyone.
    </p>
    <p style="font-size:11px;color:#64748b;margin:16px 0 0;">
      If you did not request this code, you can safely ignore this email.
    </p>
  </div>
</body>
</html>`, subject, actionLabel, code)

	if resendKey != "" {
		resendFrom := strings.TrimSpace(os.Getenv("RESEND_FROM"))
		if resendFrom == "" {
			resendFrom = from
		}
		if resendFrom == "" {
			resendFrom = "BuildBid <onboarding@resend.dev>"
		}
		if err := sendViaResend(resendKey, resendFrom, toEmail, subject, htmlBody, plainBody); err != nil {
			return false, fmt.Errorf("failed to send verification email via Resend: %w", err)
		}
		return true, nil
	}

	boundary := "buildbid-otp-boundary"
	msg := strings.Join([]string{
		"From: " + from,
		"To: " + toEmail,
		"Subject: " + subject,
		"MIME-Version: 1.0",
		"Content-Type: multipart/alternative; boundary=\"" + boundary + "\"",
		"",
		"--" + boundary,
		"Content-Type: text/plain; charset=\"UTF-8\"",
		"",
		plainBody,
		"--" + boundary,
		"Content-Type: text/html; charset=\"UTF-8\"",
		"",
		htmlBody,
		"--" + boundary + "--",
		"",
	}, "\r\n")

	var auth smtp.Auth
	if user != "" && pass != "" {
		auth = smtp.PlainAuth("", user, pass, host)
	}
	if err := smtp.SendMail(host+":"+port, auth, from, []string{toEmail}, []byte(msg)); err != nil {
		return false, fmt.Errorf("failed to send verification email: %w", err)
	}
	return true, nil
}
