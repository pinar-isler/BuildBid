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
	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/messages"
	"buildbid/backend/internal/middleware"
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
		case "description", "raw_description", "item", "aciklama", "aÃƒÆ’Ã†â€™Ãƒâ€ Ã¢â‚¬â„¢ÃƒÆ’Ã¢â‚¬Â ÃƒÂ¢Ã¢â€šÂ¬Ã¢â€žÂ¢ÃƒÆ’Ã†â€™ÃƒÂ¢Ã¢â€šÂ¬Ã‚Â ÃƒÆ’Ã‚Â¢ÃƒÂ¢Ã¢â‚¬Å¡Ã‚Â¬ÃƒÂ¢Ã¢â‚¬Å¾Ã‚Â¢ÃƒÆ’Ã†â€™Ãƒâ€ Ã¢â‚¬â„¢ÃƒÆ’Ã‚Â¢ÃƒÂ¢Ã¢â‚¬Å¡Ã‚Â¬Ãƒâ€¦Ã‚Â¡ÃƒÆ’Ã†â€™ÃƒÂ¢Ã¢â€šÂ¬Ã…Â¡ÃƒÆ’Ã¢â‚¬Å¡Ãƒâ€šÃ‚Â§ÃƒÆ’Ã†â€™Ãƒâ€ Ã¢â‚¬â„¢ÃƒÆ’Ã¢â‚¬Â ÃƒÂ¢Ã¢â€šÂ¬Ã¢â€žÂ¢ÃƒÆ’Ã†â€™Ãƒâ€šÃ‚Â¢ÃƒÆ’Ã‚Â¢ÃƒÂ¢Ã¢â€šÂ¬Ã…Â¡Ãƒâ€šÃ‚Â¬ÃƒÆ’Ã¢â‚¬Â¦Ãƒâ€šÃ‚Â¾ÃƒÆ’Ã†â€™Ãƒâ€ Ã¢â‚¬â„¢ÃƒÆ’Ã‚Â¢ÃƒÂ¢Ã¢â‚¬Å¡Ã‚Â¬Ãƒâ€¦Ã‚Â¡ÃƒÆ’Ã†â€™ÃƒÂ¢Ã¢â€šÂ¬Ã…Â¡ÃƒÆ’Ã¢â‚¬Å¡Ãƒâ€šÃ‚Â±klama", "malzeme", "kalem":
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
			if parsedQty, qErr := parseFlexibleFloat(row[colIdx["qty"]]); qErr == nil && parsedQty > 0 {
				qty = parsedQty
			}
		}

		unit := "adet"
		if colIdx["unit"] >= 0 && colIdx["unit"] < len(row) && strings.TrimSpace(row[colIdx["unit"]]) != "" {
			unit = strings.TrimSpace(row[colIdx["unit"]])
		}

		taxIncluded := false
		if colIdx["tax"] >= 0 && colIdx["tax"] < len(row) {
			val := strings.ToLower(strings.TrimSpace(row[colIdx["tax"]]))
			taxIncluded = val == "true" || val == "1" || val == "yes" || val == "evet" || val == "dahil"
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
		return nil, errors.New("no valid line items found in CSV quotation")
	}
	return items, nil
}

func parseQuotationPDF(data []byte) ([]parsedQuotationLine, error) {
	text := string(data)
	re := regexp.MustCompile(`(?m)^([^\r\n|;]{4,120}?)\s*[|;]\s*([A-Za-z0-9ÃƒÆ’Ã†â€™Ãƒâ€ Ã¢â‚¬â„¢ÃƒÆ’Ã¢â‚¬Â ÃƒÂ¢Ã¢â€šÂ¬Ã¢â€žÂ¢ÃƒÆ’Ã†â€™Ãƒâ€šÃ‚Â¢ÃƒÆ’Ã‚Â¢ÃƒÂ¢Ã¢â€šÂ¬Ã…Â¡Ãƒâ€šÃ‚Â¬ÃƒÆ’Ã¢â‚¬Â¦Ãƒâ€šÃ‚Â¡ÃƒÆ’Ã†â€™Ãƒâ€ Ã¢â‚¬â„¢ÃƒÆ’Ã‚Â¢ÃƒÂ¢Ã¢â‚¬Å¡Ã‚Â¬Ãƒâ€¦Ã‚Â¡ÃƒÆ’Ã†â€™ÃƒÂ¢Ã¢â€šÂ¬Ã…Â¡ÃƒÆ’Ã¢â‚¬Å¡Ãƒâ€šÃ‚Â²ÃƒÆ’Ã†â€™Ãƒâ€ Ã¢â‚¬â„¢ÃƒÆ’Ã¢â‚¬Â ÃƒÂ¢Ã¢â€šÂ¬Ã¢â€žÂ¢ÃƒÆ’Ã†â€™Ãƒâ€šÃ‚Â¢ÃƒÆ’Ã‚Â¢ÃƒÂ¢Ã¢â€šÂ¬Ã…Â¡Ãƒâ€šÃ‚Â¬ÃƒÆ’Ã¢â‚¬Â¦Ãƒâ€šÃ‚Â¡ÃƒÆ’Ã†â€™Ãƒâ€ Ã¢â‚¬â„¢ÃƒÆ’Ã‚Â¢ÃƒÂ¢Ã¢â‚¬Å¡Ã‚Â¬Ãƒâ€¦Ã‚Â¡ÃƒÆ’Ã†â€™ÃƒÂ¢Ã¢â€šÂ¬Ã…Â¡ÃƒÆ’Ã¢â‚¬Å¡Ãƒâ€šÃ‚Â³/%.-]{1,16})\s*[|;]\s*([\d.,]+)\s*[|;]\s*([\d.,]+)`)
	matches := re.FindAllStringSubmatch(text, -1)

	var items []parsedQuotationLine
	for _, m := range matches {
		desc := strings.TrimSpace(m[1])
		unit := strings.TrimSpace(m[2])
		qty, qErr := parseFlexibleFloat(m[3])
		price, pErr := parseFlexibleFloat(m[4])
		if desc == "" || qErr != nil || pErr != nil || qty <= 0 || price <= 0 {
			continue
		}
		items = append(items, parsedQuotationLine{
			Description: desc,
			Unit:        unit,
			Quantity:    qty,
			UnitPrice:   price,
		})
	}

	if len(items) == 0 {
		return nil, errors.New("could not extract tabular line items from PDF without live AI provider")
	}
	return items, nil
}

// CreateQuotation creates a vendor quotation via JSON payload.
func CreateQuotation(c *fiber.Ctx) error {
	projectIDParam := c.Params("projectId")
	projectID, err := strconv.ParseUint(projectIDParam, 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	userID, role := currentActor(c)
	var contractorUserID *uint
	if role == models.RoleContractor && userID != 0 {
		uid := userID
		contractorUserID = &uid
	}

	project, err := services.LoadProjectForUser(config.DB, userID, role, uint(projectID), services.AccessParticipantOrOwner)
	if err != nil {
		return err
	}

	var req CreateQuotationRequest
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}

	vendorName := strings.TrimSpace(req.VendorName)
	if role == models.RoleContractor {
		var actor models.User
		if err := config.DB.First(&actor, userID).Error; err == nil {
			if strings.TrimSpace(actor.CompanyName) != "" {
				vendorName = strings.TrimSpace(actor.CompanyName)
			} else if strings.TrimSpace(actor.FullName) != "" {
				vendorName = strings.TrimSpace(actor.FullName)
			}
		}
	}

	if vendorName == "" || len(req.Items) == 0 {
		return apperrors.BadRequest("vendor_name and at least one item are required")
	}

	var totalAmount int64
	for _, it := range req.Items {
		totalAmount += lineTotalMinor(it.Quantity, toMinorUnits(it.QuotedUnitPrice))
	}

	rawSummary := fmt.Sprintf("%d|%s|%d|%d", project.ID, vendorName, len(req.Items), totalAmount)
	fileHash := services.ComputeSHA256([]byte(rawSummary))
	subDate := parseSubmissionTime(req.SubmissionDate)

	var createdQuotation models.VendorQuotation
	err = config.DB.Transaction(func(tx *gorm.DB) error {
		createdQuotation = models.VendorQuotation{
			ProcurementProjectID: project.ID,
			ContractorID:         contractorUserID,
			SubmittedByUserID:    contractorUserID,
			QuotationID:          fmt.Sprintf("QUO-P%d-%s", project.ID, fileHash[:8]),
			VendorName:           vendorName,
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
		return apperrors.Internal("Failed to save vendor quotation", err)
	}

	return c.Status(fiber.StatusCreated).JSON(createdQuotation)
}

// UploadQuotationFile accepts a vendor quotation file (.pdf, .png, .jpg, .jpeg, .csv),
// runs multimodal AI extraction (with CSV/PDF fallback), and saves to DB.
func UploadQuotationFile(c *fiber.Ctx) error {
	projectIDParam := c.Params("projectId")
	projectID, err := strconv.ParseUint(projectIDParam, 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	userID, role := currentActor(c)
	var contractorUserID *uint
	if role == models.RoleContractor && userID != 0 {
		uid := userID
		contractorUserID = &uid
	}

	project, err := services.LoadProjectForUser(config.DB, userID, role, uint(projectID), services.AccessParticipantOrOwner)
	if err != nil {
		return err
	}

	vendorName := strings.TrimSpace(c.FormValue("vendor_name"))
	submissionDate := strings.TrimSpace(c.FormValue("submission_date"))

	if role == models.RoleContractor {
		var actor models.User
		if err := config.DB.First(&actor, userID).Error; err == nil {
			if strings.TrimSpace(actor.CompanyName) != "" {
				vendorName = strings.TrimSpace(actor.CompanyName)
			} else if strings.TrimSpace(actor.FullName) != "" {
				vendorName = strings.TrimSpace(actor.FullName)
			}
		}
	}

	fileHeader, err := c.FormFile("file")
	if err != nil {
		return apperrors.BadRequest(messages.ErrFileRequired)
	}

	f, err := fileHeader.Open()
	if err != nil {
		return apperrors.Internal("Failed to open uploaded file", err)
	}
	defer f.Close()

	rawBytes, err := io.ReadAll(f)
	if err != nil {
		return apperrors.Internal("Failed to read uploaded file", err)
	}

	fileHash := services.ComputeSHA256(rawBytes)

	// Return cached quotation if identical document was already uploaded to this project
	var existingQuotation models.VendorQuotation
	if err := config.DB.Preload("QuotationItems").
		Where("procurement_project_id = ? AND document_hash_sha256 = ?", project.ID, fileHash).
		First(&existingQuotation).Error; err == nil {
		return c.Status(fiber.StatusOK).JSON(fiber.Map{
			"cached":    true,
			"quotation": existingQuotation,
		})
	}

	ext := strings.ToLower(filepath.Ext(fileHeader.Filename))
	if ext == ".jpg" {
		ext = ".jpeg"
	}

	var totalAmount int64
	var qItems []models.QuotationItem
	extractionStatus := "Completed"
	subDate := parseSubmissionTime(submissionDate)

	switch ext {
	case ".csv":
		if vendorName == "" {
			return apperrors.BadRequest("vendor_name form field is required for CSV uploads")
		}
		parsedItems, parseErr := parseQuotationCSV(rawBytes)
		if parseErr != nil {
			return apperrors.BadRequest(parseErr.Error())
		}
		qItems = make([]models.QuotationItem, 0, len(parsedItems))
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

	case ".pdf", ".png", ".jpeg":
		if services.HasAIProviderConfigured() {
			extracted, aiErr := services.ExtractQuotationDocument(c.UserContext(), rawBytes, ext)
			if aiErr != nil {
				if ext == ".pdf" {
					parsedItems, fbErr := parseQuotationPDF(rawBytes)
					if fbErr != nil {
						return apperrors.BadRequest(aiErr.Error())
					}
					for _, p := range parsedItems {
						unitPriceMinor := toMinorUnits(p.UnitPrice)
						totalAmount += lineTotalMinor(p.Quantity, unitPriceMinor)
						qItems = append(qItems, models.QuotationItem{
							RawDescription:  p.Description,
							Quantity:        p.Quantity,
							UnitOfMeasure:   p.Unit,
							QuotedUnitPrice: unitPriceMinor,
							IsTaxIncluded:   p.IsTaxIncluded,
						})
					}
				} else {
					return apperrors.BadRequest(aiErr.Error())
				}
			} else {
				if vendorName == "" {
					vendorName = extracted.VendorName
				}
				if submissionDate == "" && !extracted.QuotationDate.IsZero() {
					subDate = extracted.QuotationDate
				}
				extractionStatus = extracted.Status
				totalAmount = extracted.TotalMinor
				qItems = make([]models.QuotationItem, 0, len(extracted.Items))
				for _, it := range extracted.Items {
					qItems = append(qItems, models.QuotationItem{
						RawDescription:  it.RawDescription,
						Quantity:        it.Quantity,
						UnitOfMeasure:   it.UnitOfMeasure,
						QuotedUnitPrice: it.QuotedUnitPriceMinor,
						IsTaxIncluded:   it.IsTaxIncluded,
					})
				}
			}
		} else if ext == ".pdf" {
			parsedItems, parseErr := parseQuotationPDF(rawBytes)
			if parseErr != nil {
				return apperrors.BadRequest(parseErr.Error())
			}
			for _, p := range parsedItems {
				unitPriceMinor := toMinorUnits(p.UnitPrice)
				totalAmount += lineTotalMinor(p.Quantity, unitPriceMinor)
				qItems = append(qItems, models.QuotationItem{
					RawDescription:  p.Description,
					Quantity:        p.Quantity,
					UnitOfMeasure:   p.Unit,
					QuotedUnitPrice: unitPriceMinor,
					IsTaxIncluded:   p.IsTaxIncluded,
				})
			}
		} else {
			return apperrors.BadRequest("AI provider API key is required to extract PNG/JPEG quotation scans")
		}

	default:
		return apperrors.BadRequest("Unsupported file format. Please upload a .pdf, .png, .jpg, or .csv vendor quotation")
	}

	if vendorName == "" {
		vendorName = "Unknown Vendor"
	}

	var createdQuotation models.VendorQuotation
	err = config.DB.Transaction(func(tx *gorm.DB) error {
		createdQuotation = models.VendorQuotation{
			ProcurementProjectID: project.ID,
			ContractorID:         contractorUserID,
			SubmittedByUserID:    contractorUserID,
			QuotationID:          fmt.Sprintf("QUO-P%d-%s", project.ID, fileHash[:8]),
			VendorName:           vendorName,
			DocumentHashSHA256:   fileHash,
			SubmissionDate:       subDate,
			TotalQuotedAmount:    totalAmount,
			ExtractionStatus:     extractionStatus,
		}

		if err := tx.Create(&createdQuotation).Error; err != nil {
			return err
		}

		for idx := range qItems {
			qItems[idx].VendorQuotationID = createdQuotation.ID
			qItems[idx].QuoteItemID = fmt.Sprintf("QI-%d-%d", createdQuotation.ID, idx+1)
		}

		if len(qItems) > 0 {
			if err := tx.Create(&qItems).Error; err != nil {
				return err
			}
		}

		createdQuotation.QuotationItems = qItems
		return nil
	})

	if err != nil {
		return apperrors.Internal("Failed to save uploaded vendor quotation", err)
	}

	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"cached":    false,
		"quotation": createdQuotation,
	})
}

// GetQuotationsByProject lists vendor quotations for a given project scoped to the caller.
func GetQuotationsByProject(c *fiber.Ctx) error {
	projectIDParam := c.Params("projectId")
	projectID, err := strconv.ParseUint(projectIDParam, 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	userID, role := currentActor(c)
	project, err := services.LoadProjectForUser(config.DB, userID, role, uint(projectID), services.AccessParticipantOrOwner)
	if err != nil {
		return err
	}

	query := config.DB.Preload("QuotationItems.ReconciliationRecord").
		Where("procurement_project_id = ?", project.ID).
		Order("id ASC")

	if role == models.RoleContractor {
		actor, _ := c.Locals(middleware.ContextUserKey).(*models.User)
		if actor != nil && strings.TrimSpace(actor.CompanyName) != "" {
			query = query.Where(
				"submitted_by_user_id = ? OR (submitted_by_user_id IS NULL AND LOWER(vendor_name) = LOWER(?))",
				userID,
				strings.TrimSpace(actor.CompanyName),
			)
		} else {
			query = query.Where("submitted_by_user_id = ?", userID)
		}
	}

	var quotations []models.VendorQuotation
	if err := query.Find(&quotations).Error; err != nil {
		return apperrors.Internal("Failed to fetch quotations", err)
	}

	return c.JSON(quotations)
}

// GetQuotationByID returns a single quotation with its items and reconciliation records.
func GetQuotationByID(c *fiber.Ctx) error {
	idParam := c.Params("id")
	id, err := strconv.ParseUint(idParam, 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	var quotation models.VendorQuotation
	if err := config.DB.Preload("QuotationItems.ReconciliationRecord").
		First(&quotation, uint(id)).Error; err != nil {
		return apperrors.NotFound(messages.ErrQuotationNotFound)
	}

	userID, role := currentActor(c)
	if _, err := services.LoadProjectForUser(config.DB, userID, role, quotation.ProcurementProjectID, services.AccessParticipantOrOwner); err != nil {
		return err
	}

	if role == models.RoleContractor {
		isOwnerByUser := quotation.SubmittedByUserID != nil && *quotation.SubmittedByUserID == userID
		actor, _ := c.Locals(middleware.ContextUserKey).(*models.User)
		isLegacyMatchByCompany := quotation.SubmittedByUserID == nil &&
			actor != nil &&
			strings.TrimSpace(actor.CompanyName) != "" &&
			strings.EqualFold(strings.TrimSpace(quotation.VendorName), strings.TrimSpace(actor.CompanyName))
		if !isOwnerByUser && !isLegacyMatchByCompany {
			return apperrors.New(fiber.StatusForbidden, apperrors.CodeAuthForbidden, messages.ErrForbidden)
		}
	}

	return c.JSON(quotation)
}
