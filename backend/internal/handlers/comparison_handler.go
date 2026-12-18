package handlers

import (
	"math"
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

type VendorCell struct {
	QuotationID     uint    `json:"quotation_id"`
	VendorName      string  `json:"vendor_name"`
	QuotedUnitPrice float64 `json:"quoted_unit_price"`
	Quantity        float64 `json:"quantity"`
	LineTotal       float64 `json:"line_total"`
	VariancePercent float64 `json:"variance_percent"`
	IsLowest        bool    `json:"is_lowest"`
	IsOmitted       bool    `json:"is_omitted"`
	IsPending       bool    `json:"is_pending"`
	IsTaxIncluded   bool    `json:"is_tax_included"`
	HasMixedTax     bool    `json:"has_mixed_tax,omitempty"`
	Status          string  `json:"status"` // "matched", "pending", or "omitted"
}

type MatrixRow struct {
	MasterBOQItemID    uint         `json:"master_boq_item_id"`
	ItemCode           string       `json:"item_code"`
	Description        string       `json:"description"`
	UnitOfMeasure      string       `json:"unit_of_measure"`
	EstimatedQuantity  float64      `json:"estimated_quantity"`
	EstimatedUnitPrice float64      `json:"estimated_unit_price"`
	BaselineLineTotal  float64      `json:"baseline_line_total"`
	VendorBids         []VendorCell `json:"vendor_bids"`
}

type VendorSummary struct {
	QuotationID          uint    `json:"quotation_id"`
	VendorName           string  `json:"vendor_name"`
	TotalEvaluatedAmount float64 `json:"total_evaluated_amount"`
	VariancePercent      float64 `json:"variance_percent"`
	OmittedItemCount     int     `json:"omitted_item_count"`
	PendingItemCount     int     `json:"pending_item_count"`
	MatchedItemCount     int     `json:"matched_item_count"`
	CoveragePct          float64 `json:"coverage_pct"`
	TaxMode              string  `json:"tax_mode"` // "included", "excluded", "mixed", or "none"
	Currency             string  `json:"currency"`
	CurrencyMismatch     bool    `json:"currency_mismatch"`
}

type matrixJoinedLine struct {
	QuotationID     uint
	MasterBOQItemID uint
	Quantity        float64
	QuotedUnitPrice int64
	IsTaxIncluded   bool
	MatchStatus     string
}

// ComputeComparisonMatrix builds the deterministic comparison matrix with 3 bounded queries
// (BOQ items, quotation headers, and 1 joined query for approved + pending matches).
func ComputeComparisonMatrix(db *gorm.DB, project *models.ProcurementProject) (fiber.Map, error) {
	var boqItems []models.MasterBOQItem
	if err := db.
		Select("id, item_code, description, unit_of_measure, estimated_quantity, estimated_unit_price").
		Where("procurement_project_id = ?", project.ID).
		Find(&boqItems).Error; err != nil {
		return nil, err
	}

	var quotations []models.VendorQuotation
	if err := db.
		Select("id, vendor_name").
		Where("procurement_project_id = ?", project.ID).
		Order("created_at DESC, id DESC").
		Find(&quotations).Error; err != nil {
		return nil, err
	}

	var joinedLines []matrixJoinedLine
	if len(quotations) > 0 && len(boqItems) > 0 {
		if err := db.Table("quotation_items qi").
			Select("qi.vendor_quotation_id AS quotation_id, rr.master_boq_item_id AS master_boq_item_id, qi.quantity AS quantity, qi.quoted_unit_price AS quoted_unit_price, qi.is_tax_included AS is_tax_included, rr.match_status AS match_status").
			Joins("JOIN vendor_quotations vq ON vq.id = qi.vendor_quotation_id AND vq.deleted_at IS NULL").
			Joins("JOIN reconciliation_records rr ON rr.quotation_item_id = qi.id AND rr.deleted_at IS NULL").
			Where("vq.procurement_project_id = ? AND qi.deleted_at IS NULL", project.ID).
			Where("rr.match_status IN ?", []string{"AutoMatched", "HumanApproved", "ManuallyOverridden", "PendingReview"}).
			Scan(&joinedLines).Error; err != nil {
			return nil, err
		}
	}

	matchMap := make(map[uint]map[uint][]matrixJoinedLine, len(quotations))
	pendingMap := make(map[uint]map[uint]bool, len(quotations))
	for _, q := range quotations {
		matchMap[q.ID] = make(map[uint][]matrixJoinedLine)
		pendingMap[q.ID] = make(map[uint]bool)
	}
	for _, line := range joinedLines {
		if line.MatchStatus == "PendingReview" {
			if p, ok := pendingMap[line.QuotationID]; ok {
				p[line.MasterBOQItemID] = true
			}
			continue
		}
		if m, ok := matchMap[line.QuotationID]; ok {
			m[line.MasterBOQItemID] = append(m[line.MasterBOQItemID], line)
		}
	}

	rows := make([]MatrixRow, 0, len(boqItems))
	vendorTotals := make(map[uint]float64, len(quotations))
	vendorOmitted := make(map[uint]int, len(quotations))
	vendorPending := make(map[uint]int, len(quotations))
	vendorMatched := make(map[uint]int, len(quotations))
	vendorSawTaxIncl := make(map[uint]bool, len(quotations))
	vendorSawTaxExcl := make(map[uint]bool, len(quotations))
	baselineTotal := 0.0

	for _, boq := range boqItems {
		baselineLineTotal := boq.EstimatedQuantity * boq.EstimatedUnitPrice
		baselineTotal += baselineLineTotal

		row := MatrixRow{
			MasterBOQItemID:    boq.ID,
			ItemCode:           boq.ItemCode,
			Description:        boq.Description,
			UnitOfMeasure:      boq.UnitOfMeasure,
			EstimatedQuantity:  boq.EstimatedQuantity,
			EstimatedUnitPrice: boq.EstimatedUnitPrice,
			BaselineLineTotal:  math.Round(baselineLineTotal*100) / 100,
			VendorBids:         make([]VendorCell, 0, len(quotations)),
		}

		minPrice := math.MaxFloat64
		hasValidBid := false

		for _, q := range quotations {
			items, exists := matchMap[q.ID][boq.ID]
			if !exists || len(items) == 0 {
				if pendingMap[q.ID][boq.ID] {
					vendorPending[q.ID]++
					row.VendorBids = append(row.VendorBids, VendorCell{
						QuotationID: q.ID,
						VendorName:  q.VendorName,
						IsPending:   true,
						Status:      "pending",
					})
				} else {
					vendorOmitted[q.ID]++
					row.VendorBids = append(row.VendorBids, VendorCell{
						QuotationID: q.ID,
						VendorName:  q.VendorName,
						IsOmitted:   true,
						Status:      "omitted",
					})
				}
				continue
			}

			totalQty := 0.0
			lineTotal := 0.0
			sawIncl := false
			sawExcl := false
			for _, it := range items {
				unitPriceMajor := float64(it.QuotedUnitPrice) / 100.0
				totalQty += it.Quantity
				lineTotal += it.Quantity * unitPriceMajor
				if it.IsTaxIncluded {
					sawIncl = true
					vendorSawTaxIncl[q.ID] = true
				} else {
					sawExcl = true
					vendorSawTaxExcl[q.ID] = true
				}
			}
			vendorMatched[q.ID]++

			avgUnitPrice := 0.0
			if totalQty > 0 {
				avgUnitPrice = lineTotal / totalQty
			}
			roundedUnitPrice := math.Round(avgUnitPrice*100) / 100

			vendorTotals[q.ID] += lineTotal

			variancePct := 0.0
			if boq.EstimatedUnitPrice > 0 {
				variancePct = ((avgUnitPrice - boq.EstimatedUnitPrice) / boq.EstimatedUnitPrice) * 100.0
			}

			if roundedUnitPrice < minPrice {
				minPrice = roundedUnitPrice
				hasValidBid = true
			}

			row.VendorBids = append(row.VendorBids, VendorCell{
				QuotationID:     q.ID,
				VendorName:      q.VendorName,
				QuotedUnitPrice: roundedUnitPrice,
				Quantity:        math.Round(totalQty*100) / 100,
				LineTotal:       math.Round(lineTotal*100) / 100,
				VariancePercent: math.Round(variancePct*100) / 100,
				IsOmitted:       false,
				IsTaxIncluded:   sawIncl && !sawExcl,
				HasMixedTax:     sawIncl && sawExcl,
				Status:          "matched",
			})
		}

		if hasValidBid {
			for i := range row.VendorBids {
				if row.VendorBids[i].Status == "matched" && math.Abs(row.VendorBids[i].QuotedUnitPrice-minPrice) < 0.005 {
					row.VendorBids[i].IsLowest = true
				}
			}
		}

		rows = append(rows, row)
	}

	totalBOQ := len(boqItems)
	projCurrency := strings.ToUpper(strings.TrimSpace(project.Currency))
	if projCurrency == "" {
		projCurrency = "TRY"
	}
	hasMixedTaxAcrossVendors := false
	seenVendorTaxModes := make(map[string]bool)

	summaries := make([]VendorSummary, 0, len(quotations))
	for _, q := range quotations {
		tot := vendorTotals[q.ID]
		variancePct := 0.0
		if baselineTotal > 0 {
			variancePct = ((tot - baselineTotal) / baselineTotal) * 100.0
		}
		coveragePct := 0.0
		if totalBOQ > 0 {
			coveragePct = math.Round((float64(vendorMatched[q.ID])/float64(totalBOQ))*1000) / 10
		}
		taxMode := "none"
		switch {
		case vendorSawTaxIncl[q.ID] && vendorSawTaxExcl[q.ID]:
			taxMode = "mixed"
			hasMixedTaxAcrossVendors = true
		case vendorSawTaxIncl[q.ID]:
			taxMode = "included"
			seenVendorTaxModes["included"] = true
		case vendorSawTaxExcl[q.ID]:
			taxMode = "excluded"
			seenVendorTaxModes["excluded"] = true
		}
		summaries = append(summaries, VendorSummary{
			QuotationID:          q.ID,
			VendorName:           q.VendorName,
			TotalEvaluatedAmount: math.Round(tot*100) / 100,
			VariancePercent:      math.Round(variancePct*100) / 100,
			OmittedItemCount:     vendorOmitted[q.ID],
			PendingItemCount:     vendorPending[q.ID],
			MatchedItemCount:     vendorMatched[q.ID],
			CoveragePct:          coveragePct,
			TaxMode:              taxMode,
			Currency:             projCurrency,
			CurrencyMismatch:     false,
		})
	}
	if seenVendorTaxModes["included"] && seenVendorTaxModes["excluded"] {
		hasMixedTaxAcrossVendors = true
	}

	return fiber.Map{
		"project_id":           project.ID,
		"project_title":        project.Title,
		"project_status":       project.Status,
		"awarded_quotation_id": project.AwardedQuotationID,
		"currency":             projCurrency,
		"has_mixed_tax":        hasMixedTaxAcrossVendors,
		"total_boq_items":      totalBOQ,
		"baseline_total":       math.Round(baselineTotal*100) / 100,
		"rows":                 rows,
		"vendor_summaries":     summaries,
	}, nil
}

// GetComparisonMatrix produces a deterministic side-by-side vendor bid comparison matrix.
func GetComparisonMatrix(c *fiber.Ctx) error {
	projectIDParam := c.Params("projectId")
	projectID, err := strconv.ParseUint(projectIDParam, 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	userID, role := currentActor(c)
	project, err := services.LoadProjectForUser(config.DB.WithContext(c.UserContext()), userID, role, uint(projectID), services.AccessOwnerOrAdmin)
	if err != nil {
		return err
	}

	c.Set("Cache-Control", "private, max-age=0, must-revalidate")
	now := time.Now().UTC()
	if cached, ok := services.GetCachedMatrix(project.ID, now); ok {
		return apperrors.WriteSuccess(c, fiber.StatusOK, cached, "Comparison matrix retrieved.")
	}

	payload, err := ComputeComparisonMatrix(config.DB.WithContext(c.UserContext()), project)
	if err != nil {
		return apperrors.Internal(messages.ErrComparisonFailed, err)
	}
	services.SetCachedMatrix(project.ID, payload, now)

	return apperrors.WriteSuccess(c, fiber.StatusOK, payload, "Comparison matrix retrieved.")
}
