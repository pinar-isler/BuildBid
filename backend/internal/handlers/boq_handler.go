package handlers

import (
	"encoding/csv"
	"strconv"
	"strings"

	"buildbid/backend/internal/config"
	"buildbid/backend/internal/models"

	"github.com/gofiber/fiber/v2"
)

type CreateBOQItemRequest struct {
	ItemCode           string  `json:"item_code"`
	Description        string  `json:"description"`
	UnitOfMeasure      string  `json:"unit_of_measure"`
	EstimatedQuantity  float64 `json:"estimated_quantity"`
	EstimatedUnitPrice float64 `json:"estimated_unit_price"`
}

// CreateBOQItem belirli bir projeye yeni bir MasterBOQItem ekler.
func CreateBOQItem(c *fiber.Ctx) error {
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

	var req CreateBOQItemRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Geçersiz JSON gövdesi",
		})
	}

	if req.ItemCode == "" || req.Description == "" || req.UnitOfMeasure == "" || req.EstimatedQuantity <= 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "item_code, description, unit_of_measure ve pozitif estimated_quantity alanları zorunludur",
		})
	}

	item := models.MasterBOQItem{
		ProcurementProjectID: uint(projectID),
		ItemCode:             req.ItemCode,
		Description:          req.Description,
		UnitOfMeasure:        req.UnitOfMeasure,
		EstimatedQuantity:    req.EstimatedQuantity,
		EstimatedUnitPrice:   req.EstimatedUnitPrice,
	}

	if err := config.DB.Create(&item).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error":   "Metraj kalemi kaydedilemedi",
			"details": err.Error(),
		})
	}

	return c.Status(fiber.StatusCreated).JSON(item)
}

// UploadBOQCSV CSV dosyasından toplu MasterBOQItem yükler.
func UploadBOQCSV(c *fiber.Ctx) error {
	projectID, err := strconv.ParseUint(c.Params("projectId"), 10, 64)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid project ID"})
	}

	var project models.ProcurementProject
	if err := config.DB.First(&project, uint(projectID)).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{"error": "Project not found"})
	}

	fileHeader, err := c.FormFile("file")
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "BOQ file is required (field: file)"})
	}

	file, err := fileHeader.Open()
	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "Failed to open uploaded file"})
	}
	defer file.Close()

	reader := csv.NewReader(file)
	reader.FieldsPerRecord = -1
	rows, err := reader.ReadAll()
	if err != nil || len(rows) == 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "Invalid or empty CSV file"})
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
			ProcurementProjectID: uint(projectID),
			ItemCode:             code,
			Description:          desc,
			UnitOfMeasure:        unit,
			EstimatedQuantity:    qty,
			EstimatedUnitPrice:   price,
		})
	}

	if len(items) == 0 {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "No valid BOQ rows found. Expected CSV columns: item_code, description, unit_of_measure, estimated_quantity, estimated_unit_price",
		})
	}

	if err := config.DB.Create(&items).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error": "Failed to save BOQ items (check for duplicate item_code values)",
		})
	}

	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"uploaded": len(items),
		"items":    items,
	})
}

// GetBOQItemsByProject belirli bir projenin tüm metraj kalemlerini listeler.
func GetBOQItemsByProject(c *fiber.Ctx) error {
	projectIDParam := c.Params("projectId")
	projectID, err := strconv.ParseUint(projectIDParam, 10, 64)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Geçersiz proje ID",
		})
	}

	var items []models.MasterBOQItem
	if err := config.DB.Where("procurement_project_id = ?", uint(projectID)).Find(&items).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error":   "Metraj kalemleri listelenemedi",
			"details": err.Error(),
		})
	}

	return c.Status(fiber.StatusOK).JSON(items)
}