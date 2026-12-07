package handlers

import (
	"strconv"
	"strings"

	"buildbid/backend/internal/config"
	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/messages"
	"buildbid/backend/internal/middleware"
	"buildbid/backend/internal/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// CreateProjectRequest defines the input payload for creating a tender project.
type CreateProjectRequest struct {
	ProjectID  string `json:"project_id"`
	Title      string `json:"title"`
	ClientName string `json:"client_name"`
	Location   string `json:"location"`
	Currency   string `json:"currency"`
	Status     string `json:"status"`
}

func currentActor(c *fiber.Ctx) (uint, string) {
	uid, _ := c.Locals(middleware.ContextUserIDKey).(uint)
	role, _ := c.Locals(middleware.ContextRoleKey).(string)
	return uid, role
}

func canAccessProject(userID uint, role string, project *models.ProcurementProject) bool {
	if role == models.RoleAdmin {
		return true
	}
	if role == models.RoleLandowner {
		return project.OwnerID != nil && *project.OwnerID == userID
	}
	if role == models.RoleContractor {
		var count int64
		_ = config.DB.Model(&models.VendorQuotation{}).
			Where("procurement_project_id = ? AND (contractor_id = ? OR submitted_by_user_id = ?)", project.ID, userID, userID).
			Count(&count).Error
		return count > 0
	}
	return false
}

// CreateProject creates a new tender workspace project owned by the authenticated user.
func CreateProject(c *fiber.Ctx) error {
	var req CreateProjectRequest
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}

	req.ProjectID = strings.ToUpper(strings.TrimSpace(req.ProjectID))
	req.Title = strings.TrimSpace(req.Title)
	req.ClientName = strings.TrimSpace(req.ClientName)
	req.Location = strings.TrimSpace(req.Location)
	req.Currency = strings.ToUpper(strings.TrimSpace(req.Currency))

	if req.ProjectID == "" || req.Title == "" || req.ClientName == "" || req.Currency == "" {
		return apperrors.BadRequest(messages.ErrValidationFailed)
	}

	userID, _ := currentActor(c)
	ownerID := userID

	project := models.ProcurementProject{
		OwnerID:    &ownerID,
		ProjectID:  req.ProjectID,
		Title:      req.Title,
		ClientName: req.ClientName,
		Location:   req.Location,
		Currency:   req.Currency,
	}
	if strings.TrimSpace(req.Status) != "" {
		project.Status = strings.ToUpper(strings.TrimSpace(req.Status))
	}

	if err := config.DB.Create(&project).Error; err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "duplicate") ||
			strings.Contains(strings.ToLower(err.Error()), "unique") {
			return apperrors.Conflict(messages.ErrProjectCodeTaken)
		}
		return apperrors.Internal(messages.ErrProjectCreateFailed, err)
	}

	CreateNotification(
		userID,
		"Tender Workspace Created",
		"Created tender "+project.ProjectID+" ("+project.Title+").",
		"success",
		"/workspace/"+strconv.FormatUint(uint64(project.ID), 10),
	)

	return apperrors.WriteSuccess(c, fiber.StatusCreated, project, messages.MsgProjectCreated)
}

// GetProjects lists tender projects scoped to the caller's role and ownership.
func GetProjects(c *fiber.Ctx) error {
	userID, role := currentActor(c)
	query := config.DB.Order("created_at desc")

	switch role {
	case models.RoleAdmin:
		// Admin sees all projects
	case models.RoleLandowner:
		query = query.Where("owner_id = ?", userID)
	case models.RoleContractor:
		query = query.Where(`id IN (
			SELECT DISTINCT procurement_project_id FROM vendor_quotations
			WHERE contractor_id = ? OR submitted_by_user_id = ?
		)`, userID, userID)
	default:
		return apperrors.New(fiber.StatusForbidden, apperrors.CodeAuthForbidden, messages.ErrForbidden)
	}

	var projects []models.ProcurementProject
	if err := query.Find(&projects).Error; err != nil {
		return apperrors.Internal(messages.ErrProjectListFailed, err)
	}

	return apperrors.WriteList(
		c,
		fiber.StatusOK,
		projects,
		fiber.Map{"total": len(projects)},
		messages.MsgProjectsListed,
	)
}

// LookupProjectByCode returns limited non-sensitive tender summary info by tender code.
func LookupProjectByCode(c *fiber.Ctx) error {
	code := strings.ToUpper(strings.TrimSpace(c.Params("code")))
	if code == "" {
		return apperrors.BadRequest(messages.ErrProjectCodeRequired)
	}

	var project models.ProcurementProject
	if err := config.DB.Where("UPPER(project_id) = ?", code).First(&project).Error; err != nil {
		return apperrors.NotFound(messages.ErrProjectNotFound)
	}

	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{
		"id":          project.ID,
		"project_id":  project.ProjectID,
		"title":       project.Title,
		"client_name": project.ClientName,
		"currency":    project.Currency,
		"status":      project.Status,
	}, messages.MsgProjectLookupFound)
}

// GetProjectByID retrieves a single tender project after verifying access rights.
func GetProjectByID(c *fiber.Ctx) error {
	id, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	var project models.ProcurementProject
	err = config.DB.
		Preload("MasterBOQItems").
		Preload("VendorQuotations.QuotationItems").
		Preload("TitleDeedRecord.ShareholderEquities").
		First(&project, uint(id)).Error

	if err != nil {
		return apperrors.NotFound(messages.ErrProjectNotFound)
	}

	userID, role := currentActor(c)
	if !canAccessProject(userID, role, &project) {
		return apperrors.New(fiber.StatusForbidden, apperrors.CodeAuthForbidden, messages.ErrForbidden)
	}

	return apperrors.WriteSuccess(c, fiber.StatusOK, project, messages.MsgProjectRetrieved)
}

// DeleteProject permanently deletes a tender project and all linked child records.
func DeleteProject(c *fiber.Ctx) error {
	id, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	var project models.ProcurementProject
	if err := config.DB.First(&project, uint(id)).Error; err != nil {
		return apperrors.NotFound(messages.ErrProjectNotFound)
	}

	userID, role := currentActor(c)
	if role != models.RoleAdmin && (project.OwnerID == nil || *project.OwnerID != userID) {
		return apperrors.New(fiber.StatusForbidden, apperrors.CodeAuthForbidden, messages.ErrForbidden)
	}

	err = config.DB.Transaction(func(tx *gorm.DB) error {
		pid := uint(id)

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

		if err := tx.Exec(`
			DELETE FROM quotation_items
			WHERE vendor_quotation_id IN (SELECT id FROM vendor_quotations WHERE procurement_project_id = ?)
		`, pid).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("procurement_project_id = ?", pid).Delete(&models.VendorQuotation{}).Error; err != nil {
			return err
		}

		if err := tx.Unscoped().Where("procurement_project_id = ?", pid).Delete(&models.MasterBOQItem{}).Error; err != nil {
			return err
		}

		if err := tx.Exec(`
			DELETE FROM shareholder_equities
			WHERE title_deed_record_id IN (SELECT id FROM title_deed_records WHERE procurement_project_id = ?)
		`, pid).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("procurement_project_id = ?", pid).Delete(&models.TitleDeedRecord{}).Error; err != nil {
			return err
		}

		return tx.Unscoped().Delete(&project).Error
	})

	if err != nil {
		return apperrors.Internal(messages.ErrProjectDeleteFailed, err)
	}

	CreateNotification(
		userID,
		"Tender Workspace Deleted",
		"Deleted tender "+project.ProjectID+" ("+project.Title+").",
		"warning",
		"/",
	)

	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{"id": project.ID}, messages.MsgProjectDeleted)
}
