package handlers

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"log"
	"math"
	"mime/multipart"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"buildbid/backend/internal/config"
	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/messages"
	"buildbid/backend/internal/models"
	"buildbid/backend/internal/services"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// CreateInventoryItemRequest defines the payload for creating a material warehouse item.
type CreateInventoryItemRequest struct {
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

// PatchInventoryItemRequest uses pointer fields so omitted fields never reset existing
// stock quantities, prices, or text columns to zero/empty (INV-09).
type PatchInventoryItemRequest struct {
	ItemCode       *string  `json:"item_code"`
	ItemName       *string  `json:"item_name"`
	Description    *string  `json:"description"`
	Category       *string  `json:"category"`
	Unit           *string  `json:"unit"`
	StockQuantity  *float64 `json:"stock_quantity"`
	UnitPrice      *float64 `json:"unit_price"`
	UnitPriceMinor *int64   `json:"unit_price_minor"`
	Currency       *string  `json:"currency"`
	IsAvailable    *bool    `json:"is_available"`
}

// ListContractorInventory returns the authenticated contractor's own material warehouse table
// with server-side search (?q=) and pagination (?page=&page_size=) covering the full dataset (INV-08).
func ListContractorInventory(c *fiber.Ctx) error {
	userID, _ := currentActor(c)
	if userID == 0 {
		return apperrors.New(fiber.StatusUnauthorized, apperrors.CodeAuthUnauthorized, messages.ErrUnauthorized)
	}

	page := 1
	if p, err := strconv.Atoi(strings.TrimSpace(c.Query("page"))); err == nil && p > 0 {
		page = p
	}
	pageSize := 50
	if ps, err := strconv.Atoi(strings.TrimSpace(c.Query("page_size"))); err == nil && ps > 0 {
		if ps > 100 {
			ps = 100
		}
		pageSize = ps
	}

	base := config.DB.Model(&models.ContractorInventoryItem{}).Where("contractor_id = ?", userID)
	if q := strings.ToLower(strings.TrimSpace(c.Query("q"))); q != "" {
		like := "%" + q + "%"
		base = base.Where(
			"LOWER(item_code) LIKE ? OR LOWER(item_name) LIKE ? OR LOWER(description) LIKE ? OR LOWER(category) LIKE ?",
			like, like, like, like,
		)
	}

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

	totalPages := int((total + int64(pageSize) - 1) / int64(pageSize))
	if totalPages < 1 {
		totalPages = 1
	}

	return apperrors.WriteList(c, fiber.StatusOK, items, fiber.Map{
		"total":       total,
		"page":        page,
		"page_size":   pageSize,
		"total_pages": totalPages,
	}, "Inventory retrieved.")
}

// CreateContractorInventoryItem adds or updates a material row by stable identity key (INV-06).
func CreateContractorInventoryItem(c *fiber.Ctx) error {
	userID, _ := currentActor(c)
	if userID == 0 {
		return apperrors.New(fiber.StatusUnauthorized, apperrors.CodeAuthUnauthorized, messages.ErrUnauthorized)
	}

	var req CreateInventoryItemRequest
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}
	name := strings.TrimSpace(req.ItemName)
	if name == "" {
		return apperrors.BadRequest("item_name is required.")
	}
	norm := services.NormalizeInventoryName(name)
	if norm == "" {
		return apperrors.BadRequest("item_name must contain letters or digits.")
	}
	unit := strings.TrimSpace(req.Unit)
	if unit == "" {
		return apperrors.BadRequest(messages.ErrValidationFailed, apperrors.FieldDetail{Field: "unit", Message: "unit is required."})
	}
	if math.IsNaN(req.StockQuantity) || math.IsInf(req.StockQuantity, 0) || req.StockQuantity < 0 || req.StockQuantity > services.MaxSupportedAmount {
		return apperrors.BadRequest(messages.ErrValidationFailed, apperrors.FieldDetail{Field: "stock_quantity", Message: "stock_quantity must be a non-negative number."})
	}
	var unitPriceMinor int64
	if req.UnitPriceMinor != nil {
		if *req.UnitPriceMinor < 0 || *req.UnitPriceMinor > services.MaxMinorUnits {
			return apperrors.BadRequest(messages.ErrValidationFailed, apperrors.FieldDetail{Field: "unit_price_minor", Message: "unit_price_minor must be non-negative."})
		}
		unitPriceMinor = *req.UnitPriceMinor
	} else {
		if math.IsNaN(req.UnitPrice) || math.IsInf(req.UnitPrice, 0) || req.UnitPrice < 0 {
			return apperrors.BadRequest(messages.ErrValidationFailed, apperrors.FieldDetail{Field: "unit_price", Message: "unit_price must be a non-negative number."})
		}
		var pErr error
		unitPriceMinor, pErr = services.ToMinorUnitsChecked(req.UnitPrice)
		if pErr != nil {
			return apperrors.BadRequest(messages.ErrValidationFailed, apperrors.FieldDetail{Field: "unit_price", Message: "unit_price is outside supported range."})
		}
	}
	currency := strings.ToUpper(strings.TrimSpace(req.Currency))
	if currency == "" {
		currency = "TRY"
	}
	available := true
	if req.IsAvailable != nil {
		available = *req.IsAvailable
	}

	code := services.NeutralizeSpreadsheetCell(strings.TrimSpace(req.ItemCode))
	desc := services.NeutralizeSpreadsheetCell(strings.TrimSpace(req.Description))
	identityKey := services.BuildInventoryIdentityKey(code, name, desc, unit)

	item := models.ContractorInventoryItem{
		ContractorID:   userID,
		IdentityKey:    identityKey,
		ItemCode:       code,
		ItemName:       services.NeutralizeSpreadsheetCell(name),
		NormalizedName: norm,
		Description:    desc,
		Category:       services.NeutralizeSpreadsheetCell(strings.TrimSpace(req.Category)),
		Unit:           services.NeutralizeSpreadsheetCell(unit),
		StockQuantity:  req.StockQuantity,
		UnitPrice:      unitPriceMinor,
		Currency:       currency,
		IsAvailable:    available,
	}

	if err := config.DB.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "contractor_id"}, {Name: "identity_key"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"item_code", "item_name", "normalized_name", "description", "category", "unit", "stock_quantity", "unit_price", "currency", "is_available", "updated_at",
		}),
	}).Create(&item).Error; err != nil {
		return apperrors.Internal("Failed to save inventory item.", err)
	}

	_ = config.DB.Where("contractor_id = ? AND identity_key = ?", userID, identityKey).First(&item).Error
	return apperrors.WriteSuccess(c, fiber.StatusCreated, item, "Inventory item saved.")
}

// UpdateContractorInventoryItem partially or fully updates an existing material row owned by the caller.
// Omitted fields are preserved; explicit zero or empty values are honored where allowed (INV-09).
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

	var req PatchInventoryItemRequest
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}

	identityChanged := false

	if req.ItemName != nil {
		name := strings.TrimSpace(*req.ItemName)
		if name == "" {
			return apperrors.BadRequest(messages.ErrValidationFailed, apperrors.FieldDetail{Field: "item_name", Message: "item_name cannot be empty."})
		}
		norm := services.NormalizeInventoryName(name)
		if norm == "" {
			return apperrors.BadRequest(messages.ErrValidationFailed, apperrors.FieldDetail{Field: "item_name", Message: "item_name must contain letters or digits."})
		}
		item.ItemName = services.NeutralizeSpreadsheetCell(name)
		item.NormalizedName = norm
		identityChanged = true
	}
	if req.ItemCode != nil {
		// Explicitly clearing item_code ("" passed) is allowed.
		item.ItemCode = services.NeutralizeSpreadsheetCell(strings.TrimSpace(*req.ItemCode))
		identityChanged = true
	}
	if req.Description != nil {
		item.Description = services.NeutralizeSpreadsheetCell(strings.TrimSpace(*req.Description))
		identityChanged = true
	}
	if req.Category != nil {
		item.Category = services.NeutralizeSpreadsheetCell(strings.TrimSpace(*req.Category))
	}
	if req.Unit != nil {
		u := strings.TrimSpace(*req.Unit)
		if u == "" {
			return apperrors.BadRequest(messages.ErrValidationFailed, apperrors.FieldDetail{Field: "unit", Message: "unit cannot be empty."})
		}
		item.Unit = services.NeutralizeSpreadsheetCell(u)
		identityChanged = true
	}
	if req.StockQuantity != nil {
		qty := *req.StockQuantity
		if math.IsNaN(qty) || math.IsInf(qty, 0) || qty < 0 || qty > services.MaxSupportedAmount {
			return apperrors.BadRequest(messages.ErrValidationFailed, apperrors.FieldDetail{Field: "stock_quantity", Message: "stock_quantity must be a non-negative number."})
		}
		item.StockQuantity = qty
	}
	if req.UnitPriceMinor != nil {
		if *req.UnitPriceMinor < 0 || *req.UnitPriceMinor > services.MaxMinorUnits {
			return apperrors.BadRequest(messages.ErrValidationFailed, apperrors.FieldDetail{Field: "unit_price_minor", Message: "unit_price_minor must be non-negative."})
		}
		item.UnitPrice = *req.UnitPriceMinor
	} else if req.UnitPrice != nil {
		price := *req.UnitPrice
		if math.IsNaN(price) || math.IsInf(price, 0) || price < 0 {
			return apperrors.BadRequest(messages.ErrValidationFailed, apperrors.FieldDetail{Field: "unit_price", Message: "unit_price must be a non-negative number."})
		}
		minor, pErr := services.ToMinorUnitsChecked(price)
		if pErr != nil {
			return apperrors.BadRequest(messages.ErrValidationFailed, apperrors.FieldDetail{Field: "unit_price", Message: "unit_price is outside supported range."})
		}
		item.UnitPrice = minor
	}
	if req.Currency != nil {
		cur := strings.ToUpper(strings.TrimSpace(*req.Currency))
		if cur == "" {
			return apperrors.BadRequest(messages.ErrValidationFailed, apperrors.FieldDetail{Field: "currency", Message: "currency cannot be empty."})
		}
		item.Currency = cur
	}
	if req.IsAvailable != nil {
		item.IsAvailable = *req.IsAvailable
	}

	if identityChanged || item.IdentityKey == "" {
		item.IdentityKey = services.BuildInventoryIdentityKey(item.ItemCode, item.ItemName, item.Description, item.Unit)
	}

	if err := config.DB.Save(&item).Error; err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "duplicate") ||
			strings.Contains(strings.ToLower(err.Error()), "unique") {
			return apperrors.Conflict("Another inventory item with this code or specification already exists.")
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
// Supports UTF-8 / UTF-8 BOM, Turkish characters, comma and semicolon delimiters, quoted commas,
// strict locale-aware numeric parsing, and explicit created/updated/duplicate/rejected counts (INV-06, INV-07).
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
		return apperrors.New(fiber.StatusRequestEntityTooLarge, apperrors.CodeFileTooLarge, messages.ErrFileTooLarge)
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

	validated, appErr := services.ValidateUpload(fh.Filename, raw, services.PurposeBOQ)
	if appErr != nil {
		return appErr
	}

	text := string(bytes.TrimPrefix(validated.Bytes, []byte{0xEF, 0xBB, 0xBF}))
	comma := ','
	if first := strings.SplitN(text, "\n", 2)[0]; strings.Count(first, ";") > strings.Count(first, ",") {
		comma = ';'
	}

	reader := csv.NewReader(strings.NewReader(text))
	reader.Comma = comma
	reader.FieldsPerRecord = -1
	rows, err := reader.ReadAll()
	if err != nil || len(rows) < 2 {
		return apperrors.BadRequest("CSV must contain a header row and at least one material row.")
	}
	if len(rows) > services.MaxCSVRows {
		return apperrors.New(fiber.StatusUnprocessableEntity, apperrors.CodeValidationFailed, fmt.Sprintf("CSV exceeds maximum allowed row count (%d).", services.MaxCSVRows))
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

	// Infer numeric locale across quantity and price columns so TR ("1.250,50") and EN ("1,250.50") parse cleanly.
	var numericSamples []string
	for _, r := range rows[1:] {
		if len(r) == 0 {
			continue
		}
		if q := col(r, "stock_quantity", "stock_qty", "stock", "quantity", "qty", "estimated_quantity", "est_qty", "est_quantity", "available_qty", "available_quantity", "in_stock", "amount", "stok", "miktar"); q != "" {
			numericSamples = append(numericSamples, q)
		}
		if p := col(r, "unit_price", "price", "estimated_unit_price", "est_unit_price", "quoted_unit_price", "unit_cost", "fiyat", "birim_fiyat"); p != "" {
			numericSamples = append(numericSamples, p)
		}
	}
	locale := services.InferNumberLocale(numericSamples)

	var batch []models.ContractorInventoryItem
	var rowErrors []apperrors.FieldDetail
	seenKeys := make(map[string]int)
	duplicateCount := 0

	for rowIdx, r := range rows[1:] {
		lineNum := rowIdx + 2
		if len(r) == 0 {
			continue
		}
		allEmpty := true
		for _, cell := range r {
			if strings.TrimSpace(cell) != "" {
				allEmpty = false
				break
			}
		}
		if allEmpty {
			continue
		}
		if len(r) > services.MaxCSVColumns {
			rowErrors = append(rowErrors, apperrors.FieldDetail{Field: fmt.Sprintf("row_%d", lineNum), Message: fmt.Sprintf("Row exceeds maximum column count (%d).", services.MaxCSVColumns)})
			continue
		}

		name := col(r, "item_name", "name", "material", "material_name", "description", "raw_description", "item_description", "malzeme", "kalem")
		if name == "" && len(r) > 0 {
			name = strings.TrimSpace(r[0])
		}
		norm := services.NormalizeInventoryName(name)
		if norm == "" {
			rowErrors = append(rowErrors, apperrors.FieldDetail{Field: fmt.Sprintf("row_%d.item_name", lineNum), Message: "Material name is required."})
			continue
		}

		unit := col(r, "unit", "uom", "unit_of_measure", "birim")
		if unit == "" {
			rowErrors = append(rowErrors, apperrors.FieldDetail{Field: fmt.Sprintf("row_%d.unit", lineNum), Message: "Unit is required."})
			continue
		}

		qtyStr := col(r,
			"stock_quantity", "stock_qty", "stock",
			"quantity", "qty",
			"estimated_quantity", "est_qty", "est_quantity",
			"available_qty", "available_quantity", "in_stock", "amount",
			"stok", "miktar",
		)
		var qty float64
		if qtyStr != "" {
			parsedQty, qErr := services.ParseDecimalStrict(qtyStr, locale)
			if qErr != nil || math.IsNaN(parsedQty) || math.IsInf(parsedQty, 0) || parsedQty < 0 {
				reason := "Stock quantity must be a non-negative number."
				if qErr != nil {
					reason = "Invalid stock quantity: " + services.DescribeNumberError(qErr)
				}
				rowErrors = append(rowErrors, apperrors.FieldDetail{Field: fmt.Sprintf("row_%d.stock_quantity", lineNum), Message: reason})
				continue
			}
			qty = parsedQty
		}

		priceStr := col(r,
			"unit_price", "price", "estimated_unit_price", "est_unit_price", "quoted_unit_price", "unit_cost",
			"fiyat", "birim_fiyat",
		)
		var priceMinor int64
		if priceStr != "" {
			parsedMinor, pErr := services.ParseMinorUnits(priceStr, locale)
			if pErr != nil || parsedMinor < 0 {
				reason := "Unit price must be a non-negative number."
				if pErr != nil {
					reason = "Invalid unit price: " + services.DescribeNumberError(pErr)
				}
				rowErrors = append(rowErrors, apperrors.FieldDetail{Field: fmt.Sprintf("row_%d.unit_price", lineNum), Message: reason})
				continue
			}
			priceMinor = parsedMinor
		}

		currency := strings.ToUpper(col(r, "currency", "para_birimi"))
		if currency == "" {
			currency = "TRY"
		}

		code := services.NeutralizeSpreadsheetCell(col(r, "item_code", "code", "sku", "kod"))
		desc := services.NeutralizeSpreadsheetCell(col(r, "description", "desc", "aciklama"))
		identityKey := services.BuildInventoryIdentityKey(code, name, desc, unit)

		item := models.ContractorInventoryItem{
			ContractorID:   userID,
			IdentityKey:    identityKey,
			ItemCode:       code,
			ItemName:       services.NeutralizeSpreadsheetCell(name),
			NormalizedName: norm,
			Description:    desc,
			Category:       services.NeutralizeSpreadsheetCell(col(r, "category", "kategori")),
			Unit:           services.NeutralizeSpreadsheetCell(unit),
			StockQuantity:  qty,
			UnitPrice:      priceMinor,
			Currency:       currency,
			IsAvailable:    true,
		}

		if existingIdx, dup := seenKeys[identityKey]; dup {
			duplicateCount++
			batch[existingIdx] = item
			continue
		}
		seenKeys[identityKey] = len(batch)
		batch = append(batch, item)
	}

	if len(rowErrors) > 0 {
		return apperrors.BadRequest("Inventory CSV contains invalid rows.", rowErrors...)
	}
	if len(batch) == 0 {
		return apperrors.BadRequest("No valid material rows found in CSV.")
	}

	// Count how many incoming identity keys already exist so created vs updated counts are exact.
	incomingKeys := make([]string, len(batch))
	for i, it := range batch {
		incomingKeys[i] = it.IdentityKey
	}
	existingKeySet := make(map[string]struct{})
	const chunkSize = 400
	for start := 0; start < len(incomingKeys); start += chunkSize {
		end := start + chunkSize
		if end > len(incomingKeys) {
			end = len(incomingKeys)
		}
		var keys []string
		if err := config.DB.Model(&models.ContractorInventoryItem{}).
			Where("contractor_id = ? AND identity_key IN ?", userID, incomingKeys[start:end]).
			Pluck("identity_key", &keys).Error; err == nil {
			for _, k := range keys {
				existingKeySet[k] = struct{}{}
			}
		}
	}

	updatedCount := 0
	createdCount := 0
	for _, it := range batch {
		if _, exists := existingKeySet[it.IdentityKey]; exists {
			updatedCount++
		} else {
			createdCount++
		}
	}

	if err := config.DB.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "contractor_id"}, {Name: "identity_key"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"item_code", "item_name", "normalized_name", "description", "category", "unit", "stock_quantity", "unit_price", "currency", "is_available", "updated_at",
		}),
	}).CreateInBatches(&batch, 100).Error; err != nil {
		log.Printf("UploadContractorInventoryCSV upsert failed for contractor %d (%d rows): %v", userID, len(batch), err)
		return apperrors.Internal("Failed to import inventory CSV.", err)
	}

	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{
		"imported":        len(batch),
		"created_count":   createdCount,
		"updated_count":   updatedCount,
		"duplicate_count": duplicateCount,
		"rejected_count":  0,
		"errors":          []apperrors.FieldDetail{},
	}, "Inventory CSV imported.")
}

// loadAllContractorInventory fetches every inventory item owned by contractorID (no pagination cap)
// so stock validation always checks the full warehouse dataset (INV-08).
func loadAllContractorInventory(db *gorm.DB, contractorID uint) ([]models.ContractorInventoryItem, error) {
	var inventory []models.ContractorInventoryItem
	if err := db.Where("contractor_id = ?", contractorID).Order("id ASC").Find(&inventory).Error; err != nil {
		return nil, err
	}
	return inventory, nil
}

// evaluateContractorInventoryForSubmission runs full backend inventory validation for a contractor's
// quotation lines (INV-01..05). Returns the report and an optional blocking AppError if strict
// enforcement is requested (STRICT_INVENTORY_ENFORCEMENT=true or enforce_inventory=true).
func evaluateContractorInventoryForSubmission(
	db *gorm.DB,
	contractorID uint,
	qItems []models.QuotationItem,
	enforceStrict bool,
) (*services.InventoryValidationReport, *apperrors.AppError) {
	if contractorID == 0 || len(qItems) == 0 {
		return nil, nil
	}
	inventory, err := loadAllContractorInventory(db, contractorID)
	if err != nil {
		return nil, apperrors.Internal("Failed to load contractor inventory for validation.", err)
	}
	if len(inventory) == 0 {
		return nil, nil
	}

	inputs := make([]services.InventoryCheckInput, 0, len(qItems))
	for _, it := range qItems {
		inputs = append(inputs, services.InventoryCheckInput{
			RawDescription: it.RawDescription,
			Quantity:       it.Quantity,
			Unit:           it.UnitOfMeasure,
		})
	}
	report := services.EvaluateInventoryForLines(inputs, inventory)

	strict := enforceStrict || strings.EqualFold(strings.TrimSpace(os.Getenv("STRICT_INVENTORY_ENFORCEMENT")), "true")
	if strict && !report.CanSubmit {
		var details []apperrors.FieldDetail
		for idx, line := range report.Items {
			if line.Status == services.InventoryStatusMatched {
				continue
			}
			msg := fmt.Sprintf("%s: %s (required %v %s, available %v, shortage %v)",
				line.RawDescription, line.Status, line.CombinedRequiredQuantity, line.NormalizedUnit, line.AvailableQuantity, line.ShortageQuantity)
			if line.ReviewReason != "" {
				msg += " [" + line.ReviewReason + "]"
			}
			details = append(details, apperrors.FieldDetail{
				Field:   fmt.Sprintf("item_%d", idx+1),
				Message: msg,
			})
		}
		appErr := apperrors.New(
			fiber.StatusUnprocessableEntity,
			apperrors.CodeValidationFailed,
			"Quotation failed warehouse inventory validation.",
		)
		appErr.Details = details
		return &report, appErr
	}
	return &report, nil
}

// PrecheckQuotationAgainstInventory extracts items from one or more uploaded PDF/image/CSV bid documents
// and validates material specs, units, aggregated demand, and stock availability against the caller's
// complete inventory (INV-01..05, INV-08).
func PrecheckQuotationAgainstInventory(c *fiber.Ctx) error {
	userID, _ := currentActor(c)
	if userID == 0 {
		return apperrors.New(fiber.StatusUnauthorized, apperrors.CodeAuthUnauthorized, messages.ErrUnauthorized)
	}

	var fileHeaders []*multipart.FileHeader
	if form, err := c.MultipartForm(); err == nil && form != nil {
		if len(form.File["files"]) > 0 {
			fileHeaders = append(fileHeaders, form.File["files"]...)
		}
		if len(form.File["file"]) > 0 {
			fileHeaders = append(fileHeaders, form.File["file"]...)
		}
	}
	if len(fileHeaders) == 0 {
		if fh, err := c.FormFile("file"); err == nil && fh != nil {
			fileHeaders = append(fileHeaders, fh)
		}
	}
	if len(fileHeaders) == 0 {
		return apperrors.BadRequest("Document file is required.")
	}
	if len(fileHeaders) > defaultMaxBatchFiles {
		return apperrors.BadRequest(fmt.Sprintf("Pre-check supports at most %d files per request.", defaultMaxBatchFiles))
	}

	var allInputs []services.InventoryCheckInput
	var filenames []string
	source := "csv"

	for _, fh := range fileHeaders {
		if fh.Size <= 0 || fh.Size > services.MaxUploadBytes {
			return apperrors.New(fiber.StatusRequestEntityTooLarge, apperrors.CodeFileTooLarge, messages.ErrFileTooLarge)
		}
		f, err := fh.Open()
		if err != nil {
			return apperrors.Internal("Failed to open document.", err)
		}
		rawBytes, readErr := io.ReadAll(io.LimitReader(f, services.MaxUploadBytes+1))
		_ = f.Close()
		if readErr != nil {
			return apperrors.Internal("Failed to read document.", readErr)
		}

		validated, appErr := services.ValidateUpload(fh.Filename, rawBytes, services.PurposeQuotation)
		if appErr != nil {
			return appErr
		}
		filenames = append(filenames, validated.SanitizedName)

		ext := strings.ToLower(filepath.Ext(validated.SanitizedName))
		if ext == ".csv" {
			parsed, parseErr := services.ParseQuotationCSV(validated.Bytes)
			if parseErr != nil {
				return parseErr.ToAppError()
			}
			for _, item := range parsed {
				allInputs = append(allInputs, services.InventoryCheckInput{
					ItemCode:       item.ItemCode,
					RawDescription: item.Description,
					Quantity:       item.Quantity,
					Unit:           item.Unit,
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
			for _, line := range extracted.Items {
				allInputs = append(allInputs, services.InventoryCheckInput{
					RawDescription: line.RawDescription,
					Quantity:       line.Quantity,
					Unit:           line.UnitOfMeasure,
				})
			}
		}
	}

	if len(allInputs) == 0 {
		return apperrors.New(fiber.StatusUnprocessableEntity, apperrors.CodeExtractionNeedsRev, "No line items could be extracted from the uploaded document. Please review the file or upload a CSV.")
	}

	inventory, err := loadAllContractorInventory(config.DB, userID)
	if err != nil {
		return apperrors.Internal("Failed to load contractor inventory.", err)
	}

	report := services.EvaluateInventoryForLines(allInputs, inventory)
	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{
		"filename":           strings.Join(filenames, ", "),
		"filenames":          filenames,
		"extraction_source":  source,
		"inventory_size":     report.InventorySize,
		"total_items":        report.TotalItems,
		"matched_count":      report.MatchedCount,
		"insufficient_count": report.InsufficientCount,
		"out_of_stock_count": report.OutOfStockCount,
		"missing_count":      report.MissingCount,
		"needs_review_count": report.NeedsReviewCount,
		"can_submit":         report.CanSubmit,
		"requires_inventory": report.RequiresInventory,
		"items":              report.Items,
		"aggregated_by_item": report.AggregatedByItem,
	}, "Inventory pre-check completed.")
}
