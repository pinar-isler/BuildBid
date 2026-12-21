package services

import (
	"math"
	"testing"

	"buildbid/backend/internal/models"
)

func mkInv(id uint, code, name, unit string, stock float64) models.ContractorInventoryItem {
	return models.ContractorInventoryItem{
		ID:             id,
		ContractorID:   1,
		ItemCode:       code,
		ItemName:       name,
		NormalizedName: NormalizeInventoryName(name),
		Unit:           unit,
		StockQuantity:  stock,
		IsAvailable:    true,
	}
}

// INV-01 regression: distinguish sufficient stock, exact stock, insufficient stock, out of stock, and missing.
func TestInventoryStockSufficiencyStatuses(t *testing.T) {
	inv := []models.ContractorInventoryItem{
		mkInv(1, "CON-30", "Ready-mix C30 concrete", "m3", 500),
		mkInv(2, "STL-420", "Steel rebar B420C", "kg", 220),
		mkInv(3, "PNT-01", "Interior acrylic paint", "l", 10),
		mkInv(4, "DR-01", "Steel entrance door", "ea", 0),
	}

	lines := []InventoryCheckInput{
		{RawDescription: "Ready-mix C30 concrete", Quantity: 220, Unit: "m³"},
		{RawDescription: "Steel rebar B420C", Quantity: 220, Unit: "kg"},
		{RawDescription: "Interior acrylic paint", Quantity: 220, Unit: "lt"},
		{RawDescription: "Steel entrance door", Quantity: 220, Unit: "adet"},
		{RawDescription: "Ceramic wall tiles", Quantity: 50, Unit: "m2"},
	}

	rep := EvaluateInventoryForLines(lines, inv)
	if rep.CanSubmit {
		t.Fatalf("expected CanSubmit=false when shortages/out-of-stock/missing exist")
	}

	want := []struct {
		status   string
		shortage float64
	}{
		{InventoryStatusMatched, 0},
		{InventoryStatusMatched, 0},
		{InventoryStatusInsufficientStock, 210},
		{InventoryStatusOutOfStock, 220},
		{InventoryStatusMissing, 0},
	}

	for i, w := range want {
		got := rep.Items[i]
		if got.Status != w.status {
			t.Errorf("line %d (%s): status=%s, want %s (eval=%+v)", i, got.RawDescription, got.Status, w.status, got)
		}
		if math.Abs(got.ShortageQuantity-w.shortage) > 1e-6 {
			t.Errorf("line %d (%s): shortage=%v, want %v", i, got.RawDescription, got.ShortageQuantity, w.shortage)
		}
	}
	if rep.MatchedCount != 2 || rep.InsufficientCount != 1 || rep.OutOfStockCount != 1 || rep.MissingCount != 1 {
		t.Errorf("unexpected counts: %+v", rep)
	}
}

// INV-02 regression: tonnes converted to kg; incompatible units trigger NEEDS_REVIEW.
func TestInventoryUnitConversionAndIncompatibility(t *testing.T) {
	inv := []models.ContractorInventoryItem{
		mkInv(1, "STL-1", "Steel rebar B420C", "kg", 2000),
		mkInv(2, "CON-1", "Ready-mix C30 concrete", "m3", 100),
	}
	lines := []InventoryCheckInput{
		{RawDescription: "Steel rebar B420C", Quantity: 1.5, Unit: "ton"},    // 1500 kg <= 2000 kg -> MATCHED
		{RawDescription: "Ready-mix C30 concrete", Quantity: 50, Unit: "m2"}, // m2 vs m3 -> NEEDS_REVIEW
	}

	rep := EvaluateInventoryForLines(lines, inv)
	if rep.Items[0].Status != InventoryStatusMatched || math.Abs(rep.Items[0].RequiredQuantity-1500) > 1e-6 {
		t.Fatalf("expected ton->kg match of 1500 kg, got %+v", rep.Items[0])
	}
	if rep.Items[1].Status != InventoryStatusNeedsReview {
		t.Fatalf("expected NEEDS_REVIEW for m2 vs m3, got %+v", rep.Items[1])
	}
}

// INV-03 regression: conflicting specs never auto-match.
func TestInventorySpecConflictsNotAutoMatched(t *testing.T) {
	inv := []models.ContractorInventoryItem{
		mkInv(1, "", "Ready-mix C25 concrete", "m3", 1000),
		mkInv(2, "", "Ribbed steel reinforcement B500C", "ton", 100),
		mkInv(3, "", "Aluminium double-glazed window", "m2", 500),
		mkInv(4, "", "20 cm aerated concrete block", "m2", 500),
		mkInv(5, "", "Standard steel door", "ea", 50),
	}
	lines := []InventoryCheckInput{
		{RawDescription: "Ready-mix C30 concrete", Quantity: 10, Unit: "m3"},
		{RawDescription: "Ribbed steel reinforcement B420C", Quantity: 5, Unit: "ton"},
		{RawDescription: "PVC double-glazed window", Quantity: 20, Unit: "m2"},
		{RawDescription: "10 cm aerated concrete block", Quantity: 30, Unit: "m2"},
		{RawDescription: "Fire-resistant steel door EI60", Quantity: 2, Unit: "ea"},
	}

	rep := EvaluateInventoryForLines(lines, inv)
	for i, item := range rep.Items {
		if item.Status == InventoryStatusMatched {
			t.Errorf("line %d (%s) must NOT match conflicting spec %s", i, item.RawDescription, item.MatchedItemName)
		}
	}
}

// INV-04 regression: repeated material requirements are aggregated before checking stock.
func TestInventoryAggregatesRepeatedMaterialDemand(t *testing.T) {
	inv := []models.ContractorInventoryItem{
		mkInv(1, "STL-1", "Steel rebar B420C", "kg", 100),
	}
	lines := []InventoryCheckInput{
		{RawDescription: "Steel rebar B420C", Quantity: 70, Unit: "kg"},
		{RawDescription: "Steel rebar B420C", Quantity: 60, Unit: "kg"},
	}

	rep := EvaluateInventoryForLines(lines, inv)
	if rep.CanSubmit {
		t.Fatalf("expected CanSubmit=false when aggregated demand (130) exceeds stock (100)")
	}
	for i, it := range rep.Items {
		if it.Status != InventoryStatusInsufficientStock {
			t.Errorf("line %d: expected INSUFFICIENT_STOCK, got %s", i, it.Status)
		}
		if math.Abs(it.CombinedRequiredQuantity-130) > 1e-6 {
			t.Errorf("line %d: combined_required=%v, want 130", i, it.CombinedRequiredQuantity)
		}
		if math.Abs(it.ShortageQuantity-30) > 1e-6 {
			t.Errorf("line %d: shortage=%v, want 30", i, it.ShortageQuantity)
		}
	}
	if len(rep.AggregatedByItem) != 1 || rep.AggregatedByItem[0].LineCount != 2 || math.Abs(rep.AggregatedByItem[0].ShortageQuantity-30) > 1e-6 {
		t.Errorf("unexpected aggregated summary: %+v", rep.AggregatedByItem)
	}
}
