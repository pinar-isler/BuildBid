package handlers

import (
	"strconv"
	"strings"

	"buildbid/backend/internal/config"
	"buildbid/backend/internal/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)
type CreateProjectRequest struct {
	ProjectID  string `json:"project_id"`
	Title      string `json:"title"`
	ClientName string `json:"client_name"`
	Location   string `json:"location"`
	Currency   string `json:"currency"`
	Status     string `json:"status"`
}

// CreateProject yeni bir ihale çalışma alanı oluşturur.
func CreateProject(c *fiber.Ctx) error {
	var req CreateProjectRequest
	if err := c.BodyParser(&req); err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Geçersiz JSON gövdesi",
		})
	}

	if req.ProjectID == "" || req.Title == "" || req.ClientName == "" || req.Currency == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "project_id, title, client_name ve currency alanları zorunludur",
		})
	}

	project := models.ProcurementProject{
		ProjectID:  strings.ToUpper(strings.TrimSpace(req.ProjectID)),
		Title:      strings.TrimSpace(req.Title),
		ClientName: strings.TrimSpace(req.ClientName),
		Location:   strings.TrimSpace(req.Location),
		Currency:   strings.ToUpper(strings.TrimSpace(req.Currency)),
	}
	if req.Status != "" {
		project.Status = req.Status
	}

	if err := config.DB.Create(&project).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error":   "Proje kaydedilemedi",
			"details": err.Error(),
		})
	}

	return c.Status(fiber.StatusCreated).JSON(project)
}

// GetProjects tüm ihale projelerini listeler.
func GetProjects(c *fiber.Ctx) error {
	var projects []models.ProcurementProject
	if err := config.DB.Order("created_at desc").Find(&projects).Error; err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error":   "Projeler listelenemedi",
			"details": err.Error(),
		})
	}

	return c.Status(fiber.StatusOK).JSON(projects)
}

// LookupProjectByCode tedarikçilerin yalnızca proje numarası ile sınırlı ihale bilgisini sorgulamasını sağlar.
func LookupProjectByCode(c *fiber.Ctx) error {
	code := strings.ToUpper(strings.TrimSpace(c.Params("code")))
	if code == "" {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Proje numarası zorunludur",
		})
	}

	var project models.ProcurementProject
	if err := config.DB.Where("UPPER(project_id) = ?", code).First(&project).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"error": "Bu proje numarasına ait ihale bulunamadı",
		})
	}

	return c.Status(fiber.StatusOK).JSON(fiber.Map{
		"id":          project.ID,
		"project_id":  project.ProjectID,
		"title":       project.Title,
		"client_name": project.ClientName,
		"currency":    project.Currency,
		"status":      project.Status,
	})
}

// GetProjectByID tek bir projenin detayını ve bağlı kayıtlarını getirir.
func GetProjectByID(c *fiber.Ctx) error {
	idParam := c.Params("id")
	id, err := strconv.ParseUint(idParam, 10, 64)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Geçersiz proje ID",
		})
	}

	var project models.ProcurementProject
	err = config.DB.
		Preload("MasterBOQItems").
		Preload("VendorQuotations.QuotationItems").
		Preload("TitleDeedRecord.ShareholderEquities").
		First(&project, uint(id)).Error

	if err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"error": "Proje bulunamadı",
		})
	}

	return c.Status(fiber.StatusOK).JSON(project)
}

// DeleteProject bir ihale çalışma alanını ve bağlı tüm kayıtlarını kalıcı olarak siler.
func DeleteProject(c *fiber.Ctx) error {
	idParam := c.Params("id")
	id, err := strconv.ParseUint(idParam, 10, 64)
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{
			"error": "Geçersiz proje ID",
		})
	}

	var project models.ProcurementProject
	if err := config.DB.First(&project, uint(id)).Error; err != nil {
		return c.Status(fiber.StatusNotFound).JSON(fiber.Map{
			"error": "Silinecek proje bulunamadı",
		})
	}

	err = config.DB.Transaction(func(tx *gorm.DB) error {
		pid := uint(id)

		// 1. Delete reconciliation_records referencing this project's BOQ items or quotation items
		if err := tx.Exec(`
			DELETE FROM reconciliation_records
			WHERE master_boq_item_id IN (SELECT id FROM master_boq_items WHERE procurement_project_id = ?)
			   OR quotation_item_id IN (
			       SELECT qi.id FROM quotation_items qi
			       JOIN vendor_quotations vq ON qi.vendor_quotation_id = vq.id
			       WHERE vq.procurement_project_id = ?
			   )
		`, pid, pid).Error; err != nil {
			return err
		}

		// 2. Delete quotation_items & vendor_quotations
		if err := tx.Exec(`
			DELETE FROM quotation_items
			WHERE vendor_quotation_id IN (SELECT id FROM vendor_quotations WHERE procurement_project_id = ?)
		`, pid).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("procurement_project_id = ?", pid).Delete(&models.VendorQuotation{}).Error; err != nil {
			return err
		}

		// 3. Delete master_boq_items
		if err := tx.Unscoped().Where("procurement_project_id = ?", pid).Delete(&models.MasterBOQItem{}).Error; err != nil {
			return err
		}

		// 4. Delete shareholder_equities & title_deed_records
		if err := tx.Exec(`
			DELETE FROM shareholder_equities
			WHERE title_deed_record_id IN (SELECT id FROM title_deed_records WHERE procurement_project_id = ?)
		`, pid).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("procurement_project_id = ?", pid).Delete(&models.TitleDeedRecord{}).Error; err != nil {
			return err
		}

		// 5. Finally delete the procurement_project
		return tx.Unscoped().Delete(&project).Error
	})

	if err != nil {
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{
			"error":   "Proje silinemedi",
			"details": err.Error(),
		})
	}

	return c.SendStatus(fiber.StatusNoContent)
}