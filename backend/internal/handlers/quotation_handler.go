package handlers

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"

	"buildbid/backend/internal/config"
	"buildbid/backend/internal/models"
	"buildbid/backend/internal/services"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

type QuotationItemInput struct {
	RawDescription  string  `json:"raw_description"`
	RawUnit         string  `json:"raw_unit"`
	Quantity        float64 `json:"quantity"`
	QuotedUnitPrice float64 `json:"quoted_unit_price"`
	IsTaxIncluded   bool    `json:"is_tax_included"`
}

type CreateQuotationRequest struct {
	VendorName      string               `json:"vendor_name"`
	VendorTaxID     string               `json:"vendor_tax_id"`
	SubmissionDate  string               `json:"submission_date"`
	SourceFileName  string               `json:"source_file_name"`
	FileStoragePath string               `json:"file_storage_path"`
	Items           []QuotationItemInput `json:"items"`
}

// CreateQuotation saves a vendor quotation and its line items inside a transaction.
func CreateQuotation(c *fiber.Ctx) error {
	projectIDParam := c.Params("projectId")
	projectID, err := strconv.ParseUint(projectIDParam, 10, 64)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid project ID",
		})
	}

	var project models.ProcurementProject
	if err := config.DB.First(&project, uint(projectID)).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"error": "Project not found",
		})
	}

	var req CreateQuotationRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid JSON request body",
		})
	}

	if req.VendorName == "" || len(req.Items) == 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "vendor_name and at least one quotation item are required",
		})
	}

	var totalAmount int64 = 0
	for _, it := range req.Items {
		unitPriceMinor := services.ToMinorUnits(it.QuotedUnitPrice)
		totalAmount += services.LineTotalMinor(it.Quantity, unitPriceMinor)
	}

<<<<<<< HEAD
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
=======
	hashInput := fmt.Sprintf("%d-%s-%d-%d", projectID, req.VendorName, len(req.Items), totalAmount)
	sum := sha256.Sum256([]byte(hashInput))
	fileHash := hex.EncodeToString(sum[:])
>>>>>>> 87e872b873f60012f6b5fa7cc7111ccb4b65c1fb

	var createdQuotation models.VendorQuotation
	err = config.DB.Transaction(func(tx *gorm.DB) error {
		createdQuotation = models.VendorQuotation{
			ProcurementProjectID: uint(projectID),
			QuotationID:          fmt.Sprintf("QUO-P%d-%s", projectID, fileHash[:8]),
			VendorName:           req.VendorName,
			VendorTaxID:          req.VendorTaxID,
			SubmissionDate:       req.SubmissionDate,
			SourceFileName:       req.SourceFileName,
			FileStoragePath:      req.FileStoragePath,
			FileHashSHA256:       fileHash,
			TotalQuotedAmount:    totalAmount,
			ParsingStatus:        "Completed",
		}

		if err := tx.Create(&createdQuotation).Error; err != nil {
			return err
		}

<<<<<<< HEAD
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
=======
		qItems := make([]models.QuotationItem, 0, len(req.Items))
		for idx, it := range req.Items {
			qItems = append(qItems, models.QuotationItem{
				VendorQuotationID: createdQuotation.ID,
				QItemID:           fmt.Sprintf("QI-%d-%d", createdQuotation.ID, idx+1),
				RawDescription:    it.RawDescription,
				RawUnit:           it.RawUnit,
				Quantity:          it.Quantity,
				QuotedUnitPrice:   services.ToMinorUnits(it.QuotedUnitPrice),
				IsTaxIncluded:     it.IsTaxIncluded,
			})
>>>>>>> 87e872b873f60012f6b5fa7cc7111ccb4b65c1fb
		}

		if err := tx.Create(&qItems).Error; err != nil {
			return err
		}

		createdQuotation.QuotationItems = qItems
		return nil
	})

	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to save vendor quotation",
		})
	}

	return c.Status(fiber.StatusCreated).JSON(createdQuotation)
}

// UploadQuotationFile accepts a vendor quotation CSV or PDF file, parses line items, and saves to DB.
func UploadQuotationFile(c *fiber.Ctx) error {
	projectIDParam := c.Params("projectId")
	projectID, err := strconv.ParseUint(projectIDParam, 10, 64)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid project ID",
		})
	}

	var project models.ProcurementProject
	if err := config.DB.First(&project, uint(projectID)).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"error": "Project not found",
		})
	}

	vendorName := strings.TrimSpace(c.FormValue("vendor_name"))
	vendorTaxID := strings.TrimSpace(c.FormValue("vendor_tax_id"))
	submissionDate := strings.TrimSpace(c.FormValue("submission_date"))

	if vendorName == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "vendor_name form field is required",
		})
	}

	fileHeader, err := c.FormFile("file")
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Quotation file is required (field: file)",
		})
	}

	f, err := fileHeader.Open()
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to open uploaded file",
		})
	}
	defer f.Close()

	rawBytes, err := io.ReadAll(f)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to read uploaded file",
		})
	}

	sum := sha256.Sum256(rawBytes)
	fileHash := hex.EncodeToString(sum[:])

	ext := strings.ToLower(filepath.Ext(fileHeader.Filename))
	var parsedItems []services.ParsedQuotationLine

<<<<<<< HEAD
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
=======
	switch ext {
	case ".csv":
		parsedItems, err = services.ParseQuotationCSV(rawBytes)
	case ".pdf":
		parsedItems, err = services.ParseQuotationPDF(rawBytes)
	default:
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Unsupported file format. Please upload a .csv or .pdf vendor quotation",
		})
	}

	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": err.Error(),
		})
>>>>>>> 87e872b873f60012f6b5fa7cc7111ccb4b65c1fb
	}

	var totalAmount int64 = 0
	qItems := make([]models.QuotationItem, 0, len(parsedItems))
	for _, p := range parsedItems {
		unitPriceMinor := services.ToMinorUnits(p.UnitPrice)
		totalAmount += services.LineTotalMinor(p.Quantity, unitPriceMinor)
		qItems = append(qItems, models.QuotationItem{
			RawDescription:  p.Description,
			RawUnit:         p.Unit,
			Quantity:        p.Quantity,
			QuotedUnitPrice: unitPriceMinor,
			IsTaxIncluded:   p.IsTaxIncluded,
		})
	}

	var createdQuotation models.VendorQuotation
	err = config.DB.Transaction(func(tx *gorm.DB) error {
		createdQuotation = models.VendorQuotation{
			ProcurementProjectID: uint(projectID),
			QuotationID:          fmt.Sprintf("QUO-P%d-%s", projectID, fileHash[:8]),
			VendorName:           vendorName,
			VendorTaxID:          vendorTaxID,
			SubmissionDate:       submissionDate,
			SourceFileName:       fileHeader.Filename,
			FileStoragePath:      fmt.Sprintf("uploads/projects/%d/quotations/%s_%s", projectID, fileHash[:8], fileHeader.Filename),
			FileHashSHA256:       fileHash,
			TotalQuotedAmount:    totalAmount,
			ParsingStatus:        "Completed",
		}

		if err := tx.Create(&createdQuotation).Error; err != nil {
			return err
		}

		for idx := range qItems {
			qItems[idx].VendorQuotationID = createdQuotation.ID
			qItems[idx].QItemID = fmt.Sprintf("QI-%d-%d", createdQuotation.ID, idx+1)
		}

		if err := tx.Create(&qItems).Error; err != nil {
			return err
		}

		createdQuotation.QuotationItems = qItems
		return nil
	})

	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to save uploaded vendor quotation",
		})
	}

	return c.Status(fiber.StatusCreated).JSON(createdQuotation)
}

// GetQuotationsByProject lists all vendor quotations for a project.
func GetQuotationsByProject(c *fiber.Ctx) error {
	projectIDParam := c.Params("projectId")
	projectID, err := strconv.ParseUint(projectIDParam, 10, 64)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid project ID",
		})
	}

	var quotations []models.VendorQuotation
	if err := config.DB.
		Preload("QuotationItems.ReconciliationRecord").
		Where("procurement_project_id = ?", uint(projectID)).
		Find(&quotations).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to load quotations",
		})
	}

	return c.Status(fiber.StatusOK).JSON(quotations)
}

// GetQuotationByID returns a single quotation with its items and reconciliation records.
func GetQuotationByID(c *fiber.Ctx) error {
	idParam := c.Params("id")
	id, err := strconv.ParseUint(idParam, 10, 64)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Invalid quotation ID",
		})
	}

	var quotation models.VendorQuotation
	if err := config.DB.
		Preload("QuotationItems.ReconciliationRecord").
		First(&quotation, uint(id)).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"error": "Quotation not found",
		})
	}

	return c.Status(fiber.StatusOK).JSON(quotation)
}
