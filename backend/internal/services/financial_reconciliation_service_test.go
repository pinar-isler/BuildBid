package services

import (
	"math"
	"testing"
)

// FIN-01 regression: 1,100 TRY incl. 20% VAT normalizes to 916.67 TRY excl. VAT, cheaper than 1,000 TRY excl. VAT.
// Unknown VAT rate on tax-inclusive price must NOT invent 20%.
func TestNormalizePriceExclVAT(t *testing.T) {
	rate20 := 20.0
	vendorA, okA, _ := NormalizePriceExclVAT(1100.0, true, &rate20)
	vendorB, okB, _ := NormalizePriceExclVAT(1000.0, false, nil)
	if !okA || !okB {
		t.Fatalf("expected both comparable: okA=%v okB=%v", okA, okB)
	}
	if math.Abs(vendorA-916.67) > 0.01 {
		t.Fatalf("vendorA excl VAT = %.2f, want 916.67", vendorA)
	}
	if !(vendorA < vendorB) {
		t.Fatalf("expected Vendor A (%.2f) < Vendor B (%.2f)", vendorA, vendorB)
	}

	// Custom 10% VAT rate must be respected (not hardcoded 20%).
	rate10 := 10.0
	got10, ok10, _ := NormalizePriceExclVAT(1100.0, true, &rate10)
	if !ok10 || math.Abs(got10-1000.0) > 0.01 {
		t.Fatalf("10%% VAT normalization = %.2f (ok=%v), want 1000.00", got10, ok10)
	}

	// Tax-inclusive with nil VAT rate must be flagged not comparable.
	_, okUnknown, reason := NormalizePriceExclVAT(1100.0, true, nil)
	if okUnknown || reason != "unknown_vat_rate" {
		t.Fatalf("expected not comparable (unknown_vat_rate), got ok=%v reason=%q", okUnknown, reason)
	}
}

// FIN-03 regression: inconsistent line totals, subtotals, VAT, and grand totals are detected without
// silently overwriting printed totals.
func TestReconcileQuotationFinancialsDetectsDiscrepancies(t *testing.T) {
	printedLine := int64(55000) // printed 550.00, actual 10 * 50.00 = 500.00
	printedSub := int64(55000)
	printedGrand := int64(70000) // calculated with 20% VAT on 500.00 = 600.00
	rate20 := 20.0

	res := ReconcileQuotationFinancials(FinancialReconciliationInput{
		Lines: []FinancialLineInput{
			{Description: "Concrete", Quantity: 10, UnitPriceMinor: 5000, ExtractedLineTotalMinor: &printedLine},
		},
		PrintedSubtotalMinor:   &printedSub,
		TaxRatePct:             &rate20,
		PrintedGrandTotalMinor: &printedGrand,
	})

	if !res.NeedsReview {
		t.Fatalf("expected NeedsReview=true for inconsistent quotation totals")
	}
	if res.CalculatedSubtotalMinor != 50000 {
		t.Errorf("CalculatedSubtotalMinor = %d, want 50000", res.CalculatedSubtotalMinor)
	}
	if res.CalculatedVATMinor != 10000 || res.CalculatedGrandTotalMinor != 60000 {
		t.Errorf("VAT=%d Grand=%d, want 10000 / 60000", res.CalculatedVATMinor, res.CalculatedGrandTotalMinor)
	}
	if len(res.Warnings) < 3 {
		t.Errorf("expected line, subtotal, and grand total warnings, got %v", res.Warnings)
	}

	// Consistent quotation with 10% discount and 20% VAT passes cleanly.
	discPct := 10.0
	okSub := int64(100000)
	okGrand := int64(108000) // (1000 - 100) * 1.20 = 1080
	clean := ReconcileQuotationFinancials(FinancialReconciliationInput{
		Lines: []FinancialLineInput{
			{Description: "Rebar", Quantity: 20, UnitPriceMinor: 5000},
		},
		PrintedSubtotalMinor:   &okSub,
		DiscountPct:            &discPct,
		TaxRatePct:             &rate20,
		PrintedGrandTotalMinor: &okGrand,
	})
	if clean.NeedsReview || clean.CalculatedGrandTotalMinor != 108000 {
		t.Fatalf("expected clean reconciliation, got %+v", clean)
	}
}
