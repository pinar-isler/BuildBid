package services

import "testing"

func TestMaterialSpecConflictsBlocked(t *testing.T) {
	conflicts := []struct {
		name   string
		a      string
		b      string
		reason string
	}{
		{"C30 vs C25 EN", "Ready-mix C30 concrete", "Ready-mix C25 concrete", "concrete_grade_mismatch"},
		{"C30 vs C25 TR", "Betonarme imalatı C30/37", "Betonarme imalatı C25/30", "concrete_grade_mismatch"},
		{"B420C vs B500C EN", "Ribbed steel reinforcement B420C", "Ribbed steel reinforcement B500C", "steel_grade_mismatch"},
		{"B420C vs B500C TR", "Nervürlü inşaat demiri B420C", "Nervürlü inşaat demiri B500C", "steel_grade_mismatch"},
		{"PVC vs Aluminium EN", "PVC double-glazed window", "Aluminium double-glazed window", "material_type_mismatch"},
		{"PVC vs Alüminyum TR", "PVC doğrama pencere", "Alüminyum doğrama pencere", "material_type_mismatch"},
		{"10cm vs 20cm AAC EN", "10 cm aerated concrete block", "20 cm aerated concrete block", "dimension_mismatch"},
		{"10cm vs 20cm Gazbeton TR", "10cm gazbeton duvar bloğu", "20 cm gazbeton duvar bloğu", "dimension_mismatch"},
		{"12.5mm vs 15mm gypsum", "Gypsum board 12.5 mm", "Gypsum board 15 mm", "dimension_mismatch"},
		{"Fire door vs standard door EN", "Fire-resistant steel door EI60", "Standard steel door", "fire_rating_mismatch"},
		{"Yangın kapısı vs normal kapı TR", "Yangına dayanıklı kapı", "İç mekan kapısı", "fire_rating_mismatch"},
		{"12kW vs 24kW heat pump", "Heat pump 12 kW", "Heat pump 24 kW", "rating_mismatch:kw"},
	}

	for _, tc := range conflicts {
		t.Run(tc.name, func(t *testing.T) {
			got := CheckMaterialSpecCompatibility(tc.a, tc.b)
			if got.Compatible {
				t.Fatalf("expected conflict for %q vs %q, got compatible (%+v)", tc.a, tc.b, got)
			}
			if got.ConflictReason != tc.reason {
				t.Errorf("ConflictReason = %q, want %q", got.ConflictReason, tc.reason)
			}
		})
	}
}

func TestMaterialSpecCompatibleAndSynonyms(t *testing.T) {
	compatible := [][2]string{
		{"Ready-mix C30/37 concrete", "C30 concrete"},
		{"10 cm aerated concrete", "100 mm gazbeton"},
		{"Aluminium double-glazed window", "Alüminyum çift camlı pencere"},
		{"B420C steel rebar", "B420C nervürlü demir"},
		{"Fire-resistant door EI60", "Yangına dayanıklı kapı EI60"},
	}
	for _, pair := range compatible {
		got := CheckMaterialSpecCompatibility(pair[0], pair[1])
		if !got.Compatible || got.NeedsReview {
			t.Errorf("expected clean compatible match for %q vs %q, got %+v", pair[0], pair[1], got)
		}
	}
}

func TestMaterialSpecUnverifiedTriggersNeedsReview(t *testing.T) {
	got := CheckMaterialSpecCompatibility("C30 concrete", "Ready-mix concrete")
	if !got.Compatible || !got.NeedsReview {
		t.Fatalf("expected Compatible=true, NeedsReview=true when grade is only on one side, got %+v", got)
	}
	gotDim := CheckMaterialSpecCompatibility("10 cm aerated concrete", "Aerated concrete block")
	if !gotDim.Compatible || !gotDim.NeedsReview {
		t.Fatalf("expected NeedsReview when thickness is missing on one side, got %+v", gotDim)
	}
}
