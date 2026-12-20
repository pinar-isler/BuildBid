package handlers

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"buildbid/backend/internal/config"
	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/messages"
	"buildbid/backend/internal/models"
	"buildbid/backend/internal/services"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm/clause"
)

// CreateBOQItemRequest defines the input payload for adding a single Master BOQ item.
type CreateBOQItemRequest struct {
	ItemCode           string  `json:"item_code"`
	Description        string  `json:"description"`
	UnitOfMeasure      string  `json:"unit_of_measure"`
	EstimatedQuantity  float64 `json:"estimated_quantity"`
	EstimatedUnitPrice float64 `json:"estimated_unit_price"`
}

// CreateBOQItem adds a MasterBOQItem to a tender project.
func CreateBOQItem(c *fiber.Ctx) error {
	projectID, err := strconv.ParseUint(c.Params("projectId"), 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	userID, role := currentActor(c)
	project, err := services.LoadProjectForUser(config.DB, userID, role, uint(projectID), services.AccessOwnerOrAdmin)
	if err != nil {
		return err
	}

	var req CreateBOQItemRequest
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}

	req.ItemCode = strings.TrimSpace(req.ItemCode)
	req.Description = strings.TrimSpace(req.Description)
	req.UnitOfMeasure = strings.TrimSpace(req.UnitOfMeasure)

	if req.ItemCode == "" || req.Description == "" || req.UnitOfMeasure == "" || req.EstimatedQuantity <= 0 {
		return apperrors.BadRequest(messages.ErrValidationFailed)
	}

	item := models.MasterBOQItem{
		ProcurementProjectID: project.ID,
		ItemCode:             req.ItemCode,
		Description:          req.Description,
		UnitOfMeasure:        req.UnitOfMeasure,
		EstimatedQuantity:    req.EstimatedQuantity,
		EstimatedUnitPrice:   req.EstimatedUnitPrice,
	}

	if err := config.DB.Create(&item).Error; err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "duplicate") ||
			strings.Contains(strings.ToLower(err.Error()), "unique") {
			return apperrors.Conflict("A BOQ item with this item code already exists in this tender.")
		}
		return apperrors.Internal(messages.ErrBOQUploadFailed, err)
	}
	services.InvalidateMatrixCache(project.ID)

	return apperrors.WriteSuccess(c, fiber.StatusCreated, item, messages.MsgBOQUploaded)
}

// UploadBOQCSV bulk-imports MasterBOQItem rows from a CSV file.
func UploadBOQCSV(c *fiber.Ctx) error {
	projectID, err := strconv.ParseUint(c.Params("projectId"), 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	userID, role := currentActor(c)
	project, err := services.LoadProjectForUser(config.DB, userID, role, uint(projectID), services.AccessOwnerOrAdmin)
	if err != nil {
		return err
	}

	fileHeader, err := c.FormFile("file")
	if err != nil {
		return apperrors.BadRequest(messages.ErrFileRequired)
	}

	file, err := fileHeader.Open()
	if err != nil {
		return apperrors.Internal(messages.ErrBOQUploadFailed, err)
	}
	defer file.Close()

	rawBytes, err := io.ReadAll(io.LimitReader(file, services.MaxUploadBytes+1))
	if err != nil {
		return apperrors.Internal(messages.ErrBOQUploadFailed, err)
	}

	validated, appErr := services.ValidateUpload(fileHeader.Filename, rawBytes, services.PurposeBOQ)
	if appErr != nil {
		return appErr
	}

	text := string(bytes.TrimPrefix(validated.Bytes, []byte{0xEF, 0xBB, 0xBF}))
	comma := ','
	if first := strings.SplitN(text, "\n", 2)[0]; strings.Count(first, ";") > strings.Count(first, ",") {
		comma = ';'
	}

	var rows [][]string
	if comma == ',' && len(validated.ParsedCSVRows) > 0 {
		rows = validated.ParsedCSVRows
	} else {
		reader := csv.NewReader(strings.NewReader(text))
		reader.Comma = comma
		reader.FieldsPerRecord = -1
		rows, err = reader.ReadAll()
		if err != nil || len(rows) == 0 {
			return apperrors.New(422, apperrors.CodeFileCorrupt, messages.ErrFileCorrupt)
		}
	}

	items := make([]models.MasterBOQItem, 0, len(rows))
	var details []apperrors.FieldDetail
	for i, row := range rows {
		rowNum := i + 1
		if len(row) < 4 {
			details = append(details, apperrors.FieldDetail{
				Field:   fmt.Sprintf("row_%d", rowNum),
				Message: fmt.Sprintf("Row %d must have at least 4 columns (item_code, description, unit, estimated_quantity).", rowNum),
			})
			continue
		}
		code := strings.TrimSpace(row[0])
		desc := strings.TrimSpace(row[1])
		unit := strings.TrimSpace(row[2])
		qty, qErr := strconv.ParseFloat(strings.TrimSpace(row[3]), 64)

		if i == 0 && qErr != nil {
			continue
		}

		price := 0.0
		var pErr error
		if len(row) >= 5 && strings.TrimSpace(row[4]) != "" {
			price, pErr = strconv.ParseFloat(strings.TrimSpace(row[4]), 64)
		}

		if code == "" || desc == "" || unit == "" || qErr != nil || math.IsNaN(qty) || math.IsInf(qty, 0) || qty <= 0 ||
			pErr != nil || math.IsNaN(price) || math.IsInf(price, 0) || price < 0 {
			details = append(details, apperrors.FieldDetail{
				Field:   fmt.Sprintf("row_%d", rowNum),
				Message: fmt.Sprintf("Row %d has invalid or missing BOQ fields.", rowNum),
			})
			continue
		}

		items = append(items, models.MasterBOQItem{
			ProcurementProjectID: project.ID,
			ItemCode:             services.NeutralizeSpreadsheetCell(code),
			Description:          services.NeutralizeSpreadsheetCell(desc),
			UnitOfMeasure:        services.NeutralizeSpreadsheetCell(unit),
			EstimatedQuantity:    qty,
			EstimatedUnitPrice:   price,
		})
	}

	if len(details) > 0 {
		return apperrors.BadRequest("Invalid BOQ CSV rows.", details...)
	}

	if len(items) == 0 {
		return apperrors.BadRequest(messages.ErrValidationFailed)
	}

	// Deduplicate by item_code within the same CSV so Postgres ON CONFLICT never updates a row twice.
	deduped := make([]models.MasterBOQItem, 0, len(items))
	idxByCode := make(map[string]int, len(items))
	for _, it := range items {
		if idx, exists := idxByCode[it.ItemCode]; exists {
			deduped[idx] = it
		} else {
			idxByCode[it.ItemCode] = len(deduped)
			deduped = append(deduped, it)
		}
	}
	items = deduped

	if err := config.DB.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "procurement_project_id"}, {Name: "item_code"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"description", "unit_of_measure", "estimated_quantity", "estimated_unit_price", "deleted_at", "updated_at",
		}),
	}).Create(&items).Error; err != nil {
		return apperrors.Internal(messages.ErrBOQUploadFailed, err)
	}
	services.InvalidateMatrixCache(project.ID)

	return apperrors.WriteSuccess(c, fiber.StatusCreated, fiber.Map{
		"uploaded": len(items),
		"items":    items,
		"filename": validated.SanitizedName,
		"sha256":   validated.SHA256,
	}, messages.MsgBOQUploaded)
}

// GetBOQItemsByProject lists all Master BOQ items for a tender project.
func GetBOQItemsByProject(c *fiber.Ctx) error {
	projectID, err := strconv.ParseUint(c.Params("projectId"), 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	userID, role := currentActor(c)
	project, err := services.LoadProjectForUser(config.DB, userID, role, uint(projectID), services.AccessOwnerOrAdmin)
	if err != nil {
		return err
	}

	var items []models.MasterBOQItem
	if err := config.DB.Where("procurement_project_id = ?", project.ID).Find(&items).Error; err != nil {
		return apperrors.Internal(messages.ErrBOQUploadFailed, err)
	}

	return apperrors.WriteList(
		c,
		fiber.StatusOK,
		items,
		fiber.Map{"total": len(items)},
		messages.MsgBOQRetrieved,
	)
}
