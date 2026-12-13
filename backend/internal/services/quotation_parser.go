package services

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
)

type ParsedQuotationLine struct {
	ItemCode    string
	Description string
	Unit        string
	Quantity    float64
	UnitPrice   int64 // minor units (kurus)
}

type ParseErrorDetail struct {
	Row    int    `json:"row"`
	Reason string `json:"reason"`
}

type QuotationParseFailure struct {
	Code    string             `json:"code"`
	Message string             `json:"message"`
	BadRows []ParseErrorDetail `json:"bad_rows,omitempty"`
}

func (e *QuotationParseFailure) Error() string { return e.Message }

// NeutralizeSpreadsheetFormula prevents CSV/spreadsheet formula injection (=, +, -, @, tab, CR).
func NeutralizeSpreadsheetFormula(val string) string {
	trimmed := strings.TrimLeft(val, " \t")
	if trimmed == "" {
		return val
	}
	switch trimmed[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + val
	default:
		return val
	}
}

func ParseQuotationCSV(data []byte) ([]ParsedQuotationLine, *QuotationParseFailure) {
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1
	r.TrimLeadingSpace = true

	header, err := r.Read()
	if err != nil {
		return nil, &QuotationParseFailure{
			Code:    "INVALID_CSV",
			Message: "Unable to read CSV header.",
		}
	}

	colIdx := map[string]int{}
	for i, h := range header {
		key := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\ufeff")))
		switch key {
		case "item_code", "code", "kalem_kodu":
			colIdx["item_code"] = i
		case "description", "desc", "aciklama", "açıklama":
			colIdx["description"] = i
		case "unit", "birim":
			colIdx["unit"] = i
		case "quantity", "qty", "miktar":
			colIdx["quantity"] = i
		case "unit_price", "price", "birim_fiyat":
			colIdx["unit_price"] = i
		}
	}

	for _, req := range []string{"description", "unit", "quantity", "unit_price"} {
		if _, ok := colIdx[req]; !ok {
			return nil, &QuotationParseFailure{
				Code:    "MISSING_COLUMNS",
				Message: fmt.Sprintf("CSV is missing required column: %s", req),
			}
		}
	}

	var lines []ParsedQuotationLine
	var badRows []ParseErrorDetail
	rowNum := 1

	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		rowNum++
		if err != nil {
			badRows = append(badRows, ParseErrorDetail{Row: rowNum, Reason: "malformed CSV row"})
			continue
		}
		if isAllEmpty(rec) {
			continue
		}

		get := func(k string) string {
			idx, ok := colIdx[k]
			if !ok || idx >= len(rec) {
				return ""
			}
			return strings.TrimSpace(rec[idx])
		}

		desc := NeutralizeSpreadsheetFormula(get("description"))
		unit := NeutralizeSpreadsheetFormula(get("unit"))
		qtyStr := get("quantity")
		priceStr := get("unit_price")
		itemCode := NeutralizeSpreadsheetFormula(get("item_code"))

		var reasons []string
		if desc == "" {
			reasons = append(reasons, "empty description")
		}
		if unit == "" {
			reasons = append(reasons, "empty unit")
		}

		qty, qErr := strconv.ParseFloat(strings.ReplaceAll(qtyStr, ",", "."), 64)
		if qErr != nil || math.IsNaN(qty) || math.IsInf(qty, 0) || qty <= 0 {
			reasons = append(reasons, "invalid quantity")
		}

		minorPrice, pErr := parseMinorUnitsStrict(priceStr)
		if pErr != nil || minorPrice < 0 {
			reasons = append(reasons, "invalid unit_price")
		}

		if len(reasons) > 0 {
			if len(badRows) < 5 {
				badRows = append(badRows, ParseErrorDetail{
					Row:    rowNum,
					Reason: strings.Join(reasons, "; "),
				})
			}
			continue
		}

		lines = append(lines, ParsedQuotationLine{
			ItemCode:    itemCode,
			Description: desc,
			Unit:        unit,
			Quantity:    qty,
			UnitPrice:   minorPrice,
		})
	}

	if len(badRows) > 0 {
		return nil, &QuotationParseFailure{
			Code:    "INVALID_CSV_ROWS",
			Message: "One or more CSV rows failed validation; no lines were imported.",
			BadRows: badRows,
		}
	}
	if len(lines) == 0 {
		return nil, &QuotationParseFailure{
			Code:    "EMPTY_QUOTATION",
			Message: "CSV contains no valid quotation lines.",
		}
	}
	return lines, nil
}

func parseMinorUnitsStrict(raw string) (int64, error) {
	s := strings.TrimSpace(raw)
	if s == "" || strings.HasPrefix(s, "-") {
		return 0, fmt.Errorf("invalid price")
	}
	s = strings.TrimPrefix(s, "TRY")
	s = strings.TrimPrefix(s, "₺")
	s = strings.TrimSpace(s)

	// Reject ambiguous multi-separator strings; handle decimal point cleanly.
	if strings.Count(s, ".") > 1 || strings.Contains(s, ",") {
		return 0, fmt.Errorf("ambiguous decimal format")
	}
	val, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(val) || math.IsInf(val, 0) || val < 0 {
		return 0, fmt.Errorf("non-numeric price")
	}
	return int64(math.Round(val * 100)), nil
}

func isAllEmpty(rec []string) bool {
	for _, v := range rec {
		if strings.TrimSpace(v) != "" {
			return false
		}
	}
	return true
}
