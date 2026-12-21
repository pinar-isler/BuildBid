package services

import (
	"errors"
	"math"
	"strconv"
	"strings"
)

// ---------------------------------------------------------------------------
// Financial rounding and numeric policy (documented, enforced by tests)
//
//   * Money is stored as integer minor units (kurus/cents).
//   * Parsing never goes through float for money: ParseMinorUnits works on the
//     decimal string and rounds half away from zero at the 2nd decimal place.
//   * A line total is round_half_away(quantity * unit_price_minor). Quote totals
//     are the exact integer sum of line totals; totals are never re-rounded.
//   * Printed vs calculated totals are compared with FinancialToleranceMinor.
//   * Supported numeric range: |value| <= MaxSupportedAmount.
// ---------------------------------------------------------------------------

const (
	// MaxSupportedAmount is the largest absolute major-unit value accepted from input.
	MaxSupportedAmount = 1e12
	// MaxMinorUnits is MaxSupportedAmount expressed in minor units (safe for int64).
	MaxMinorUnits int64 = 1e14
	// FinancialToleranceMinor is the maximum absolute difference (in minor units)
	// between a printed and a calculated figure that is still treated as equal.
	// It covers per-line rounding performed by the issuing vendor (1 kurus per line
	// is not tolerated; 1 TRY/EUR/USD of total rounding is).
	FinancialToleranceMinor int64 = 100
)

// NumberLocale selects how ambiguous separators are interpreted.
type NumberLocale int

const (
	// LocaleAuto flags a lone separator followed by exactly three digits as ambiguous.
	LocaleAuto NumberLocale = iota
	// LocaleTR uses '.' as grouping and ',' as decimal separator (1.250,00).
	LocaleTR
	// LocaleEN uses ',' as grouping and '.' as decimal separator (1,250.00).
	LocaleEN
)

var (
	ErrNumberEmpty      = errors.New("empty numeric value")
	ErrNumberMalformed  = errors.New("malformed numeric value")
	ErrNumberAmbiguous  = errors.New("ambiguous numeric value: separator meaning cannot be determined")
	ErrNumberOutOfRange = errors.New("numeric value outside supported range")
)

// currency tokens that may surround a number; anything else is rejected.
var currencyTokens = []string{"tl", "try", "usd", "eur", "gbp", "\u20ba", "$", "\u20ac", "\u00a3"}

// ToMinorUnits converts a major currency amount (e.g. TRY) to integer minor units (kurus/cents).
// Non-finite or out-of-range values return 0; use ToMinorUnitsChecked where input is untrusted.
func ToMinorUnits(major float64) int64 {
	v, err := ToMinorUnitsChecked(major)
	if err != nil {
		return 0
	}
	return v
}

// ToMinorUnitsChecked converts major units to minor units, rejecting NaN, Inf and out-of-range values.
func ToMinorUnitsChecked(major float64) (int64, error) {
	if math.IsNaN(major) || math.IsInf(major, 0) {
		return 0, ErrNumberMalformed
	}
	if math.Abs(major) > MaxSupportedAmount {
		return 0, ErrNumberOutOfRange
	}
	return int64(math.Round(major * 100.0)), nil
}

// LineTotalMinor computes the rounded minor-unit total for a quantity and unit price in minor units.
func LineTotalMinor(qty float64, unitPriceMinor int64) int64 {
	v, err := LineTotalMinorChecked(qty, unitPriceMinor)
	if err != nil {
		return 0
	}
	return v
}

// LineTotalMinorChecked is LineTotalMinor with overflow and NaN protection.
func LineTotalMinorChecked(qty float64, unitPriceMinor int64) (int64, error) {
	if math.IsNaN(qty) || math.IsInf(qty, 0) {
		return 0, ErrNumberMalformed
	}
	total := math.Round(qty * float64(unitPriceMinor))
	if math.IsNaN(total) || math.IsInf(total, 0) || math.Abs(total) > float64(MaxMinorUnits) {
		return 0, ErrNumberOutOfRange
	}
	return int64(total), nil
}

// AddMinorChecked adds two minor-unit amounts and reports overflow.
func AddMinorChecked(a, b int64) (int64, error) {
	if (b > 0 && a > math.MaxInt64-b) || (b < 0 && a < math.MinInt64-b) {
		return 0, ErrNumberOutOfRange
	}
	return a + b, nil
}

// MinorAlmostEqual reports whether two minor-unit amounts differ by at most FinancialToleranceMinor.
func MinorAlmostEqual(a, b int64) bool {
	d := a - b
	if d < 0 {
		d = -d
	}
	return d <= FinancialToleranceMinor
}

type parsedDecimal struct {
	negative bool
	intPart  string // digits only, no leading zeros except "0"
	fracPart string // digits only
}

// stripCurrency removes one optional currency token from either end of the string.
func stripCurrency(s string) string {
	s = strings.TrimSpace(s)
	lower := strings.ToLower(s)
	for _, tok := range currencyTokens {
		if strings.HasPrefix(lower, tok) {
			s = strings.TrimSpace(s[len(tok):])
			lower = strings.ToLower(s)
			break
		}
	}
	for _, tok := range currencyTokens {
		if strings.HasSuffix(lower, tok) {
			s = strings.TrimSpace(s[:len(s)-len(tok)])
			break
		}
	}
	return s
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

// validGroups checks "1", "12", "123", "1 234", "12 345 678" style grouping (first 1-3 digits, rest exactly 3).
func validGroups(parts []string) bool {
	if len(parts) == 0 {
		return false
	}
	if len(parts[0]) < 1 || len(parts[0]) > 3 || !allDigits(parts[0]) {
		return false
	}
	if len(parts) > 1 && len(parts[0]) > 1 && parts[0][0] == '0' {
		return false
	}
	if len(parts) > 1 && parts[0] == "0" {
		return false
	}
	for _, p := range parts[1:] {
		if len(p) != 3 || !allDigits(p) {
			return false
		}
	}
	return true
}

func parseDecimalString(raw string, locale NumberLocale) (*parsedDecimal, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, ErrNumberEmpty
	}
	s = stripCurrency(s)
	if s == "" {
		return nil, ErrNumberEmpty
	}
	s = strings.ReplaceAll(s, "\u00a0", " ")

	neg := false
	switch s[0] {
	case '-':
		neg = true
		s = strings.TrimSpace(s[1:])
	case '+':
		s = strings.TrimSpace(s[1:])
	}
	if s == "" {
		return nil, ErrNumberMalformed
	}

	// Only digits, '.', ',' and plain spaces (as grouping) may remain.
	for _, r := range s {
		if !(r >= '0' && r <= '9') && r != '.' && r != ',' && r != ' ' {
			return nil, ErrNumberMalformed
		}
	}
	hasSpace := strings.Contains(s, " ")
	if hasSpace {
		// A space is only valid as a thousands separator between digit groups.
		spaceParts := strings.Split(s, " ")
		head := spaceParts[0]
		for _, p := range spaceParts[1:] {
			// tail group may contain a decimal separator after exactly 3 digits
			digits := p
			if i := strings.IndexAny(p, ".,"); i >= 0 {
				digits = p[:i]
			}
			if len(digits) != 3 || !allDigits(digits) {
				return nil, ErrNumberMalformed
			}
		}
		if i := strings.IndexAny(head, ".,"); i >= 0 || !allDigits(head) || len(head) > 3 {
			return nil, ErrNumberMalformed
		}
		s = strings.ReplaceAll(s, " ", "")
		// After removing spaces the remaining separators can only be a decimal one.
		if strings.Count(s, ".")+strings.Count(s, ",") > 1 {
			return nil, ErrNumberMalformed
		}
	}

	dots := strings.Count(s, ".")
	commas := strings.Count(s, ",")
	var intDigits, fracDigits string

	switch {
	case dots == 0 && commas == 0:
		if !allDigits(s) {
			return nil, ErrNumberMalformed
		}
		intDigits = s

	case dots > 0 && commas > 0:
		lastDot, lastComma := strings.LastIndex(s, "."), strings.LastIndex(s, ",")
		decSep, grpSep := byte(','), "."
		if lastDot > lastComma {
			decSep, grpSep = '.', ","
		}
		decIdx := strings.LastIndexByte(s, decSep)
		intRaw, fracRaw := s[:decIdx], s[decIdx+1:]
		if strings.Count(s, string(decSep)) != 1 || !allDigits(fracRaw) {
			return nil, ErrNumberMalformed
		}
		if strings.Contains(intRaw, string(decSep)) {
			return nil, ErrNumberMalformed
		}
		if !validGroups(strings.Split(intRaw, grpSep)) {
			return nil, ErrNumberMalformed
		}
		// Explicit locale must agree with the separators actually used.
		if (locale == LocaleTR && decSep != ',') || (locale == LocaleEN && decSep != '.') {
			return nil, ErrNumberMalformed
		}
		intDigits, fracDigits = strings.ReplaceAll(intRaw, grpSep, ""), fracRaw

	default:
		sep := "."
		if commas > 0 {
			sep = ","
		}
		count := strings.Count(s, sep)
		parts := strings.Split(s, sep)
		if count > 1 {
			// Repeated single separator type can only be grouping (1.250.000).
			if !validGroups(parts) {
				return nil, ErrNumberMalformed
			}
			if (locale == LocaleTR && sep != ".") || (locale == LocaleEN && sep != ",") {
				return nil, ErrNumberMalformed
			}
			intDigits = strings.Join(parts, "")
			break
		}
		left, right := parts[0], parts[1]
		if left == "" && right != "" {
			// ".5" / ",5" style: leading separator is a decimal point.
			left = "0"
		}
		if !allDigits(left) || !allDigits(right) {
			return nil, ErrNumberMalformed
		}
		isDecimal := false
		switch {
		case len(right) != 3 || left == "0" || (len(left) > 3):
			isDecimal = true // unambiguous decimal (e.g. 12,5 / 0.250 / 1234.567)
		case locale == LocaleTR:
			isDecimal = sep == ","
		case locale == LocaleEN:
			isDecimal = sep == "."
		default:
			return nil, ErrNumberAmbiguous
		}
		// When an explicit locale says this separator is grouping, validate group shape.
		if isDecimal {
			if (locale == LocaleTR && sep == ".") && len(right) != 3 {
				return nil, ErrNumberMalformed
			}
			if (locale == LocaleEN && sep == ",") && len(right) != 3 {
				return nil, ErrNumberMalformed
			}
			intDigits, fracDigits = left, right
		} else {
			intDigits = left + right
		}
	}

	if len(fracDigits) > 8 {
		return nil, ErrNumberMalformed
	}
	intDigits = strings.TrimLeft(intDigits, "0")
	if intDigits == "" {
		intDigits = "0"
	}
	if len(intDigits) > 13 {
		return nil, ErrNumberOutOfRange
	}
	return &parsedDecimal{negative: neg, intPart: intDigits, fracPart: fracDigits}, nil
}

// ParseDecimalStrict parses a decimal quantity or amount strictly. See ErrNumber* for failure modes.
func ParseDecimalStrict(raw string, locale NumberLocale) (float64, error) {
	p, err := parseDecimalString(raw, locale)
	if err != nil {
		return 0, err
	}
	canonical := p.intPart
	if p.fracPart != "" {
		canonical += "." + p.fracPart
	}
	v, err := strconv.ParseFloat(canonical, 64)
	if err != nil {
		return 0, ErrNumberMalformed
	}
	if v > MaxSupportedAmount {
		return 0, ErrNumberOutOfRange
	}
	if p.negative {
		v = -v
	}
	return v, nil
}

// ParseMinorUnits parses a money string directly to integer minor units without float arithmetic.
// Amounts with more than two decimals are rounded half away from zero.
func ParseMinorUnits(raw string, locale NumberLocale) (int64, error) {
	p, err := parseDecimalString(raw, locale)
	if err != nil {
		return 0, err
	}
	frac := p.fracPart
	for len(frac) < 3 {
		frac += "0"
	}
	whole, err := strconv.ParseInt(p.intPart, 10, 64)
	if err != nil || whole > int64(MaxSupportedAmount) {
		return 0, ErrNumberOutOfRange
	}
	minor := whole*100 + int64(frac[0]-'0')*10 + int64(frac[1]-'0')
	if frac[2] >= '5' {
		minor++
	}
	if p.negative {
		minor = -minor
	}
	return minor, nil
}

// ParseFlexibleFloat parses TR/EN formatted numbers strictly. It rejects malformed, non-finite,
// scientific-notation and ambiguous inputs. Ambiguous single-separator values (e.g. "1.250")
// return ErrNumberAmbiguous unless locale context is supplied through ParseDecimalStrict.
func ParseFlexibleFloat(raw string) (float64, error) {
	return ParseDecimalStrict(raw, LocaleAuto)
}

// InferNumberLocale inspects the cells of a document to decide the locale used by its numbers.
// It returns LocaleAuto when no decisive or only conflicting evidence is present.
func InferNumberLocale(cells []string) NumberLocale {
	locale := LocaleAuto
	for _, raw := range cells {
		s := strings.TrimSpace(stripCurrency(raw))
		s = strings.TrimLeft(s, "+-")
		dots, commas := strings.Count(s, "."), strings.Count(s, ",")
		var found NumberLocale
		switch {
		case dots > 0 && commas > 0:
			if strings.LastIndex(s, ",") > strings.LastIndex(s, ".") {
				found = LocaleTR
			} else {
				found = LocaleEN
			}
		case dots == 1 && commas == 0:
			if i := strings.Index(s, "."); len(s)-i-1 != 3 {
				found = LocaleEN
			}
		case commas == 1 && dots == 0:
			if i := strings.Index(s, ","); len(s)-i-1 != 3 {
				found = LocaleTR
			}
		case dots > 1 && commas == 0:
			found = LocaleTR
		case commas > 1 && dots == 0:
			found = LocaleEN
		}
		if found == LocaleAuto {
			continue
		}
		if locale == LocaleAuto {
			locale = found
		} else if locale != found {
			return LocaleAuto
		}
	}
	return locale
}

// DescribeNumberError returns a short user-facing reason for a parse failure.
func DescribeNumberError(err error) string {
	switch {
	case errors.Is(err, ErrNumberEmpty):
		return "value is empty"
	case errors.Is(err, ErrNumberAmbiguous):
		return "value is ambiguous (use 1250,00 or 1,250.00 style)"
	case errors.Is(err, ErrNumberOutOfRange):
		return "value is outside the supported range"
	case err != nil:
		return "value is not a valid number"
	}
	return ""
}
