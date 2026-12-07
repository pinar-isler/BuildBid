package services

import (
	"math"

	"buildbid/backend/internal/models"
)

// PriceVariance holds deterministic price variance metrics independent of AI extraction.
type PriceVariance struct {
	QuotedUnitPrice    float64 `json:"quoted_unit_price"`
	EstimatedUnitPrice float64 `json:"estimated_unit_price"`
	UnitVariance       float64 `json:"unit_variance"`
	VariancePercent    float64 `json:"variance_percent"`
}

// ReconciliationResult represents match and price variance output for a single quotation line item.
type ReconciliationResult struct {
	Record   models.ReconciliationRecord `json:"record"`
	Variance PriceVariance               `json:"variance"`
}

func round2(val float64) float64 {
	return math.Round(val*100) / 100
}

// CalculatePriceVariance computes unit price difference and percentage variance deterministically.
func CalculatePriceVariance(quoted, estimated float64) PriceVariance {
	q := round2(quoted)
	e := round2(estimated)
	diff := round2(q - e)

	var pct float64
	if e > 0 {
		pct = round2((diff / e) * 100.0)
	}

	return PriceVariance{
		QuotedUnitPrice:    q,
		EstimatedUnitPrice: e,
		UnitVariance:       diff,
		VariancePercent:    pct,
	}
}
