package services

import (
	"bytes"
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/pinar-isler/BuildBid/validation/extraction"
	"gorm.io/gorm"
)

// SEC-02: ValidateUpload rejects disallowed extensions, mismatched magic bytes, empty files, oversized files,
// and neutralizes traversal filenames and spreadsheet formula injection.
func TestSEC02_UploadValidationAndFormulaNeutralization(t *testing.T) {
	// 1. Disallowed executable disguised with .pdf extension (bad magic bytes)
	if _, err := ValidateUpload("evil.pdf", []byte("MZ\x90\x00not-a-pdf"), PurposeQuotation); err == nil {
		t.Fatalf("expected non-PDF bytes with .pdf extension to be rejected")
	}

	// 2. Path traversal filename sanitized
	res, err := ValidateUpload("../../etc/passwd.csv", []byte("code,name,unit,stock_qty\nC1,Cement,bag,10\n"), PurposeQuotation)
	if err != nil {
		t.Fatalf("valid csv rejected unexpectedly: %v", err)
	}
	if res.SanitizedName == "../../etc/passwd.csv" || bytes.Contains([]byte(res.SanitizedName), []byte("..")) {
		t.Fatalf("expected path traversal stripped from filename, got %q", res.SanitizedName)
	}

	// 3. Oversized file rejected
	oversized := make([]byte, MaxUploadBytes+10)
	copy(oversized, []byte("%PDF-1.4\n"))
	if _, err := ValidateUpload("huge.pdf", oversized, PurposeQuotation); err == nil {
		t.Fatalf("expected file > MaxUploadBytes to be rejected")
	}

	// 4. Formula injection neutralization
	for _, dangerous := range []string{"=CMD|' /C calc'!A0", "+1+1", "-2+3", "@SUM(A1:A2)"} {
		clean := NeutralizeSpreadsheetCell(dangerous)
		if clean == dangerous || clean[0] != '\'' {
			t.Fatalf("expected formula %q to be neutralized with leading apostrophe, got %q", dangerous, clean)
		}
	}
}

// SEC-04: Production deployment guard rejects weak/placeholder secrets and insecure cookies.
func TestSEC04_ValidateDeploymentConfig(t *testing.T) {
	t.Setenv("APP_ENV", "development")
	t.Setenv("JWT_SECRET", "short")
	if err := ValidateDeploymentConfig(); err != nil {
		t.Fatalf("development env should allow local config, got %v", err)
	}

	t.Setenv("APP_ENV", "production")
	t.Setenv("JWT_SECRET", "replace-with-a-long-random-secret-value-12345")
	t.Setenv("COOKIE_SECURE", "true")
	t.Setenv("OTP_DEV_LOG", "false")
	if err := ValidateDeploymentConfig(); err == nil {
		t.Fatalf("expected production to reject placeholder JWT_SECRET")
	}

	t.Setenv("JWT_SECRET", "9b8c7d6e5f4a3b2c1d0e9f8a7b6c5d4e3f2a1b0c9d8e7f6a")
	t.Setenv("COOKIE_SECURE", "false")
	if err := ValidateDeploymentConfig(); err == nil {
		t.Fatalf("expected production to reject COOKIE_SECURE=false")
	}

	t.Setenv("COOKIE_SECURE", "true")
	t.Setenv("OTP_DEV_LOG", "true")
	if err := ValidateDeploymentConfig(); err == nil {
		t.Fatalf("expected production to reject OTP_DEV_LOG=true")
	}

	t.Setenv("OTP_DEV_LOG", "false")
	t.Setenv("OTP_FIXED_CODE", "123456")
	if err := ValidateDeploymentConfig(); err == nil {
		t.Fatalf("expected production to reject OTP_FIXED_CODE")
	}

	t.Setenv("OTP_FIXED_CODE", "")
	t.Setenv("ADMIN_PASSWORD", "Str0ng!ProdAdminPass2026")
	if err := ValidateDeploymentConfig(); err != nil {
		t.Fatalf("expected valid production config to pass, got %v", err)
	}
}

// SEC-05: AI provider validation + extraction cache key includes provider, actual model, prompt & schema versions, and settings.
func TestSEC05_AIProviderConfigAndExtractionCacheKey(t *testing.T) {
	t.Setenv("AI_PROVIDER", "gemini")
	t.Setenv("GEMINI_API_KEY", "")
	t.Setenv("GOOGLE_API_KEY", "")
	if err := ValidateAIProviderConfig(); err == nil {
		t.Fatalf("expected missing GEMINI_API_KEY to fail validation")
	}
	t.Setenv("GEMINI_API_KEY", "test-key")
	if err := ValidateAIProviderConfig(); err != nil {
		t.Fatalf("expected GEMINI_API_KEY to pass validation, got %v", err)
	}

	t.Setenv("AI_PROVIDER", "openai")
	t.Setenv("OPENAI_API_KEY", "")
	if err := ValidateAIProviderConfig(); err == nil {
		t.Fatalf("expected missing OPENAI_API_KEY to fail validation")
	}
	t.Setenv("OPENAI_API_KEY", "sk-test")
	if err := ValidateAIProviderConfig(); err != nil {
		t.Fatalf("expected OPENAI_API_KEY to pass validation, got %v", err)
	}

	base := BuildExtractionCacheKey("hash1", extraction.Quotation, "gemini", "gemini-2.5-flash", "v1", "s1", "default")
	diffModel := BuildExtractionCacheKey("hash1", extraction.Quotation, "gemini", "gemini-2.5-pro", "v1", "s1", "default")
	diffProvider := BuildExtractionCacheKey("hash1", extraction.Quotation, "openai", "gemini-2.5-flash", "v1", "s1", "default")
	diffPrompt := BuildExtractionCacheKey("hash1", extraction.Quotation, "gemini", "gemini-2.5-flash", "v2", "s1", "default")
	diffSchema := BuildExtractionCacheKey("hash1", extraction.Quotation, "gemini", "gemini-2.5-flash", "v1", "s2", "default")
	diffSettings := BuildExtractionCacheKey("hash1", extraction.Quotation, "gemini", "gemini-2.5-flash", "v1", "s1", "ocr=high")

	for name, k := range map[string]string{
		"model":    diffModel,
		"provider": diffProvider,
		"prompt":   diffPrompt,
		"schema":   diffSchema,
		"settings": diffSettings,
	} {
		if k == base {
			t.Fatalf("cache key must change when %s changes", name)
		}
	}

	// Cache invalidation helper test
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	_ = db.AutoMigrate(&ExtractionCacheEntry{})
	db.Create(&ExtractionCacheEntry{
		CacheKey:       base,
		DocumentSHA256: "hash1",
		DocumentKind:   "quotation",
		PromptVersion:  "v1",
		ModelName:      "gemini-2.5-flash",
		SchemaVersion:  "s1",
		Status:         "complete",
		PayloadJSON:    "{}",
	})
	if err := InvalidateExtractionCache(db, "hash1"); err != nil {
		t.Fatalf("InvalidateExtractionCache: %v", err)
	}
	var cnt int64
	db.Model(&ExtractionCacheEntry{}).Count(&cnt)
	if cnt != 0 {
		t.Fatalf("expected 0 cached rows after invalidation, got %d", cnt)
	}
}
