package handlers

import (
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"buildbid/backend/internal/config"
	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/messages"
	"buildbid/backend/internal/models"
	"buildbid/backend/internal/services"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

type ReviewQueueProjectRef struct {
	ID    uint   `json:"id"`
	Title string `json:"title"`
	Code  string `json:"code"`
}

type ReviewQueueQuotationRef struct {
	ID         uint   `json:"id"`
	VendorName string `json:"vendor_name"`
	Currency   string `json:"currency"`
}

type ReviewQueueVendorLine struct {
	Description    string  `json:"description"`
	Unit           string  `json:"unit"`
	Quantity       float64 `json:"quantity"`
	UnitPriceMinor int64   `json:"unit_price_minor"`
}

type ReviewQueueBOQRef struct {
	ID                      uint   `json:"id"`
	Code                    string `json:"code"`
	Description             string `json:"description"`
	Unit                    string `json:"unit"`
	EstimatedUnitPriceMinor int64  `json:"estimated_unit_price_minor"`
}

type ReviewQueueItem struct {
	ID                string                  `json:"id"`
	ReconciliationID  *uint                   `json:"reconciliation_id,omitempty"`
	QuotationItemID   *uint                   `json:"quotation_item_id,omitempty"`
	Kind              string                  `json:"kind"`
	Reason            string                  `json:"reason"`
	Project           ReviewQueueProjectRef   `json:"project"`
	Quotation         ReviewQueueQuotationRef `json:"quotation"`
	VendorLine        *ReviewQueueVendorLine  `json:"vendor_line,omitempty"`
	SuggestedBOQ      *ReviewQueueBOQRef      `json:"suggested_boq,omitempty"`
	Confidence        *float64                `json:"confidence,omitempty"`
	PriceDiffPercent  *float64                `json:"price_diff_percent,omitempty"`
	UnavailableFields []string                `json:"unavailable_fields,omitempty"`
	CreatedAt         time.Time               `json:"created_at"`
}

type reviewLineJoinRow struct {
	ItemID          uint
	ItemCreatedAt   time.Time
	RawDescription  string
	UnitOfMeasure   string
	Quantity        float64
	QuotedUnitPrice int64
	QuotationID     uint
	VendorName      string
	ProjectID       uint
	ProjectCode     string
	ProjectTitle    string
	ProjectCurrency string
	RecID           *uint
	RecCreatedAt    *time.Time
	MatchStatus     *string
	ConfidenceScore *float64
	IsHumanVerified *bool
	MasterBOQItemID *uint
	BOQCode         *string
	BOQDescription  *string
	BOQUnit         *string
	BOQEstUnitPrice *float64
}

type reviewExtractionJoinRow struct {
	QuotationID     uint
	VendorName      string
	CreatedAt       time.Time
	ProjectID       uint
	ProjectCode     string
	ProjectTitle    string
	ProjectCurrency string
}

func loadReviewQueueItems(db *gorm.DB, userID uint, role string) ([]ReviewQueueItem, error) {
	items := make([]ReviewQueueItem, 0)

	// 1. Joined query for PENDING_MATCH and UNMATCHED quotation lines in OPEN/CLOSED tenders.
	lineQuery := db.Table("quotation_items qi").
		Select(`
			qi.id AS item_id,
			qi.created_at AS item_created_at,
			qi.raw_description AS raw_description,
			qi.unit_of_measure AS unit_of_measure,
			qi.quantity AS quantity,
			qi.quoted_unit_price AS quoted_unit_price,
			vq.id AS quotation_id,
			vq.vendor_name AS vendor_name,
			pp.id AS project_id,
			pp.project_id AS project_code,
			pp.title AS project_title,
			pp.currency AS project_currency,
			rr.id AS rec_id,
			rr.created_at AS rec_created_at,
			rr.match_status AS match_status,
			rr.confidence_score AS confidence_score,
			rr.is_human_verified AS is_human_verified,
			mb.id AS master_boq_item_id,
			mb.item_code AS boq_code,
			mb.description AS boq_description,
			mb.unit_of_measure AS boq_unit,
			mb.estimated_unit_price AS boq_est_unit_price
		`).
		Joins("JOIN vendor_quotations vq ON vq.id = qi.vendor_quotation_id AND vq.deleted_at IS NULL").
		Joins("JOIN procurement_projects pp ON pp.id = vq.procurement_project_id AND pp.deleted_at IS NULL").
		Joins("LEFT JOIN reconciliation_records rr ON rr.quotation_item_id = qi.id AND rr.deleted_at IS NULL").
		Joins("LEFT JOIN master_boq_items mb ON mb.id = rr.master_boq_item_id AND mb.deleted_at IS NULL").
		Where("qi.deleted_at IS NULL").
		Where("UPPER(pp.status) IN ?", []string{models.ProjectStatusOpen, models.ProjectStatusClosed}).
		Where("(rr.id IS NULL OR rr.match_status = ? OR (rr.match_status = ? AND rr.is_human_verified = ?))",
			"PendingReview", "DiscardedOrUncataloged", false)

	if role != models.RoleAdmin {
		lineQuery = lineQuery.Where("pp.owner_id = ?", userID)
	}

	var lineRows []reviewLineJoinRow
	if err := lineQuery.Scan(&lineRows).Error; err != nil {
		return nil, err
	}

	for _, r := range lineRows {
		kind := "UNMATCHED"
		reason := "UNMATCHED"
		idStr := "item:" + strconv.FormatUint(uint64(r.ItemID), 10)
		createdAt := r.ItemCreatedAt

		if r.RecID != nil && r.MatchStatus != nil && *r.MatchStatus == "PendingReview" {
			kind = "PENDING_MATCH"
			idStr = "rec:" + strconv.FormatUint(uint64(*r.RecID), 10)
			if r.RecCreatedAt != nil && !r.RecCreatedAt.IsZero() {
				createdAt = *r.RecCreatedAt
			}
			conf := 0.0
			if r.ConfidenceScore != nil {
				conf = *r.ConfidenceScore
			}
			// Handle either 0..1 or 0..100 confidence scale
			if (conf <= 1.0 && conf < 0.70) || (conf > 1.0 && conf < 70.0) {
				reason = "LOW_CONFIDENCE"
			} else {
				reason = "AMBIGUOUS"
			}
		}

		var boqRef *ReviewQueueBOQRef
		var priceDiff *float64
		if r.MasterBOQItemID != nil && *r.MasterBOQItemID > 0 && r.BOQCode != nil {
			estMinor := int64(0)
			if r.BOQEstUnitPrice != nil {
				estMinor = int64(math.Round(*r.BOQEstUnitPrice * 100.0))
			}
			boqRef = &ReviewQueueBOQRef{
				ID:                      *r.MasterBOQItemID,
				Code:                    *r.BOQCode,
				Description:             derefStr(r.BOQDescription),
				Unit:                    derefStr(r.BOQUnit),
				EstimatedUnitPriceMinor: estMinor,
			}
			if estMinor > 0 {
				diff := (float64(r.QuotedUnitPrice-estMinor) / float64(estMinor)) * 100.0
				rounded := math.Round(diff*100) / 100
				priceDiff = &rounded
			}
		}

		qItemID := r.ItemID
		items = append(items, ReviewQueueItem{
			ID:               idStr,
			ReconciliationID: r.RecID,
			QuotationItemID:  &qItemID,
			Kind:             kind,
			Reason:           reason,
			Project: ReviewQueueProjectRef{
				ID:    r.ProjectID,
				Title: r.ProjectTitle,
				Code:  r.ProjectCode,
			},
			Quotation: ReviewQueueQuotationRef{
				ID:         r.QuotationID,
				VendorName: r.VendorName,
				Currency:   r.ProjectCurrency,
			},
			VendorLine: &ReviewQueueVendorLine{
				Description:    r.RawDescription,
				Unit:           r.UnitOfMeasure,
				Quantity:       r.Quantity,
				UnitPriceMinor: r.QuotedUnitPrice,
			},
			SuggestedBOQ:     boqRef,
			Confidence:       r.ConfidenceScore,
			PriceDiffPercent: priceDiff,
			CreatedAt:        createdAt,
		})
	}

	// 2. Joined query for EXTRACTION_REVIEW quotations in OPEN/CLOSED tenders.
	extQuery := db.Table("vendor_quotations vq").
		Select(`
			vq.id AS quotation_id,
			vq.vendor_name AS vendor_name,
			vq.created_at AS created_at,
			pp.id AS project_id,
			pp.project_id AS project_code,
			pp.title AS project_title,
			pp.currency AS project_currency
		`).
		Joins("JOIN procurement_projects pp ON pp.id = vq.procurement_project_id AND pp.deleted_at IS NULL").
		Where("vq.deleted_at IS NULL AND vq.extraction_status = ?", "NeedsReview").
		Where("UPPER(pp.status) IN ?", []string{models.ProjectStatusOpen, models.ProjectStatusClosed})

	if role != models.RoleAdmin {
		extQuery = extQuery.Where("pp.owner_id = ?", userID)
	}

	var extRows []reviewExtractionJoinRow
	if err := extQuery.Scan(&extRows).Error; err != nil {
		return nil, err
	}

	for _, er := range extRows {
		items = append(items, ReviewQueueItem{
			ID:     "ext:" + strconv.FormatUint(uint64(er.QuotationID), 10),
			Kind:   "EXTRACTION_REVIEW",
			Reason: "MISSING_FIELDS",
			Project: ReviewQueueProjectRef{
				ID:    er.ProjectID,
				Title: er.ProjectTitle,
				Code:  er.ProjectCode,
			},
			Quotation: ReviewQueueQuotationRef{
				ID:         er.QuotationID,
				VendorName: er.VendorName,
				Currency:   er.ProjectCurrency,
			},
			UnavailableFields: []string{"line_items_or_totals"},
			CreatedAt:         er.CreatedAt,
		})
	}

	return items, nil
}

func derefStr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// GetReviewQueue returns filtered, sorted, paginated review items for owned OPEN/CLOSED tenders.
func GetReviewQueue(c *fiber.Ctx) error {
	return getReviewQueueWithDB(config.DB, c)
}

func getReviewQueueWithDB(db *gorm.DB, c *fiber.Ctx) error {
	userID, role := currentActor(c)
	if role != models.RoleLandowner && role != models.RoleAdmin {
		return apperrors.New(fiber.StatusForbidden, apperrors.CodeAuthForbidden, messages.ErrForbidden)
	}

	allItems, err := loadReviewQueueItems(db, userID, role)
	if err != nil {
		return apperrors.Internal("Failed to load review queue.", err)
	}

	projectFilter := strings.TrimSpace(c.Query("project_id"))
	quotationFilter := strings.TrimSpace(c.Query("quotation_id"))
	kindFilter := strings.ToUpper(strings.TrimSpace(c.Query("kind")))
	reasonFilter := strings.ToUpper(strings.TrimSpace(c.Query("reason")))
	vendorFilter := strings.ToLower(strings.TrimSpace(c.Query("vendor")))
	sortParam := strings.ToLower(strings.TrimSpace(c.Query("sort")))

	page := 1
	if raw := strings.TrimSpace(c.Query("page")); raw != "" {
		if p, err := strconv.Atoi(raw); err == nil && p > 0 {
			page = p
		}
	}
	pageSize := 25
	if raw := strings.TrimSpace(c.Query("page_size")); raw != "" {
		if ps, err := strconv.Atoi(raw); err == nil && ps > 0 {
			if ps > 100 {
				ps = 100
			}
			pageSize = ps
		}
	}

	filtered := make([]ReviewQueueItem, 0, len(allItems))
	countsByKind := map[string]int{
		"PENDING_MATCH":     0,
		"UNMATCHED":         0,
		"EXTRACTION_REVIEW": 0,
	}

	for _, it := range allItems {
		if projectFilter != "" && strconv.FormatUint(uint64(it.Project.ID), 10) != projectFilter {
			continue
		}
		if quotationFilter != "" && strconv.FormatUint(uint64(it.Quotation.ID), 10) != quotationFilter {
			continue
		}
		if kindFilter != "" && it.Kind != kindFilter {
			continue
		}
		if reasonFilter != "" && it.Reason != reasonFilter {
			continue
		}
		if vendorFilter != "" && !strings.Contains(strings.ToLower(it.Quotation.VendorName), vendorFilter) {
			continue
		}
		countsByKind[it.Kind]++
		filtered = append(filtered, it)
	}

	if sortParam == "confidence_asc" {
		sort.SliceStable(filtered, func(i, j int) bool {
			ci := 9999.0
			cj := 9999.0
			if filtered[i].Confidence != nil {
				ci = *filtered[i].Confidence
			}
			if filtered[j].Confidence != nil {
				cj = *filtered[j].Confidence
			}
			if ci == cj {
				return filtered[i].CreatedAt.Before(filtered[j].CreatedAt)
			}
			return ci < cj
		})
	} else {
		sort.SliceStable(filtered, func(i, j int) bool {
			return filtered[i].CreatedAt.Before(filtered[j].CreatedAt)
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
			"total":          total,
			"counts_by_kind": countsByKind,
			"page":           page,
			"page_size":      pageSize,
		},
		messages.MsgReviewQueueListed,
	)
}

// GetReviewQueueSummary returns counts (total, by_kind, by_project) for nav and tender badges.
func GetReviewQueueSummary(c *fiber.Ctx) error {
	return getReviewQueueSummaryWithDB(config.DB, c)
}

func getReviewQueueSummaryWithDB(db *gorm.DB, c *fiber.Ctx) error {
	userID, role := currentActor(c)
	if role != models.RoleLandowner && role != models.RoleAdmin {
		return apperrors.New(fiber.StatusForbidden, apperrors.CodeAuthForbidden, messages.ErrForbidden)
	}

	items, err := loadReviewQueueItems(db, userID, role)
	if err != nil {
		return apperrors.Internal("Failed to load review queue summary.", err)
	}

	byKind := map[string]int{
		"PENDING_MATCH":     0,
		"UNMATCHED":         0,
		"EXTRACTION_REVIEW": 0,
	}
	byProject := make(map[string]int)

	for _, it := range items {
		byKind[it.Kind]++
		pid := strconv.FormatUint(uint64(it.Project.ID), 10)
		byProject[pid]++
	}

	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{
		"total":      len(items),
		"by_kind":    byKind,
		"by_project": byProject,
	}, messages.MsgReviewQueueSummary)
}

type reviewQueueActionInput struct {
	ReconciliationID uint   `json:"reconciliation_id"`
	Action           string `json:"action"`
	MasterBOQItemID  *uint  `json:"master_boq_item_id"`
}

type reviewQueueActionsRequest struct {
	Actions []reviewQueueActionInput `json:"actions"`
}

type reviewQueueActionResult struct {
	ID        uint   `json:"id"`
	OK        bool   `json:"ok"`
	ErrorCode string `json:"error_code,omitempty"`
	Message   string `json:"message,omitempty"`
}

// PostReviewQueueActions processes up to 100 reconciliation decisions independently.
func PostReviewQueueActions(c *fiber.Ctx) error {
	return postReviewQueueActionsWithDB(config.DB, c)
}

func postReviewQueueActionsWithDB(db *gorm.DB, c *fiber.Ctx) error {
	userID, role := currentActor(c)
	if role != models.RoleLandowner && role != models.RoleAdmin {
		return apperrors.New(fiber.StatusForbidden, apperrors.CodeAuthForbidden, messages.ErrForbidden)
	}

	var req reviewQueueActionsRequest
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}
	if len(req.Actions) == 0 {
		return apperrors.BadRequest("At least one action is required.")
	}
	if len(req.Actions) > 100 {
		return apperrors.BadRequest("At most 100 actions are allowed per request.")
	}

	results := make([]reviewQueueActionResult, 0, len(req.Actions))
	for _, act := range req.Actions {
		_, appErr := services.ApplyReconciliationAction(
			db,
			act.ReconciliationID,
			act.Action,
			act.MasterBOQItemID,
			userID,
			role,
		)
		if appErr != nil {
			results = append(results, reviewQueueActionResult{
				ID:        act.ReconciliationID,
				OK:        false,
				ErrorCode: appErr.Code,
				Message:   appErr.Message,
			})
			continue
		}
		results = append(results, reviewQueueActionResult{
			ID: act.ReconciliationID,
			OK: true,
		})
	}

	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{
		"results": results,
	}, messages.MsgReviewQueueActionsDone)
}
