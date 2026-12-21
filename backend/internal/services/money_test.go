package services

import (
	"errors"
	"math"
	"testing"
)

// FIN-04 regression: the old parser stripped every non-numeric rune, so "12abc34" parsed as 1234.
func TestParseFlexibleFloatRejectsMalformed(t *testing.T) {
	for _, bad := range []string{"12abc34", "NaN", "Infinity", "-Inf", "1e5", "1E+3", "1.2.3,4", "1,25.0,0", "abc", "--5", "1..5", "1,,5", "12 3", "99999999999999999999"} {
		if v, err := ParseFlexibleFloat(bad); err == nil {
			t.Errorf("ParseFlexibleFloat(%q) = %v, want error", bad, v)
		}
	}
}

func TestParseDecimalStrictLocaleFormats(t *testing.T) {
	cases := []struct {
		in     string
		locale NumberLocale
		want   float64
	}{
		{"1.250,00", LocaleAuto, 1250},
		{"1,250.00", LocaleAuto, 1250},
		{"1.250,75", LocaleTR, 1250.75},
		{"1,250.75", LocaleEN, 1250.75},
		{"₺ 1.250,75", LocaleAuto, 1250.75},
		{"1250 TL", LocaleAuto, 1250},
		{"$1,250.5", LocaleAuto, 1250.5},
		{"12,5", LocaleAuto, 12.5},
		{"12.5", LocaleAuto, 12.5},
		{"0.250", LocaleAuto, 0.25},
		{"1.250.000", LocaleAuto, 1250000},
		{"1,250,000", LocaleAuto, 1250000},
		{"1 250,50", LocaleAuto, 1250.5},
		{"-42,10", LocaleAuto, -42.1},
		{"1.250", LocaleTR, 1250},
		{"1.250", LocaleEN, 1.25},
		{"1,250", LocaleEN, 1250},
		{"1,250", LocaleTR, 1.25},
		{"0", LocaleAuto, 0},
		{"1234.567", LocaleAuto, 1234.567},
	}
	for _, tc := range cases {
		got, err := ParseDecimalStrict(tc.in, tc.locale)
		if err != nil {
			t.Errorf("ParseDecimalStrict(%q, %d) error: %v", tc.in, tc.locale, err)
			continue
		}
		if math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("ParseDecimalStrict(%q, %d) = %v, want %v", tc.in, tc.locale, got, tc.want)
		}
	}
}

func TestParseDecimalStrictAmbiguousIsFlagged(t *testing.T) {
	for _, in := range []string{"1.250", "1,250", "12.345", "999,999"} {
		_, err := ParseDecimalStrict(in, LocaleAuto)
		if !errors.Is(err, ErrNumberAmbiguous) {
			t.Errorf("ParseDecimalStrict(%q) err = %v, want ErrNumberAmbiguous", in, err)
		}
	}
}

func TestParseDecimalStrictRange(t *testing.T) {
	if _, err := ParseDecimalStrict("1000000000001", LocaleAuto); !errors.Is(err, ErrNumberOutOfRange) {
		t.Fatalf("expected out of range, got %v", err)
	}
	if _, err := ParseMinorUnits("9999999999999999", LocaleAuto); !errors.Is(err, ErrNumberOutOfRange) {
		t.Fatalf("expected out of range for minor units, got %v", err)
	}
}

func TestParseMinorUnitsExactAndRounding(t *testing.T) {
	cases := map[string]int64{
		"1.250,75": 125075,
		"0,10":     10,
		"19.99":    1999,
	}
	for in, want := range cases {
		got, err := ParseMinorUnits(in, LocaleAuto)
		if err != nil || got != want {
			t.Errorf("ParseMinorUnits(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	// Half away from zero at the third decimal.
	if got, _ := ParseMinorUnits("10,005", LocaleTR); got != 1001 {
		t.Errorf("10,005 -> %d, want 1001", got)
	}
	if got, _ := ParseMinorUnits("-10,005", LocaleTR); got != -1001 {
		t.Errorf("-10,005 -> %d, want -1001", got)
	}
	if got, _ := ParseMinorUnits("10.004", LocaleEN); got != 1000 {
		t.Errorf("10.004 -> %d, want 1000", got)
	}
}

func TestMoneyOverflowProtection(t *testing.T) {
	if _, err := ToMinorUnitsChecked(math.NaN()); err == nil {
		t.Error("NaN must be rejected")
	}
	if _, err := ToMinorUnitsChecked(math.Inf(1)); err == nil {
		t.Error("Inf must be rejected")
	}
	if _, err := ToMinorUnitsChecked(5e12); err == nil {
		t.Error("out-of-range must be rejected")
	}
	if got := ToMinorUnits(math.NaN()); got != 0 {
		t.Errorf("ToMinorUnits(NaN) = %d, want 0", got)
	}
	if _, err := LineTotalMinorChecked(1e12, 1e14); err == nil {
		t.Error("line total overflow must be rejected")
	}
	if _, err := AddMinorChecked(math.MaxInt64, 1); err == nil {
		t.Error("AddMinorChecked overflow must be rejected")
	}
	if got, err := LineTotalMinorChecked(2.5, 1000); err != nil || got != 2500 {
		t.Errorf("LineTotalMinorChecked(2.5,1000) = %d, %v", got, err)
	}
}

func TestMinorAlmostEqualTolerance(t *testing.T) {
	if !MinorAlmostEqual(100000, 100100) {
		t.Error("difference equal to tolerance must pass")
	}
	if MinorAlmostEqual(100000, 100101) {
		t.Error("difference above tolerance must fail")
	}
}

func TestInferNumberLocale(t *testing.T) {
	if got := InferNumberLocale([]string{"1.250", "2.500,00"}); got != LocaleTR {
		t.Errorf("TR evidence -> %d", got)
	}
	if got := InferNumberLocale([]string{"1.250", "2,500.50"}); got != LocaleEN {
		t.Errorf("EN evidence -> %d", got)
	}
	if got := InferNumberLocale([]string{"1.250", "2,500.50", "3.500,00"}); got != LocaleAuto {
		t.Errorf("conflicting evidence must stay auto, got %d", got)
	}
	if got := InferNumberLocale([]string{"1.250"}); got != LocaleAuto {
		t.Errorf("no evidence must stay auto, got %d", got)
	}
}
