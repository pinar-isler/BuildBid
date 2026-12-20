package handlers

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"log"
	"math"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"buildbid/backend/internal/config"
	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/messages"
	"buildbid/backend/internal/models"
	"buildbid/backend/internal/services"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm/clause"
)

type UpsertInventoryItemRequest struct {
	ItemCode       string  `json:"item_code"`
	ItemName       string  `json:"item_name"`
	Description    string  `json:"description"`
	Category       string  `json:"category"`
	Unit           string  `json:"unit"`
	StockQuantity  float64 `json:"stock_quantity"`
	UnitPrice      float64 `json:"unit_price"`
	UnitPriceMinor *int64  `json:"unit_price_minor"`
	Currency       string  `json:"currency"`
	IsAvailable    *bool   `json:"is_available"`
}

func normalizeInventoryText(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	replacer := strings.NewReplacer(
		"ı", "i", "İ", "i", "ğ", "g", "ü", "u", "ş", "s", "ö", "o", "ç", "c",
		"-", " ", "_", " ", "/", " ", "(", " ", ")", " ", ",", " ", ".", " ",
	)
	s = replacer.Replace(s)
	var b strings.Builder
	lastSpace := false
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			lastSpace = false
		} else if unicode.IsSpace(r) && !lastSpace && b.Len() > 0 {
			b.WriteByte(' ')
			lastSpace = true
		}
	}
	return strings.TrimSpace(b.String())
}

func tokensOf(norm string) map[string]struct{} {
	out := make(map[string]struct{})
	for _, tok := range strings.Fields(norm) {
		if len(tok) >= 2 {
			out[tok] = struct{}{}
		}
	}
	return out
}

func matchInventoryItem(rawDesc string, inventory []models.ContractorInventoryItem) (*models.ContractorInventoryItem, string) {
	normQuery := normalizeInventoryText(rawDesc)
	if normQuery == "" || len(inventory) == 0 {
		return nil, "none"
	}

	// 1. Exact normalized name or item code match.
	for i := range inventory {
		it := &inventory[i]
		if !it.IsAvailable {
			continue
		}
		if it.NormalizedName == normQuery {
			return it, "exact"
		}
		if codeNorm := normalizeInventoryText(it.ItemCode); codeNorm != "" && codeNorm == normQuery {
			return it, "code"
		}
	}

	// 2. Substring match.
	for i := range inventory {
		it := &inventory[i]
		if !it.IsAvailable {
			continue
		}
		if it.NormalizedName != "" && (strings.Contains(normQuery, it.NormalizedName) || strings.Contains(it.NormalizedName, normQuery)) {
			return it, "partial"
		}
		if codeNorm := normalizeInventoryText(it.ItemCode); len(codeNorm) >= 3 && strings.Contains(normQuery, codeNorm) {
			return it, "code"
		}
	}

	// 3. Token overlap (at least 50% of inventory item tokens or query tokens match, min 2 shared tokens or 100% of 1-word item).
	queryTokens := tokensOf(normQuery)
	if len(queryTokens) == 0 {
		return nil, "none"
	}
	var best *models.ContractorInventoryItem
	bestScore := 0.0
	for i := range inventory {
		it := &inventory[i]
		if !it.IsAvailable {
			continue
		}
		itemTokens := tokensOf(it.NormalizedName + " " + normalizeInventoryText(it.Description))
		if len(itemTokens) == 0 {
			continue
		}
		shared := 0
		for t := range queryTokens {
			if _, ok := itemTokens[t]; ok {
				shared++
			}
		}
		if shared == 0 {
			continue
		}
		qRatio := float64(shared) / float64(len(queryTokens))
		iRatio := float64(shared) / float64(len(itemTokens))
		score := qRatio
		if iRatio > score {
			score = iRatio
		}
		if score >= 0.5 && score > bestScore {
			bestScore = score
			best = it
		}
	}
	if best != nil {
		return best, "fuzzy"
	}
	return nil, "none"
}

// ListContractorInventory returns the authenticated contractor's own material warehouse table.
func ListContractorInventory(c *fiber.Ctx) error {
	userID, _ := currentActor(c)
	if userID == 0 {
		return apperrors.New(fiber.StatusUnauthorized, apperrors.CodeAuthUnauthorized, messages.ErrUnauthorized)
	}

	page := 1
	if p, err := strconv.Atoi(strings.TrimSpace(c.Query("page"))); err == nil && p > 0 {
		page = p
	}
	pageSize := 100
	if ps, err := strconv.Atoi(strings.TrimSpace(c.Query("page_size"))); err == nil && ps > 0 {
		if ps > 100 {
			ps = 100
		}
		pageSize = ps
	}

	base := config.DB.Model(&models.ContractorInventoryItem{}).Where("contractor_id = ?", userID)
	var total int64
	if err := base.Count(&total).Error; err != nil {
		return apperrors.Internal("Failed to count contractor inventory.", err)
	}

	var items []models.ContractorInventoryItem
	if err := base.
		Order("updated_at DESC, id DESC").
		Offset((page - 1) * pageSize).
		Limit(pageSize).
		Find(&items).Error; err != nil {
		return apperrors.Internal("Failed to load contractor inventory.", err)
	}
	return apperrors.WriteList(c, fiber.StatusOK, items, fiber.Map{
		"total":     total,
		"page":      page,
		"page_size": pageSize,
	}, "Inventory retrieved.")
}

// CreateContractorInventoryItem adds a material row to the caller's inventory table.
func CreateContractorInventoryItem(c *fiber.Ctx) error {
	userID, _ := currentActor(c)
	if userID == 0 {
		return apperrors.New(fiber.StatusUnauthorized, apperrors.CodeAuthUnauthorized, messages.ErrUnauthorized)
	}

	var req UpsertInventoryItemRequest
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}
	name := strings.TrimSpace(req.ItemName)
	if name == "" {
		return apperrors.BadRequest("item_name is required.")
	}
	norm := normalizeInventoryText(name)
	if norm == "" {
		return apperrors.BadRequest("item_name must contain letters or digits.")
	}
	unit := strings.TrimSpace(req.Unit)
	if unit == "" {
		return apperrors.BadRequest(messages.ErrValidationFailed, apperrors.FieldDetail{Field: "unit", Message: "unit is required."})
	}
	if math.IsNaN(req.StockQuantity) || math.IsInf(req.StockQuantity, 0) || req.StockQuantity < 0 {
		return apperrors.BadRequest(messages.ErrValidationFailed, apperrors.FieldDetail{Field: "stock_quantity", Message: "stock_quantity must be a non-negative number."})
	}
	var unitPriceMinor int64
	if req.UnitPriceMinor != nil {
		if *req.UnitPriceMinor < 0 {
			return apperrors.BadRequest(messages.ErrValidationFailed, apperrors.FieldDetail{Field: "unit_price_minor", Message: "unit_price_minor must be non-negative."})
		}
		unitPriceMinor = *req.UnitPriceMinor
	} else {
		if math.IsNaN(req.UnitPrice) || math.IsInf(req.UnitPrice, 0) || req.UnitPrice < 0 {
			return apperrors.BadRequest(messages.ErrValidationFailed, apperrors.FieldDetail{Field: "unit_price", Message: "unit_price must be a non-negative number."})
		}
		unitPriceMinor = services.ToMinorUnits(req.UnitPrice)
	}
	currency := strings.ToUpper(strings.TrimSpace(req.Currency))
	if currency == "" {
		currency = "TRY"
	}
	available := true
	if req.IsAvailable != nil {
		available = *req.IsAvailable
	}

	item := models.ContractorInventoryItem{
		ContractorID:   userID,
		ItemCode:       services.NeutralizeSpreadsheetCell(strings.TrimSpace(req.ItemCode)),
		ItemName:       services.NeutralizeSpreadsheetCell(name),
		NormalizedName: norm,
		Description:    services.NeutralizeSpreadsheetCell(strings.TrimSpace(req.Description)),
		Category:       services.NeutralizeSpreadsheetCell(strings.TrimSpace(req.Category)),
		Unit:           services.NeutralizeSpreadsheetCell(unit),
		StockQuantity:  req.StockQuantity,
		UnitPrice:      unitPriceMinor,
		Currency:       currency,
		IsAvailable:    available,
	}

	if err := config.DB.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "contractor_id"}, {Name: "normalized_name"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"item_code", "item_name", "description", "category", "unit", "stock_quantity", "unit_price", "currency", "is_available", "updated_at",
		}),
	}).Create(&item).Error; err != nil {
		return apperrors.Internal("Failed to save inventory item.", err)
	}

	// Re-fetch to return accurate ID on upsert.
	_ = config.DB.Where("contractor_id = ? AND normalized_name = ?", userID, norm).First(&item).Error
	return apperrors.WriteSuccess(c, fiber.StatusCreated, item, "Inventory item saved.")
}

// UpdateContractorInventoryItem updates an existing material row owned by the caller.
func UpdateContractorInventoryItem(c *fiber.Ctx) error {
	userID, _ := currentActor(c)
	id, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil || id == 0 {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	var item models.ContractorInventoryItem
	if err := config.DB.Where("id = ? AND contractor_id = ?", uint(id), userID).First(&item).Error; err != nil {
		return apperrors.NotFound("Inventory item not found.")
	}

	var req UpsertInventoryItemRequest
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}

	if name := strings.TrimSpace(req.ItemName); name != "" {
		item.ItemName = name
		item.NormalizedName = normalizeInventoryText(name)
	}
	if req.ItemCode != "" {
		item.ItemCode = strings.TrimSpace(req.ItemCode)
	}
	item.Description = strings.TrimSpace(req.Description)
	item.Category = strings.TrimSpace(req.Category)
	if u := strings.TrimSpace(req.Unit); u != "" {
		item.Unit = services.NeutralizeSpreadsheetCell(u)
	}
	if math.IsNaN(req.StockQuantity) || math.IsInf(req.StockQuantity, 0) || req.StockQuantity < 0 {
		return apperrors.BadRequest(messages.ErrValidationFailed, apperrors.FieldDetail{Field: "stock_quantity", Message: "stock_quantity must be a non-negative number."})
	}
	item.StockQuantity = req.StockQuantity
	if req.UnitPriceMinor != nil {
		if *req.UnitPriceMinor < 0 {
			return apperrors.BadRequest(messages.ErrValidationFailed, apperrors.FieldDetail{Field: "unit_price_minor", Message: "unit_price_minor must be non-negative."})
		}
		item.UnitPrice = *req.UnitPriceMinor
	} else {
		if math.IsNaN(req.UnitPrice) || math.IsInf(req.UnitPrice, 0) || req.UnitPrice < 0 {
			return apperrors.BadRequest(messages.ErrValidationFailed, apperrors.FieldDetail{Field: "unit_price", Message: "unit_price must be a non-negative number."})
		}
		item.UnitPrice = services.ToMinorUnits(req.UnitPrice)
	}
	if cur := strings.ToUpper(strings.TrimSpace(req.Currency)); cur != "" {
		item.Currency = cur
	}
	if req.IsAvailable != nil {
		item.IsAvailable = *req.IsAvailable
	}

	if err := config.DB.Save(&item).Error; err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "duplicate") ||
			strings.Contains(strings.ToLower(err.Error()), "unique") {
			return apperrors.Conflict("Another inventory item with this name already exists.")
		}
		return apperrors.Internal("Failed to update inventory item.", err)
	}
	return apperrors.WriteSuccess(c, fiber.StatusOK, item, "Inventory item updated.")
}

// DeleteContractorInventoryItem removes a material row owned by the caller.
func DeleteContractorInventoryItem(c *fiber.Ctx) error {
	userID, _ := currentActor(c)
	id, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil || id == 0 {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	res := config.DB.Where("id = ? AND contractor_id = ?", uint(id), userID).Delete(&models.ContractorInventoryItem{})
	if res.Error != nil {
		return apperrors.Internal("Failed to delete inventory item.", res.Error)
	}
	if res.RowsAffected == 0 {
		return apperrors.NotFound("Inventory item not found.")
	}
	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{"id": id}, "Inventory item deleted.")
}

// UploadContractorInventoryCSV bulk-imports material items from a CSV file into the contractor's table.
func UploadContractorInventoryCSV(c *fiber.Ctx) error {
	userID, _ := currentActor(c)
	if userID == 0 {
		return apperrors.New(fiber.StatusUnauthorized, apperrors.CodeAuthUnauthorized, messages.ErrUnauthorized)
	}

	fh, err := c.FormFile("file")
	if err != nil || fh == nil {
		return apperrors.BadRequest("CSV file is required.")
	}
	if fh.Size <= 0 || fh.Size > services.MaxUploadBytes {
		return apperrors.BadRequest("File exceeds maximum allowed size.")
	}
	f, err := fh.Open()
	if err != nil {
		return apperrors.Internal("Failed to open uploaded CSV.", err)
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, services.MaxUploadBytes+1))
	if err != nil {
		return apperrors.Internal("Failed to read uploaded CSV.", err)
	}

	reader := csv.NewReader(bytes.NewReader(raw))
	reader.FieldsPerRecord = -1
	rows, err := reader.ReadAll()
	if err != nil || len(rows) < 2 {
		return apperrors.BadRequest("CSV must contain a header row and at least one material row.")
	}

	header := make(map[string]int)
	for i, h := range rows[0] {
		key := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(h, "\uFEFF")))
		key = strings.ReplaceAll(key, "-", "_")
		key = strings.ReplaceAll(key, " ", "_")
		for strings.Contains(key, "__") {
			key = strings.ReplaceAll(key, "__", "_")
		}
		header[key] = i
	}
	col := func(r []string, keys ...string) string {
		for _, k := range keys {
			if idx, ok := header[k]; ok && idx < len(r) {
				return strings.TrimSpace(r[idx])
			}
		}
		return ""
	}

	var batch []models.ContractorInventoryItem
	var rowErrors []apperrors.FieldDetail
	seen := make(map[string]struct{})
	for rowIdx, r := range rows[1:] {
		lineNum := rowIdx + 2
		if len(r) == 0 {
			continue
		}
		name := col(r, "item_name", "name", "material", "material_name", "description", "raw_description", "item_description", "malzeme", "kalem")
		if name == "" && len(r) > 0 {
			name = strings.TrimSpace(r[0])
		}
		norm := normalizeInventoryText(name)
		if norm == "" {
			rowErrors = append(rowErrors, apperrors.FieldDetail{Field: fmt.Sprintf("row_%d.item_name", lineNum), Message: "Material name is required."})
			continue
		}
		if _, dup := seen[norm]; dup {
			continue
		}
		seen[norm] = struct{}{}

		unit := col(r, "unit", "uom", "unit_of_measure", "birim")
		if unit == "" {
			rowErrors = append(rowErrors, apperrors.FieldDetail{Field: fmt.Sprintf("row_%d.unit", lineNum), Message: "Unit is required."})
			continue
		}
		qtyStr := strings.ReplaceAll(col(r,
			"stock_quantity", "stock_qty", "stock",
			"quantity", "qty",
			"estimated_quantity", "est_qty", "est_quantity",
			"available_qty", "available_quantity", "in_stock", "amount",
			"stok", "miktar",
		), ",", ".")
		var qty float64
		if qtyStr != "" {
			parsedQty, qErr := strconv.ParseFloat(qtyStr, 64)
			if qErr != nil || math.IsNaN(parsedQty) || math.IsInf(parsedQty, 0) || parsedQty < 0 {
				rowErrors = append(rowErrors, apperrors.FieldDetail{Field: fmt.Sprintf("row_%d.stock_quantity", lineNum), Message: "Stock quantity must be a non-negative number."})
				continue
			}
			qty = parsedQty
		}
		priceStr := strings.ReplaceAll(col(r,
			"unit_price", "price", "estimated_unit_price", "est_unit_price", "quoted_unit_price", "unit_cost",
			"fiyat", "birim_fiyat",
		), ",", ".")
		var priceMinor int64
		if priceStr != "" {
			parsedPrice, pErr := strconv.ParseFloat(priceStr, 64)
			if pErr != nil || math.IsNaN(parsedPrice) || math.IsInf(parsedPrice, 0) || parsedPrice < 0 {
				rowErrors = append(rowErrors, apperrors.FieldDetail{Field: fmt.Sprintf("row_%d.unit_price", lineNum), Message: "Unit price must be a non-negative number."})
				continue
			}
			priceMinor = services.ToMinorUnits(parsedPrice)
		}
		currency := strings.ToUpper(col(r, "currency", "para_birimi"))
		if currency == "" {
			currency = "TRY"
		}
		batch = append(batch, models.ContractorInventoryItem{
			ContractorID:   userID,
			ItemCode:       services.NeutralizeSpreadsheetCell(col(r, "item_code", "code", "sku", "kod")),
			ItemName:       services.NeutralizeSpreadsheetCell(name),
			NormalizedName: norm,
			Description:    services.NeutralizeSpreadsheetCell(col(r, "description", "desc", "aciklama")),
			Category:       services.NeutralizeSpreadsheetCell(col(r, "category", "kategori")),
			Unit:           services.NeutralizeSpreadsheetCell(unit),
			StockQuantity:  qty,
			UnitPrice:      priceMinor,
			Currency:       currency,
			IsAvailable:    true,
		})
	}
	if len(rowErrors) > 0 {
		return apperrors.BadRequest("Inventory CSV contains invalid rows.", rowErrors...)
	}
	if len(batch) == 0 {
		return apperrors.BadRequest("No valid material rows found in CSV.")
	}

	if err := config.DB.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "contractor_id"}, {Name: "normalized_name"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"item_code", "item_name", "description", "category", "unit", "stock_quantity", "unit_price", "currency", "is_available", "updated_at",
		}),
	}).CreateInBatches(&batch, 100).Error; err != nil {
		return apperrors.Internal("Failed to import inventory CSV.", err)
	}

	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{"imported": len(batch)}, "Inventory CSV imported.")
}

type InventoryPrecheckLineResult struct {
	RawDescription  string  `json:"raw_description"`
	Quantity        float64 `json:"quantity"`
	Unit            string  `json:"unit"`
	InInventory     bool    `json:"in_inventory"`
	MatchType       string  `json:"match_type"`
	MatchedItemID   *uint   `json:"matched_item_id,omitempty"`
	MatchedItemName string  `json:"matched_item_name,omitempty"`
	StockQuantity   float64 `json:"stock_quantity,omitempty"`
}

// PrecheckQuotationAgainstInventory extracts items from an uploaded PDF/image/CSV bid document
// and verifies whether each item exists in the authenticated contractor's material table.
func PrecheckQuotationAgainstInventory(c *fiber.Ctx) error {
	userID, _ := currentActor(c)
	if userID == 0 {
		return apperrors.New(fiber.StatusUnauthorized, apperrors.CodeAuthUnauthorized, messages.ErrUnauthorized)
	}

	fh, err := c.FormFile("file")
	if err != nil || fh == nil {
		return apperrors.BadRequest("Document file is required.")
	}
	if fh.Size <= 0 || fh.Size > services.MaxUploadBytes {
		return apperrors.BadRequest("File exceeds maximum allowed size.")
	}
	f, err := fh.Open()
	if err != nil {
		return apperrors.Internal("Failed to open document.", err)
	}
	defer f.Close()
	rawBytes, err := io.ReadAll(io.LimitReader(f, services.MaxUploadBytes+1))
	if err != nil {
		return apperrors.Internal("Failed to read document.", err)
	}

	validated, appErr := services.ValidateUpload(fh.Filename, rawBytes, services.PurposeQuotation)
	if appErr != nil {
		return appErr
	}

	ext := strings.ToLower(filepath.Ext(validated.SanitizedName))
	var extractedLines []services.ExtractedQuotationLine
	source := "csv"

	if ext == ".csv" {
		parsed, parseErr := services.ParseQuotationCSV(validated.Bytes)
		if parseErr != nil {
			return parseErr.ToAppError()
		}
		for _, item := range parsed {
			extractedLines = append(extractedLines, services.ExtractedQuotationLine{
				RawDescription:       item.Description,
				Quantity:             item.Quantity,
				UnitOfMeasure:        item.Unit,
				QuotedUnitPriceMinor: item.UnitPrice,
			})
		}
	} else {
		source = "ai"
		if !services.HasAIProviderConfigured() {
			return apperrors.New(fiber.StatusServiceUnavailable, apperrors.CodeExtractionUnavailable, "Document extraction service is currently unavailable. Please upload a CSV file or try again later.")
		}
		extracted, aiErr := services.ExtractQuotationDocument(c.UserContext(), validated.Bytes, ext)
		if aiErr != nil {
			log.Printf("inventory precheck extraction failed for contractor %d: %v", userID, aiErr)
			return apperrors.New(fiber.StatusBadGateway, apperrors.CodeExtractionFailed, "Document extraction provider failed. Please try again later or upload a CSV file.")
		}
		extractedLines = extracted.Items
	}

	if len(extractedLines) == 0 {
		return apperrors.New(fiber.StatusUnprocessableEntity, apperrors.CodeExtractionNeedsRev, "No line items could be extracted from the uploaded document. Please review the file or upload a CSV.")
	}

	var inventory []models.ContractorInventoryItem
	if err := config.DB.Where("contractor_id = ?", userID).Find(&inventory).Error; err != nil {
		return apperrors.Internal("Failed to load contractor inventory.", err)
	}

	results := make([]InventoryPrecheckLineResult, 0, len(extractedLines))
	matchedCount := 0
	missingCount := 0

	for _, line := range extractedLines {
		matched, matchType := matchInventoryItem(line.RawDescription, inventory)
		entry := InventoryPrecheckLineResult{
			RawDescription: line.RawDescription,
			Quantity:       line.Quantity,
			Unit:           line.UnitOfMeasure,
			InInventory:    matched != nil,
			MatchType:      matchType,
		}
		if matched != nil {
			idCopy := matched.ID
			entry.MatchedItemID = &idCopy
			entry.MatchedItemName = matched.ItemName
			entry.StockQuantity = matched.StockQuantity
			matchedCount++
		} else {
			missingCount++
		}
		results = append(results, entry)
	}

	canSubmit := matchedCount > 0 && missingCount == 0
	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{
		"filename":           validated.SanitizedName,
		"extraction_source":  source,
		"inventory_size":     len(inventory),
		"total_items":        len(extractedLines),
		"matched_count":      matchedCount,
		"missing_count":      missingCount,
		"can_submit":         canSubmit,
		"requires_inventory": len(inventory) > 0,
		"items":              results,
	}, "Inventory pre-check completed.")
}
