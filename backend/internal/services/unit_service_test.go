package services

import (
	"math"
	"strings"
	"testing"
)

func TestNormalizeUnitAliases(t *testing.T) {
	cases := []struct {
		in        string
		canonical string
		dim       UnitDimension
	}{
		{"m²", "m2", DimArea},
		{"M2", "m2", DimArea},
		{"sqm", "m2", DimArea},
		{"metrekare", "m2", DimArea},
		{"m³", "m3", DimVolume},
		{"m3", "m3", DimVolume},
		{"cubic meter", "m3", DimVolume},
		{"metreküp", "m3", DimVolume},
		{"kg", "kg", DimMass},
		{"kilogram", "kg", DimMass},
		{"ton", "ton", DimMass},
		{"tonne", "ton", DimMass},
		{"t", "ton", DimMass},
		{"adet", "ea", DimCount},
		{"pcs", "ea", DimCount},
		{"pc", "ea", DimCount},
		{"piece", "ea", DimCount},
		{"metre", "m", DimLength},
		{"meter", "m", DimLength},
		{"m", "m", DimLength},
		{"lump sum", "lump_sum", DimLumpSum},
		{"götürü", "lump_sum", DimLumpSum},
		{"set", "set", DimSet},
		{"takım", "set", DimSet},
		{"paket", "pack", DimPack},
		{"torba", "bag", DimBag},
	}
	for _, tc := range cases {
		got := NormalizeUnit(tc.in)
		if !got.Known || got.Canonical != tc.canonical || got.Dimension != tc.dim {
			t.Errorf("NormalizeUnit(%q) = %+v, want canonical=%s dim=%s", tc.in, got, tc.canonical, tc.dim)
		}
	}
}

func TestConvertQuantityCompatible(t *testing.T) {
	cases := []struct {
		qty  float64
		from string
		to   string
		want float64
	}{
		{2.5, "ton", "kg", 2500},
		{2500, "kg", "tonne", 2.5},
		{500, "g", "kg", 0.5},
		{150, "cm", "m", 1.5},
		{2500, "mm", "metre", 2.5},
		{10, "m²", "metrekare", 10},
		{12, "m³", "cubic meter", 12},
		{4, "adet", "pcs", 4},
		{1, "lump sum", "götürü", 1},
		{3, "set", "takım", 3},
	}
	for _, tc := range cases {
		got, ok, reason := ConvertQuantity(tc.qty, tc.from, tc.to)
		if !ok {
			t.Errorf("ConvertQuantity(%v, %q, %q) failed: %s", tc.qty, tc.from, tc.to, reason)
			continue
		}
		if math.Abs(got-tc.want) > 1e-6 {
			t.Errorf("ConvertQuantity(%v, %q, %q) = %v, want %v", tc.qty, tc.from, tc.to, got, tc.want)
		}
	}
}

func TestConvertQuantityRejectsIncompatibleUnknownMissing(t *testing.T) {
	incompatible := [][2]string{
		{"m2", "m3"},
		{"m3", "kg"},
		{"ton", "m3"},
		{"m", "m2"},
		{"lump sum", "pcs"},
		{"set", "adet"},
		{"pack", "ea"},
		{"bag", "kg"},
		{"box", "pcs"},
	}
	for _, pair := range incompatible {
		if _, ok, reason := ConvertQuantity(10, pair[0], pair[1]); ok || !strings.HasPrefix(reason, "incompatible_units") {
			t.Errorf("expected incompatible_units for %s -> %s, got ok=%v reason=%q", pair[0], pair[1], ok, reason)
		}
	}

	if _, ok, reason := ConvertQuantity(10, "", "kg"); ok || reason != "missing_unit" {
		t.Errorf("expected missing_unit, got ok=%v reason=%q", ok, reason)
	}
	if _, ok, reason := ConvertQuantity(10, "kg", ""); ok || reason != "missing_unit" {
		t.Errorf("expected missing_unit, got ok=%v reason=%q", ok, reason)
	}
	if _, ok, reason := ConvertQuantity(10, "foobarunit", "kg"); ok || !strings.HasPrefix(reason, "unknown_unit") {
		t.Errorf("expected unknown_unit, got ok=%v reason=%q", ok, reason)
	}
	if _, ok, reason := ConvertQuantity(10, "foobarunit", "foobarunit"); ok || !strings.HasPrefix(reason, "unknown_unit") {
		t.Errorf("expected unknown_unit even when identical unknown strings, got ok=%v reason=%q", ok, reason)
	}
}
