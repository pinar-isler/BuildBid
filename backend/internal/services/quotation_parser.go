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
	ItemCode                string
	Description             string
	Unit                    string
	Quantity                float64
	UnitPrice               int64 // minor units (kurus)
	ExtractedLineTotalMinor *int64
	IsTaxIncluded           bool
	TaxRatePct              *float64
	Currency                string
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
		case "tax_rate", "tax_rate_pct", "vat_rate", "vat_rate_pct", "kdv_orani", "kdv_oranı":
			colIdx["tax_rate"] = i
		case "currency", "para_birimi":
			colIdx["currency"] = i
		case "line_total", "total", "tutar", "toplam":
			colIdx["line_total"] = i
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

	type csvRecord struct {
		row    int
		fields []string
		err    error
	}
	var records []csvRecord
	var numericCells []string
	rowCounter := 1
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		rowCounter++
		records = append(records, csvRecord{row: rowCounter, fields: rec, err: err})
		if err == nil {
			for _, key := range []string{"quantity", "unit_price"} {
				if idx, ok := colIdx[key]; ok && idx < len(rec) {
					numericCells = append(numericCells, rec[idx])
				}
			}
		}
	}
	// Ambiguous values such as "1.250" are resolved with locale evidence from the same document.
	locale := InferNumberLocale(numericCells)

	for _, record := range records {
		rowNum := record.row
		rec := record.fields
		if record.err != nil {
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

		qty, qErr := ParseDecimalStrict(qtyStr, locale)
		if qErr != nil {
			reasons = append(reasons, "invalid quantity: "+DescribeNumberError(qErr))
		} else if math.IsNaN(qty) || math.IsInf(qty, 0) || qty <= 0 {
			reasons = append(reasons, "invalid quantity: must be greater than zero")
		}

		priceMinor, pErr := ParseMinorUnits(priceStr, locale)
		if pErr != nil {
			reasons = append(reasons, "invalid unit_price: "+DescribeNumberError(pErr))
		} else if priceMinor < 0 {
			reasons = append(reasons, "invalid unit_price: must not be negative")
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

		var taxRatePtr *float64
		if trRaw := strings.TrimSuffix(get("tax_rate"), "%"); trRaw != "" {
			if trVal, trErr := ParseDecimalStrict(trRaw, locale); trErr == nil && trVal >= 0 && trVal <= 100 {
				taxRatePtr = &trVal
			}
		}
		var lineTotalPtr *int64
		if ltRaw := get("line_total"); ltRaw != "" {
			if ltMinor, ltErr := ParseMinorUnits(ltRaw, locale); ltErr == nil && ltMinor >= 0 {
				lineTotalPtr = &ltMinor
			}
		}

		lines = append(lines, ParsedQuotationLine{
			ItemCode:                itemCode,
			Description:             desc,
			Unit:                    unit,
			Quantity:                qty,
			UnitPrice:               priceMinor,
			ExtractedLineTotalMinor: lineTotalPtr,
			IsTaxIncluded:           taxIncluded,
			TaxRatePct:              taxRatePtr,
			Currency:                strings.ToUpper(get("currency")),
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
