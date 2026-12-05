package handlers

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"buildbid/backend/internal/config"
	"buildbid/backend/internal/models"
	"buildbid/backend/internal/services"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

type QuotationItemInput struct {
	RawDescription  string  `json:"raw_description"`
	UnitOfMeasure   string  `json:"unit_of_measure"`
	RawUnit         string  `json:"raw_unit"`
	Quantity        float64 `json:"quantity"`
	QuotedUnitPrice float64 `json:"quoted_unit_price"`
	IsTaxIncluded   bool    `json:"is_tax_included"`
}

type CreateQuotationRequest struct {
	VendorName     string               `json:"vendor_name"`
	SubmissionDate string               `json:"submission_date"`
	Items          []QuotationItemInput `json:"items"`
}

type parsedQuotationLine struct {
	Description   string
	Unit          string
	Quantity      float64
	UnitPrice     float64
	IsTaxIncluded bool
}

func toMinorUnits(major float64) int64 {
	return int64(math.Round(major * 100.0))
}

func lineTotalMinor(qty float64, unitPriceMinor int64) int64 {
	return int64(math.Round(qty * float64(unitPriceMinor)))
}

func parseSubmissionTime(raw string) time.Time {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Now().UTC()
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC()
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t.UTC()
	}
	return time.Now().UTC()
}

func parseFlexibleFloat(raw string) (float64, error) {
	s := regexp.MustCompile(`[^\d.,-]`).ReplaceAllString(strings.TrimSpace(raw), "")
	if s == "" {
		return 0, errors.New("empty numeric value")
	}
	if strings.Contains(s, ",") && strings.Contains(s, ".") {
		if strings.LastIndex(s, ",") > strings.LastIndex(s, ".") {
			s = strings.ReplaceAll(strings.ReplaceAll(s, ".", ""), ",", ".")
		} else {
			s = strings.ReplaceAll(s, ",", "")
		}
	} else if strings.Contains(s, ",") {
		s = strings.ReplaceAll(s, ",", ".")
	}
	return strconv.ParseFloat(s, 64)
}

func parseQuotationCSV(data []byte) ([]parsedQuotationLine, error) {
	text := string(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}))
	comma := ','
	if first := strings.SplitN(text, "\n", 2)[0]; strings.Count(first, ";") > strings.Count(first, ",") {
		comma = ';'
	}

	reader := csv.NewReader(strings.NewReader(text))
	reader.Comma = comma
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true

	rows, err := reader.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(rows) < 2 {
		return nil, errors.New("CSV quotation must include a header row and at least one item row")
	}

	colIdx := map[string]int{"desc": -1, "unit": -1, "qty": -1, "price": -1, "tax": -1}
	for i, h := range rows[0] {
		switch strings.ToLower(strings.TrimSpace(h)) {
		case "description", "raw_description", "item", "aciklama", "açıklama", "malzeme", "kalem":
			colIdx["desc"] = i
		case "unit", "raw_unit", "unit_of_measure", "birim":
			colIdx["unit"] = i
		case "quantity", "qty", "miktar":
			colIdx["qty"] = i
		case "unit_price", "quoted_unit_price", "price", "birim_fiyat", "birim fiyat", "fiyat":
			colIdx["price"] = i
		case "is_tax_included", "tax_included", "kdv", "kdv_dahil":
			colIdx["tax"] = i
		}
	}

	if colIdx["desc"] == -1 || colIdx["price"] == -1 {
		if len(rows[0]) >= 4 {
			colIdx["desc"], colIdx["unit"], colIdx["qty"], colIdx["price"] = 0, 1, 2, 3
		} else {
			return nil, errors.New("CSV header must contain description and unit_price columns")
		}
	}

	var items []parsedQuotationLine
	for _, row := range rows[1:] {
		if colIdx["desc"] >= len(row) || colIdx["price"] >= len(row) {
			continue
		}
		desc := strings.TrimSpace(row[colIdx["desc"]])
		price, err := parseFlexibleFloat(row[colIdx["price"]])
		if desc == "" || err != nil || price <= 0 {
			continue
		}

		qty := 1.0
		if colIdx["qty"] >= 0 && colIdx["qty"] < len(row) {
			if q, err := parseFlexibleFloat(row[colIdx["qty"]]); err == nil && q > 0 {
				qty = q
			}
		}

		unit := "adet"
		if colIdx["unit"] >= 0 && colIdx["unit"] < len(row) {
			if u := strings.TrimSpace(row[colIdx["unit"]]); u != "" {
				unit = u
			}
		}

		taxIncluded := false
		if colIdx["tax"] >= 0 && colIdx["tax"] < len(row) {
			t := strings.ToLower(strings.TrimSpace(row[colIdx["tax"]]))
			taxIncluded = t == "true" || t == "1" || t == "yes" || t == "evet" || t == "dahil"
		}

		items = append(items, parsedQuotationLine{
			Description:   desc,
			Unit:          unit,
			Quantity:      qty,
			UnitPrice:     price,
			IsTaxIncluded: taxIncluded,
		})
	}

	if len(items) == 0 {
		return nil, errors.New("no valid line items with positive unit prices found in CSV")
	}
	return items, nil
}

func parseQuotationPDF(data []byte) ([]parsedQuotationLine, error) {
	if len(data) == 0 {
		return nil, io.ErrUnexpectedEOF
	}
	textRe := regexp.MustCompile(`\(([^()\\]{3,})\)`)
	lineRe := regexp.MustCompile(`^(.+?)\s+(m3|m2|m|ton|kg|adet|set|lt)\s+([\d.,]+)\s+([\d.,]+)$`)

	var items []parsedQuotationLine
	for _, m := range textRe.FindAllSubmatch(data, -1) {
		line := strings.TrimSpace(string(m[1]))
		parts := lineRe.FindStringSubmatch(line)
		if len(parts) != 5 {
			continue
		}
		qty, err1 := parseFlexibleFloat(parts[3])
		price, err2 := parseFlexibleFloat(parts[4])
		if err1 == nil && err2 == nil && qty > 0 && price > 0 {
			items = append(items, parsedQuotationLine{
				Description: strings.TrimSpace(parts[1]),
				Unit:        strings.TrimSpace(parts[2]),
				Quantity:    qty,
				UnitPrice:   price,
			})
		}
	}

	if len(items) == 0 {
		return nil, errors.New("no tabular line items extracted by fallback PDF parser")
	}
	return items, nil
}

// CreateQuotation saves a vendor quotation and its line items inside a transaction.
func CreateQuotation(c *fiber.Ctx) error {
	projectIDParam := c.Params("projectId")
	projectID, err := strconv.ParseUint(projectIDParam, 10, 64)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid project ID"})
	}

	var project models.ProcurementProject
	if err := config.DB.First(&project, uint(projectID)).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Project not found"})
	}

	var req CreateQuotationRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid JSON request body"})
	}

	if req.VendorName == "" || len(req.Items) == 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "vendor_name and at least one quotation item are required",
		})
	}

	var totalAmount int64
	for _, it := range req.Items {
		totalAmount += lineTotalMinor(it.Quantity, toMinorUnits(it.QuotedUnitPrice))
	}

	hashInput := fmt.Sprintf("%d-%s-%d-%d", projectID, req.VendorName, len(req.Items), totalAmount)
	fileHash := services.ComputeSHA256([]byte(hashInput))
	subDate := parseSubmissionTime(req.SubmissionDate)

	var createdQuotation models.VendorQuotation
	err = config.DB.Transaction(func(tx *gorm.DB) error {
		createdQuotation = models.VendorQuotation{
			ProcurementProjectID: uint(projectID),
			QuotationID:          fmt.Sprintf("QUO-P%d-%s", projectID, fileHash[:8]),
			VendorName:           req.VendorName,
			DocumentHashSHA256:   fileHash,
			SubmissionDate:       subDate,
			TotalQuotedAmount:    totalAmount,
			ExtractionStatus:     "Completed",
		}

		if err := tx.Create(&createdQuotation).Error; err != nil {
			return err
		}

		qItems := make([]models.QuotationItem, 0, len(req.Items))
		for idx, it := range req.Items {
			uom := strings.TrimSpace(it.UnitOfMeasure)
			if uom == "" {
				uom = strings.TrimSpace(it.RawUnit)
			}
			if uom == "" {
				uom = "adet"
			}
			qItems = append(qItems, models.QuotationItem{
				VendorQuotationID: createdQuotation.ID,
				QuoteItemID:       fmt.Sprintf("QI-%d-%d", createdQuotation.ID, idx+1),
				RawDescription:    it.RawDescription,
				Quantity:          it.Quantity,
				UnitOfMeasure:     uom,
				QuotedUnitPrice:   toMinorUnits(it.QuotedUnitPrice),
				IsTaxIncluded:     it.IsTaxIncluded,
			})
		}

		if err := tx.Create(&qItems).Error; err != nil {
			return err
		}

		createdQuotation.QuotationItems = qItems
		return nil
	})

	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to save vendor quotation"})
	}

	return c.Status(fiber.StatusCreated).JSON(createdQuotation)
}

// UploadQuotationFile accepts a vendor quotation file, parses line items, and saves to DB.
func UploadQuotationFile(c *fiber.Ctx) error {
	projectIDParam := c.Params("projectId")
	projectID, err := strconv.ParseUint(projectIDParam, 10, 64)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid project ID"})
	}

	var project models.ProcurementProject
	if err := config.DB.First(&project, uint(projectID)).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Project not found"})
	}

	vendorName := strings.TrimSpace(c.FormValue("vendor_name"))
	submissionDate := strings.TrimSpace(c.FormValue("submission_date"))

	if vendorName == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "vendor_name form field is required"})
	}

	fileHeader, err := c.FormFile("file")
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Quotation file is required (field: file)"})
	}

	f, err := fileHeader.Open()
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to open uploaded file"})
	}
	defer f.Close()

	rawBytes, err := io.ReadAll(f)
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to read uploaded file"})
	}

	fileHash := services.ComputeSHA256(rawBytes)
	ext := strings.ToLower(filepath.Ext(fileHeader.Filename))

	var parsedItems []parsedQuotationLine
	switch ext {
	case ".csv":
		parsedItems, err = parseQuotationCSV(rawBytes)
	case ".pdf":
		parsedItems, err = parseQuotationPDF(rawBytes)
	default:
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Unsupported file format. Please upload a .csv or .pdf vendor quotation",
		})
	}

	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": err.Error()})
	}

	var totalAmount int64
	qItems := make([]models.QuotationItem, 0, len(parsedItems))
	for _, p := range parsedItems {
		unitPriceMinor := toMinorUnits(p.UnitPrice)
		totalAmount += lineTotalMinor(p.Quantity, unitPriceMinor)
		uom := strings.TrimSpace(p.Unit)
		if uom == "" {
			uom = "adet"
		}
		qItems = append(qItems, models.QuotationItem{
			RawDescription:  p.Description,
			Quantity:        p.Quantity,
			UnitOfMeasure:   uom,
			QuotedUnitPrice: unitPriceMinor,
			IsTaxIncluded:   p.IsTaxIncluded,
		})
	}

	subDate := parseSubmissionTime(submissionDate)

	var createdQuotation models.VendorQuotation
	err = config.DB.Transaction(func(tx *gorm.DB) error {
		createdQuotation = models.VendorQuotation{
			ProcurementProjectID: uint(projectID),
			QuotationID:          fmt.Sprintf("QUO-P%d-%s", projectID, fileHash[:8]),
			VendorName:           vendorName,
			DocumentHashSHA256:   fileHash,
			SubmissionDate:       subDate,
			TotalQuotedAmount:    totalAmount,
			ExtractionStatus:     "Completed",
		}

		if err := tx.Create(&createdQuotation).Error; err != nil {
			return err
		}

		for idx := range qItems {
			qItems[idx].VendorQuotationID = createdQuotation.ID
			qItems[idx].QuoteItemID = fmt.Sprintf("QI-%d-%d", createdQuotation.ID, idx+1)
		}

		if err := tx.Create(&qItems).Error; err != nil {
			return err
		}

		createdQuotation.QuotationItems = qItems
		return nil
	})

	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to save uploaded vendor quotation"})
	}

	return c.Status(fiber.StatusCreated).JSON(createdQuotation)
}

// GetQuotationsByProject lists all vendor quotations for a project.
func GetQuotationsByProject(c *fiber.Ctx) error {
	projectIDParam := c.Params("projectId")
	projectID, err := strconv.ParseUint(projectIDParam, 10, 64)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid project ID"})
	}

	var quotations []models.VendorQuotation
	if err := config.DB.
		Preload("QuotationItems.ReconciliationRecord").
		Where("procurement_project_id = ?", uint(projectID)).
		Find(&quotations).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to load quotations"})
	}

	return c.Status(fiber.StatusOK).JSON(quotations)
}

// GetQuotationByID returns a single quotation with its items and reconciliation records.
func GetQuotationByID(c *fiber.Ctx) error {
	idParam := c.Params("id")
	id, err := strconv.ParseUint(idParam, 10, 64)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid quotation ID"})
	}

	var quotation models.VendorQuotation
	if err := config.DB.
		Preload("QuotationItems.ReconciliationRecord").
		First(&quotation, uint(id)).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Quotation not found"})
	}

	return c.Status(fiber.StatusOK).JSON(quotation)
}