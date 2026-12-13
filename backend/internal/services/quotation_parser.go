package services

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"strings"

	apperrors "buildbid/backend/internal/errors"
)

type ParsedQuotationLine struct {
	ItemCode      string
	Description   string
	Unit          string
	Quantity      float64
	UnitPrice     int64 // minor units (kurus)
	IsTaxIncluded bool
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

// ToAppError converts a QuotationParseFailure into a structured 400 AppError with row-level details.
func (e *QuotationParseFailure) ToAppError() *apperrors.AppError {
	if e == nil {
		return nil
	}
	details := make([]apperrors.FieldDetail, 0, len(e.BadRows))
	for _, b := range e.BadRows {
		details = append(details, apperrors.FieldDetail{
			Field:   fmt.Sprintf("row_%d", b.Row),
			Message: fmt.Sprintf("Row %d: %s", b.Row, b.Reason),
		})
	}
	return apperrors.BadRequest(e.Message, details...)
}

// ParseQuotationCSV parses and strictly validates a vendor quotation CSV into normalized lines.
func ParseQuotationCSV(data []byte) ([]ParsedQuotationLine, *QuotationParseFailure) {
	text := string(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}))
	comma := ','
	if first := strings.SplitN(text, "\n", 2)[0]; strings.Count(first, ";") > strings.Count(first, ",") {
		comma = ';'
	}

	r := csv.NewReader(strings.NewReader(text))
	r.Comma = comma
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
		case "description", "raw_description", "desc", "item", "aciklama", "açıklama", "malzeme", "kalem":
			colIdx["description"] = i
		case "unit", "raw_unit", "unit_of_measure", "birim":
			colIdx["unit"] = i
		case "quantity", "qty", "miktar":
			colIdx["quantity"] = i
		case "unit_price", "quoted_unit_price", "price", "birim_fiyat", "birim fiyat", "fiyat":
			colIdx["unit_price"] = i
		case "is_tax_included", "tax_included", "kdv", "kdv_dahil":
			colIdx["is_tax_included"] = i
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

		desc := NeutralizeSpreadsheetCell(get("description"))
		unit := NeutralizeSpreadsheetCell(get("unit"))
		qtyStr := get("quantity")
		priceStr := get("unit_price")
		itemCode := NeutralizeSpreadsheetCell(get("item_code"))

		var reasons []string
		if desc == "" {
			reasons = append(reasons, "empty description")
		}
		if unit == "" {
			reasons = append(reasons, "empty unit")
		}

		qty, qErr := ParseFlexibleFloat(qtyStr)
		if qErr != nil || math.IsNaN(qty) || math.IsInf(qty, 0) || qty <= 0 {
			reasons = append(reasons, "invalid quantity")
		}

		priceMajor, pErr := ParseFlexibleFloat(priceStr)
		if pErr != nil || math.IsNaN(priceMajor) || math.IsInf(priceMajor, 0) || priceMajor < 0 {
			reasons = append(reasons, "invalid unit_price")
		}

		if len(reasons) > 0 {
			if len(badRows) < 20 {
				badRows = append(badRows, ParseErrorDetail{
					Row:    rowNum,
					Reason: strings.Join(reasons, "; "),
				})
			}
			continue
		}

		taxVal := strings.ToLower(get("is_tax_included"))
		taxIncluded := taxVal == "true" || taxVal == "1" || taxVal == "yes" || taxVal == "evet" || taxVal == "dahil"

		lines = append(lines, ParsedQuotationLine{
			ItemCode:      itemCode,
			Description:   desc,
			Unit:          unit,
			Quantity:      qty,
			UnitPrice:     ToMinorUnits(priceMajor),
			IsTaxIncluded: taxIncluded,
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

func isAllEmpty(rec []string) bool {
	for _, v := range rec {
		if strings.TrimSpace(v) != "" {
			return false
		}
	}
	return true
}
