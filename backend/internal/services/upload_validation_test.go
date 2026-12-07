package services

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"
)

func TestValidateUploadAcceptsValidPNGAndNeutralizesCSV(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(0, 0, color.RGBA{R: 255, G: 0, B: 0, A: 255})
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		t.Fatalf("failed to encode png: %v", err)
	}

	res, appErr := ValidateUpload("quote.png", pngBuf.Bytes(), PurposeQuotation)
	if appErr != nil {
		t.Fatalf("expected valid png upload, got error: %+v", appErr)
	}
	if res.StorageName == "" || res.SHA256 == "" {
		t.Fatalf("expected storage name and sha256 to be populated")
	}

	csvData := []byte("item_code,description,unit,qty,price\n=CMD(),\"+1+1\",m3,10,500\n")
	csvRes, csvErr := ValidateUpload("boq.csv", csvData, PurposeBOQ)
	if csvErr != nil {
		t.Fatalf("expected valid csv upload, got error: %+v", csvErr)
	}
	if got := NeutralizeSpreadsheetCell(csvRes.ParsedCSVRows[1][0]); got != "'=CMD()" {
		t.Fatalf("expected formula-prefixed cell to be neutralized, got %q", got)
	}
}

func TestValidateUploadRejectsMaliciousAndInvalidSamples(t *testing.T) {
	// Empty file
	if _, appErr := ValidateUpload("empty.pdf", []byte{}, PurposeQuotation); appErr == nil {
		t.Fatalf("expected error for empty file")
	}

	// Renamed executable / HTML disguised as .pdf
	if _, appErr := ValidateUpload("payload.pdf", []byte("MZ\x90\x00<html>not a pdf</html>"), PurposeQuotation); appErr == nil {
		t.Fatalf("expected error for fake pdf payload")
	}

	// Encrypted PDF
	encPDF := []byte("%PDF-1.4\n1 0 obj << /Encrypt 2 0 R >> endobj\n%%EOF")
	if _, appErr := ValidateUpload("locked.pdf", encPDF, PurposeQuotation); appErr == nil {
		t.Fatalf("expected error for encrypted pdf")
	}

	// Oversized file (>25MB)
	oversized := make([]byte, MaxUploadBytes+1)
	if _, appErr := ValidateUpload("huge.csv", oversized, PurposeBOQ); appErr == nil {
		t.Fatalf("expected error for oversized file")
	}

	// Disallowed extension for title deed (.csv)
	if _, appErr := ValidateUpload("deed.csv", []byte("a,b\n1,2\n"), PurposeTitleDeed); appErr == nil {
		t.Fatalf("expected error for csv on title deed upload")
	}
}
