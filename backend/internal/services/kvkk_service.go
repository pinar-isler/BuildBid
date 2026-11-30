package services

import (
	"regexp"
	"strings"

	"buildbid/backend/internal/models"
)

// tcknCandidatePattern, 11 haneli sayısal dizileri yakalar.
var tcknCandidatePattern = regexp.MustCompile(`\b[1-9][0-9]{10}\b`)

// IsValidTCKN, 11 haneli T.C. Kimlik Numarasının ilk hane ve mod-10/mod-11 doğrulamasını yapar.
func IsValidTCKN(tckn string) bool {
	s := strings.TrimSpace(tckn)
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

	tenth := ((oddSum * 7) - evenSum) % 10
	if tenth < 0 {
		tenth += 10
	}
	if digits[9] != tenth {
		return false
	}

	firstTenSum := 0
	for i := 0; i < 10; i++ {
		firstTenSum += digits[i]
	}

	return digits[10] == (firstTenSum % 10)
}

// MaskTCKN, 11 haneli kimlik numarasını KVKK uyumlu formatta maskeler (ör. 12345678901 -> 123******01).
func MaskTCKN(tckn string) string {
	s := strings.TrimSpace(tckn)
	if len(s) != 11 {
		return ScrubTCKNFromText(s)
	}
	return s[:3] + "******" + s[9:]
}

// ScrubTCKNFromText, metin içindeki 11 haneli T.C. Kimlik Numaralarını maskeler.
func ScrubTCKNFromText(text string) string {
	if strings.TrimSpace(text) == "" {
		return text
	}
	return tcknCandidatePattern.ReplaceAllStringFunc(text, func(match string) string {
		return MaskTCKN(match)
	})
}

// SanitizeShareholderEquity, paydaş kaydındaki metin alanlarında TCKN kalıplarını temizler.
func SanitizeShareholderEquity(eq *models.ShareholderEquity) {
	if eq == nil {
		return
	}
	eq.FullName = strings.TrimSpace(ScrubTCKNFromText(eq.FullName))
	eq.ShareFraction = strings.TrimSpace(ScrubTCKNFromText(eq.ShareFraction))
}

// SanitizeTitleDeedRecord, tapu kaydı ve bağlı paydaş listesini KVKK maskelemesinden geçirir.
func SanitizeTitleDeedRecord(deed *models.TitleDeedRecord) {
	if deed == nil {
		return
	}
	deed.Neighborhood = strings.TrimSpace(ScrubTCKNFromText(deed.Neighborhood))
	deed.LandUseType = strings.TrimSpace(ScrubTCKNFromText(deed.LandUseType))

	for i := range deed.ShareholderEquities {
		SanitizeShareholderEquity(&deed.ShareholderEquities[i])
	}
}
