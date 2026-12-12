package handlers

import (
	"encoding/csv"
	"strconv"
	"strings"

	"buildbid/backend/internal/config"
	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/messages"
	"buildbid/backend/internal/models"
	"buildbid/backend/internal/services"

	"github.com/gofiber/fiber/v2"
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
		return apperrors.Internal(messages.ErrBOQUploadFailed, err)
	}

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

	reader := csv.NewReader(file)
	reader.FieldsPerRecord = -1
	rows, err := reader.ReadAll()
	if err != nil || len(rows) == 0 {
		return apperrors.New(422, apperrors.CodeFileCorrupt, messages.ErrFileCorrupt)
	}

	items := make([]models.MasterBOQItem, 0, len(rows))
	for i, row := range rows {
		if len(row) < 4 {
			continue
		}
		code := strings.TrimSpace(row[0])
		desc := strings.TrimSpace(row[1])
		unit := strings.TrimSpace(row[2])
		qty, qErr := strconv.ParseFloat(strings.TrimSpace(row[3]), 64)
		price := 0.0
		if len(row) >= 5 {
			price, _ = strconv.ParseFloat(strings.TrimSpace(row[4]), 64)
		}

		if i == 0 && qErr != nil {
			continue
		}
		if code == "" || desc == "" || unit == "" || qty <= 0 {
			continue
		}

		items = append(items, models.MasterBOQItem{
			ProcurementProjectID: project.ID,
			ItemCode:             code,
			Description:          desc,
			UnitOfMeasure:        unit,
			EstimatedQuantity:    qty,
			EstimatedUnitPrice:   price,
		})
	}

	if len(items) == 0 {
		return apperrors.BadRequest(messages.ErrValidationFailed)
	}

	if err := config.DB.Create(&items).Error; err != nil {
		return apperrors.Internal(messages.ErrBOQUploadFailed, err)
	}

	return apperrors.WriteSuccess(c, fiber.StatusCreated, fiber.Map{
		"uploaded": len(items),
		"items":    items,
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
