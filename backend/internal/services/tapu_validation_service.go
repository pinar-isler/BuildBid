package services

import (
	"fmt"
	"math"
	"math/big"
	"regexp"
	"strings"
)

const (
	TapuOwnershipComplete    = "COMPLETE"
	TapuOwnershipIncomplete  = "INCOMPLETE"
	TapuOwnershipUnallocated = "UNALLOCATED"
	TapuOwnershipInvalid     = "INVALID"

	// TapuAreaToleranceM2 allows minor rounding differences (e.g. 0.05 m2) before flagging discrepancy.
	TapuAreaToleranceM2 = 0.05
)

var strictIntRe = regexp.MustCompile(`^[0-9]+$`)

// TapuShareholderValidationInput represents a shareholder entry to validate (TAP-01/02/03).
type TapuShareholderValidationInput struct {
	FullName              string
	MaskedNationalID      string
	ShareFraction         string
	SubmittedComputedArea *float64
}

// ValidatedTapuShareholder carries server-derived rational ownership and area values.
type ValidatedTapuShareholder struct {
	FullName           string   `json:"full_name"`
	MaskedNationalID   string   `json:"masked_national_id"`
	NormalizedFraction string   `json:"share_fraction"`
	SharePercentage    float64  `json:"share_percentage"`
	DerivedAreaM2      float64  `json:"computed_area_m2"`
	SubmittedAreaM2    *float64 `json:"submitted_area_m2,omitempty"`
	AreaDiscrepancyM2  float64  `json:"area_discrepancy_m2,omitempty"`
	HasAreaDiscrepancy bool     `json:"has_area_discrepancy,omitempty"`
}

// TapuOwnershipValidationResult summarizes exact rational ownership validation across all shareholders.
type TapuOwnershipValidationResult struct {
	Valid             bool                       `json:"valid"`
	Exceeds100        bool                       `json:"exceeds_100"`
	OwnershipStatus   string                     `json:"ownership_status"` // COMPLETE, INCOMPLETE, UNALLOCATED, INVALID
	NeedsReview       bool                       `json:"needs_review"`
	AllocatedFraction string                     `json:"allocated_fraction"`
	AllocatedPct      float64                    `json:"allocated_pct"`
	UnallocatedAreaM2 float64                    `json:"unallocated_area_m2"`
	Shareholders      []ValidatedTapuShareholder `json:"shareholders"`
	Errors            []string                   `json:"errors,omitempty"`
	Warnings          []string                   `json:"warnings,omitempty"`
}

// ParseOwnershipFraction parses and strictly validates a shareholder fraction using exact rational math (TAP-01).
// Rejects negative values, zero numerator/denominator, fractions > 100% (e.g. 3/2), NaN, Infinity, or non-integer parts.
func ParseOwnershipFraction(raw string) (*big.Rat, string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, "", fmt.Errorf("share_fraction is required")
	}
	lower := strings.ToLower(trimmed)
	if strings.Contains(lower, "nan") || strings.Contains(lower, "inf") {
		return nil, "", fmt.Errorf("share_fraction %q contains non-finite value", trimmed)
	}

	// Support "1" or "100%" as 1/1, or standard "a/b" integers.
	if trimmed == "1" || trimmed == "100%" {
		return big.NewRat(1, 1), "1/1", nil
	}

	parts := strings.Split(trimmed, "/")
	if len(parts) != 2 {
		return nil, "", fmt.Errorf("share_fraction %q must be in numerator/denominator format (e.g. 1/2)", trimmed)
	}
	numStr := strings.TrimSpace(parts[0])
	denStr := strings.TrimSpace(parts[1])

	if strings.HasPrefix(numStr, "-") || strings.HasPrefix(denStr, "-") {
		return nil, "", fmt.Errorf("share_fraction %q must not be negative", trimmed)
	}
	if !strictIntRe.MatchString(numStr) || !strictIntRe.MatchString(denStr) {
		return nil, "", fmt.Errorf("share_fraction %q must contain positive integer numerator and denominator", trimmed)
	}

	num, ok1 := new(big.Int).SetString(numStr, 10)
	den, ok2 := new(big.Int).SetString(denStr, 10)
	if !ok1 || !ok2 {
		return nil, "", fmt.Errorf("share_fraction %q could not be parsed as rational number", trimmed)
	}
	if den.Sign() <= 0 {
		return nil, "", fmt.Errorf("share_fraction %q must have a positive nonzero denominator", trimmed)
	}
	if num.Sign() <= 0 {
		return nil, "", fmt.Errorf("share_fraction %q must have a positive numerator for a recorded shareholder", trimmed)
	}

	rat := new(big.Rat).SetFrac(num, den)
	one := big.NewRat(1, 1)
	if rat.Cmp(one) > 0 {
		return nil, "", fmt.Errorf("share_fraction %q exceeds 100%%", trimmed)
	}
	return rat, fmt.Sprintf("%s/%s", num.String(), den.String()), nil
}

// ValidateTapuOwnership validates total property area, every shareholder's fraction (TAP-01),
// derives exact shareholder areas and flags discrepancies vs submitted values (TAP-02),
// and checks total ownership coverage using exact rational summation (TAP-03).
func ValidateTapuOwnership(totalAreaM2 float64, inputs []TapuShareholderValidationInput) TapuOwnershipValidationResult {
	res := TapuOwnershipValidationResult{
		Valid:        true,
		Shareholders: make([]ValidatedTapuShareholder, 0, len(inputs)),
	}

	if math.IsNaN(totalAreaM2) || math.IsInf(totalAreaM2, 0) || totalAreaM2 <= 0 {
		res.Valid = false
		res.OwnershipStatus = TapuOwnershipInvalid
		res.NeedsReview = true
		res.Errors = append(res.Errors, "total_area_m2 must be a positive finite number")
		return res
	}

	totalRat := big.NewRat(0, 1)
	one := big.NewRat(1, 1)

	for idx, in := range inputs {
		name := strings.TrimSpace(in.FullName)
		if name == "" {
			res.Valid = false
			res.Errors = append(res.Errors, fmt.Sprintf("shareholder %d: full_name is required", idx+1))
			continue
		}

		rat, normalizedFrac, err := ParseOwnershipFraction(in.ShareFraction)
		if err != nil {
			res.Valid = false
			res.Errors = append(res.Errors, fmt.Sprintf("shareholder %d (%s): %v", idx+1, name, err))
			continue
		}

		totalRat.Add(totalRat, rat)

		ratFloat, _ := rat.Float64()
		derivedArea := math.Round(totalAreaM2*ratFloat*100.0) / 100.0
		sharePct := math.Round(ratFloat*10000.0) / 100.0

		sh := ValidatedTapuShareholder{
			FullName:           name,
			MaskedNationalID:   MaskNationalIDKVKK(in.MaskedNationalID),
			NormalizedFraction: normalizedFrac,
			SharePercentage:    sharePct,
			DerivedAreaM2:      derivedArea,
		}

		if in.SubmittedComputedArea != nil {
			sub := *in.SubmittedComputedArea
			if math.IsNaN(sub) || math.IsInf(sub, 0) || sub < 0 {
				res.Valid = false
				res.Errors = append(res.Errors, fmt.Sprintf("shareholder %d (%s): submitted computed_area_m2 is invalid", idx+1, name))
				continue
			}
			if sub > 0 {
				diff := math.Round((sub-derivedArea)*100.0) / 100.0
				if math.Abs(diff) > TapuAreaToleranceM2 {
					subCopy := math.Round(sub*100.0) / 100.0
					sh.SubmittedAreaM2 = &subCopy
					sh.AreaDiscrepancyM2 = diff
					sh.HasAreaDiscrepancy = true
					res.NeedsReview = true
					res.Warnings = append(res.Warnings, fmt.Sprintf(
						"shareholder %s (%s): submitted area %.2f m2 differs from derived %.2f m2 (using derived area)",
						name, normalizedFrac, subCopy, derivedArea,
					))
				}
			}
		}

		res.Shareholders = append(res.Shareholders, sh)
	}

	if !res.Valid {
		res.OwnershipStatus = TapuOwnershipInvalid
		res.NeedsReview = true
		return res
	}

	allocatedFloat, _ := totalRat.Float64()
	res.AllocatedFraction = totalRat.RatString()
	res.AllocatedPct = math.Round(allocatedFloat*10000.0) / 100.0

	cmp := totalRat.Cmp(one)
	switch {
	case len(inputs) == 0:
		res.OwnershipStatus = TapuOwnershipUnallocated
		res.NeedsReview = true
		res.UnallocatedAreaM2 = math.Round(totalAreaM2*100.0) / 100.0
		res.Warnings = append(res.Warnings, "no shareholders recorded; ownership coverage is 0% and requires review")
	case cmp > 0:
		res.Valid = false
		res.Exceeds100 = true
		res.OwnershipStatus = TapuOwnershipInvalid
		res.NeedsReview = true
		res.Errors = append(res.Errors, fmt.Sprintf("total shareholder ownership (%s = %.2f%%) exceeds 100%%", totalRat.RatString(), res.AllocatedPct))
	case cmp == 0:
		res.OwnershipStatus = TapuOwnershipComplete
		res.UnallocatedAreaM2 = 0
	default:
		res.OwnershipStatus = TapuOwnershipIncomplete
		res.NeedsReview = true
		remainingRat := new(big.Rat).Sub(one, totalRat)
		remFloat, _ := remainingRat.Float64()
		res.UnallocatedAreaM2 = math.Round(totalAreaM2*remFloat*100.0) / 100.0
		res.Warnings = append(res.Warnings, fmt.Sprintf(
			"incomplete ownership coverage: %.2f%% allocated, %.2f m2 unallocated (requires review)",
			res.AllocatedPct, res.UnallocatedAreaM2,
		))
	}

	return res
}
