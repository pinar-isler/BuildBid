package services

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const MaxUploadBytes int64 = 25 * 1024 * 1024 // 25 MB

var (
	ErrFileTooLarge    = errors.New("dosya boyutu 25 MB sınırını aşıyor")
	ErrUnsupportedMIME = errors.New("desteklenmeyen dosya formatı veya MIME tipi")
)

// DocumentCacheRecord, aynı dosyanın tekrar parse/AI çıkarımına girmesini önlemek için SHA-256 önbelleğini tutar.
type DocumentCacheRecord struct {
	gorm.Model
	FileHash      string    `gorm:"type:char(64);uniqueIndex;not null"`
	OriginalName  string    `gorm:"type:varchar(255);not null"`
	MimeType      string    `gorm:"type:varchar(100);not null"`
	FileSizeBytes int64     `gorm:"not null"`
	ExtractedJSON string    `gorm:"type:text;not null"`
	ProcessedAt   time.Time `gorm:"not null"`
}

// ComputeSHA256, dosya baytlarından küçük harfli hex SHA-256 özeti üretir.
func ComputeSHA256(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// ValidateDocumentBoundary, dosya boyutunun 25 MB sınırında ve dosya tipinin izinli listede olduğunu doğrular.
func ValidateDocumentBoundary(filename string, data []byte) (string, error) {
	if int64(len(data)) == 0 {
		return "", errors.New("boş dosya yüklenemez")
	}
	if int64(len(data)) > MaxUploadBytes {
		return "", ErrFileTooLarge
	}

	sniffLen := len(data)
	if sniffLen > 512 {
		sniffLen = 512
	}
	detectedMIME := http.DetectContentType(data[:sniffLen])
	baseMIME := strings.TrimSpace(strings.Split(detectedMIME, ";")[0])
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(filename)))

	allowed := map[string][]string{
		".pdf":  {"application/pdf"},
		".xlsx": {"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", "application/zip", "application/octet-stream"},
		".xls":  {"application/vnd.ms-excel", "application/octet-stream"},
		".png":  {"image/png"},
		".jpg":  {"image/jpeg"},
		".jpeg": {"image/jpeg"},
		".webp": {"image/webp"},
	}

	validMimes, ok := allowed[ext]
	if !ok {
		return "", fmt.Errorf("%w: uzantı=%s, algılanan_mime=%s", ErrUnsupportedMIME, ext, baseMIME)
	}

	for _, m := range validMimes {
		if strings.EqualFold(baseMIME, m) {
			return baseMIME, nil
		}
	}

	return "", fmt.Errorf("%w: uzantı=%s, algılanan_mime=%s", ErrUnsupportedMIME, ext, baseMIME)
}

// GetCachedExtraction, SHA-256 hash ile önbellekte kayıtlı çıkarım verisini getirir.
func GetCachedExtraction(db *gorm.DB, fileHash string) (*DocumentCacheRecord, bool, error) {
	if db == nil {
		return nil, false, errors.New("veritabanı bağlantısı boş olamaz")
	}

	var rec DocumentCacheRecord
	err := db.Where("file_hash = ?", fileHash).First(&rec).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return &rec, true, nil
}

// SaveCachedExtraction, işlenmiş çıkarım çıktısını SHA-256 hash anahtarıyla ACID transaction içinde kaydeder.
func SaveCachedExtraction(db *gorm.DB, rec *DocumentCacheRecord) error {
	if db == nil {
		return errors.New("veritabanı bağlantısı boş olamaz")
	}
	if rec == nil || rec.FileHash == "" {
		return errors.New("önbellek kaydı veya file_hash boş olamaz")
	}
	if rec.ProcessedAt.IsZero() {
		rec.ProcessedAt = time.Now().UTC()
	}

	return db.Transaction(func(tx *gorm.DB) error {
		return tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "file_hash"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"original_name",
				"mime_type",
				"file_size_bytes",
				"extracted_json",
				"processed_at",
				"updated_at",
			}),
		}).Create(rec).Error
	})
}
