package handlers

import (
	"math"
	"strconv"

	"buildbid/backend/internal/config"
	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/messages"
	"buildbid/backend/internal/models"
	"buildbid/backend/internal/services"

	"github.com/gofiber/fiber/v2"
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
}

// GetComparisonMatrix produces a deterministic side-by-side vendor bid comparison matrix.
func GetComparisonMatrix(c *fiber.Ctx) error {
	projectIDParam := c.Params("projectId")
	projectID, err := strconv.ParseUint(projectIDParam, 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	userID, role := currentActor(c)
	project, err := services.LoadProjectForUser(config.DB, userID, role, uint(projectID), services.AccessOwnerOrAdmin)
	if err != nil {
		return err
	}

	var boqItems []models.MasterBOQItem
	if err := config.DB.Where("procurement_project_id = ?", project.ID).Order("id ASC").Find(&boqItems).Error; err != nil {
		return apperrors.Internal("Failed to load Master BOQ items.", err)
	}

	var quotations []models.VendorQuotation
	if err := config.DB.
		Preload("QuotationItems.ReconciliationRecord").
		Where("procurement_project_id = ?", project.ID).
		Order("created_at DESC, id DESC").
		Find(&quotations).Error; err != nil {
		return apperrors.Internal("Failed to load vendor quotations.", err)
	}

	// Build lookup: quotationID -> masterBOQItemID -> []QuotationItem (approved matches only)
	matchMap := make(map[uint]map[uint][]models.QuotationItem)
	for _, q := range quotations {
		matchMap[q.ID] = make(map[uint][]models.QuotationItem)
		for _, item := range q.QuotationItems {
			rec := item.ReconciliationRecord
			if rec == nil {
				continue
			}
			if rec.MatchStatus == "AutoMatched" || rec.MatchStatus == "HumanApproved" || rec.MatchStatus == "ManuallyOverridden" {
				matchMap[q.ID][rec.MasterBOQItemID] = append(matchMap[q.ID][rec.MasterBOQItemID], item)
			}
		}
	}

	rows := make([]MatrixRow, 0, len(boqItems))
	vendorTotals := make(map[uint]float64)
	vendorOmitted := make(map[uint]int)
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
				vendorOmitted[q.ID]++
				row.VendorBids = append(row.VendorBids, VendorCell{
					QuotationID: q.ID,
					VendorName:  q.VendorName,
					IsOmitted:   true,
				})
				continue
			}

			totalQty := 0.0
			lineTotal := 0.0
			for _, it := range items {
				unitPriceMajor := float64(it.QuotedUnitPrice) / 100.0
				totalQty += it.Quantity
				lineTotal += it.Quantity * unitPriceMajor
			}

			avgUnitPrice := 0.0
			if totalQty > 0 {
				avgUnitPrice = lineTotal / totalQty
			}

			vendorTotals[q.ID] += lineTotal

			variancePct := 0.0
			if boq.EstimatedUnitPrice > 0 {
				variancePct = ((avgUnitPrice - boq.EstimatedUnitPrice) / boq.EstimatedUnitPrice) * 100.0
			}

			if avgUnitPrice < minPrice {
				minPrice = avgUnitPrice
				hasValidBid = true
			}

			row.VendorBids = append(row.VendorBids, VendorCell{
				QuotationID:     q.ID,
				VendorName:      q.VendorName,
				QuotedUnitPrice: math.Round(avgUnitPrice*100) / 100,
				Quantity:        math.Round(totalQty*100) / 100,
				LineTotal:       math.Round(lineTotal*100) / 100,
				VariancePercent: math.Round(variancePct*100) / 100,
				IsOmitted:       false,
			})
		}

		if hasValidBid {
			for i := range row.VendorBids {
				if !row.VendorBids[i].IsOmitted && row.VendorBids[i].QuotedUnitPrice == minPrice {
					row.VendorBids[i].IsLowest = true
				}
			}
		}

		rows = append(rows, row)
	}

	summaries := make([]VendorSummary, 0, len(quotations))
	for _, q := range quotations {
		tot := vendorTotals[q.ID]
		variancePct := 0.0
		if baselineTotal > 0 {
			variancePct = ((tot - baselineTotal) / baselineTotal) * 100.0
		}
		summaries = append(summaries, VendorSummary{
			QuotationID:          q.ID,
			VendorName:           q.VendorName,
			TotalEvaluatedAmount: math.Round(tot*100) / 100,
			VariancePercent:      math.Round(variancePct*100) / 100,
			OmittedItemCount:     vendorOmitted[q.ID],
		})
	}

	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{
		"project_id":       project.ID,
		"project_title":    project.Title,
		"currency":         project.Currency,
		"baseline_total":   math.Round(baselineTotal*100) / 100,
		"rows":             rows,
		"vendor_summaries": summaries,
	}, "Comparison matrix retrieved.")
}
