package services

import (
	"encoding/json"
	"strings"
	"testing"

	"buildbid/backend/internal/models"
	"github.com/pinar-isler/BuildBid/validation/extraction"
)

func TestIsValidTCKN(t *testing.T) {
	if !IsValidTCKN("10000000146") {
		t.Fatalf("expected valid TCKN 10000000146 to pass checksum")
	}
	if IsValidTCKN("12345678901") {
		t.Fatalf("expected invalid checksum TCKN 12345678901 to fail")
	}
	if IsValidTCKN("01234567890") {
		t.Fatalf("expected leading-zero TCKN to fail")
	}
	if IsValidTCKN("1234567890") {
		t.Fatalf("expected 10-digit TCKN to fail")
	}
}

func TestMaskNationalIDKVKKAndSanitizePayload(t *testing.T) {
	if got := MaskNationalIDKVKK("10000000146"); got != "100******46" {
		t.Fatalf("expected masked TCKN 100******46, got %q", got)
	}
	if got := MaskNationalIDKVKK("12345678901"); got != "123******01" {
		t.Fatalf("expected masked 11-digit ID 123******01, got %q", got)
	}
	if got := MaskNationalIDKVKK("SYN-DEV-004"); got != "SYN******04" {
		t.Fatalf("expected masked synthetic ID SYN******04, got %q", got)
	}
	if got := MaskNationalIDKVKK(""); got != "" {
		t.Fatalf("expected empty national ID to stay empty, got %q", got)
	}

	raw := `{"city":"Ankara","shareholders":[{"nationalId":"10000000146","fullName":"Ali Veli","shareFraction":"1/2"},{"nationalId":"12345678901","fullName":"Ayse Fatma","shareFraction":"1/2"}]}`
	cleaned, err := SanitizeTitleDeedPayloadJSON([]byte(raw))
	if err != nil {
		t.Fatalf("SanitizeTitleDeedPayloadJSON failed: %v", err)
	}
	cleanedStr := string(cleaned)
	if strings.Contains(cleanedStr, "10000000146") || strings.Contains(cleanedStr, "12345678901") {
		t.Fatalf("raw TCKN leaked in sanitized payload: %s", cleanedStr)
	}
	if !strings.Contains(cleanedStr, "100******46") || !strings.Contains(cleanedStr, "123******01") {
		t.Fatalf("expected masked IDs in sanitized payload: %s", cleanedStr)
	}
}

func TestMaskTCKNAndScrubText(t *testing.T) {
	if got := MaskTCKN("12345678901"); got != "123******01" {
		t.Fatalf("beklenen 123******01, gelen: %s", got)
	}

	input := "Malik TCKN: 12345678901 ve diğer kayıt 98765432109"
	scrubbed := ScrubTCKNFromText(input)
	if strings.Contains(scrubbed, "12345678901") || strings.Contains(scrubbed, "98765432109") {
		t.Fatalf("ham TCKN maskelenmedi: %s", scrubbed)
	}
	if !strings.Contains(scrubbed, "123******01") {
		t.Fatalf("masked value not found: %s", scrubbed)
	}
}

func TestSanitizeTitleDeedAndShareholder(t *testing.T) {
	deed := models.TitleDeedRecord{
		Neighborhood: "Şile Merkez TCKN: 12345678901",
		LandUseType:  "Konut",
		ShareholderEquities: []models.ShareholderEquity{
			{
				FullName:      "Ahmet Yılmaz - 12345678901",
				ShareFraction: "1/2",
			},
		},
	}

	SanitizeTitleDeedRecord(&deed)

	if strings.Contains(deed.Neighborhood, "12345678901") {
		t.Fatalf("TCKN remained in title deed neighborhood field: %s", deed.Neighborhood)
	}
	if strings.Contains(deed.ShareholderEquities[0].FullName, "12345678901") {
		t.Fatalf("TCKN remained in shareholder full name: %s", deed.ShareholderEquities[0].FullName)
	}
}

func TestSanitizeExtractionResultMasksAndDropsNationalID(t *testing.T) {
	res := extraction.Result{
		Status: extraction.Complete,
		Kind:   extraction.TitleDeed,
		Payload: map[string]any{
			"city": "Ankara",
			"shareholders": []any{
				map[string]any{
					"nationalId":    "10000000146",
					"fullName":      "Valid Shareholder",
					"shareFraction": "1/2",
				},
				map[string]any{
					"nationalId":    "12345678901",
					"fullName":      "Invalid Checksum Shareholder",
					"shareFraction": "1/2",
				},
			},
		},
	}

	sanitizeExtractionResult(extraction.TitleDeed, &res)

	raw, err := json.Marshal(res.Payload)
	if err != nil {
		t.Fatalf("marshal sanitized payload: %v", err)
	}
	s := string(raw)
	if strings.Contains(s, "10000000146") || strings.Contains(s, "12345678901") {
		t.Fatalf("unmasked nationalId remained in extraction result: %s", s)
	}
	if !strings.Contains(s, "100******46") || !strings.Contains(s, "123******01") {
		t.Fatalf("expected masked IDs in extraction result: %s", s)
	}
}
