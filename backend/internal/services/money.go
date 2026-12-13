package services

import (
	"errors"
	"math"
	"regexp"
	"strconv"
	"strings"
)

var nonNumericFloatCharsRe = regexp.MustCompile(`[^\d.,-]`)

// ToMinorUnits converts a major currency amount (e.g. TRY) to integer minor units (kurus/cents).
func ToMinorUnits(major float64) int64 {
	return int64(math.Round(major * 100.0))
}

// LineTotalMinor computes the rounded minor-unit total for a quantity and unit price in minor units.
func LineTotalMinor(qty float64, unitPriceMinor int64) int64 {
	return int64(math.Round(qty * float64(unitPriceMinor)))
}

// ParseFlexibleFloat parses localized numeric strings (supporting TR/US comma/dot separators and currency text).
func ParseFlexibleFloat(raw string) (float64, error) {
	s := nonNumericFloatCharsRe.ReplaceAllString(strings.TrimSpace(raw), "")
	if s == "" {
		return 0, errors.New("empty numeric value")
	}
	if strings.Contains(s, ",") && strings.Contains(s, ".") {
		if strings.LastIndex(s, ",") > strings.LastIndex(s, ".") {
			s = strings.ReplaceAll(strings.ReplaceAll(s, ".", ""), ",", ".")
		} else {
			s = strings.ReplaceAll(s, ",", "")
		}
	} else if strings.Contains(s, ",") {
		s = strings.ReplaceAll(s, ",", ".")
	}
	return strconv.ParseFloat(s, 64)
}
