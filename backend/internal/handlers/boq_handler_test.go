package handlers

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"buildbid/backend/internal/config"
	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/middleware"
	"buildbid/backend/internal/models"
	"buildbid/backend/internal/services"

	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

func setupBOQTestApp(t *testing.T) (*fiber.App, models.ProcurementProject) {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&models.User{}, &models.ProcurementProject{}, &models.MasterBOQItem{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	prevDB := config.DB
	config.DB = db
	t.Cleanup(func() { config.DB = prevDB })

	owner := models.User{
		Email:    "owner-boq@example.com",
		FullName: "Owner BOQ",
		Role:     models.RoleLandowner,
	}
	if err := db.Create(&owner).Error; err != nil {
		t.Fatalf("create owner: %v", err)
	}
	project := models.ProcurementProject{
		OwnerID:    &owner.ID,
		ProjectID:  "TND-BOQ-001",
		Title:      "BOQ Test Project",
		ClientName: "Test Client",
		Currency:   "TRY",
		Status:     "Open",
	}
	if err := db.Create(&project).Error; err != nil {
		t.Fatalf("create project: %v", err)
	}

	app := fiber.New(fiber.Config{
		ErrorHandler: func(c *fiber.Ctx, err error) error {
			var appErr *apperrors.AppError
			if errors.As(err, &appErr) {
				return c.Status(appErr.Status).JSON(apperrors.ErrorEnvelope{
					Error: apperrors.ErrorBody{
						Code:    appErr.Code,
						Message: appErr.Message,
						Details: appErr.Details,
					},
				})
			}
			return c.Status(fiber.StatusInternalServerError).SendString(err.Error())
		},
	})
	app.Use(func(c *fiber.Ctx) error {
		c.Locals(middleware.ContextUserIDKey, owner.ID)
		c.Locals(middleware.ContextRoleKey, models.RoleLandowner)
		return c.Next()
	})
	app.Post("/api/v1/projects/:projectId/boq-items/upload", UploadBOQCSV)
	return app, project
}

func TestUploadBOQCSV_ValidateUploadAndRejectsBadRowsWithDetails(t *testing.T) {
	app, project := setupBOQTestApp(t)

	// 1. Disallowed extension rejected by ValidateUpload
	reqBadType := makeMultipartUploadRequest(t, "/api/v1/projects/1/boq-items/upload", "file", "evil.exe", []byte("MZ\x90\x00"))
	respBadType, err := app.Test(reqBadType, -1)
	if err != nil {
		t.Fatalf("app.Test bad type: %v", err)
	}
	defer respBadType.Body.Close()
	if respBadType.StatusCode != fiber.StatusUnsupportedMediaType {
		t.Fatalf("expected 415 for .exe, got %d", respBadType.StatusCode)
	}

	// 2. Bad row (row 3 missing unit / invalid qty) rejected with row number in details, saving nothing
	csvBad := "code,description,unit,qty,price\n03.100,Concrete C30,m3,100,2500\n03.200,,m3,-5,100\n"
	reqBadRow := makeMultipartUploadRequest(t, "/api/v1/projects/1/boq-items/upload", "file", "boq.csv", []byte(csvBad))
	respBadRow, err := app.Test(reqBadRow, -1)
	if err != nil {
		t.Fatalf("app.Test bad row: %v", err)
	}
	defer respBadRow.Body.Close()
	if respBadRow.StatusCode != fiber.StatusBadRequest {
		t.Fatalf("expected 400 for bad CSV row, got %d", respBadRow.StatusCode)
	}
	var env apperrors.ErrorEnvelope
	if err := json.NewDecoder(respBadRow.Body).Decode(&env); err != nil {
		t.Fatalf("decode error envelope: %v", err)
	}
	if len(env.Error.Details) != 1 || env.Error.Details[0].Field != "row_3" {
		t.Fatalf("expected row_3 in details, got %+v", env.Error.Details)
	}
	var count int64
	config.DB.Model(&models.MasterBOQItem{}).Where("procurement_project_id = ?", project.ID).Count(&count)
	if count != 0 {
		t.Fatalf("expected 0 BOQ items saved on invalid CSV, got %d", count)
	}

	// 3. Valid CSV neutralizes formula cells and returns sanitized filename + sha256
	csvGood := "code,description,unit,qty,price\n=CMD(),+Steel Rebar,-ton,50,1200\n"
	reqGood := makeMultipartUploadRequest(t, "/api/v1/projects/1/boq-items/upload", "file", "../../dir/boq:list.csv", []byte(csvGood))
	respGood, err := app.Test(reqGood, -1)
	if err != nil {
		t.Fatalf("app.Test good csv: %v", err)
	}
	defer respGood.Body.Close()
	if respGood.StatusCode != fiber.StatusCreated {
		t.Fatalf("expected 201, got %d", respGood.StatusCode)
	}

	var saved []models.MasterBOQItem
	config.DB.Where("procurement_project_id = ?", project.ID).Find(&saved)
	if len(saved) != 1 {
		t.Fatalf("expected 1 saved BOQ item, got %d", len(saved))
	}
	if !strings.HasPrefix(saved[0].ItemCode, "'=") || !strings.HasPrefix(saved[0].Description, "'+") || !strings.HasPrefix(saved[0].UnitOfMeasure, "'-") {
		t.Fatalf("expected neutralized formula cells, got %+v", saved[0])
	}

	var successEnv struct {
		Data struct {
			Filename string `json:"filename"`
			SHA256   string `json:"sha256"`
		} `json:"data"`
	}
	if err := json.NewDecoder(respGood.Body).Decode(&successEnv); err != nil {
		t.Fatalf("decode success: %v", err)
	}
	if successEnv.Data.Filename != "boq_list.csv" || len(successEnv.Data.SHA256) != 64 {
		t.Fatalf("expected sanitized filename and sha256, got %+v", successEnv.Data)
	}
}

func TestParseQuotationCSV_RejectsBadRowsWithDetails(t *testing.T) {
	csvData := []byte("description,unit,quantity,unit_price\nConcrete,m3,10,100\n,m3,0,-1\n")
	_, parseErr := services.ParseQuotationCSV(csvData)
	if parseErr == nil {
		t.Fatal("expected QuotationParseFailure for invalid quotation CSV row")
	}
	appErr := parseErr.ToAppError()
	if len(appErr.Details) != 1 || appErr.Details[0].Field != "row_3" {
		t.Fatalf("expected row_3 in details, got %+v", appErr.Details)
	}
}
