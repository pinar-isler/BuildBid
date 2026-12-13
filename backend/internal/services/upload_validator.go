package services

import (
	"bytes"
	"crypto/rand"
	"encoding/csv"
	"encoding/hex"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/messages"
	"github.com/google/uuid"
)

const (
	MaxUploadBytes    int64 = 25 * 1024 * 1024 // 25 MB
	MaxPDFPages             = 30
	MaxImageDimension       = 10000
	MaxCSVRows              = 5000
	MaxCSVColumns           = 64
)

// UploadPurpose identifies which document workflow is validating an upload.
type UploadPurpose string

const (
	PurposeQuotation UploadPurpose = "quotation"
	PurposeTitleDeed UploadPurpose = "title_deed"
	PurposeBOQ       UploadPurpose = "boq"
)

// ValidatedUpload holds sanitized metadata and verified bytes for an accepted file.
type ValidatedUpload struct {
	OriginalName  string
	SanitizedName string
	StorageName   string
	Extension     string
	DetectedMIME  string
	SizeBytes     int64
	SHA256        string
	Bytes         []byte
	ParsedCSVRows [][]string
}

var controlCharsRe = regexp.MustCompile(`[\x00-\x1F\x7F]+`)

// SanitizeFilename strips directory paths and control characters while keeping a safe basename.
func SanitizeFilename(rawName string) string {
	base := filepath.Base(strings.ReplaceAll(strings.TrimSpace(rawName), "\\", "/"))
	base = controlCharsRe.ReplaceAllString(base, "")
	base = strings.Map(func(r rune) rune {
		if r == '/' || r == '\\' || r == ':' || r == '*' || r == '?' || r == '"' || r == '<' || r == '>' || r == '|' {
			return '_'
		}
		return r
	}, base)
	base = strings.Trim(base, ". ")
	if base == "" {
		return "upload"
	}
	if len(base) > 180 {
		ext := filepath.Ext(base)
		stem := strings.TrimSuffix(base, ext)
		if len(ext) > 16 {
			ext = ext[:16]
		}
		if len(stem) > 180-len(ext) {
			stem = stem[:180-len(ext)]
		}
		base = stem + ext
	}
	return base
}

// NeutralizeSpreadsheetCell prevents CSV/spreadsheet formula injection on export or display.
func NeutralizeSpreadsheetCell(cell string) string {
	trimmed := strings.TrimLeft(cell, " ")
	if trimmed == "" {
		return cell
	}
	switch trimmed[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + cell
	default:
		return cell
	}
}

// ValidateUpload enforces file size, extension, magic bytes, PDF/image integrity, and CSV rules.
func ValidateUpload(filename string, data []byte, purpose UploadPurpose) (*ValidatedUpload, *apperrors.AppError) {
	safeName := SanitizeFilename(filename)
	ext := strings.ToLower(filepath.Ext(safeName))

	if int64(len(data)) == 0 {
		return nil, apperrors.New(http.StatusBadRequest, apperrors.CodeFileCorrupt, messages.ErrFileCorrupt)
	}
	if int64(len(data)) > MaxUploadBytes {
		return nil, apperrors.New(http.StatusRequestEntityTooLarge, apperrors.CodeFileTooLarge, messages.ErrFileTooLarge)
	}

	allowedExts := map[string]bool{
		".pdf":  purpose == PurposeQuotation || purpose == PurposeTitleDeed,
		".png":  purpose == PurposeQuotation || purpose == PurposeTitleDeed,
		".jpg":  purpose == PurposeQuotation || purpose == PurposeTitleDeed,
		".jpeg": purpose == PurposeQuotation || purpose == PurposeTitleDeed,
		".csv":  purpose == PurposeQuotation || purpose == PurposeBOQ,
	}

	if !allowedExts[ext] {
		return nil, apperrors.New(http.StatusUnsupportedMediaType, apperrors.CodeFileTypeNotAllowed, messages.ErrFileTypeNotAllowed)
	}

	sniffLen := len(data)
	if sniffLen > 512 {
		sniffLen = 512
	}
	detectedMIME := strings.TrimSpace(strings.Split(http.DetectContentType(data[:sniffLen]), ";")[0])

	var parsedRows [][]string

	switch ext {
	case ".pdf":
		if !bytes.HasPrefix(data, []byte("%PDF-")) || !bytes.Contains(data, []byte("%%EOF")) {
			return nil, apperrors.New(http.StatusUnprocessableEntity, apperrors.CodeFileCorrupt, messages.ErrFileCorrupt)
		}
		if bytes.Contains(data, []byte("/Encrypt")) {
			return nil, apperrors.New(http.StatusUnprocessableEntity, apperrors.CodeFileCorrupt, "Encrypted PDF files are not supported.")
		}
		pageCount := bytes.Count(data, []byte("/Type /Page")) - bytes.Count(data, []byte("/Type /Pages"))
		if pageCount > MaxPDFPages {
			return nil, apperrors.New(http.StatusUnprocessableEntity, apperrors.CodeValidationFailed, fmt.Sprintf("PDF exceeds maximum allowed page count (%d).", MaxPDFPages))
		}
		detectedMIME = "application/pdf"

	case ".png":
		if detectedMIME != "image/png" {
			return nil, apperrors.New(http.StatusUnsupportedMediaType, apperrors.CodeFileTypeNotAllowed, messages.ErrFileTypeNotAllowed)
		}
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
			return nil, apperrors.New(http.StatusUnprocessableEntity, apperrors.CodeFileCorrupt, messages.ErrFileCorrupt)
		}
		if cfg.Width > MaxImageDimension || cfg.Height > MaxImageDimension {
			return nil, apperrors.New(http.StatusUnprocessableEntity, apperrors.CodeValidationFailed, "Image dimensions exceed allowed maximum.")
		}

	case ".jpg", ".jpeg":
		if detectedMIME != "image/jpeg" {
			return nil, apperrors.New(http.StatusUnsupportedMediaType, apperrors.CodeFileTypeNotAllowed, messages.ErrFileTypeNotAllowed)
		}
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
			return nil, apperrors.New(http.StatusUnprocessableEntity, apperrors.CodeFileCorrupt, messages.ErrFileCorrupt)
		}
		if cfg.Width > MaxImageDimension || cfg.Height > MaxImageDimension {
			return nil, apperrors.New(http.StatusUnprocessableEntity, apperrors.CodeValidationFailed, "Image dimensions exceed allowed maximum.")
		}

	case ".csv":
		if !utf8.Valid(data) {
			return nil, apperrors.New(http.StatusUnprocessableEntity, apperrors.CodeFileCorrupt, "CSV file must be valid UTF-8.")
		}
		reader := csv.NewReader(bytes.NewReader(data))
		reader.FieldsPerRecord = -1
		rows, err := reader.ReadAll()
		if err != nil || len(rows) == 0 {
			return nil, apperrors.New(http.StatusUnprocessableEntity, apperrors.CodeFileCorrupt, messages.ErrFileCorrupt)
		}
		if len(rows) > MaxCSVRows {
			return nil, apperrors.New(http.StatusUnprocessableEntity, apperrors.CodeValidationFailed, fmt.Sprintf("CSV exceeds maximum allowed row count (%d).", MaxCSVRows))
		}
		for rIdx := range rows {
			if len(rows[rIdx]) > MaxCSVColumns {
				return nil, apperrors.New(http.StatusUnprocessableEntity, apperrors.CodeValidationFailed, fmt.Sprintf("CSV exceeds maximum allowed column count (%d).", MaxCSVColumns))
			}
			for cIdx := range rows[rIdx] {
				rows[rIdx][cIdx] = strings.TrimSpace(rows[rIdx][cIdx])
			}
		}
		parsedRows = rows
		detectedMIME = "text/csv"
	}

	return &ValidatedUpload{
		OriginalName:  strings.TrimSpace(filename),
		SanitizedName: safeName,
		StorageName:   uuid.NewString() + ext,
		Extension:     ext,
		DetectedMIME:  detectedMIME,
		SizeBytes:     int64(len(data)),
		SHA256:        ComputeSHA256(data),
		Bytes:         data,
		ParsedCSVRows: parsedRows,
	}, nil
}

// SavePrivateUpload writes uploaded bytes to a private directory with owner-only permissions.
func SavePrivateUpload(ext string, data []byte) (string, error) {
	uploadDir := strings.TrimSpace(os.Getenv("UPLOAD_DIR"))
	if uploadDir == "" {
		uploadDir = filepath.Join(os.TempDir(), "buildbid-uploads")
	}
	if err := os.MkdirAll(uploadDir, 0o700); err != nil {
		return "", err
	}

	randBytes := make([]byte, 16)
	if _, err := rand.Read(randBytes); err != nil {
		return "", err
	}
	storedPath := filepath.Join(uploadDir, hex.EncodeToString(randBytes)+ext)
	if err := os.WriteFile(storedPath, data, 0o600); err != nil {
		return "", err
	}
	return storedPath, nil
}
