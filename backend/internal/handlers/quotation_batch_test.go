package handlers

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http/httptest"
	"testing"

	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/middleware"
	"buildbid/backend/internal/models"

	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

func TestUploadQuotationBatch_PartialSuccessAndOwnerAutoReconcile(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&models.User{},
		&models.ProcurementProject{},
		&models.ProjectParticipant{},
		&models.MasterBOQItem{},
		&models.VendorQuotation{},
		&models.QuotationItem{},
		&models.ReconciliationRecord{},
		&models.Notification{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	owner := models.User{
		FullName:    "Owner User",
		Email:       "owner@buildbid.local",
		Role:        models.RoleLandowner,
		CompanyName: "Owner Co",
		IsActive:    true,
	}
	db.Create(&owner)

	project := models.ProcurementProject{
		OwnerID:    &owner.ID,
		ProjectID:  "TND-BATCH-01",
		Title:      "Batch Upload Tender",
		ClientName: "Client B",
		Currency:   "TRY",
		Status:     "Open",
	}
	db.Create(&project)

	boq := models.MasterBOQItem{
		ProcurementProjectID: project.ID,
		ItemCode:             "CONC-01",
		Description:          "C30 Ready Mix Concrete",
		UnitOfMeasure:        "m3",
		EstimatedQuantity:    100,
		EstimatedUnitPrice:   2500,
	}
	db.Create(&boq)

	app := fiber.New(fiber.Config{
		ErrorHandler: func(c *fiber.Ctx, err error) error {
			if appErr, ok := err.(*apperrors.AppError); ok {
				return c.Status(appErr.Status).JSON(apperrors.ErrorEnvelope{
					Error: apperrors.ErrorBody{Code: appErr.Code, Message: appErr.Message},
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
	app.Post("/projects/:projectId/quotations/upload-batch", func(c *fiber.Ctx) error {
		return uploadQuotationBatchWithDB(db, c)
	})

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	_ = writer.WriteField("vendor_name", "Batch Vendor")

	w1, _ := writer.CreateFormFile("files", "quote1.csv")
	_, _ = w1.Write([]byte("description,unit,quantity,unit_price\nC30 Ready Mix Concrete,m3,50,2400\n"))

	w2, _ := writer.CreateFormFile("files", "quote2.csv")
	_, _ = w2.Write([]byte("description,unit,quantity,unit_price\nC30 Ready Mix Concrete,m3,60,2550\n"))

	w3, _ := writer.CreateFormFile("files", "bad.exe")
	_, _ = w3.Write([]byte("MZ\x90\x00not allowed"))

	_ = writer.Close()

	req := httptest.NewRequest("POST", "/projects/1/quotations/upload-batch", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())

	resp, err := app.Test(req)
	if err != nil {
		t.Fatalf("batch request failed: %v", err)
	}
	respBytes, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != fiber.StatusCreated {
		t.Fatalf("status = %d, body = %s", resp.StatusCode, string(respBytes))
	}

	var parsed struct {
		Data struct {
			Total     int                        `json:"total"`
			Succeeded int                        `json:"succeeded"`
			Failed    int                        `json:"failed"`
			Results   []BatchQuotationFileResult `json:"results"`
		} `json:"data"`
	}
	if err := json.Unmarshal(respBytes, &parsed); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	if parsed.Data.Total != 3 || parsed.Data.Succeeded != 2 || parsed.Data.Failed != 1 {
		t.Fatalf("unexpected batch counts: %+v", parsed.Data)
	}
	if !parsed.Data.Results[0].AutoReconciled || !parsed.Data.Results[1].AutoReconciled {
		t.Fatalf("expected owner batch uploads to be auto-reconciled")
	}
	if parsed.Data.Results[2].Error == "" {
		t.Fatalf("expected error on bad.exe in batch results")
	}
}
