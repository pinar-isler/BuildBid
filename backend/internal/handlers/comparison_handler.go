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
	QuotationID              uint     `json:"quotation_id"`
	VendorName               string   `json:"vendor_name"`
	QuotedUnitPrice          float64  `json:"quoted_unit_price"`
	NormalizedUnitPriceExcl  float64  `json:"normalized_unit_price_excl_vat"`
	Quantity                 float64  `json:"quantity"`
	NormalizedQuantity       float64  `json:"normalized_quantity"`
	QuantityCoveragePct      float64  `json:"quantity_coverage_pct"`
	MissingQuantity          float64  `json:"missing_quantity"`
	ExcessQuantity           float64  `json:"excess_quantity"`
	IsPartiallyQuoted        bool     `json:"is_partially_quoted,omitempty"`
	UnitIncompatible         bool     `json:"unit_incompatible,omitempty"`
	UnitMismatchReason       string   `json:"unit_mismatch_reason,omitempty"`
	LineTotal                float64  `json:"line_total"`
	NormalizedScopeLineTotal float64  `json:"normalized_scope_line_total"`
	VariancePercent          float64  `json:"variance_percent"`
	IsLowest                 bool     `json:"is_lowest"`
	IsOmitted                bool     `json:"is_omitted"`
	IsPending                bool     `json:"is_pending"`
	IsTaxIncluded            bool     `json:"is_tax_included"`
	TaxRatePct               *float64 `json:"tax_rate_pct,omitempty"`
	TaxComparable            bool     `json:"tax_comparable"`
	NotComparableReason      string   `json:"not_comparable_reason,omitempty"`
	HasMixedTax              bool     `json:"has_mixed_tax,omitempty"`
	HasDuplicateLines        bool     `json:"has_duplicate_lines,omitempty"`
	Status                   string   `json:"status"` // "matched", "pending", or "omitted"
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
	QuotationID               uint    `json:"quotation_id"`
	VendorName                string  `json:"vendor_name"`
	TotalEvaluatedAmount      float64 `json:"total_evaluated_amount"`
	SubmittedTotalExclVAT     float64 `json:"submitted_total_excl_vat"`
	NormalizedScopeTotal      float64 `json:"normalized_scope_total"`
	VariancePercent           float64 `json:"variance_percent"`
	OmittedItemCount          int     `json:"omitted_item_count"`
	PendingItemCount          int     `json:"pending_item_count"`
	MatchedItemCount          int     `json:"matched_item_count"`
	PartiallyQuotedCount      int     `json:"partially_quoted_count"`
	IncompatibleUnitCount     int     `json:"incompatible_unit_count"`
	CoveragePct               float64 `json:"coverage_pct"`
	QuantityCoveragePct       float64 `json:"quantity_coverage_pct"`
	TaxMode                   string  `json:"tax_mode"` // "included", "excluded", "mixed", or "none"
	TaxComparable             bool    `json:"tax_comparable"`
	Currency                  string  `json:"currency"`
	CurrencyMismatch          bool    `json:"currency_mismatch"`
	CurrencyUnknown           bool    `json:"currency_unknown,omitempty"`
	IsComparableRankable      bool    `json:"is_comparable_rankable"`
	FinancialDiscrepancyMinor int64   `json:"financial_discrepancy_minor,omitempty"`
	FinancialWarning          string  `json:"financial_warning,omitempty"`
}

type matrixJoinedLine struct {
	QuotationID     uint
	MasterBOQItemID uint
	Quantity        float64
	UnitOfMeasure   string
	QuotedUnitPrice int64
	IsTaxIncluded   bool
	TaxRatePct      *float64
	MatchStatus     string
}

// ComputeComparisonMatrix builds the deterministic comparison matrix with 3 bounded queries
// (BOQ items, active non-withdrawn quotation headers, and 1 joined query for approved + pending matches).
// Implements FIN-01 (VAT normalization), FIN-02 (currency isolation), FIN-05 (quantity + item coverage),
// FIN-06 (duplicate line flagging), and TEN-01 (withdrawn quotations excluded).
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
		Select("id, vendor_name, currency, tax_rate_pct, financial_discrepancy_minor, financial_warning").
		Where("procurement_project_id = ? AND COALESCE(UPPER(bid_status), '') <> ?", project.ID, models.QuotationStatusWithdrawn).
		Order("created_at DESC, id DESC").
		Find(&quotations).Error; err != nil {
		return nil, err
	}

	var joinedLines []matrixJoinedLine
	if len(quotations) > 0 && len(boqItems) > 0 {
		if err := db.Table("quotation_items qi").
			Select("qi.vendor_quotation_id AS quotation_id, rr.master_boq_item_id AS master_boq_item_id, qi.quantity AS quantity, qi.unit_of_measure AS unit_of_measure, qi.quoted_unit_price AS quoted_unit_price, qi.is_tax_included AS is_tax_included, qi.tax_rate_pct AS tax_rate_pct, rr.match_status AS match_status").
			Joins("JOIN vendor_quotations vq ON vq.id = qi.vendor_quotation_id AND vq.deleted_at IS NULL").
			Joins("JOIN reconciliation_records rr ON rr.quotation_item_id = qi.id AND rr.deleted_at IS NULL").
			Where("vq.procurement_project_id = ? AND COALESCE(UPPER(vq.bid_status), '') <> ? AND qi.deleted_at IS NULL", project.ID, models.QuotationStatusWithdrawn).
			Where("rr.match_status IN ?", []string{"AutoMatched", "HumanApproved", "ManuallyOverridden", "PendingReview"}).
			Scan(&joinedLines).Error; err != nil {
			return nil, err
		}
	}

	projCurrency := strings.ToUpper(strings.TrimSpace(project.Currency))
	if projCurrency == "" {
		projCurrency = "TRY"
	}

	matchMap := make(map[uint]map[uint][]matrixJoinedLine, len(quotations))
	pendingMap := make(map[uint]map[uint]bool, len(quotations))
	quoteCurrency := make(map[uint]string, len(quotations))
	quoteCurrencyMismatch := make(map[uint]bool, len(quotations))
	quoteCurrencyUnknown := make(map[uint]bool, len(quotations))
	quoteTaxRate := make(map[uint]*float64, len(quotations))

	for _, q := range quotations {
		matchMap[q.ID] = make(map[uint][]matrixJoinedLine)
		pendingMap[q.ID] = make(map[uint]bool)
		quoteTaxRate[q.ID] = q.TaxRatePct
		c := strings.ToUpper(strings.TrimSpace(q.Currency))
		if c == "" {
			// Backward-compatible: legacy rows created before FIN-02 default to project currency unless marked UNKNOWN.
			quoteCurrency[q.ID] = projCurrency
		} else if c == "UNKNOWN" {
			quoteCurrency[q.ID] = "UNKNOWN"
			quoteCurrencyUnknown[q.ID] = true
			quoteCurrencyMismatch[q.ID] = true
		} else {
			quoteCurrency[q.ID] = c
			if c != projCurrency {
				quoteCurrencyMismatch[q.ID] = true
			}
		}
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
	vendorExclTotals := make(map[uint]float64, len(quotations))
	vendorNormalizedScopeTotals := make(map[uint]float64, len(quotations))
	vendorOmitted := make(map[uint]int, len(quotations))
	vendorPending := make(map[uint]int, len(quotations))
	vendorMatched := make(map[uint]int, len(quotations))
	vendorPartial := make(map[uint]int, len(quotations))
	vendorUnitIncompat := make(map[uint]int, len(quotations))
	vendorQtyCoverageSum := make(map[uint]float64, len(quotations))
	vendorTaxComparable := make(map[uint]bool, len(quotations))
	vendorSawTaxIncl := make(map[uint]bool, len(quotations))
	vendorSawTaxExcl := make(map[uint]bool, len(quotations))
	for _, q := range quotations {
		vendorTaxComparable[q.ID] = true
	}

	baselineTotal := 0.0
	anyCurrencyMismatch := false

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

		minComparablePrice := math.MaxFloat64
		hasComparableBid := false

		for _, q := range quotations {
			if quoteCurrencyMismatch[q.ID] {
				anyCurrencyMismatch = true
			}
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
						QuotationID:     q.ID,
						VendorName:      q.VendorName,
						MissingQuantity: math.Round(boq.EstimatedQuantity*100) / 100,
						IsOmitted:       true,
						Status:          "omitted",
					})
				}
				continue
			}

			totalRawQty := 0.0
			totalNormQty := 0.0
			lineTotal := 0.0
			lineExclTotal := 0.0
			sawIncl := false
			sawExcl := false
			cellTaxComparable := true
			cellNotComparableReason := ""
			unitIncompat := false
			unitMismatchReason := ""
			var cellTaxRate *float64

			for _, it := range items {
				unitPriceMajor := float64(it.QuotedUnitPrice) / 100.0
				totalRawQty += it.Quantity
				lineTotal += it.Quantity * unitPriceMajor

				rate := it.TaxRatePct
				if rate == nil {
					rate = quoteTaxRate[q.ID]
				}
				if rate != nil && cellTaxRate == nil {
					cellTaxRate = rate
				}
				normUnitPrice, taxOK, taxReason := services.NormalizePriceExclVAT(unitPriceMajor, it.IsTaxIncluded, rate)
				if !taxOK {
					cellTaxComparable = false
					if cellNotComparableReason == "" {
						cellNotComparableReason = taxReason
					}
					vendorTaxComparable[q.ID] = false
				}

				// Convert quantity to BOQ unit when possible (FIN-05).
				convQty, unitOK, uReason := services.ConvertQuantity(it.Quantity, it.UnitOfMeasure, boq.UnitOfMeasure)
				if unitOK {
					totalNormQty += convQty
					// Scale unit price if e.g. quoted per ton while BOQ is in kg.
					if convQty > 0 && it.Quantity > 0 {
						scale := it.Quantity / convQty
						lineExclTotal += convQty * (normUnitPrice * scale)
					} else {
						lineExclTotal += it.Quantity * normUnitPrice
					}
				} else {
					unitIncompat = true
					unitMismatchReason = uReason
					totalNormQty += it.Quantity
					lineExclTotal += it.Quantity * normUnitPrice
				}

				if it.IsTaxIncluded {
					sawIncl = true
					vendorSawTaxIncl[q.ID] = true
				} else {
					sawExcl = true
					vendorSawTaxExcl[q.ID] = true
				}
			}
			vendorMatched[q.ID]++
			if unitIncompat {
				vendorUnitIncompat[q.ID]++
			}

			avgUnitPrice := 0.0
			if totalRawQty > 0 {
				avgUnitPrice = lineTotal / totalRawQty
			}
			avgExclPrice := 0.0
			if totalNormQty > 0 {
				avgExclPrice = lineExclTotal / totalNormQty
			}
			roundedUnitPrice := math.Round(avgUnitPrice*100) / 100
			roundedExclPrice := math.Round(avgExclPrice*100) / 100

			// Quantity coverage (FIN-05)
			qtyCovPct := 0.0
			missingQty := 0.0
			excessQty := 0.0
			isPartial := false
			if boq.EstimatedQuantity > 0 && !unitIncompat {
				ratio := totalNormQty / boq.EstimatedQuantity
				qtyCovPct = math.Round(ratio*1000) / 10
				cappedRatio := ratio
				if cappedRatio > 1.0 {
					cappedRatio = 1.0
				}
				vendorQtyCoverageSum[q.ID] += cappedRatio
				if totalNormQty+1e-6 < boq.EstimatedQuantity {
					missingQty = math.Round((boq.EstimatedQuantity-totalNormQty)*100) / 100
					isPartial = true
					vendorPartial[q.ID]++
				} else if totalNormQty > boq.EstimatedQuantity+1e-6 {
					excessQty = math.Round((totalNormQty-boq.EstimatedQuantity)*100) / 100
				}
			}

			scopeLineTotal := math.Round((roundedExclPrice*boq.EstimatedQuantity)*100) / 100
			vendorTotals[q.ID] += lineTotal
			vendorExclTotals[q.ID] += lineExclTotal
			vendorNormalizedScopeTotals[q.ID] += scopeLineTotal

			variancePct := 0.0
			if boq.EstimatedUnitPrice > 0 {
				variancePct = ((avgExclPrice - boq.EstimatedUnitPrice) / boq.EstimatedUnitPrice) * 100.0
			}

			// Only cells with matching currency, comparable VAT basis, and compatible units participate in lowest-price ranking.
			canCompare := !quoteCurrencyMismatch[q.ID] && cellTaxComparable && !unitIncompat
			if !canCompare && cellNotComparableReason == "" {
				if quoteCurrencyMismatch[q.ID] {
					cellNotComparableReason = "currency_mismatch"
				} else if unitIncompat {
					cellNotComparableReason = unitMismatchReason
				}
			}
			if canCompare && roundedExclPrice < minComparablePrice {
				minComparablePrice = roundedExclPrice
				hasComparableBid = true
			}

			row.VendorBids = append(row.VendorBids, VendorCell{
				QuotationID:              q.ID,
				VendorName:               q.VendorName,
				QuotedUnitPrice:          roundedUnitPrice,
				NormalizedUnitPriceExcl:  roundedExclPrice,
				Quantity:                 math.Round(totalRawQty*100) / 100,
				NormalizedQuantity:       math.Round(totalNormQty*100) / 100,
				QuantityCoveragePct:      qtyCovPct,
				MissingQuantity:          missingQty,
				ExcessQuantity:           excessQty,
				IsPartiallyQuoted:        isPartial,
				UnitIncompatible:         unitIncompat,
				UnitMismatchReason:       unitMismatchReason,
				LineTotal:                math.Round(lineTotal*100) / 100,
				NormalizedScopeLineTotal: scopeLineTotal,
				VariancePercent:          math.Round(variancePct*100) / 100,
				IsOmitted:                false,
				IsTaxIncluded:            sawIncl && !sawExcl,
				TaxRatePct:               cellTaxRate,
				TaxComparable:            cellTaxComparable,
				NotComparableReason:      cellNotComparableReason,
				HasMixedTax:              sawIncl && sawExcl,
				HasDuplicateLines:        len(items) > 1,
				Status:                   "matched",
			})
		}

		if hasComparableBid {
			for i := range row.VendorBids {
				cell := &row.VendorBids[i]
				if cell.Status == "matched" &&
					cell.TaxComparable &&
					!cell.UnitIncompatible &&
					!quoteCurrencyMismatch[cell.QuotationID] &&
					math.Abs(cell.NormalizedUnitPriceExcl-minComparablePrice) < 0.005 {
					cell.IsLowest = true
				}
			}
		}

		rows = append(rows, row)
	}

	totalBOQ := len(boqItems)
	hasMixedTaxAcrossVendors := false
	seenVendorTaxModes := make(map[string]bool)

	summaries := make([]VendorSummary, 0, len(quotations))
	for _, q := range quotations {
		tot := vendorTotals[q.ID]
		exclTot := vendorExclTotals[q.ID]
		scopeTot := vendorNormalizedScopeTotals[q.ID]
		variancePct := 0.0
		if baselineTotal > 0 {
			variancePct = ((exclTot - baselineTotal) / baselineTotal) * 100.0
		}
		coveragePct := 0.0
		qtyCoveragePct := 0.0
		if totalBOQ > 0 {
			coveragePct = math.Round((float64(vendorMatched[q.ID])/float64(totalBOQ))*1000) / 10
			qtyCoveragePct = math.Round((vendorQtyCoverageSum[q.ID]/float64(totalBOQ))*1000) / 10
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

		comparableRankable := !quoteCurrencyMismatch[q.ID] &&
			vendorTaxComparable[q.ID] &&
			vendorUnitIncompat[q.ID] == 0 &&
			vendorOmitted[q.ID] == 0 &&
			vendorPending[q.ID] == 0 &&
			vendorPartial[q.ID] == 0 &&
			totalBOQ > 0

		summaries = append(summaries, VendorSummary{
			QuotationID:               q.ID,
			VendorName:                q.VendorName,
			TotalEvaluatedAmount:      math.Round(tot*100) / 100,
			SubmittedTotalExclVAT:     math.Round(exclTot*100) / 100,
			NormalizedScopeTotal:      math.Round(scopeTot*100) / 100,
			VariancePercent:           math.Round(variancePct*100) / 100,
			OmittedItemCount:          vendorOmitted[q.ID],
			PendingItemCount:          vendorPending[q.ID],
			MatchedItemCount:          vendorMatched[q.ID],
			PartiallyQuotedCount:      vendorPartial[q.ID],
			IncompatibleUnitCount:     vendorUnitIncompat[q.ID],
			CoveragePct:               coveragePct,
			QuantityCoveragePct:       qtyCoveragePct,
			TaxMode:                   taxMode,
			TaxComparable:             vendorTaxComparable[q.ID],
			Currency:                  quoteCurrency[q.ID],
			CurrencyMismatch:          quoteCurrencyMismatch[q.ID],
			CurrencyUnknown:           quoteCurrencyUnknown[q.ID],
			IsComparableRankable:      comparableRankable,
			FinancialDiscrepancyMinor: q.FinancialDiscrepancyMinor,
			FinancialWarning:          q.FinancialWarning,
		})
	}
	if seenVendorTaxModes["included"] && seenVendorTaxModes["excluded"] {
		hasMixedTaxAcrossVendors = true
	}

	return fiber.Map{
		"project_id":            project.ID,
		"project_title":         project.Title,
		"project_status":        project.Status,
		"awarded_quotation_id":  project.AwardedQuotationID,
		"currency":              projCurrency,
		"has_mixed_tax":         hasMixedTaxAcrossVendors,
		"has_currency_mismatch": anyCurrencyMismatch,
		"total_boq_items":       totalBOQ,
		"baseline_total":        math.Round(baselineTotal*100) / 100,
		"rows":                  rows,
		"vendor_summaries":      summaries,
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
