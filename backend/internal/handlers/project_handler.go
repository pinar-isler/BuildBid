package handlers

import (
	"strconv"
	"strings"
	"sync"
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

// CreateProjectRequest defines the input payload for creating a tender project.
type CreateProjectRequest struct {
	ProjectID          string `json:"project_id"`
	Title              string `json:"title"`
	ClientName         string `json:"client_name"`
	Location           string `json:"location"`
	Currency           string `json:"currency"`
	Status             string `json:"status"`
	SubmissionDeadline string `json:"submission_deadline"`
}

type ContractorProjectSummary struct {
	ID                 uint       `json:"id"`
	ProjectID          string     `json:"project_id"`
	Title              string     `json:"title"`
	ClientName         string     `json:"client_name"`
	Location           string     `json:"location"`
	Currency           string     `json:"currency"`
	Status             string     `json:"status"`
	SubmissionDeadline *time.Time `json:"submission_deadline,omitempty"`
	PublishedAt        *time.Time `json:"published_at,omitempty"`
	ClosedAt           *time.Time `json:"closed_at,omitempty"`
	AwardedAt          *time.Time `json:"awarded_at,omitempty"`
}

// FeedTenderSummary exposes non-sensitive summary fields for the contractor live tender feed.
type FeedTenderSummary struct {
	ID                 uint       `json:"id"`
	ProjectID          string     `json:"project_id"`
	Title              string     `json:"title"`
	ClientName         string     `json:"client_name"`
	Location           string     `json:"location"`
	Currency           string     `json:"currency"`
	Status             string     `json:"status"`
	SubmissionDeadline *time.Time `json:"submission_deadline,omitempty"`
	CreatedAt          time.Time  `json:"created_at"`
	Joined             bool       `json:"joined"`
}

func currentActor(c *fiber.Ctx) (uint, string) {
	uid, _ := c.Locals(middleware.ContextUserIDKey).(uint)
	role, _ := c.Locals(middleware.ContextRoleKey).(string)
	return uid, role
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

	status := models.ProjectStatusDraft
	if strings.TrimSpace(req.Status) != "" {
		status = models.NormalizeProjectStatus(req.Status)
		if !models.IsValidProjectStatus(status) {
			return apperrors.BadRequest("Invalid project status. Allowed values: DRAFT, OPEN, NEEDS_VERIFICATION, READY, CLOSED, AWARDED.")
		}
	}

	nowUTC := time.Now().UTC()
	var submissionDeadline *time.Time
	if strings.TrimSpace(req.SubmissionDeadline) != "" {
		parsed, appErr := parseDeadlineRFC3339(req.SubmissionDeadline)
		if appErr != nil {
			return appErr
		}
		if parsed.Before(nowUTC.Add(1 * time.Hour)) {
			return apperrors.BadRequest(messages.ErrDeadlineTooSoon, apperrors.FieldDetail{
				Field:   "submission_deadline",
				Message: messages.ErrDeadlineTooSoon,
			})
		}
		submissionDeadline = &parsed
	}

	var publishedAt *time.Time
	if status == models.ProjectStatusOpen {
		publishedAt = &nowUTC
	}

	project := models.ProcurementProject{
		OwnerID:            &ownerID,
		ProjectID:          req.ProjectID,
		Title:              req.Title,
		ClientName:         req.ClientName,
		Location:           req.Location,
		Currency:           req.Currency,
		Status:             status,
		SubmissionDeadline: submissionDeadline,
		PublishedAt:        publishedAt,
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
		models.NotificationTenderCreated,
		"Tender Workspace Created",
		"Created tender "+project.ProjectID+" ("+project.Title+").",
		"/workspace/"+strconv.FormatUint(uint64(project.ID), 10),
	)

	return apperrors.WriteSuccess(c, fiber.StatusCreated, project, messages.MsgProjectCreated)
}

// GetProjects lists tender projects scoped to the caller's role and ownership.
func GetProjects(c *fiber.Ctx) error {
	userID, role := currentActor(c)
	query := config.DB.WithContext(c.UserContext()).
		Select("id, owner_id, project_id, title, client_name, location, currency, status, submission_deadline, published_at, closed_at, awarded_quotation_id, awarded_at, created_at").
		Order("created_at desc")

	switch role {
	case models.RoleAdmin:
		// Admin sees all projects
	case models.RoleLandowner:
		query = query.Where("owner_id = ?", userID)
	case models.RoleContractor:
		query = query.Where(`id IN (
            SELECT project_id FROM project_participants
            WHERE user_id = ?
        )`, userID)
	default:
		return apperrors.New(fiber.StatusForbidden, apperrors.CodeAuthForbidden, messages.ErrForbidden)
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

	var total int64
	if err := query.Model(&models.ProcurementProject{}).Count(&total).Error; err != nil {
		return apperrors.Internal(messages.ErrProjectListFailed, err)
	}

	var projects []models.ProcurementProject
	if err := query.Offset((page - 1) * pageSize).Limit(pageSize).Find(&projects).Error; err != nil {
		return apperrors.Internal(messages.ErrProjectListFailed, err)
	}

	if role == models.RoleContractor {
		summaries := make([]ContractorProjectSummary, 0, len(projects))
		for _, p := range projects {
			summaries = append(summaries, ContractorProjectSummary{
				ID:                 p.ID,
				ProjectID:          p.ProjectID,
				Title:              p.Title,
				ClientName:         p.ClientName,
				Location:           p.Location,
				Currency:           p.Currency,
				Status:             p.Status,
				SubmissionDeadline: p.SubmissionDeadline,
				PublishedAt:        p.PublishedAt,
				ClosedAt:           p.ClosedAt,
				AwardedAt:          p.AwardedAt,
			})
		}
		return apperrors.WriteList(
			c,
			fiber.StatusOK,
			summaries,
			fiber.Map{"total": total, "page": page, "page_size": pageSize},
			messages.MsgProjectsListed,
		)
	}

	return apperrors.WriteList(
		c,
		fiber.StatusOK,
		projects,
		fiber.Map{"total": len(projects)},
		messages.MsgProjectsListed,
	)
}

// GetAvailableTendersFeed returns a newest-first summary feed of open landowner tenders without exposing bids or BOQ data.
func GetAvailableTendersFeed(c *fiber.Ctx) error {
	return getAvailableTendersFeedWithDB(config.DB.WithContext(c.UserContext()), c)
}

func getAvailableTendersFeedWithDB(db *gorm.DB, c *fiber.Ctx) error {
	userID, _ := currentActor(c)
	if userID == 0 {
		return apperrors.New(fiber.StatusUnauthorized, apperrors.CodeAuthUnauthorized, messages.ErrUnauthorized)
	}

	limit := 50
	if rawLimit := strings.TrimSpace(c.Query("limit")); rawLimit != "" {
		if parsed, err := strconv.Atoi(rawLimit); err == nil && parsed > 0 {
			if parsed > 100 {
				parsed = 100
			}
			limit = parsed
		}
	}

	var projects []models.ProcurementProject
	if err := db.
		Where("UPPER(COALESCE(status, '')) NOT IN ?", []string{models.ProjectStatusClosed, models.ProjectStatusAwarded}).
		Order("created_at DESC, id DESC").
		Limit(limit).
		Find(&projects).Error; err != nil {
		return apperrors.Internal(messages.ErrProjectListFailed, err)
	}

	joinedSet := make(map[uint]bool)
	if len(projects) > 0 {
		var participants []models.ProjectParticipant
		if err := db.Where("user_id = ?", userID).Find(&participants).Error; err == nil {
			for _, p := range participants {
				joinedSet[p.ProjectID] = true
			}
		}
	}

	feed := make([]FeedTenderSummary, 0, len(projects))
	for _, p := range projects {
		feed = append(feed, FeedTenderSummary{
			ID:                 p.ID,
			ProjectID:          p.ProjectID,
			Title:              p.Title,
			ClientName:         p.ClientName,
			Location:           p.Location,
			Currency:           p.Currency,
			Status:             p.Status,
			SubmissionDeadline: p.SubmissionDeadline,
			CreatedAt:          p.CreatedAt,
			Joined:             joinedSet[p.ID],
		})
	}

	return apperrors.WriteList(
		c,
		fiber.StatusOK,
		feed,
		fiber.Map{"total": len(feed)},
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

	return apperrors.WriteSuccess(c, fiber.StatusOK, ContractorProjectSummary{
		ID:                 project.ID,
		ProjectID:          project.ProjectID,
		Title:              project.Title,
		ClientName:         project.ClientName,
		Location:           project.Location,
		Currency:           project.Currency,
		Status:             project.Status,
		SubmissionDeadline: project.SubmissionDeadline,
		PublishedAt:        project.PublishedAt,
		ClosedAt:           project.ClosedAt,
		AwardedAt:          project.AwardedAt,
	}, messages.MsgProjectLookupFound)
}

// JoinProject records the authenticated user as a participant in the specified tender.
func JoinProject(c *fiber.Ctx) error {
	return joinProjectWithDB(config.DB, c, time.Now().UTC())
}

func joinProjectWithDB(db *gorm.DB, c *fiber.Ctx, now time.Time) error {
	id, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	var project models.ProcurementProject
	if err := db.First(&project, uint(id)).Error; err != nil {
		return apperrors.NotFound(messages.ErrProjectNotFound)
	}

	if appErr := enforceTenderAcceptsSubmissions(&project, now); appErr != nil {
		return appErr
	}

	userID, _ := currentActor(c)

	var participant models.ProjectParticipant
	err = db.
		Where("project_id = ? AND user_id = ?", project.ID, userID).
		FirstOrCreate(&participant, models.ProjectParticipant{
			ProjectID: project.ID,
			UserID:    userID,
		}).Error
	if err != nil {
		return apperrors.Internal("Failed to join tender.", err)
	}

	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{
		"project_id": project.ID,
		"user_id":    userID,
		"joined_at":  participant.JoinedAt,
	}, "Joined tender.")
}

// GetProjectByID retrieves a single tender project after verifying access rights.
// Uses lightweight aggregated quotation statistics instead of nested QuotationItems/ReconciliationRecord preloads (PERF #2).
func GetProjectByID(c *fiber.Ctx) error {
	id, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	db := config.DB.WithContext(c.UserContext())
	userID, role := currentActor(c)
	project, err := services.LoadProjectForUser(db, userID, role, uint(id), services.AccessParticipantOrOwner)
	if err != nil {
		return err
	}

	if role == models.RoleContractor {
		return apperrors.WriteSuccess(c, fiber.StatusOK, ContractorProjectSummary{
			ID:                 project.ID,
			ProjectID:          project.ProjectID,
			Title:              project.Title,
			ClientName:         project.ClientName,
			Location:           project.Location,
			Currency:           project.Currency,
			Status:             project.Status,
			SubmissionDeadline: project.SubmissionDeadline,
			PublishedAt:        project.PublishedAt,
			ClosedAt:           project.ClosedAt,
			AwardedAt:          project.AwardedAt,
		}, messages.MsgProjectRetrieved)
	}

	includeMode := strings.ToLower(strings.TrimSpace(c.Query("include")))
	summaryOnly := includeMode == "summary"

	type aggregatedQuotationRow struct {
		ID                   uint      `gorm:"column:id"`
		ProcurementProjectID uint      `gorm:"column:procurement_project_id"`
		ContractorID         *uint     `gorm:"column:contractor_id"`
		SubmittedByUserID    *uint     `gorm:"column:submitted_by_user_id"`
		SubmittedByRole      string    `gorm:"column:submitted_by_role"`
		SubmittedByUsername  string    `gorm:"column:submitted_by_username"`
		QuotationID          string    `gorm:"column:quotation_id"`
		VendorName           string    `gorm:"column:vendor_name"`
		Currency             string    `gorm:"column:currency"`
		TotalQuotedAmount    int64     `gorm:"column:total_quoted_amount"`
		ExtractionStatus     string    `gorm:"column:extraction_status"`
		BidStatus            string    `gorm:"column:bid_status"`
		SubmissionDate       time.Time `gorm:"column:submission_date"`
		CreatedAt            time.Time `gorm:"column:created_at"`
		ResolvedUsername     string    `gorm:"column:resolved_username"`
		ResolvedLogoURL      string    `gorm:"column:resolved_logo_url"`
		ItemCount            int       `gorm:"column:item_count"`
		ReconciledCount      int       `gorm:"column:reconciled_count"`
		MatchedCount         int       `gorm:"column:matched_count"`
		PendingCount         int       `gorm:"column:pending_count"`
		DiscardedCount       int       `gorm:"column:discarded_count"`
	}

	orderClause := "vq.created_at DESC, vq.id DESC"
	switch strings.ToLower(strings.TrimSpace(c.Query("sort"))) {
	case "oldest":
		orderClause = "vq.created_at ASC, vq.id ASC"
	case "name_asc":
		orderClause = "LOWER(vq.vendor_name) ASC, vq.id DESC"
	case "total_asc":
		orderClause = "vq.total_quoted_amount ASC, vq.id DESC"
	case "total_desc":
		orderClause = "vq.total_quoted_amount DESC, vq.id DESC"
	}

	var boqItems []models.MasterBOQItem
	var aggRows []aggregatedQuotationRow
	var boqErr, quoteErr error

	loadBOQ := func() {
		if summaryOnly {
			return
		}
		boqErr = db.
			Select("id, procurement_project_id, item_code, description, unit_of_measure, estimated_quantity, estimated_unit_price").
			Where("procurement_project_id = ?", project.ID).
			Order("id ASC").
			Find(&boqItems).Error
	}

	loadAggQuotes := func() {
		quoteErr = db.Table("vendor_quotations AS vq").
			Select(`
				vq.id, vq.procurement_project_id, vq.contractor_id, vq.submitted_by_user_id,
				vq.submitted_by_role, vq.submitted_by_username, vq.quotation_id, vq.vendor_name,
				vq.currency, vq.total_quoted_amount, vq.extraction_status, vq.bid_status,
				vq.submission_date, vq.created_at,
				COALESCE(NULLIF(TRIM(vq.submitted_by_username), ''), NULLIF(TRIM(u.full_name), ''), u.email, '') AS resolved_username,
				COALESCE(u.company_logo_url, '') AS resolved_logo_url,
				COUNT(qi.id) AS item_count,
				COUNT(rr.id) AS reconciled_count,
				COALESCE(SUM(CASE WHEN rr.match_status IN ('AutoMatched', 'HumanApproved', 'ManuallyOverridden') THEN 1 ELSE 0 END), 0) AS matched_count,
				COALESCE(SUM(CASE WHEN rr.match_status = 'PendingReview' THEN 1 ELSE 0 END), 0) AS pending_count,
				COALESCE(SUM(CASE WHEN rr.match_status = 'DiscardedOrUncataloged' THEN 1 ELSE 0 END), 0) AS discarded_count
			`).
			Joins("LEFT JOIN users AS u ON u.id = COALESCE(vq.submitted_by_user_id, vq.contractor_id) AND u.deleted_at IS NULL").
			Joins("LEFT JOIN quotation_items AS qi ON qi.vendor_quotation_id = vq.id AND qi.deleted_at IS NULL").
			Joins("LEFT JOIN reconciliation_records AS rr ON rr.quotation_item_id = qi.id AND rr.deleted_at IS NULL").
			Where("vq.procurement_project_id = ? AND vq.deleted_at IS NULL AND COALESCE(UPPER(vq.bid_status), '') <> ?", project.ID, models.QuotationStatusWithdrawn).
			Group("vq.id, u.full_name, u.email, u.company_logo_url").
			Order(orderClause).
			Scan(&aggRows).Error
	}

	if db.Dialector.Name() == "postgres" && !summaryOnly {
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			loadBOQ()
		}()
		go func() {
			defer wg.Done()
			loadAggQuotes()
		}()
		wg.Wait()
	} else {
		loadBOQ()
		loadAggQuotes()
	}

	if boqErr != nil || quoteErr != nil {
		errToWrap := boqErr
		if errToWrap == nil {
			errToWrap = quoteErr
		}
		return apperrors.Internal("Failed to load project workspace data.", errToWrap)
	}

	quotations := make([]models.VendorQuotation, 0, len(aggRows))
	for _, r := range aggRows {
		quotations = append(quotations, models.VendorQuotation{
			ID:                   r.ID,
			ProcurementProjectID: r.ProcurementProjectID,
			ContractorID:         r.ContractorID,
			SubmittedByUserID:    r.SubmittedByUserID,
			SubmittedByRole:      r.SubmittedByRole,
			SubmittedByUsername:  r.ResolvedUsername,
			VendorLogoURL:        r.ResolvedLogoURL,
			QuotationID:          r.QuotationID,
			VendorName:           r.VendorName,
			Currency:             r.Currency,
			TotalQuotedAmount:    r.TotalQuotedAmount,
			ExtractionStatus:     r.ExtractionStatus,
			BidStatus:            r.BidStatus,
			SubmissionDate:       r.SubmissionDate,
			CreatedAt:            r.CreatedAt,
			ItemCount:            r.ItemCount,
			ReconciledCount:      r.ReconciledCount,
			MatchedCount:         r.MatchedCount,
			PendingCount:         r.PendingCount,
			DiscardedCount:       r.DiscardedCount,
		})
	}

	full := *project
	full.MasterBOQItems = boqItems
	full.VendorQuotations = quotations

	return apperrors.WriteSuccess(c, fiber.StatusOK, full, messages.MsgProjectRetrieved)
}

// DeleteProject permanently deletes a tender project and all linked child records.
func DeleteProject(c *fiber.Ctx) error {
	id, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	userID, role := currentActor(c)
	project, err := services.LoadProjectForUser(config.DB, userID, role, uint(id), services.AccessOwnerOrAdmin)
	if err != nil {
		return err
	}

	err = config.DB.Transaction(func(tx *gorm.DB) error {
		pid := project.ID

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

		if err := tx.Where("project_id = ?", pid).Delete(&models.ProjectParticipant{}).Error; err != nil {
			return err
		}

		if err := tx.Where("project_id = ?", pid).Delete(&models.Notification{}).Error; err != nil {
			return err
		}

		return tx.Unscoped().Delete(project).Error
	})

	if err != nil {
		return apperrors.Internal(messages.ErrProjectDeleteFailed, err)
	}

	CreateNotification(
		userID,
		"TENDER_DELETED",
		"Tender Workspace Deleted",
		"Deleted tender "+project.ProjectID+" ("+project.Title+").",
		"/",
	)

	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{"id": project.ID}, messages.MsgProjectDeleted)
}
