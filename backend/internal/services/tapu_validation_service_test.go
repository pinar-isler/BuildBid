package services

import (
	"math"
	"testing"
)

func TestTAP01_ParseOwnershipFractionValidation(t *testing.T) {
	valid := []struct {
		in   string
		want string
	}{
		{"1/2", "1/2"},
		{"1/4", "1/4"},
		{"2/3", "2/3"},
		{"1/1", "1/1"},
		{"1", "1/1"},
		{"100%", "1/1"},
		{" 3 / 8 ", "3/8"},
	}
	for _, tc := range valid {
		rat, norm, err := ParseOwnershipFraction(tc.in)
		if err != nil || rat == nil {
			t.Fatalf("expected valid fraction %q, got err=%v", tc.in, err)
		}
		if norm != tc.want {
			t.Fatalf("fraction %q normalized to %q, want %q", tc.in, norm, tc.want)
		}
	}

	invalid := []string{
		"",
		"3/2",
		"-1/2",
		"1/-2",
		"1/0",
		"0/2",
		"0/0",
		"NaN/2",
		"Infinity/2",
		"1/Infinity",
		"abc/def",
		"0.5/1",
		"1/2/3",
	}
	for _, raw := range invalid {
		if _, _, err := ParseOwnershipFraction(raw); err == nil {
			t.Fatalf("expected invalid fraction %q to be rejected", raw)
		}
	}
}

func TestTAP01_TAP02_TAP03_ValidateTapuOwnership(t *testing.T) {
	// Case 1: 1250 m2 -> 1/2 (625 m2) + 1/4 (312.5 m2) + 1/4 (312.5 m2) = 100% COMPLETE
	res := ValidateTapuOwnership(1250, []TapuShareholderValidationInput{
		{FullName: "Alice", ShareFraction: "1/2"},
		{FullName: "Bob", ShareFraction: "1/4"},
		{FullName: "Carol", ShareFraction: "1/4"},
	})
	if !res.Valid || res.Exceeds100 || res.NeedsReview || res.OwnershipStatus != TapuOwnershipComplete {
		t.Fatalf("expected valid COMPLETE 100%% ownership, got %+v", res)
	}
	if res.Shareholders[0].DerivedAreaM2 != 625 || res.Shareholders[1].DerivedAreaM2 != 312.5 {
		t.Fatalf("unexpected derived areas: %+v", res.Shareholders)
	}
	if res.UnallocatedAreaM2 != 0 || res.AllocatedPct != 100 {
		t.Fatalf("expected 100%% allocated / 0 unallocated, got %.2f%% / %.2f", res.AllocatedPct, res.UnallocatedAreaM2)
	}

	// Case 2 (TAP-02): Submitted area 900 m2 for 1/2 of 1250 m2 must be overridden by 625 m2 and flagged
	wrongArea := 900.0
	resDisc := ValidateTapuOwnership(1250, []TapuShareholderValidationInput{
		{FullName: "Alice", ShareFraction: "1/2", SubmittedComputedArea: &wrongArea},
		{FullName: "Bob", ShareFraction: "1/2"},
	})
	if !resDisc.Valid || !resDisc.NeedsReview {
		t.Fatalf("expected valid but NeedsReview on area discrepancy, got %+v", resDisc)
	}
	if resDisc.Shareholders[0].DerivedAreaM2 != 625 || !resDisc.Shareholders[0].HasAreaDiscrepancy {
		t.Fatalf("expected derived area 625 and HasAreaDiscrepancy=true, got %+v", resDisc.Shareholders[0])
	}

	// Case 3 (TAP-03): Exact rational sum 1/3 + 1/3 + 1/3 = 100% (no floating-point drift!)
	resThirds := ValidateTapuOwnership(900, []TapuShareholderValidationInput{
		{FullName: "A", ShareFraction: "1/3"},
		{FullName: "B", ShareFraction: "1/3"},
		{FullName: "C", ShareFraction: "1/3"},
	})
	if !resThirds.Valid || resThirds.OwnershipStatus != TapuOwnershipComplete || resThirds.NeedsReview {
		t.Fatalf("exact rational 1/3+1/3+1/3 must equal COMPLETE 100%%, got %+v", resThirds)
	}

	// Case 4 (TAP-03): Incomplete ownership (1/2 + 1/4 = 75% -> 312.5 m2 unallocated, NeedsReview)
	resInc := ValidateTapuOwnership(1250, []TapuShareholderValidationInput{
		{FullName: "Alice", ShareFraction: "1/2"},
		{FullName: "Bob", ShareFraction: "1/4"},
	})
	if !resInc.Valid || resInc.OwnershipStatus != TapuOwnershipIncomplete || !resInc.NeedsReview {
		t.Fatalf("expected INCOMPLETE NeedsReview, got %+v", resInc)
	}
	if math.Abs(resInc.AllocatedPct-75.0) > 0.01 || math.Abs(resInc.UnallocatedAreaM2-312.5) > 0.01 {
		t.Fatalf("expected 75%% allocated & 312.5 m2 unallocated, got %.2f%% / %.2f", resInc.AllocatedPct, resInc.UnallocatedAreaM2)
	}

	// Case 5 (TAP-03): Total > 100% (1/2 + 3/4 = 125%) must be rejected
	resOver := ValidateTapuOwnership(1250, []TapuShareholderValidationInput{
		{FullName: "Alice", ShareFraction: "1/2"},
		{FullName: "Bob", ShareFraction: "3/4"},
	})
	if resOver.Valid || !resOver.Exceeds100 {
		t.Fatalf("expected >100%% total ownership to fail validation with Exceeds100=true, got %+v", resOver)
	}

	// Case 6 (TAP-01): Non-finite or non-positive total area must be rejected
	for _, badArea := range []float64{0, -100, math.NaN(), math.Inf(1)} {
		r := ValidateTapuOwnership(badArea, nil)
		if r.Valid {
			t.Fatalf("expected bad totalArea=%v to be rejected", badArea)
		}
	}
}
