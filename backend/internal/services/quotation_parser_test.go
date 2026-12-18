package services

import (
	"os"
	"strings"
	"testing"
)

func TestMoneyHelpersAndParseFlexibleFloat(t *testing.T) {
	if got := ToMinorUnits(123.45); got != 12345 {
		t.Fatalf("ToMinorUnits(123.45) = %d, want 12345", got)
	}
	if got := LineTotalMinor(2.5, 1000); got != 2500 {
		t.Fatalf("LineTotalMinor(2.5, 1000) = %d, want 2500", got)
	}
	val, err := ParseFlexibleFloat("₺ 1.250,75")
	if err != nil || val != 1250.75 {
		t.Fatalf("ParseFlexibleFloat failed: val=%v err=%v", val, err)
	}
}

func TestParseQuotationCSV_SemicolonFormulaAndErrors(t *testing.T) {
	csvData := []byte("\xEF\xBB\xBFraw_description;raw_unit;quantity;quoted_unit_price;is_tax_included\n=CMD();m3;10;125,50;evet\n")
	lines, fail := ParseQuotationCSV(csvData)
	if fail != nil {
		t.Fatalf("unexpected parse failure: %+v", fail)
	}
	if len(lines) != 1 || lines[0].Description != "'=CMD()" || lines[0].UnitPrice != 12550 || !lines[0].IsTaxIncluded {
		t.Fatalf("unexpected parsed lines: %+v", lines)
	}

	badCSV := []byte("description,unit,quantity,unit_price\nConcrete,m3,10,100\n,m3,0,-5\n")
	_, fail = ParseQuotationCSV(badCSV)
	if fail == nil || len(fail.BadRows) != 1 || fail.BadRows[0].Row != 3 {
		t.Fatalf("expected row 3 error, got %+v", fail)
	}
	appErr := fail.ToAppError()
	if len(appErr.Details) != 1 || appErr.Details[0].Field != "row_3" {
		t.Fatalf("expected row_3 in AppError details, got %+v", appErr.Details)
	}
}

func TestSavePrivateUpload(t *testing.T) {
	tmpDir := t.TempDir()
	t.Setenv("UPLOAD_DIR", tmpDir)

	storedPath, err := SavePrivateUpload(".csv", []byte("a,b\n1,2\n"))
	if err != nil {
		t.Fatalf("SavePrivateUpload failed: %v", err)
	}
	if !strings.HasPrefix(storedPath, tmpDir) || !strings.HasSuffix(storedPath, ".csv") {
		t.Fatalf("unexpected stored path: %s", storedPath)
	}
	if _, err := os.Stat(storedPath); err != nil {
		t.Fatalf("stored file missing: %v", err)
	}
}
