package handlers

import (
	"math"
	"strconv"
	"strings"
	"sync"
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

type reviewUnifiedRow struct {
	RowKind         string
	RowReason       string
	ItemID          *uint
	RecID           *uint
	CreatedAt       time.Time
	SortConfidence  float64
	ConfidenceScore *float64
	RawDescription  *string
	UnitOfMeasure   *string
	Quantity        *float64
	QuotedUnitPrice *int64
	QuotationID     uint
	VendorName      string
	ProjectID       uint
	ProjectCode     string
	ProjectTitle    string
	ProjectCurrency string
	MasterBOQItemID *uint
	BOQCode         *string
	BOQDescription  *string
	BOQUnit         *string
	BOQEstUnitPrice *float64
}

type reviewKindCountRow struct {
	RowKind string
	Cnt     int
}

type reviewProjectKindCountRow struct {
	ProjectID uint
	RowKind   string
	Cnt       int
}

// buildReviewQueueUnionSQL builds the database-filtered UNION ALL subquery covering
// PENDING_MATCH, UNMATCHED, and EXTRACTION_REVIEW items so filtering, counting, sorting,
// and pagination execute entirely inside SQL (PERF #8).
func buildReviewQueueUnionSQL(
	userID uint,
	role string,
	projectID *uint64,
	quotationID *uint64,
	vendorSubstr string,
	kindFilter string,
	reasonFilter string,
) (string, []any) {
	args := make([]any, 0, 16)
	parts := make([]string, 0, 2)

	includeLines := kindFilter == "" || kindFilter == "PENDING_MATCH" || kindFilter == "UNMATCHED"
	if reasonFilter == "MISSING_FIELDS" {
		includeLines = false
	}
	includeExt := kindFilter == "" || kindFilter == "EXTRACTION_REVIEW"
	if reasonFilter != "" && reasonFilter != "MISSING_FIELDS" {
		includeExt = false
	}

	if includeLines {
		var sb strings.Builder
		sb.WriteString(`
			SELECT
				CASE WHEN rr.id IS NOT NULL AND rr.match_status = 'PendingReview' THEN 'PENDING_MATCH' ELSE 'UNMATCHED' END AS row_kind,
				CASE
					WHEN rr.id IS NOT NULL AND rr.match_status = 'PendingReview' THEN
						CASE WHEN ((COALESCE(rr.confidence_score, 0) <= 1.0 AND COALESCE(rr.confidence_score, 0) < 0.70)
						        OR (COALESCE(rr.confidence_score, 0) > 1.0 AND COALESCE(rr.confidence_score, 0) < 70.0))
						     THEN 'LOW_CONFIDENCE' ELSE 'AMBIGUOUS' END
					ELSE 'UNMATCHED'
				END AS row_reason,
				qi.id AS item_id,
				rr.id AS rec_id,
				COALESCE(rr.created_at, qi.created_at) AS created_at,
				COALESCE(rr.confidence_score, 9999.0) AS sort_confidence,
				rr.confidence_score AS confidence_score,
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
				mb.id AS master_boq_item_id,
				mb.item_code AS boq_code,
				mb.description AS boq_description,
				mb.unit_of_measure AS boq_unit,
				mb.estimated_unit_price AS boq_est_unit_price
			FROM quotation_items qi
			JOIN vendor_quotations vq ON vq.id = qi.vendor_quotation_id AND vq.deleted_at IS NULL
			JOIN procurement_projects pp ON pp.id = vq.procurement_project_id AND pp.deleted_at IS NULL
			LEFT JOIN reconciliation_records rr ON rr.quotation_item_id = qi.id AND rr.deleted_at IS NULL
			LEFT JOIN master_boq_items mb ON mb.id = rr.master_boq_item_id AND mb.deleted_at IS NULL
			WHERE qi.deleted_at IS NULL
			  AND UPPER(pp.status) IN (?, ?)
			  AND (rr.id IS NULL OR rr.match_status = ? OR (rr.match_status = ? AND rr.is_human_verified = ?))
		`)
		args = append(args, models.ProjectStatusOpen, models.ProjectStatusClosed, "PendingReview", "DiscardedOrUncataloged", false)
		if role != models.RoleAdmin {
			sb.WriteString(" AND pp.owner_id = ?")
			args = append(args, userID)
		}
		if projectID != nil {
			sb.WriteString(" AND pp.id = ?")
			args = append(args, *projectID)
		}
		if quotationID != nil {
			sb.WriteString(" AND vq.id = ?")
			args = append(args, *quotationID)
		}
		if vendorSubstr != "" {
			sb.WriteString(" AND LOWER(vq.vendor_name) LIKE ?")
			args = append(args, "%"+vendorSubstr+"%")
		}
		if kindFilter == "PENDING_MATCH" {
			sb.WriteString(" AND rr.id IS NOT NULL AND rr.match_status = ?")
			args = append(args, "PendingReview")
		} else if kindFilter == "UNMATCHED" {
			sb.WriteString(" AND (rr.id IS NULL OR rr.match_status <> ?)")
			args = append(args, "PendingReview")
		}
		switch reasonFilter {
		case "LOW_CONFIDENCE":
			sb.WriteString(" AND rr.id IS NOT NULL AND rr.match_status = 'PendingReview' AND ((COALESCE(rr.confidence_score, 0) <= 1.0 AND COALESCE(rr.confidence_score, 0) < 0.70) OR (COALESCE(rr.confidence_score, 0) > 1.0 AND COALESCE(rr.confidence_score, 0) < 70.0))")
		case "AMBIGUOUS":
			sb.WriteString(" AND rr.id IS NOT NULL AND rr.match_status = 'PendingReview' AND NOT ((COALESCE(rr.confidence_score, 0) <= 1.0 AND COALESCE(rr.confidence_score, 0) < 0.70) OR (COALESCE(rr.confidence_score, 0) > 1.0 AND COALESCE(rr.confidence_score, 0) < 70.0))")
		case "UNMATCHED":
			sb.WriteString(" AND (rr.id IS NULL OR rr.match_status <> 'PendingReview')")
		}
		parts = append(parts, sb.String())
	}

	if includeExt {
		var sb strings.Builder
		sb.WriteString(`
			SELECT
				'EXTRACTION_REVIEW' AS row_kind,
				'MISSING_FIELDS' AS row_reason,
				NULL AS item_id,
				NULL AS rec_id,
				vq.created_at AS created_at,
				9999.0 AS sort_confidence,
				NULL AS confidence_score,
				NULL AS raw_description,
				NULL AS unit_of_measure,
				NULL AS quantity,
				NULL AS quoted_unit_price,
				vq.id AS quotation_id,
				vq.vendor_name AS vendor_name,
				pp.id AS project_id,
				pp.project_id AS project_code,
				pp.title AS project_title,
				pp.currency AS project_currency,
				NULL AS master_boq_item_id,
				NULL AS boq_code,
				NULL AS boq_description,
				NULL AS boq_unit,
				NULL AS boq_est_unit_price
			FROM vendor_quotations vq
			JOIN procurement_projects pp ON pp.id = vq.procurement_project_id AND pp.deleted_at IS NULL
			WHERE vq.deleted_at IS NULL
			  AND vq.extraction_status = ?
			  AND UPPER(pp.status) IN (?, ?)
		`)
		args = append(args, "NeedsReview", models.ProjectStatusOpen, models.ProjectStatusClosed)
		if role != models.RoleAdmin {
			sb.WriteString(" AND pp.owner_id = ?")
			args = append(args, userID)
		}
		if projectID != nil {
			sb.WriteString(" AND pp.id = ?")
			args = append(args, *projectID)
		}
		if quotationID != nil {
			sb.WriteString(" AND vq.id = ?")
			args = append(args, *quotationID)
		}
		if vendorSubstr != "" {
			sb.WriteString(" AND LOWER(vq.vendor_name) LIKE ?")
			args = append(args, "%"+vendorSubstr+"%")
		}
		parts = append(parts, sb.String())
	}

	if len(parts) == 0 {
		return "", nil
	}
	return strings.Join(parts, " UNION ALL "), args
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

	db = db.WithContext(c.UserContext())

	var projectFilterPtr *uint64
	if raw := strings.TrimSpace(c.Query("project_id")); raw != "" {
		if parsed, err := strconv.ParseUint(raw, 10, 64); err == nil {
			projectFilterPtr = &parsed
		} else {
			zero := uint64(0)
			projectFilterPtr = &zero
		}
	}
	var quotationFilterPtr *uint64
	if raw := strings.TrimSpace(c.Query("quotation_id")); raw != "" {
		if parsed, err := strconv.ParseUint(raw, 10, 64); err == nil {
			quotationFilterPtr = &parsed
		} else {
			zero := uint64(0)
			quotationFilterPtr = &zero
		}
	}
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

	countsByKind := map[string]int{
		"PENDING_MATCH":     0,
		"UNMATCHED":         0,
		"EXTRACTION_REVIEW": 0,
	}

	unionSQL, unionArgs := buildReviewQueueUnionSQL(userID, role, projectFilterPtr, quotationFilterPtr, vendorFilter, kindFilter, reasonFilter)
	if unionSQL == "" {
		return apperrors.WriteList(
			c,
			fiber.StatusOK,
			[]ReviewQueueItem{},
			fiber.Map{
				"total":          0,
				"counts_by_kind": countsByKind,
				"page":           page,
				"page_size":      pageSize,
			},
			messages.MsgReviewQueueListed,
		)
	}

	orderBy := "created_at ASC, quotation_id ASC"
	if sortParam == "confidence_asc" {
		orderBy = "sort_confidence ASC, created_at ASC, quotation_id ASC"
	}

	// Query 1: SQL COUNT + GROUP BY kind across filtered result set.
	// Query 2: SQL ORDER BY + LIMIT/OFFSET for the requested page only.
	countSQL := "SELECT row_kind, COUNT(*) AS cnt FROM (" + unionSQL + ") AS rq GROUP BY row_kind"
	pageSQL := "SELECT * FROM (" + unionSQL + ") AS rq ORDER BY " + orderBy + " LIMIT ? OFFSET ?"
	pageArgs := append(append([]any{}, unionArgs...), pageSize, (page-1)*pageSize)

	var kindRows []reviewKindCountRow
	var pageRows []reviewUnifiedRow
	var countErr, pageErr error

	if db.Dialector.Name() == "postgres" {
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			countErr = db.Raw(countSQL, unionArgs...).Scan(&kindRows).Error
		}()
		go func() {
			defer wg.Done()
			pageErr = db.Raw(pageSQL, pageArgs...).Scan(&pageRows).Error
		}()
		wg.Wait()
	} else {
		countErr = db.Raw(countSQL, unionArgs...).Scan(&kindRows).Error
		if countErr == nil {
			pageErr = db.Raw(pageSQL, pageArgs...).Scan(&pageRows).Error
		}
	}
	if countErr != nil {
		return apperrors.Internal("Failed to count review queue.", countErr)
	}
	if pageErr != nil {
		return apperrors.Internal("Failed to load review queue.", pageErr)
	}

	total := 0
	for _, kr := range kindRows {
		countsByKind[kr.RowKind] = kr.Cnt
		total += kr.Cnt
	}

	paged := make([]ReviewQueueItem, 0, len(pageRows))
	for _, r := range pageRows {
		if r.RowKind == "EXTRACTION_REVIEW" {
			paged = append(paged, ReviewQueueItem{
				ID:     "ext:" + strconv.FormatUint(uint64(r.QuotationID), 10),
				Kind:   "EXTRACTION_REVIEW",
				Reason: "MISSING_FIELDS",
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
				UnavailableFields: []string{"line_items_or_totals"},
				CreatedAt:         r.CreatedAt,
			})
			continue
		}

		idStr := "item:"
		if r.ItemID != nil {
			idStr += strconv.FormatUint(uint64(*r.ItemID), 10)
		}
		if r.RowKind == "PENDING_MATCH" && r.RecID != nil {
			idStr = "rec:" + strconv.FormatUint(uint64(*r.RecID), 10)
		}

		var boqRef *ReviewQueueBOQRef
		var priceDiff *float64
		quotedUnitPrice := int64(0)
		if r.QuotedUnitPrice != nil {
			quotedUnitPrice = *r.QuotedUnitPrice
		}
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
				diff := (float64(quotedUnitPrice-estMinor) / float64(estMinor)) * 100.0
				rounded := math.Round(diff*100) / 100
				priceDiff = &rounded
			}
		}

		qty := 0.0
		if r.Quantity != nil {
			qty = *r.Quantity
		}
		paged = append(paged, ReviewQueueItem{
			ID:               idStr,
			ReconciliationID: r.RecID,
			QuotationItemID:  r.ItemID,
			Kind:             r.RowKind,
			Reason:           r.RowReason,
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
				Description:    derefStr(r.RawDescription),
				Unit:           derefStr(r.UnitOfMeasure),
				Quantity:       qty,
				UnitPriceMinor: quotedUnitPrice,
			},
			SuggestedBOQ:     boqRef,
			Confidence:       r.ConfidenceScore,
			PriceDiffPercent: priceDiff,
			CreatedAt:        r.CreatedAt,
		})
	}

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

// GetReviewQueueSummary returns counts (total, by_kind, by_project) using pure SQL COUNT + GROUP BY (PERF #8).
func GetReviewQueueSummary(c *fiber.Ctx) error {
	return getReviewQueueSummaryWithDB(config.DB, c)
}

func getReviewQueueSummaryWithDB(db *gorm.DB, c *fiber.Ctx) error {
	userID, role := currentActor(c)
	if role != models.RoleLandowner && role != models.RoleAdmin {
		return apperrors.New(fiber.StatusForbidden, apperrors.CodeAuthForbidden, messages.ErrForbidden)
	}

	db = db.WithContext(c.UserContext())

	lineArgs := []any{models.ProjectStatusOpen, models.ProjectStatusClosed, "PendingReview", "DiscardedOrUncataloged", false}
	lineOwnerClause := ""
	if role != models.RoleAdmin {
		lineOwnerClause = " AND pp.owner_id = ?"
		lineArgs = append(lineArgs, userID)
	}
	lineSQL := `
		SELECT
			pp.id AS project_id,
			CASE WHEN rr.id IS NOT NULL AND rr.match_status = 'PendingReview' THEN 'PENDING_MATCH' ELSE 'UNMATCHED' END AS row_kind,
			COUNT(*) AS cnt
		FROM quotation_items qi
		JOIN vendor_quotations vq ON vq.id = qi.vendor_quotation_id AND vq.deleted_at IS NULL
		JOIN procurement_projects pp ON pp.id = vq.procurement_project_id AND pp.deleted_at IS NULL
		LEFT JOIN reconciliation_records rr ON rr.quotation_item_id = qi.id AND rr.deleted_at IS NULL
		WHERE qi.deleted_at IS NULL
		  AND UPPER(pp.status) IN (?, ?)
		  AND (rr.id IS NULL OR rr.match_status = ? OR (rr.match_status = ? AND rr.is_human_verified = ?))` + lineOwnerClause + `
		GROUP BY pp.id, CASE WHEN rr.id IS NOT NULL AND rr.match_status = 'PendingReview' THEN 'PENDING_MATCH' ELSE 'UNMATCHED' END`

	extArgs := []any{"NeedsReview", models.ProjectStatusOpen, models.ProjectStatusClosed}
	extOwnerClause := ""
	if role != models.RoleAdmin {
		extOwnerClause = " AND pp.owner_id = ?"
		extArgs = append(extArgs, userID)
	}
	extSQL := `
		SELECT
			pp.id AS project_id,
			'EXTRACTION_REVIEW' AS row_kind,
			COUNT(*) AS cnt
		FROM vendor_quotations vq
		JOIN procurement_projects pp ON pp.id = vq.procurement_project_id AND pp.deleted_at IS NULL
		WHERE vq.deleted_at IS NULL
		  AND vq.extraction_status = ?
		  AND UPPER(pp.status) IN (?, ?)` + extOwnerClause + `
		GROUP BY pp.id`

	var lineCounts []reviewProjectKindCountRow
	var extCounts []reviewProjectKindCountRow
	var lineErr, extErr error

	if db.Dialector.Name() == "postgres" {
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			lineErr = db.Raw(lineSQL, lineArgs...).Scan(&lineCounts).Error
		}()
		go func() {
			defer wg.Done()
			extErr = db.Raw(extSQL, extArgs...).Scan(&extCounts).Error
		}()
		wg.Wait()
	} else {
		lineErr = db.Raw(lineSQL, lineArgs...).Scan(&lineCounts).Error
		if lineErr == nil {
			extErr = db.Raw(extSQL, extArgs...).Scan(&extCounts).Error
		}
	}

	if lineErr != nil {
		return apperrors.Internal("Failed to load review queue summary.", lineErr)
	}
	if extErr != nil {
		return apperrors.Internal("Failed to load review queue summary.", extErr)
	}

	byKind := map[string]int{
		"PENDING_MATCH":     0,
		"UNMATCHED":         0,
		"EXTRACTION_REVIEW": 0,
	}
	byProject := make(map[string]int)
	total := 0

	for _, row := range append(lineCounts, extCounts...) {
		byKind[row.RowKind] += row.Cnt
		pid := strconv.FormatUint(uint64(row.ProjectID), 10)
		byProject[pid] += row.Cnt
		total += row.Cnt
	}

	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{
		"total":      total,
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
