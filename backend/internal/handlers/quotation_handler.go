package handlers

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"buildbid/backend/internal/config"
	"buildbid/backend/internal/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

type CreateQuotationItemInput struct {
	QuoteItemID     string  `json:"quote_item_id"`
	RawDescription  string  `json:"raw_description"`
	Quantity        float64 `json:"quantity"`
	UnitOfMeasure   string  `json:"unit_of_measure"`
	QuotedUnitPrice float64 `json:"quoted_unit_price"`
	IsTaxIncluded   bool    `json:"is_tax_included"`
}

type CreateQuotationRequest struct {
	QuotationID        string                     `json:"quotation_id"`
	VendorName         string                     `json:"vendor_name"`
	DocumentHashSHA256 string                     `json:"document_hash_sha256"`
	SubmissionDate     *time.Time                 `json:"submission_date"`
	TotalQuotedAmount  float64                    `json:"total_quoted_amount"`
	ExtractionStatus   string                     `json:"extraction_status"`
	Items              []CreateQuotationItemInput `json:"items"`
}

// CreateQuotation bir projeye tedarikçi teklifi ve satır kalemlerini ekler (SHA-256 cache destekli).
func CreateQuotation(c *fiber.Ctx) error {
	projectIDParam := c.Params("projectId")
	projectID, err := strconv.ParseUint(projectIDParam, 10, 64)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Geçersiz proje ID",
		})
	}

	var project models.ProcurementProject
	if err := config.DB.First(&project, uint(projectID)).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"error": "Bağlı proje bulunamadı",
		})
	}

	var req CreateQuotationRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Geçersiz JSON gövdesi",
		})
	}

	if req.QuotationID == "" || req.VendorName == "" || req.DocumentHashSHA256 == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "quotation_id, vendor_name ve document_hash_sha256 alanları zorunludur",
		})
	}

	// SHA-256 Cache Kontrolü (Proje bazlı)
	var existing models.VendorQuotation
	err = config.DB.Preload("QuotationItems").
		Where("document_hash_sha256 = ? AND procurement_project_id = ?", req.DocumentHashSHA256, uint(projectID)).
		First(&existing).Error
	if err == nil {
		return c.Status(fiber.StatusOK).JSON(fiber.Map{
			"cached":    true,
			"quotation": existing,
		})
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error":   "Önbellek kontrolü başarısız",
			"details": err.Error(),
		})
	}

	submissionDate := time.Now()
	if req.SubmissionDate != nil {
		submissionDate = *req.SubmissionDate
	}

	extractionStatus := "Parsed"
	if req.ExtractionStatus != "" {
		extractionStatus = req.ExtractionStatus
	}

	totalAmount := req.TotalQuotedAmount
	if totalAmount == 0 && len(req.Items) > 0 {
		for _, it := range req.Items {
			totalAmount += it.Quantity * it.QuotedUnitPrice
		}
	}

	quotation := models.VendorQuotation{
		ProcurementProjectID: uint(projectID),
		QuotationID:          req.QuotationID,
		VendorName:           req.VendorName,
		DocumentHashSHA256:   req.DocumentHashSHA256,
		SubmissionDate:       submissionDate,
		TotalQuotedAmount:    int64(totalAmount),
		ExtractionStatus:     extractionStatus,
	}

	err = config.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&quotation).Error; err != nil {
			return err
		}

		if len(req.Items) > 0 {
			items := make([]models.QuotationItem, 0, len(req.Items))
			for _, it := range req.Items {
				items = append(items, models.QuotationItem{
					VendorQuotationID: quotation.ID,
					QuoteItemID:       it.QuoteItemID,
					RawDescription:    it.RawDescription,
					Quantity:          it.Quantity,
					UnitOfMeasure:     it.UnitOfMeasure,
					QuotedUnitPrice:   int64(it.QuotedUnitPrice),
					IsTaxIncluded:     it.IsTaxIncluded,
				})
			}
			if err := tx.Create(&items).Error; err != nil {
				return err
			}
			quotation.QuotationItems = items
		}

		return nil
	})

	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error":   "Teklif kaydedilemedi",
			"details": err.Error(),
		})
	}

	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"cached":    false,
		"quotation": quotation,
	})
}

// UploadQuotationFile PDF/Excel/CSV teklif dosyasını yükler, sunucuda SHA-256 hash hesaplar ve kaydeder.
func UploadQuotationFile(c *fiber.Ctx) error {
	projectID, err := strconv.ParseUint(c.Params("projectId"), 10, 64)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid project ID"})
	}

	var project models.ProcurementProject
	if err := config.DB.First(&project, uint(projectID)).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Project not found"})
	}

	vendorName := strings.TrimSpace(c.FormValue("vendor_name"))
	if vendorName == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "vendor_name is required"})
	}

	fileHeader, err := c.FormFile("file")
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Quotation document is required (field: file)"})
	}

	f, err := fileHeader.Open()
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to read uploaded file"})
	}
	defer f.Close()

	fileBytes, err := io.ReadAll(f)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to read file bytes"})
	}

	sum := sha256.Sum256(fileBytes)
	docHash := hex.EncodeToString(sum[:])

	var existing models.VendorQuotation
	err = config.DB.Preload("QuotationItems").
		Where("document_hash_sha256 = ? AND procurement_project_id = ?", docHash, uint(projectID)).
		First(&existing).Error
	if err == nil {
		return c.Status(fiber.StatusOK).JSON(fiber.Map{
			"cached":    true,
			"quotation": existing,
		})
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Cache lookup failed"})
	}

	ext := strings.ToLower(filepath.Ext(fileHeader.Filename))
	var parsedItems []models.QuotationItem
	totalAmount := 0.0
	extractionStatus := "PendingAI"

	if ext == ".csv" {
		reader := csv.NewReader(bytes.NewReader(fileBytes))
		reader.FieldsPerRecord = -1
		rows, csvErr := reader.ReadAll()
		if csvErr == nil {
			for i, row := range rows {
				if len(row) < 4 {
					continue
				}
				desc := strings.TrimSpace(row[0])
				unit := strings.TrimSpace(row[1])
				qty, qErr := strconv.ParseFloat(strings.TrimSpace(row[2]), 64)
				unitPrice, pErr := strconv.ParseFloat(strings.TrimSpace(row[3]), 64)
				if i == 0 && (qErr != nil || pErr != nil) {
					continue
				}
				if desc == "" || qty <= 0 {
					continue
				}
				totalAmount += qty * unitPrice
				parsedItems = append(parsedItems, models.QuotationItem{
					QuoteItemID:     fmt.Sprintf("QI-%d-%d", time.Now().UnixNano(), i+1),
					RawDescription:  desc,
					UnitOfMeasure:   unit,
					Quantity:        qty,
					QuotedUnitPrice: int64(unitPrice),
					IsTaxIncluded:   false,
				})
			}
			if len(parsedItems) > 0 {
				extractionStatus = "Parsed"
			}
		}
	}

	quotation := models.VendorQuotation{
		ProcurementProjectID: uint(projectID),
		QuotationID:          fmt.Sprintf("QT-%d", time.Now().UnixNano()),
		VendorName:           vendorName,
		DocumentHashSHA256:   docHash,
		SubmissionDate:       time.Now(),
		TotalQuotedAmount:    int64(totalAmount),
		ExtractionStatus:     extractionStatus,
	}

	err = config.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(&quotation).Error; err != nil {
			return err
		}
		if len(parsedItems) > 0 {
			for i := range parsedItems {
				parsedItems[i].VendorQuotationID = quotation.ID
			}
			if err := tx.Create(&parsedItems).Error; err != nil {
				return err
			}
			quotation.QuotationItems = parsedItems
		}
		return nil
	})

	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to save uploaded quotation"})
	}

	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"cached":    false,
		"filename":  fileHeader.Filename,
		"quotation": quotation,
	})
}

// GetQuotationsByProject belirli bir projeye ait tüm teklifleri ve satır kalemlerini listeler.
func GetQuotationsByProject(c *fiber.Ctx) error {
	projectIDParam := c.Params("projectId")
	projectID, err := strconv.ParseUint(projectIDParam, 10, 64)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Geçersiz proje ID",
		})
	}

	var quotations []models.VendorQuotation
	if err := config.DB.
		Preload("QuotationItems").
		Where("procurement_project_id = ?", uint(projectID)).
		Find(&quotations).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error":   "Teklifler listelenemedi",
			"details": err.Error(),
		})
	}

	return c.Status(fiber.StatusOK).JSON(quotations)
}

// GetQuotationByID tek bir teklifin detayını, kalemlerini ve varsa eşleştirme kayıtlarını getirir.
func GetQuotationByID(c *fiber.Ctx) error {
	idParam := c.Params("id")
	id, err := strconv.ParseUint(idParam, 10, 64)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Geçersiz teklif ID",
		})
	}

	var quotation models.VendorQuotation
	if err := config.DB.
		Preload("QuotationItems.ReconciliationRecord").
		First(&quotation, uint(id)).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"error": "Teklif bulunamadı",
		})
	}

	return c.Status(fiber.StatusOK).JSON(quotation)
}
