package handlers_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"buildbid/backend/internal/handlers"
	"buildbid/backend/internal/models"
	"buildbid/backend/internal/services"
)

// INV-09 regression: omitted fields in PATCH/PUT must NOT reset stock_quantity or unit_price to zero,
// while explicit 0 or "" for optional fields must be honored.
func TestInventoryPartialUpdatePreservesOmittedFields(t *testing.T) {
	app, _, _, _, _, _ := setupInventoryTestApp(t)

	createBody, _ := json.Marshal(map[string]any{
		"item_code":      "CON-030",
		"item_name":      "C30 Concrete",
		"description":    "Ready mix concrete",
		"unit":           "m3",
		"stock_quantity": 250.5,
		"unit_price":     1450.75,
	})
	reqCreate := httptest.NewRequest(http.MethodPost, "/contractor/inventory/", bytes.NewReader(createBody))
	reqCreate.Header.Set("Content-Type", "application/json")
	reqCreate.Header.Set("X-Test-User", "cA")
	respCreate, err := app.Test(reqCreate)
	if err != nil || respCreate.StatusCode != http.StatusCreated {
		t.Fatalf("create failed: err=%v status=%d", err, respCreate.StatusCode)
	}
	var created struct {
		Data models.ContractorInventoryItem `json:"data"`
	}
	_ = json.NewDecoder(respCreate.Body).Decode(&created)

	// 1. Update only item_name: stock_quantity (250.5), unit_price (145075), item_code, description must stay intact.
	patch1, _ := json.Marshal(map[string]any{"item_name": "C30 Ready-Mix Concrete"})
	reqP1 := httptest.NewRequest(http.MethodPatch, fmt.Sprintf("/contractor/inventory/%d", created.Data.ID), bytes.NewReader(patch1))
	reqP1.Header.Set("Content-Type", "application/json")
	reqP1.Header.Set("X-Test-User", "cA")
	respP1, _ := app.Test(reqP1)
	if respP1.StatusCode != http.StatusOK {
		t.Fatalf("patch1 status=%d", respP1.StatusCode)
	}
	var updated1 struct {
		Data models.ContractorInventoryItem `json:"data"`
	}
	_ = json.NewDecoder(respP1.Body).Decode(&updated1)
	if updated1.Data.StockQuantity != 250.5 {
		t.Fatalf("omitted stock_quantity reset to %v, want 250.5", updated1.Data.StockQuantity)
	}
	if updated1.Data.UnitPrice != 145075 {
		t.Fatalf("omitted unit_price reset to %d, want 145075", updated1.Data.UnitPrice)
	}
	if updated1.Data.ItemCode != "CON-030" {
		t.Fatalf("omitted item_code changed to %q", updated1.Data.ItemCode)
	}

	// 2. Explicitly set stock_quantity to 0 and clear item_code to "".
	patch2, _ := json.Marshal(map[string]any{"stock_quantity": 0, "item_code": ""})
	reqP2 := httptest.NewRequest(http.MethodPatch, fmt.Sprintf("/contractor/inventory/%d", created.Data.ID), bytes.NewReader(patch2))
	reqP2.Header.Set("Content-Type", "application/json")
	reqP2.Header.Set("X-Test-User", "cA")
	respP2, _ := app.Test(reqP2)
	if respP2.StatusCode != http.StatusOK {
		t.Fatalf("patch2 status=%d", respP2.StatusCode)
	}
	var updated2 struct {
		Data models.ContractorInventoryItem `json:"data"`
	}
	_ = json.NewDecoder(respP2.Body).Decode(&updated2)
	if updated2.Data.StockQuantity != 0 {
		t.Fatalf("explicit stock_quantity=0 got %v", updated2.Data.StockQuantity)
	}
	if updated2.Data.ItemCode != "" {
		t.Fatalf("explicit clear item_code got %q", updated2.Data.ItemCode)
	}
	if updated2.Data.UnitPrice != 145075 {
		t.Fatalf("omitted unit_price changed to %d", updated2.Data.UnitPrice)
	}

	// 3. Clearing required field unit must fail with 400.
	patch3, _ := json.Marshal(map[string]any{"unit": ""})
	reqP3 := httptest.NewRequest(http.MethodPatch, fmt.Sprintf("/contractor/inventory/%d", created.Data.ID), bytes.NewReader(patch3))
	reqP3.Header.Set("Content-Type", "application/json")
	reqP3.Header.Set("X-Test-User", "cA")
	respP3, _ := app.Test(reqP3)
	if respP3.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for empty unit, got %d", respP3.StatusCode)
	}
}

// INV-06 & INV-07 regression: UTF-8 BOM, Turkish chars, semicolon & comma CSV, quoted commas,
// same material name with different specs/codes preserved, explicit created/updated/duplicate counts.
func TestInventoryCSVImportIdentityAndFormats(t *testing.T) {
	app, _, _, _, _, _ := setupInventoryTestApp(t)

	// Existing structure: code,name,unit,stock_qty,unit_price (plus BOM, Turkish chars, quoted comma, and two items with same name & different codes)
	csv1 := "\xEF\xBB\xBFcode,name,unit,stock_qty,unit_price\n" +
		"MAT-01,\"Betonarme, C30/37\",m3,500.5,1450.00\n" +
		"MAT-02,\"Betonarme, C30/37\",m3,200,1520.00\n" +
		"MAT-01,\"Betonarme, C30/37\",m3,550.5,1450.00\n" + // in-file duplicate of MAT-01
		",Gazbeton 10 cm,m2,100,250.50\n" +
		",Gazbeton 20 cm,m2,80,410.00\n"

	uploadCSV := func(content, filename string) *http.Response {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		part, _ := w.CreateFormFile("file", filename)
		_, _ = part.Write([]byte(content))
		_ = w.Close()
		req := httptest.NewRequest(http.MethodPost, "/contractor/inventory/upload-csv", &buf)
		req.Header.Set("Content-Type", w.FormDataContentType())
		req.Header.Set("X-Test-User", "cA")
		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("upload %s: %v", filename, err)
		}
		return resp
	}

	resp1 := uploadCSV(csv1, "warehouse.csv")
	if resp1.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for csv1, got %d", resp1.StatusCode)
	}
	var env1 struct {
		Data struct {
			Imported       int `json:"imported"`
			CreatedCount   int `json:"created_count"`
			UpdatedCount   int `json:"updated_count"`
			DuplicateCount int `json:"duplicate_count"`
		} `json:"data"`
	}
	_ = json.NewDecoder(resp1.Body).Decode(&env1)
	if env1.Data.Imported != 4 || env1.Data.CreatedCount != 4 || env1.Data.DuplicateCount != 1 {
		t.Fatalf("unexpected import counts: %+v", env1.Data)
	}

	// Semicolon-separated Turkish CSV updating MAT-02 and adding one new row.
	csv2 := "kod;malzeme;birim;stok;fiyat\n" +
		"MAT-02;Betonarme C30/37;m3;350,25;1.600,50\n" +
		"MAT-03;İç Cephe Boyası;lt;45,5;\n"
	resp2 := uploadCSV(csv2, "depo.csv")
	if resp2.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for semicolon csv2, got %d", resp2.StatusCode)
	}
	var env2 struct {
		Data struct {
			Imported     int `json:"imported"`
			CreatedCount int `json:"created_count"`
			UpdatedCount int `json:"updated_count"`
		} `json:"data"`
	}
	_ = json.NewDecoder(resp2.Body).Decode(&env2)
	if env2.Data.Imported != 2 || env2.Data.UpdatedCount != 1 || env2.Data.CreatedCount != 1 {
		t.Fatalf("unexpected csv2 counts: %+v", env2.Data)
	}

	// Reject malformed numeric and negative values.
	badCSV := "code,name,unit,stock_qty,unit_price\nBAD-1,Steel,kg,-10,100\nBAD-2,Paint,lt,12abc34,50\n"
	respBad := uploadCSV(badCSV, "bad.csv")
	if respBad.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400 for bad CSV, got %d", respBad.StatusCode)
	}
}

// INV-08 regression: 150 inventory items are paginated cleanly, searched across the full dataset,
// and server-side pre-check validates against item #150 (beyond page 1's 100-item limit).
func TestInventoryPaginationAndFullDatasetValidation150Items(t *testing.T) {
	app, db, cA, _, _, _ := setupInventoryTestApp(t)

	items := make([]models.ContractorInventoryItem, 0, 150)
	for i := 1; i <= 150; i++ {
		name := fmt.Sprintf("Warehouse Material %03d", i)
		code := fmt.Sprintf("WH-%03d", i)
		items = append(items, models.ContractorInventoryItem{
			ContractorID:   cA.ID,
			IdentityKey:    services.BuildInventoryIdentityKey(code, name, "", "kg"),
			ItemCode:       code,
			ItemName:       name,
			NormalizedName: services.NormalizeInventoryName(name),
			Unit:           "kg",
			StockQuantity:  float64(i * 10),
			UnitPrice:      int64(i * 1000),
			Currency:       "TRY",
			IsAvailable:    true,
		})
	}
	if err := db.CreateInBatches(&items, 50).Error; err != nil {
		t.Fatalf("seed 150 items: %v", err)
	}

	// Page 1 (page_size=50) reports total=150, total_pages=3.
	r1 := httptest.NewRequest(http.MethodGet, "/contractor/inventory/?page=1&page_size=50", nil)
	r1.Header.Set("X-Test-User", "cA")
	resp1, _ := app.Test(r1)
	var list1 struct {
		Data []models.ContractorInventoryItem `json:"data"`
		Meta struct {
			Total      int `json:"total"`
			Page       int `json:"page"`
			PageSize   int `json:"page_size"`
			TotalPages int `json:"total_pages"`
		} `json:"meta"`
	}
	_ = json.NewDecoder(resp1.Body).Decode(&list1)
	if len(list1.Data) != 50 || list1.Meta.Total != 150 || list1.Meta.TotalPages != 3 {
		t.Fatalf("page 1 mismatch: len=%d meta=%+v", len(list1.Data), list1.Meta)
	}

	// Search finds item #150 (which would not be on page 1 if sorted by id/updated_at).
	rSearch := httptest.NewRequest(http.MethodGet, "/contractor/inventory/?q=WH-150", nil)
	rSearch.Header.Set("X-Test-User", "cA")
	respSearch, _ := app.Test(rSearch)
	var searchEnv struct {
		Data []models.ContractorInventoryItem `json:"data"`
		Meta struct {
			Total int `json:"total"`
		} `json:"meta"`
	}
	_ = json.NewDecoder(respSearch.Body).Decode(&searchEnv)
	if len(searchEnv.Data) != 1 || searchEnv.Data[0].ItemCode != "WH-150" || searchEnv.Meta.Total != 1 {
		t.Fatalf("search WH-150 failed: len=%d meta=%+v", len(searchEnv.Data), searchEnv.Meta)
	}

	// Pre-check across two CSV files referencing item #001 (stock 10 kg, demand 7+6=13 kg -> INSUFFICIENT_STOCK)
	// and item #150 (stock 1500 kg, demand 1 ton = 1000 kg -> MATCHED).
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	p1, _ := w.CreateFormFile("files", "bid1.csv")
	_, _ = p1.Write([]byte("item_code,description,unit,quantity,unit_price\nWH-001,Warehouse Material 001,kg,7,100\nWH-150,Warehouse Material 150,ton,1,5000\n"))
	p2, _ := w.CreateFormFile("files", "bid2.csv")
	_, _ = p2.Write([]byte("item_code,description,unit,quantity,unit_price\nWH-001,Warehouse Material 001,kg,6,100\n"))
	_ = w.Close()

	rPre := httptest.NewRequest(http.MethodPost, "/contractor/inventory/precheck", &buf)
	rPre.Header.Set("Content-Type", w.FormDataContentType())
	rPre.Header.Set("X-Test-User", "cA")
	respPre, err := app.Test(rPre)
	if err != nil || respPre.StatusCode != http.StatusOK {
		t.Fatalf("multi-file precheck failed: err=%v status=%d", err, respPre.StatusCode)
	}
	var preEnv struct {
		Data struct {
			InventorySize     int                                `json:"inventory_size"`
			MatchedCount      int                                `json:"matched_count"`
			InsufficientCount int                                `json:"insufficient_count"`
			CanSubmit         bool                               `json:"can_submit"`
			Items             []services.InventoryLineEvaluation `json:"items"`
		} `json:"data"`
	}
	_ = json.NewDecoder(respPre.Body).Decode(&preEnv)
	if preEnv.Data.InventorySize != 150 {
		t.Fatalf("expected inventory_size=150, got %d", preEnv.Data.InventorySize)
	}
	if preEnv.Data.CanSubmit || preEnv.Data.MatchedCount != 1 || preEnv.Data.InsufficientCount != 2 {
		t.Fatalf("expected 1 matched (WH-150) and 2 insufficient (aggregated WH-001 7+6=13 > 10), got %+v", preEnv.Data)
	}
}

// INV-05 regression: direct API quotation upload runs backend inventory validation and blocks
// when enforce_inventory=true (or STRICT_INVENTORY_ENFORCEMENT=true), and includes warnings otherwise.
func TestQuotationUploadCannotBypassBackendInventoryValidation(t *testing.T) {
	app, db, cA, _, owner, _ := setupInventoryTestApp(t)
	if err := db.AutoMigrate(
		&models.ProcurementProject{},
		&models.ProjectParticipant{},
		&models.MasterBOQItem{},
		&models.VendorQuotation{},
		&models.QuotationItem{},
		&models.ReconciliationRecord{},
		&models.Notification{},
		&models.ActivityLog{},
	); err != nil {
		t.Fatalf("migrate project tables: %v", err)
	}
	app.Post("/projects/:projectId/quotations/upload", handlers.UploadQuotationFile)

	proj := models.ProcurementProject{
		OwnerID:    &owner.ID,
		ProjectID:  "TND-INV-05",
		Title:      "Inventory Enforcement Tender",
		ClientName: "Client",
		Currency:   "TRY",
		Status:     models.ProjectStatusOpen,
	}
	if err := db.Create(&proj).Error; err != nil {
		t.Fatalf("create project: %v", err)
	}
	_ = db.Create(&models.ProjectParticipant{ProjectID: proj.ID, UserID: cA.ID}).Error
	_ = db.Create(&models.ContractorInventoryItem{
		ContractorID:   cA.ID,
		IdentityKey:    services.BuildInventoryIdentityKey("CEM-1", "Portland Cement", "", "kg"),
		ItemCode:       "CEM-1",
		ItemName:       "Portland Cement",
		NormalizedName: services.NormalizeInventoryName("Portland Cement"),
		Unit:           "kg",
		StockQuantity:  50,
		UnitPrice:      500,
		Currency:       "TRY",
		IsAvailable:    true,
	}).Error

	upload := func(enforce string, csvData string) *http.Response {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		_ = w.WriteField("vendor_name", "Contractor A Ltd")
		if enforce != "" {
			_ = w.WriteField("enforce_inventory", enforce)
		}
		part, _ := w.CreateFormFile("file", "bid.csv")
		_, _ = part.Write([]byte(csvData))
		_ = w.Close()
		req := httptest.NewRequest(http.MethodPost, fmt.Sprintf("/projects/%d/quotations/upload", proj.ID), &buf)
		req.Header.Set("Content-Type", w.FormDataContentType())
		req.Header.Set("X-Test-User", "cA")
		resp, err := app.Test(req)
		if err != nil {
			t.Fatalf("upload: %v", err)
		}
		return resp
	}

	shortCSV := "description,unit,quantity,unit_price\nPortland Cement,kg,200,10\n"
	// Direct API call with strict enforcement must be blocked (422) even without calling /precheck first.
	respBlocked := upload("true", shortCSV)
	if respBlocked.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 when enforce_inventory=true with shortage, got %d", respBlocked.StatusCode)
	}

	// Default warning mode returns 201 with explicit inventory_validation report attached.
	respWarn := upload("", shortCSV)
	if respWarn.StatusCode != http.StatusCreated {
		t.Fatalf("expected 201 with warning report, got %d", respWarn.StatusCode)
	}
	var resMap map[string]any
	_ = json.NewDecoder(respWarn.Body).Decode(&resMap)
	iv, ok := resMap["inventory_validation"].(map[string]any)
	if !ok || iv["can_submit"] != false || iv["insufficient_count"] != float64(1) {
		t.Fatalf("expected inventory_validation with can_submit=false, insufficient_count=1; got %#v", resMap["inventory_validation"])
	}
	if !strings.Contains(fmt.Sprint(iv["items"]), services.InventoryStatusInsufficientStock) {
		t.Fatalf("expected INSUFFICIENT_STOCK in items, got %#v", iv["items"])
	}
}
