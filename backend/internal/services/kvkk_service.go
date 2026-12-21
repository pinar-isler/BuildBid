package services

import (
	"encoding/json"
	"regexp"
	"strings"

	"buildbid/backend/internal/models"
)

// IsValidTCKN validates an 11-digit Turkish Republic Identification Number using the official checksum.
func IsValidTCKN(id string) bool {
	s := strings.TrimSpace(id)
	if len(s) != 11 || s[0] == '0' {
		return false
	}
	digits := make([]int, 11)
	for i := 0; i < 11; i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
		digits[i] = int(s[i] - '0')
	}

	oddSum := digits[0] + digits[2] + digits[4] + digits[6] + digits[8]
	evenSum := digits[1] + digits[3] + digits[5] + digits[7]
	d10 := ((oddSum * 7) - evenSum) % 10
	if d10 < 0 {
		d10 += 10
	}
	if digits[9] != d10 {
		return false
	}

	totalFirstTen := 0
	for i := 0; i < 10; i++ {
		totalFirstTen += digits[i]
	}
	return digits[10] == (totalFirstTen % 10)
}

// MaskTCKN masks an 11-digit ID as first 3 + 6 asterisks + last 2 (123******01).
func MaskTCKN(id string) string {
	s := strings.TrimSpace(id)
	if len(s) != 11 {
		return ""
	}
	return s[:3] + "******" + s[9:]
}

// ScrubTCKNText masks 11-digit national ID / TCKN occurrences in free text or JSON strings.
var digitRunRe = regexp.MustCompile(`[1-9][0-9]{10}`)

// ScrubTCKNText replaces any 11-digit national ID / TCKN sequence with its masked form.
func ScrubTCKNText(input string) string {
	return digitRunRe.ReplaceAllStringFunc(input, func(match string) string {
		return MaskTCKN(match)
	})
}

// ScrubTCKNFromText keeps compatibility with tests expecting ScrubTCKNFromText.
func ScrubTCKNFromText(input string) string {
	return ScrubTCKNText(input)
}

var maskedTCKNRe = regexp.MustCompile(`^[1-9][0-9]{1,2}\*{6,7}[0-9]{2}$`)

func isAlreadyMaskedTCKN(s string) bool {
	trimmed := strings.TrimSpace(s)
	return maskedTCKNRe.MatchString(trimmed) ||
		strings.Contains(trimmed, "**") ||
		strings.Contains(strings.ToUpper(trimmed), "XXX")
}

// MaskNationalID masks an 11-digit TCKN (validated via IsValidTCKN) or synthetic identifier,
// returning an empty string only when the input is empty.
func MaskNationalID(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if isAlreadyMaskedTCKN(s) {
		return s
	}
	if IsValidTCKN(s) || len(s) == 11 {
		if masked := MaskTCKN(s); masked != "" {
			return masked
		}
	}
	if len(s) >= 5 {
		return s[:3] + strings.Repeat("*", len(s)-5) + s[len(s)-2:]
	}
	return strings.Repeat("*", len(s))
}

func scrubJSONStrings(v any) any {
	switch val := v.(type) {
	case map[string]any:
		for k, child := range val {
			if k == "nationalId" {
				if s, ok := child.(string); ok && strings.TrimSpace(s) != "" {
					val[k] = MaskNationalID(s)
					continue
				}
				delete(val, k)
				continue
			}
			val[k] = scrubJSONStrings(child)
		}
		return val
	case []any:
		for i, child := range val {
			val[i] = scrubJSONStrings(child)
		}
		return val
	case string:
		return ScrubTCKNText(val)
	default:
		return v
	}
}

// SanitizeTitleDeedPayloadJSON scrubs/masks TCKNs across the entire payload before cache/DB/log writes.
func SanitizeTitleDeedPayloadJSON(raw []byte) ([]byte, error) {
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return []byte(ScrubTCKNText(string(raw))), nil
	}

	cleanedVal := scrubJSONStrings(payload)
	cleaned, err := json.Marshal(cleanedVal)
	if err != nil {
		return nil, err
	}
	return []byte(ScrubTCKNText(string(cleaned))), nil
}

// SanitizeShareholderEquity masks any 11-digit national ID patterns on a shareholder record in place.
func SanitizeShareholderEquity(eq *models.ShareholderEquity) {
	if eq == nil {
		return
	}
	eq.FullName = strings.TrimSpace(ScrubTCKNText(eq.FullName))
	eq.ShareFraction = strings.TrimSpace(ScrubTCKNText(eq.ShareFraction))
	if trimmed := strings.TrimSpace(eq.MaskedNationalID); trimmed != "" {
		eq.MaskedNationalID = ScrubTCKNText(trimmed)
	}
}

// SanitizeTitleDeedRecord scrubs/masks TCKN patterns across a title deed record and its shareholders in place.
func SanitizeTitleDeedRecord(deed *models.TitleDeedRecord) {
	if deed == nil {
		return
	}
	deed.Province = strings.TrimSpace(ScrubTCKNText(deed.Province))
	deed.District = strings.TrimSpace(ScrubTCKNText(deed.District))
	deed.Neighborhood = strings.TrimSpace(ScrubTCKNText(deed.Neighborhood))
	deed.BlockNo = strings.TrimSpace(ScrubTCKNText(deed.BlockNo))
	deed.ParcelNo = strings.TrimSpace(ScrubTCKNText(deed.ParcelNo))
	deed.SheetNo = strings.TrimSpace(ScrubTCKNText(deed.SheetNo))
	deed.LandUseType = strings.TrimSpace(ScrubTCKNText(deed.LandUseType))

	for i := range deed.ShareholderEquities {
		SanitizeShareholderEquity(&deed.ShareholderEquities[i])
	}
}
