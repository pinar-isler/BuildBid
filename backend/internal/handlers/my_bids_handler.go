package handlers

import (
	"strconv"
	"strings"
	"time"

	"buildbid/backend/internal/config"
	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/messages"
	"buildbid/backend/internal/models"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

// MyBidItem represents a contractor's own submitted quotation and derived tender outcome.
type MyBidItem struct {
	QuotationID        uint       `json:"quotation_id"`
	QuotationCode      string     `json:"quotation_code"`
	ProjectID          uint       `json:"project_id"`
	ProjectCode        string     `json:"project_code"`
	ProjectTitle       string     `json:"project_title"`
	Currency           string     `json:"currency"`
	TenderStatus       string     `json:"tender_status"`
	SubmissionDeadline *time.Time `json:"submission_deadline,omitempty"`
	ExtractionStatus   string     `json:"extraction_status"`
	TotalQuotedAmount  int64      `json:"total_quoted_amount"`
	SubmittedAt        time.Time  `json:"submitted_at"`
	State              string     `json:"state"`
}

func deriveContractorBidState(project models.ProcurementProject, quotation models.VendorQuotation) string {
	status := models.NormalizeProjectStatus(project.Status)
	switch status {
	case models.ProjectStatusAwarded:
		if project.AwardedQuotationID != nil && *project.AwardedQuotationID == quotation.ID {
			return "AWARDED"
		}
		return "NOT_SELECTED"
	case models.ProjectStatusClosed:
		return "UNDER_REVIEW"
	default:
		return "SUBMITTED"
	}
}

// GetMyBids returns the authenticated contractor's own quotations with derived state and pagination.
func GetMyBids(c *fiber.Ctx) error {
	return getMyBidsWithDB(config.DB, c)
}

func getMyBidsWithDB(db *gorm.DB, c *fiber.Ctx) error {
	userID, role := currentActor(c)
	if userID == 0 {
		return apperrors.New(fiber.StatusUnauthorized, apperrors.CodeAuthUnauthorized, messages.ErrUnauthorized)
	}
	if role != models.RoleContractor {
		return apperrors.New(fiber.StatusForbidden, apperrors.CodeAuthForbidden, messages.ErrForbidden)
	}

	page := 1
	if raw := strings.TrimSpace(c.Query("page")); raw != "" {
		if p, err := strconv.Atoi(raw); err == nil && p > 0 {
			page = p
		}
	}
	pageSize := 20
	if raw := strings.TrimSpace(c.Query("page_size")); raw != "" {
		if ps, err := strconv.Atoi(raw); err == nil && ps > 0 {
			if ps > 50 {
				ps = 50
			}
			pageSize = ps
		}
	}

	stateFilter := strings.ToUpper(strings.TrimSpace(c.Query("state")))
	search := strings.ToLower(strings.TrimSpace(c.Query("q")))
	projectFilter := strings.TrimSpace(c.Query("project_id"))

	var rows []models.VendorQuotation
	query := db.Preload("ProcurementProject").
		Where("(submitted_by_user_id = ? OR contractor_id = ?) AND COALESCE(UPPER(bid_status), '') <> ?", userID, userID, models.QuotationStatusWithdrawn).
		Order("created_at DESC, id DESC")

	if projectFilter != "" {
		if pid, err := strconv.ParseUint(projectFilter, 10, 64); err == nil {
			query = query.Where("procurement_project_id = ?", uint(pid))
		}
	}

	if err := query.Find(&rows).Error; err != nil {
		return apperrors.Internal("Failed to load your bids.", err)
	}

	filtered := make([]MyBidItem, 0, len(rows))
	for _, q := range rows {
		proj := q.ProcurementProject
		if search != "" {
			titleMatch := strings.Contains(strings.ToLower(proj.Title), search)
			codeMatch := strings.Contains(strings.ToLower(proj.ProjectID), search)
			if !titleMatch && !codeMatch {
				continue
			}
		}

		derived := deriveContractorBidState(proj, q)
		if stateFilter != "" && derived != stateFilter {
			continue
		}

		submittedAt := q.SubmissionDate
		if submittedAt.IsZero() {
			submittedAt = q.CreatedAt
		}

		filtered = append(filtered, MyBidItem{
			QuotationID:        q.ID,
			QuotationCode:      q.QuotationID,
			ProjectID:          proj.ID,
			ProjectCode:        proj.ProjectID,
			ProjectTitle:       proj.Title,
			Currency:           proj.Currency,
			TenderStatus:       proj.Status,
			SubmissionDeadline: proj.SubmissionDeadline,
			ExtractionStatus:   q.ExtractionStatus,
			TotalQuotedAmount:  q.TotalQuotedAmount,
			SubmittedAt:        submittedAt,
			State:              derived,
		})
	}

	total := len(filtered)
	start := (page - 1) * pageSize
	if start > total {
		start = total
	}
	end := start + pageSize
	if end > total {
		end = total
	}
	paged := filtered[start:end]

	return apperrors.WriteList(
		c,
		fiber.StatusOK,
		paged,
		fiber.Map{
			"total":     total,
			"page":      page,
			"page_size": pageSize,
		},
		messages.MsgMyBidsListed,
	)
}
