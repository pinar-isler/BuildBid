package handlers

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"buildbid/backend/internal/config"
	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/messages"
	"buildbid/backend/internal/middleware"
	"buildbid/backend/internal/models"
	"buildbid/backend/internal/services"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

func applyQuotationSort(query *gorm.DB, sortParam string) *gorm.DB {
	switch strings.ToLower(strings.TrimSpace(sortParam)) {
	case "oldest":
		return query.Order("created_at ASC, id ASC")
	case "name_asc":
		return query.Order("LOWER(vendor_name) ASC, id DESC")
	case "total_asc":
		return query.Order("total_quoted_amount ASC, id DESC")
	case "total_desc":
		return query.Order("total_quoted_amount DESC, id DESC")
	default:
		return query.Order("created_at DESC, id DESC")
	}
}

func resolveContractorVendorName(db *gorm.DB, userID uint, requested string) string {
	trimmedReq := strings.TrimSpace(requested)
	if db == nil || userID == 0 {
		return trimmedReq
	}
	var actor models.User
	if err := db.Select("id, full_name, company_name, email").First(&actor, userID).Error; err != nil {
		return trimmedReq
	}

	if db.Migrator().HasTable(&models.UserCompany{}) {
		var companies []models.UserCompany
		if err := db.Where("user_id = ?", userID).Order("is_default DESC, id ASC").Find(&companies).Error; err == nil && len(companies) > 0 {
			if len(companies) == 1 {
				return strings.TrimSpace(companies[0].Name)
			}
			for _, comp := range companies {
				if strings.EqualFold(strings.TrimSpace(comp.Name), trimmedReq) {
					return strings.TrimSpace(comp.Name)
				}
			}
			return strings.TrimSpace(companies[0].Name)
		}
	}

	if strings.TrimSpace(actor.CompanyName) != "" {
		return strings.TrimSpace(actor.CompanyName)
	}
	if strings.TrimSpace(actor.FullName) != "" {
		return strings.TrimSpace(actor.FullName)
	}
	if trimmedReq != "" {
		return trimmedReq
	}
	return strings.TrimSpace(actor.Email)
}

func resolveSubmitterUsername(db *gorm.DB, userID uint) string {
	if db == nil || userID == 0 {
		return ""
	}
	var user models.User
	if err := db.Select("id, full_name, email").First(&user, userID).Error; err != nil {
		return ""
	}
	if name := strings.TrimSpace(user.FullName); name != "" {
		return name
	}
	return strings.TrimSpace(user.Email)
}

func populateQuotationSubmitterNames(db *gorm.DB, quotations []models.VendorQuotation) {
	if db == nil || len(quotations) == 0 {
		return
	}
	userIDSet := make(map[uint]struct{})
	for i := range quotations {
		if quotations[i].SubmittedByUserID != nil && *quotations[i].SubmittedByUserID > 0 {
			userIDSet[*quotations[i].SubmittedByUserID] = struct{}{}
		} else if quotations[i].ContractorID != nil && *quotations[i].ContractorID > 0 {
			userIDSet[*quotations[i].ContractorID] = struct{}{}
		}
	}
	if len(userIDSet) == 0 {
		return
	}

	ids := make([]uint, 0, len(userIDSet))
	for id := range userIDSet {
		ids = append(ids, id)
	}
	var users []models.User
	if err := db.Select("id, full_name, email, company_logo_url").Where("id IN ?", ids).Find(&users).Error; err != nil {
		return
	}

	nameByID := make(map[uint]string, len(users))
	logoByID := make(map[uint]string, len(users))
	for _, u := range users {
		name := strings.TrimSpace(u.FullName)
		if name == "" {
			name = strings.TrimSpace(u.Email)
		}
		if name != "" {
			nameByID[u.ID] = name
		}
		if logo := strings.TrimSpace(u.CompanyLogoURL); logo != "" {
			logoByID[u.ID] = logo
		}
	}

	for i := range quotations {
		if quotations[i].SubmittedByUserID != nil {
			if logo, ok := logoByID[*quotations[i].SubmittedByUserID]; ok {
				quotations[i].VendorLogoURL = logo
			}
		}
		if quotations[i].VendorLogoURL == "" && quotations[i].ContractorID != nil {
			if logo, ok := logoByID[*quotations[i].ContractorID]; ok {
				quotations[i].VendorLogoURL = logo
			}
		}
		if strings.TrimSpace(quotations[i].SubmittedByUsername) != "" {
			continue
		}
		if quotations[i].SubmittedByUserID != nil {
			if name, ok := nameByID[*quotations[i].SubmittedByUserID]; ok {
				quotations[i].SubmittedByUsername = name
				continue
			}
		}
		if quotations[i].ContractorID != nil {
			if name, ok := nameByID[*quotations[i].ContractorID]; ok {
				quotations[i].SubmittedByUsername = name
			}
		}
	}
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

	query := config.DB.WithContext(c.UserContext()).
		Select("id, procurement_project_id, contractor_id, submitted_by_user_id, submitted_by_role, submitted_by_username, quotation_id, vendor_name, total_quoted_amount, extraction_status, submission_date, created_at").
		Where("procurement_project_id = ?", project.ID)
	query = applyQuotationSort(query, c.Query("sort"))

	if strings.EqualFold(strings.TrimSpace(c.Query("include_items")), "true") {
		query = query.Preload("QuotationItems.ReconciliationRecord")
	}

	page := 1
	if raw := strings.TrimSpace(c.Query("page")); raw != "" {
		if p, pErr := strconv.Atoi(raw); pErr == nil && p > 0 {
			page = p
		}
	}
	pageSize := 50
	if raw := strings.TrimSpace(c.Query("page_size")); raw != "" {
		if ps, pErr := strconv.Atoi(raw); pErr == nil && ps > 0 {
			if ps > 100 {
				ps = 100
			}
			pageSize = ps
		}
	}
	query = query.Offset((page - 1) * pageSize).Limit(pageSize)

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
	populateQuotationSubmitterNames(config.DB, quotations)

	return c.JSON(quotations)
}

// GetQuotationByID returns a single quotation with its items, reconciliation records, and matched BOQ metadata in 2 bounded queries (PERF #7).
func GetQuotationByID(c *fiber.Ctx) error {
	idParam := c.Params("id")
	id, err := strconv.ParseUint(idParam, 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	db := config.DB.WithContext(c.UserContext())
	userID, role := currentActor(c)

	var quotation models.VendorQuotation
	if err := db.First(&quotation, uint(id)).Error; err != nil {
		return apperrors.NotFound(messages.ErrQuotationNotFound)
	}

	if _, err := services.LoadProjectForUser(db, userID, role, quotation.ProcurementProjectID, services.AccessParticipantOrOwner); err != nil {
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

	type joinedItem struct {
		ID                 uint    `gorm:"column:id"`
		VendorQuotationID  uint    `gorm:"column:vendor_quotation_id"`
		QuoteItemID        string  `gorm:"column:quote_item_id"`
		RawDescription     string  `gorm:"column:raw_description"`
		Quantity           float64 `gorm:"column:quantity"`
		UnitOfMeasure      string  `gorm:"column:unit_of_measure"`
		QuotedUnitPrice    int64   `gorm:"column:quoted_unit_price"`
		IsTaxIncluded      bool    `gorm:"column:is_tax_included"`
		RecID              *uint   `gorm:"column:rec_id"`
		ReconciliationID   string  `gorm:"column:reconciliation_id"`
		MasterBOQItemID    *uint   `gorm:"column:master_boq_item_id"`
		ConfidenceScore    float64 `gorm:"column:confidence_score"`
		MatchStatus        string  `gorm:"column:match_status"`
		IsHumanVerified    bool    `gorm:"column:is_human_verified"`
		RecQuotationItemID uint    `gorm:"column:rec_quotation_item_id"`
		MatchedBOQCode     string  `gorm:"column:matched_boq_code"`
		MatchedBOQDesc     string  `gorm:"column:matched_boq_description"`
		MatchedBOQUnit     string  `gorm:"column:matched_boq_unit"`
	}
	var rows []joinedItem
	if err := db.Table("quotation_items AS qi").
		Select(`qi.id, qi.vendor_quotation_id, qi.quote_item_id, qi.raw_description, qi.quantity, qi.unit_of_measure, qi.quoted_unit_price, qi.is_tax_included,
			rr.id AS rec_id, rr.reconciliation_id, rr.master_boq_item_id, rr.confidence_score, rr.match_status, rr.is_human_verified, rr.quotation_item_id AS rec_quotation_item_id,
			COALESCE(mb.item_code, '') AS matched_boq_code, COALESCE(mb.description, '') AS matched_boq_description, COALESCE(mb.unit_of_measure, '') AS matched_boq_unit`).
		Joins("LEFT JOIN reconciliation_records AS rr ON rr.quotation_item_id = qi.id AND rr.deleted_at IS NULL").
		Joins("LEFT JOIN master_boq_items AS mb ON mb.id = rr.master_boq_item_id AND mb.deleted_at IS NULL").
		Where("qi.vendor_quotation_id = ? AND qi.deleted_at IS NULL", quotation.ID).
		Order("qi.id ASC").
		Scan(&rows).Error; err != nil {
		return apperrors.Internal("Failed to load quotation items.", err)
	}
	quotation.QuotationItems = make([]models.QuotationItem, 0, len(rows))
	for _, r := range rows {
		item := models.QuotationItem{
			ID:                r.ID,
			VendorQuotationID: r.VendorQuotationID,
			QuoteItemID:       r.QuoteItemID,
			RawDescription:    r.RawDescription,
			Quantity:          r.Quantity,
			UnitOfMeasure:     r.UnitOfMeasure,
			QuotedUnitPrice:   r.QuotedUnitPrice,
			IsTaxIncluded:     r.IsTaxIncluded,
		}
		if r.RecID != nil {
			var boqID uint
			if r.MasterBOQItemID != nil {
				boqID = *r.MasterBOQItemID
			}
			// Contractors never see landowner Master BOQ descriptions/codes.
			boqCode, boqDesc, boqUnit := r.MatchedBOQCode, r.MatchedBOQDesc, r.MatchedBOQUnit
			if role == models.RoleContractor {
				boqCode, boqDesc, boqUnit = "", "", ""
			}
			item.ReconciliationRecord = &models.ReconciliationRecord{
				ID:                    *r.RecID,
				ReconciliationID:      r.ReconciliationID,
				QuotationItemID:       r.RecQuotationItemID,
				MasterBOQItemID:       boqID,
				ConfidenceScore:       r.ConfidenceScore,
				MatchStatus:           r.MatchStatus,
				IsHumanVerified:       r.IsHumanVerified,
				MatchedBOQCode:        boqCode,
				MatchedBOQDescription: boqDesc,
				MatchedBOQUnit:        boqUnit,
			}
		}
		quotation.QuotationItems = append(quotation.QuotationItems, item)
	}

	return c.JSON(quotation)
}

// DeleteQuotation permanently removes a vendor quotation and its child items/reconciliations.
func DeleteQuotation(c *fiber.Ctx) error {
	return deleteQuotationWithDB(config.DB, c)
}

func deleteQuotationWithDB(db *gorm.DB, c *fiber.Ctx) error {
	id, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil || id == 0 {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	var quotation models.VendorQuotation
	if err := db.Select("id, procurement_project_id, vendor_name, stored_file_path").First(&quotation, uint(id)).Error; err != nil {
		return apperrors.NotFound(messages.ErrQuotationNotFound)
	}

	userID, role := currentActor(c)
	if _, err := services.LoadProjectForUser(db, userID, role, quotation.ProcurementProjectID, services.AccessOwnerOrAdmin); err != nil {
		return err
	}

	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`
			DELETE FROM reconciliation_records
			WHERE quotation_item_id IN (
				SELECT id FROM quotation_items WHERE vendor_quotation_id = ?
			)
		`, quotation.ID).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("vendor_quotation_id = ?", quotation.ID).Delete(&models.QuotationItem{}).Error; err != nil {
			return err
		}
		if err := tx.Where("quotation_id = ?", quotation.ID).Delete(&models.Notification{}).Error; err != nil {
			return err
		}
		return tx.Unscoped().Delete(&quotation).Error
	})
	if err != nil {
		return apperrors.Internal("Failed to delete vendor quotation.", err)
	}
	// Clean up private uploaded document after DB commit (only within the configured upload root).
	if p := strings.TrimSpace(quotation.StoredFilePath); p != "" {
		if safePath, ok := resolveSafeUploadPath(p); ok {
			_ = os.Remove(safePath)
		}
	}
	services.InvalidateMatrixCache(quotation.ProcurementProjectID)
	RecordProjectActivity(db, quotation.ProcurementProjectID, models.ActivityBidDeleted, &quotation.ID, quotation.VendorName, userID, role,
		fmt.Sprintf("Removed bid for %s.", quotation.VendorName))

	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{"id": quotation.ID}, "Vendor quotation deleted successfully.")
}

func resolveSafeUploadPath(rawPath string) (string, bool) {
	uploadDir := strings.TrimSpace(os.Getenv("UPLOAD_DIR"))
	if uploadDir == "" {
		uploadDir = filepath.Join(os.TempDir(), "buildbid-uploads")
	}
	absRoot, err1 := filepath.Abs(uploadDir)
	absTarget, err2 := filepath.Abs(rawPath)
	if err1 != nil || err2 != nil {
		return "", false
	}
	rel, err := filepath.Rel(absRoot, absTarget)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", false
	}
	return absTarget, true
}

// DownloadQuotationDocument serves the private uploaded quotation file only to the project owner,
// admin, or the contractor who submitted that specific quotation (TEN-04).
func DownloadQuotationDocument(c *fiber.Ctx) error {
	id, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil || id == 0 {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	var quotation models.VendorQuotation
	if err := config.DB.First(&quotation, uint(id)).Error; err != nil {
		return apperrors.NotFound(messages.ErrQuotationNotFound)
	}

	userID, role := currentActor(c)
	isSubmitter := (quotation.SubmittedByUserID != nil && *quotation.SubmittedByUserID == userID) ||
		(quotation.ContractorID != nil && *quotation.ContractorID == userID)
	if !isSubmitter {
		if _, err := services.LoadProjectForUser(config.DB, userID, role, quotation.ProcurementProjectID, services.AccessOwnerOrAdmin); err != nil {
			return err
		}
	}

	if strings.TrimSpace(quotation.StoredFilePath) == "" {
		return apperrors.NotFound("No stored document file is attached to this quotation.")
	}
	safePath, ok := resolveSafeUploadPath(quotation.StoredFilePath)
	if !ok {
		return apperrors.New(fiber.StatusForbidden, apperrors.CodeAuthForbidden, "Stored file path is outside the allowed upload root.")
	}
	data, readErr := os.ReadFile(safePath)
	if readErr != nil {
		return apperrors.NotFound("Stored document file could not be found.")
	}
	filename := services.SanitizeFilename(quotation.QuotationID + filepath.Ext(safePath))
	c.Set("X-Content-Type-Options", "nosniff")
	c.Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	switch strings.ToLower(filepath.Ext(safePath)) {
	case ".pdf":
		c.Set("Content-Type", "application/pdf")
	case ".csv":
		c.Set("Content-Type", "text/csv; charset=utf-8")
	case ".png":
		c.Set("Content-Type", "image/png")
	case ".jpg", ".jpeg":
		c.Set("Content-Type", "image/jpeg")
	default:
		c.Set("Content-Type", "application/octet-stream")
	}
	return c.Status(fiber.StatusOK).Send(data)
}
