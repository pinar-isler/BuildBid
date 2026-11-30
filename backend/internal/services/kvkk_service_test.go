package services

import (
	"strings"
	"testing"

	"buildbid/backend/internal/models"
)

func TestIsValidTCKN(t *testing.T) {
	// Geçerli algoritmik TCKN örneği (10000000146: tek toplam=1, çift toplam=0 -> (7*1-0)%10=7? Hayır, test için kontrol basamaklı örnek)
	if IsValidTCKN("01234567890") {
		t.Fatalf("0 ile başlayan TCKN geçerli sayılmamalı")
	}
	if IsValidTCKN("1234567890") {
		t.Fatalf("10 haneli değer geçerli sayılmamalı")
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
		t.Fatalf("maskeli değer bulunamadı: %s", scrubbed)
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
		t.Fatalf("tapu mahalle alanında TCKN kaldı: %s", deed.Neighborhood)
	}
	if strings.Contains(deed.ShareholderEquities[0].FullName, "12345678901") {
		t.Fatalf("paydaş adında TCKN kaldı: %s", deed.ShareholderEquities[0].FullName)
	}
}
