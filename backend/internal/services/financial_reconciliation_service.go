package services

import (
	"fmt"
	"math"
	"strings"
)

// NormalizePriceExclVAT converts a quoted unit price to a VAT-exclusive basis when possible (FIN-01).
// Never assumes a default VAT rate: if isTaxIncluded is true and taxRatePct is nil, comparable=false.
func NormalizePriceExclVAT(unitPriceMajor float64, isTaxIncluded bool, taxRatePct *float64) (normalized float64, comparable bool, reason string) {
	if math.IsNaN(unitPriceMajor) || math.IsInf(unitPriceMajor, 0) || unitPriceMajor < 0 {
		return 0, false, "invalid_price"
	}
	if !isTaxIncluded {
		return math.Round(unitPriceMajor*100) / 100, true, ""
	}
	if taxRatePct == nil || math.IsNaN(*taxRatePct) || math.IsInf(*taxRatePct, 0) || *taxRatePct < 0 || *taxRatePct > 100 {
		return math.Round(unitPriceMajor*100) / 100, false, "unknown_vat_rate"
	}
	divisor := 1.0 + (*taxRatePct / 100.0)
	if divisor <= 0 {
		return math.Round(unitPriceMajor*100) / 100, false, "invalid_vat_rate"
	}
	excl := unitPriceMajor / divisor
	return math.Round(excl*100) / 100, true, ""
}

// FinancialLineInput represents one quotation line for arithmetic verification (FIN-03).
type FinancialLineInput struct {
	Description             string
	Quantity                float64
	UnitPriceMinor          int64
	ExtractedLineTotalMinor *int64
	IsTaxIncluded           bool
}

// FinancialReconciliationInput bundles printed and extracted values for a quotation.
type FinancialReconciliationInput struct {
	Lines                  []FinancialLineInput
	PrintedSubtotalMinor   *int64
	DiscountMinor          int64
	DiscountPct            *float64
	TaxRatePct             *float64
	PrintedVATAmountMinor  *int64
	PrintedGrandTotalMinor *int64
}

// FinancialReconciliationResult reports calculated totals, discrepancies, and review routing.
// Printed values are never silently overwritten.
type FinancialReconciliationResult struct {
	CalculatedSubtotalMinor   int64    `json:"calculated_subtotal_minor"`
	DiscountMinor             int64    `json:"discount_minor"`
	CalculatedVATMinor        int64    `json:"calculated_vat_minor"`
	CalculatedGrandTotalMinor int64    `json:"calculated_grand_total_minor"`
	DiscrepancyMinor          int64    `json:"discrepancy_minor"`
	NeedsReview               bool     `json:"needs_review"`
	Warnings                  []string `json:"warnings,omitempty"`
}

// ReconcileQuotationFinancials validates line arithmetic (qty * unit_price), discounts, VAT,
// and printed vs calculated totals using FinancialToleranceMinor (FIN-03).
func ReconcileQuotationFinancials(in FinancialReconciliationInput) FinancialReconciliationResult {
	res := FinancialReconciliationResult{}
	var subtotal int64
	allTaxIncluded := len(in.Lines) > 0

	for idx, line := range in.Lines {
		if !line.IsTaxIncluded {
			allTaxIncluded = false
		}
		calcLine, err := LineTotalMinorChecked(line.Quantity, line.UnitPriceMinor)
		if err != nil {
			res.NeedsReview = true
			res.Warnings = append(res.Warnings, fmt.Sprintf("line %d (%s): arithmetic overflow or invalid quantity", idx+1, strings.TrimSpace(line.Description)))
			continue
		}
		if line.ExtractedLineTotalMinor != nil && !MinorAlmostEqual(calcLine, *line.ExtractedLineTotalMinor) {
			diff := calcLine - *line.ExtractedLineTotalMinor
			if abs64(diff) > abs64(res.DiscrepancyMinor) {
				res.DiscrepancyMinor = diff
			}
			res.NeedsReview = true
			res.Warnings = append(res.Warnings, fmt.Sprintf(
				"line %d (%s): calculated total %.2f differs from printed %.2f",
				idx+1, strings.TrimSpace(line.Description), float64(calcLine)/100.0, float64(*line.ExtractedLineTotalMinor)/100.0,
			))
		}
		nextSub, addErr := AddMinorChecked(subtotal, calcLine)
		if addErr != nil {
			res.NeedsReview = true
			res.Warnings = append(res.Warnings, "subtotal overflow")
			break
		}
		subtotal = nextSub
	}
	res.CalculatedSubtotalMinor = subtotal

	if in.PrintedSubtotalMinor != nil && !MinorAlmostEqual(subtotal, *in.PrintedSubtotalMinor) {
		diff := subtotal - *in.PrintedSubtotalMinor
		if abs64(diff) > abs64(res.DiscrepancyMinor) {
			res.DiscrepancyMinor = diff
		}
		res.NeedsReview = true
		res.Warnings = append(res.Warnings, fmt.Sprintf(
			"subtotal mismatch: calculated %.2f vs printed %.2f",
			float64(subtotal)/100.0, float64(*in.PrintedSubtotalMinor)/100.0,
		))
	}

	discount := in.DiscountMinor
	if discount == 0 && in.DiscountPct != nil && *in.DiscountPct > 0 && *in.DiscountPct <= 100 {
		discount = int64(math.Round(float64(subtotal) * (*in.DiscountPct / 100.0)))
	}
	if discount < 0 {
		discount = 0
	}
	res.DiscountMinor = discount

	netSubtotal := subtotal - discount
	if netSubtotal < 0 {
		netSubtotal = 0
	}

	var calcVAT int64
	if !allTaxIncluded {
		if in.TaxRatePct != nil && *in.TaxRatePct > 0 && *in.TaxRatePct <= 100 {
			calcVAT = int64(math.Round(float64(netSubtotal) * (*in.TaxRatePct / 100.0)))
		} else if in.PrintedVATAmountMinor != nil && *in.PrintedVATAmountMinor >= 0 {
			calcVAT = *in.PrintedVATAmountMinor
		}
	}
	res.CalculatedVATMinor = calcVAT

	if in.PrintedVATAmountMinor != nil && !allTaxIncluded && in.TaxRatePct != nil && !MinorAlmostEqual(calcVAT, *in.PrintedVATAmountMinor) {
		diff := calcVAT - *in.PrintedVATAmountMinor
		if abs64(diff) > abs64(res.DiscrepancyMinor) {
			res.DiscrepancyMinor = diff
		}
		res.NeedsReview = true
		res.Warnings = append(res.Warnings, fmt.Sprintf(
			"VAT mismatch: calculated %.2f vs printed %.2f",
			float64(calcVAT)/100.0, float64(*in.PrintedVATAmountMinor)/100.0,
		))
	}

	grandTotal := netSubtotal + calcVAT
	res.CalculatedGrandTotalMinor = grandTotal

	if in.PrintedGrandTotalMinor != nil && !MinorAlmostEqual(grandTotal, *in.PrintedGrandTotalMinor) {
		diff := grandTotal - *in.PrintedGrandTotalMinor
		if abs64(diff) > abs64(res.DiscrepancyMinor) {
			res.DiscrepancyMinor = diff
		}
		res.NeedsReview = true
		res.Warnings = append(res.Warnings, fmt.Sprintf(
			"grand total mismatch: calculated %.2f vs printed %.2f",
			float64(grandTotal)/100.0, float64(*in.PrintedGrandTotalMinor)/100.0,
		))
	}

	return res
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}
