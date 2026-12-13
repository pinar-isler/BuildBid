package handlers

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/middleware"
	"buildbid/backend/internal/models"

	"github.com/glebarez/sqlite"
	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
)

func setupQuotationMgmtTestApp(db *gorm.DB, userID uint, role string) *fiber.App {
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
		c.Locals(middleware.ContextUserIDKey, userID)
		c.Locals(middleware.ContextRoleKey, role)
		return c.Next()
	})
	app.Post("/quotations/:id/reconciliations/bulk", func(c *fiber.Ctx) error {
		return bulkVerifyReconciliationsWithDB(db, c)
	})
	app.Delete("/quotations/:id", func(c *fiber.Ctx) error {
		return deleteQuotationWithDB(db, c)
	})
	return app
}

func TestBulkVerifyAndDeleteQuotation(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(
		&models.ProcurementProject{},
		&models.MasterBOQItem{},
		&models.VendorQuotation{},
		&models.QuotationItem{},
		&models.ReconciliationRecord{},
		&models.Notification{},
	); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	ownerID := uint(1)
	contractorID := uint(2)

	project := models.ProcurementProject{
		OwnerID:    &ownerID,
		ProjectID:  "TND-MGMT-01",
		Title:      "Mgmt Test",
		ClientName: "Client",
		Currency:   "TRY",
		Status:     "Open",
	}
	db.Create(&project)

	boq := models.MasterBOQItem{
		ProcurementProjectID: project.ID,
		ItemCode:             "B-1",
		Description:          "Concrete",
		UnitOfMeasure:        "m3",
		EstimatedQuantity:    10,
		EstimatedUnitPrice:   100,
	}
	db.Create(&boq)

	quote := models.VendorQuotation{
		ProcurementProjectID: project.ID,
		SubmittedByUserID:    &contractorID,
		QuotationID:          "QUO-MGMT-1",
		VendorName:           "Vendor X",
		DocumentHashSHA256:   "hash-mgmt-1",
		SubmissionDate:       time.Now().UTC(),
		ExtractionStatus:     "Completed",
	}
	db.Create(&quote)

	qi1 := models.QuotationItem{VendorQuotationID: quote.ID, QuoteItemID: "QI-1", RawDescription: "Concrete", Quantity: 10, UnitOfMeasure: "m3", QuotedUnitPrice: 10000}
	qi2 := models.QuotationItem{VendorQuotationID: quote.ID, QuoteItemID: "QI-2", RawDescription: "Steel", Quantity: 5, UnitOfMeasure: "ton", QuotedUnitPrice: 20000}
	db.Create(&qi1)
	db.Create(&qi2)

	db.Create(&models.ReconciliationRecord{QuotationItemID: qi1.ID, MasterBOQItemID: boq.ID, ReconciliationID: "REC-1", ConfidenceScore: 65, MatchStatus: "PendingReview"})
	db.Create(&models.ReconciliationRecord{QuotationItemID: qi2.ID, MasterBOQItemID: boq.ID, ReconciliationID: "REC-2", ConfidenceScore: 62, MatchStatus: "PendingReview"})

	// Contractor cannot bulk-approve or delete.
	contractorApp := setupQuotationMgmtTestApp(db, contractorID, models.RoleContractor)
	req := httptest.NewRequest("POST", "/quotations/1/reconciliations/bulk", bytes.NewBufferString(`{"action":"approve_all"}`))
	req.Header.Set("Content-Type", "application/json")
	resp, _ := contractorApp.Test(req)
	if resp.StatusCode != fiber.StatusForbidden {
		t.Fatalf("contractor bulk status = %d, want 403", resp.StatusCode)
	}
	delReq := httptest.NewRequest("DELETE", "/quotations/1", nil)
	delResp, _ := contractorApp.Test(delReq)
	if delResp.StatusCode != fiber.StatusForbidden {
		t.Fatalf("contractor delete status = %d, want 403", delResp.StatusCode)
	}

	// Owner can approve_all.
	ownerApp := setupQuotationMgmtTestApp(db, ownerID, models.RoleLandowner)
	req2 := httptest.NewRequest("POST", "/quotations/1/reconciliations/bulk", bytes.NewBufferString(`{"action":"approve_all"}`))
	req2.Header.Set("Content-Type", "application/json")
	resp2, _ := ownerApp.Test(req2)
	if resp2.StatusCode != fiber.StatusOK {
		t.Fatalf("owner approve_all status = %d, want 200", resp2.StatusCode)
	}
	var approvedCount int64
	db.Model(&models.ReconciliationRecord{}).Where("match_status = ? AND is_human_verified = ?", "HumanApproved", true).Count(&approvedCount)
	if approvedCount != 2 {
		t.Fatalf("approvedCount = %d, want 2", approvedCount)
	}

	// Owner can discard_all.
	req3 := httptest.NewRequest("POST", "/quotations/1/reconciliations/bulk", bytes.NewBufferString(`{"action":"discard_all"}`))
	req3.Header.Set("Content-Type", "application/json")
	resp3, _ := ownerApp.Test(req3)
	if resp3.StatusCode != fiber.StatusOK {
		t.Fatalf("owner discard_all status = %d, want 200", resp3.StatusCode)
	}
	var discardedCount int64
	db.Model(&models.ReconciliationRecord{}).Where("match_status = ? AND is_human_verified = ?", "DiscardedOrUncataloged", true).Count(&discardedCount)
	if discardedCount != 2 {
		t.Fatalf("discardedCount = %d, want 2", discardedCount)
	}

	// Owner can delete quotation and child records.
	delResp2, _ := ownerApp.Test(httptest.NewRequest("DELETE", "/quotations/1", nil))
	if delResp2.StatusCode != fiber.StatusOK {
		t.Fatalf("owner delete status = %d, want 200", delResp2.StatusCode)
	}
	var qCount, itemCount, recCount int64
	db.Unscoped().Model(&models.VendorQuotation{}).Count(&qCount)
	db.Unscoped().Model(&models.QuotationItem{}).Count(&itemCount)
	db.Unscoped().Model(&models.ReconciliationRecord{}).Count(&recCount)
	if qCount != 0 || itemCount != 0 || recCount != 0 {
		t.Fatalf("expected all deleted, got q=%d items=%d recs=%d", qCount, itemCount, recCount)
	}
	_ = json.Marshal
}
