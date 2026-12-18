package handlers

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"buildbid/backend/internal/config"
	apperrors "buildbid/backend/internal/errors"
	"buildbid/backend/internal/messages"
	"buildbid/backend/internal/middleware"
	"buildbid/backend/internal/models"
	"buildbid/backend/internal/services"

	"github.com/gofiber/fiber/v2"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	defaultMaxQuotationsPerContractor = 10
	defaultUploadMaxBytes             = 10 * 1024 * 1024
	defaultMaxBatchFiles              = 20
)

type BatchQuotationFileResult struct {
	Filename       string                  `json:"filename"`
	Cached         bool                    `json:"cached"`
	AutoReconciled bool                    `json:"auto_reconciled"`
	Quotation      *models.VendorQuotation `json:"quotation,omitempty"`
	Error          string                  `json:"error,omitempty"`
	Code           string                  `json:"code,omitempty"`
}

type QuotationItemInput struct {
	RawDescription  string  `json:"raw_description"`
	UnitOfMeasure   string  `json:"unit_of_measure"`
	RawUnit         string  `json:"raw_unit"`
	Quantity        float64 `json:"quantity"`
	QuotedUnitPrice float64 `json:"quoted_unit_price"`
	IsTaxIncluded   bool    `json:"is_tax_included"`
}

type CreateQuotationRequest struct {
	VendorName     string               `json:"vendor_name"`
	SubmissionDate string               `json:"submission_date"`
	Items          []QuotationItemInput `json:"items"`
}

type parsedQuotationLine struct {
	Description   string
	Unit          string
	Quantity      float64
	UnitPrice     float64
	IsTaxIncluded bool
}

func toMinorUnits(major float64) int64 {
	return int64(math.Round(major * 100.0))
}

func lineTotalMinor(qty float64, unitPriceMinor int64) int64 {
	return int64(math.Round(qty * float64(unitPriceMinor)))
}

func parseSubmissionTime(raw string) time.Time {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Now().UTC()
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC()
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t.UTC()
	}
	return time.Now().UTC()
}

func normalizeExtractionStatus(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "needsreview", "needs_review", "pending_review", "pendingreview":
		return "NeedsReview"
	default:
		return "Completed"
	}
}

func parseFlexibleFloat(raw string) (float64, error) {
	s := regexp.MustCompile(`[^\d.,-]`).ReplaceAllString(strings.TrimSpace(raw), "")
	if s == "" {
		return 0, errors.New("empty numeric value")
	}
	if strings.Contains(s, ",") && strings.Contains(s, ".") {
		if strings.LastIndex(s, ",") > strings.LastIndex(s, ".") {
			s = strings.ReplaceAll(strings.ReplaceAll(s, ".", ""), ",", ".")
		} else {
			s = strings.ReplaceAll(s, ",", "")
		}
	} else if strings.Contains(s, ",") {
		s = strings.ReplaceAll(s, ",", ".")
	}
	return strconv.ParseFloat(s, 64)
}

func neutralizeFormulaCell(val string) string {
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

func parseQuotationCSV(data []byte) ([]parsedQuotationLine, error) {
	text := string(bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF}))
	comma := ','
	if first := strings.SplitN(text, "\n", 2)[0]; strings.Count(first, ";") > strings.Count(first, ",") {
		comma = ';'
	}

	reader := csv.NewReader(strings.NewReader(text))
	reader.Comma = comma
	reader.FieldsPerRecord = -1
	reader.TrimLeadingSpace = true

	rows, err := reader.ReadAll()
	if err != nil {
		return nil, err
	}
	if len(rows) < 2 {
		return nil, errors.New("CSV quotation must include a header row and at least one item row")
	}

	colIdx := map[string]int{"desc": -1, "unit": -1, "qty": -1, "price": -1, "tax": -1}
	for i, h := range rows[0] {
		switch strings.ToLower(strings.TrimSpace(h)) {
		case "description", "raw_description", "item", "aciklama", "açıklama", "malzeme", "kalem":
			colIdx["desc"] = i
		case "unit", "raw_unit", "unit_of_measure", "birim":
			colIdx["unit"] = i
		case "quantity", "qty", "miktar":
			colIdx["qty"] = i
		case "unit_price", "quoted_unit_price", "price", "birim_fiyat", "birim fiyat", "fiyat":
			colIdx["price"] = i
		case "is_tax_included", "tax_included", "kdv", "kdv_dahil":
			colIdx["tax"] = i
		}
	}

	if colIdx["desc"] == -1 || colIdx["unit"] == -1 || colIdx["qty"] == -1 || colIdx["price"] == -1 {
		return nil, errors.New("CSV header must contain description, unit, quantity, and unit_price columns")
	}

	var items []parsedQuotationLine
	var badRows []string
	for rowIdx, row := range rows[1:] {
		rowNum := rowIdx + 2
		desc := ""
		if colIdx["desc"] < len(row) {
			desc = neutralizeFormulaCell(strings.TrimSpace(row[colIdx["desc"]]))
		}
		unit := ""
		if colIdx["unit"] < len(row) {
			unit = neutralizeFormulaCell(strings.TrimSpace(row[colIdx["unit"]]))
		}
		qtyStr := ""
		if colIdx["qty"] < len(row) {
			qtyStr = strings.TrimSpace(row[colIdx["qty"]])
		}
		priceStr := ""
		if colIdx["price"] < len(row) {
			priceStr = strings.TrimSpace(row[colIdx["price"]])
		}

		qty, qErr := parseFlexibleFloat(qtyStr)
		price, pErr := parseFlexibleFloat(priceStr)
		if desc == "" || unit == "" || qErr != nil || math.IsNaN(qty) || math.IsInf(qty, 0) || qty <= 0 ||
			pErr != nil || math.IsNaN(price) || math.IsInf(price, 0) || price < 0 {
			if len(badRows) < 5 {
				badRows = append(badRows, fmt.Sprintf("row %d", rowNum))
			}
			continue
		}

		taxIncluded := false
		if colIdx["tax"] >= 0 && colIdx["tax"] < len(row) {
			val := strings.ToLower(strings.TrimSpace(row[colIdx["tax"]]))
			taxIncluded = val == "true" || val == "1" || val == "yes" || val == "evet" || val == "dahil"
		}

		items = append(items, parsedQuotationLine{
			Description:   desc,
			Unit:          unit,
			Quantity:      qty,
			UnitPrice:     price,
			IsTaxIncluded: taxIncluded,
		})
	}

	if len(badRows) > 0 {
		return nil, fmt.Errorf("invalid CSV rows (%s); no items were imported", strings.Join(badRows, ", "))
	}
	if len(items) == 0 {
		return nil, errors.New("no valid line items found in CSV quotation")
	}
	return items, nil
}

func checkContractorQuotationCap(projectID uint, userID uint) *apperrors.AppError {
	capLimit := defaultMaxQuotationsPerContractor
	if raw := strings.TrimSpace(os.Getenv("MAX_QUOTATIONS_PER_CONTRACTOR")); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			capLimit = parsed
		}
	}

	var count int64
	if err := config.DB.Model(&models.VendorQuotation{}).
		Where("procurement_project_id = ? AND submitted_by_user_id = ?", projectID, userID).
		Count(&count).Error; err != nil {
		return apperrors.Internal("Failed to check quotation submission limit", err)
	}
	if int(count) >= capLimit {
		return apperrors.New(
			fiber.StatusConflict,
			"QUOTATION_LIMIT_REACHED",
			"Maximum number of quotations for this tender has been reached",
		)
	}
	return nil
}

func savePrivateUpload(ext string, data []byte) (string, error) {
	uploadDir := strings.TrimSpace(os.Getenv("UPLOAD_DIR"))
	if uploadDir == "" {
		uploadDir = filepath.Join(os.TempDir(), "buildbid-uploads")
	}
	if err := os.MkdirAll(uploadDir, 0o700); err != nil {
		return "", err
	}

	randBytes := make([]byte, 16)
	if _, err := rand.Read(randBytes); err != nil {
		return "", err
	}
	storedPath := filepath.Join(uploadDir, hex.EncodeToString(randBytes)+ext)
	if err := os.WriteFile(storedPath, data, 0o600); err != nil {
		return "", err
	}
	return storedPath, nil
}

func ensureOwnerNotificationForQuotation(
	project *models.ProcurementProject,
	quotation *models.VendorQuotation,
) error {
	if project == nil || quotation == nil || project.OwnerID == nil || *project.OwnerID == 0 {
		return nil
	}

	var existingCount int64
	if err := config.DB.Model(&models.Notification{}).
		Where("user_id = ? AND quotation_id = ?", *project.OwnerID, quotation.ID).
		Count(&existingCount).Error; err != nil {
		return err
	}
	if existingCount > 0 {
		return nil
	}

	if err := config.DB.Transaction(func(tx *gorm.DB) error {
		return CreateQuotationNotificationsInTx(tx, project, quotation)
	}); err != nil {
		return err
	}
	PublishQuotationNotifications(project, quotation)
	return nil
}

func resolveSubmitterUsername(db *gorm.DB, userID uint) string {
	if db == nil || userID == 0 {
		return ""
	}
	var user models.User
	if err := db.Select("id, full_name, email").First(&user, userID).Error; err != nil {
		return ""
	}
	if name := strings.TrimSpace(user.FullName); name != "" {
		return name
	}
	return strings.TrimSpace(user.Email)
}

// resolveContractorVendorName picks the vendor name for a contractor bid:
// - 0 registered companies -> falls back to account FullName (username)
// - 1 registered company -> always uses that company directly
// - >1 registered companies -> uses requested if it matches a registered company, else default/first
func resolveContractorVendorName(db *gorm.DB, userID uint, requested string) string {
	var actor models.User
	if err := db.Preload("Companies", func(tx *gorm.DB) *gorm.DB {
		return tx.Order("is_default DESC, id ASC")
	}).First(&actor, userID).Error; err != nil {
		return strings.TrimSpace(requested)
	}

	var registered []string
	seen := make(map[string]struct{})
	for _, c := range actor.Companies {
		name := strings.TrimSpace(c.Name)
		if name == "" {
			continue
		}
		key := strings.ToLower(name)
		if _, ok := seen[key]; !ok {
			seen[key] = struct{}{}
			registered = append(registered, name)
		}
	}
	if len(registered) == 0 {
		if legacy := strings.TrimSpace(actor.CompanyName); legacy != "" {
			registered = append(registered, legacy)
		}
	}

	switch len(registered) {
	case 0:
		if full := strings.TrimSpace(actor.FullName); full != "" {
			return full
		}
		if strings.TrimSpace(actor.Email) != "" {
			return strings.TrimSpace(actor.Email)
		}
		return strings.TrimSpace(requested)
	case 1:
		return registered[0]
	default:
		reqTrim := strings.TrimSpace(requested)
		for _, r := range registered {
			if strings.EqualFold(r, reqTrim) {
				return r
			}
		}
		return registered[0]
	}
}

func applyQuotationSort(query *gorm.DB, sortParam string) *gorm.DB {
	switch strings.ToLower(strings.TrimSpace(sortParam)) {
	case "oldest":
		return query.Order("created_at ASC, id ASC")
	case "name_asc":
		return query.Order("LOWER(vendor_name) ASC, id DESC")
	case "total_asc":
		return query.Order("total_quoted_amount ASC, id DESC")
	case "total_desc":
		return query.Order("total_quoted_amount DESC, id DESC")
	default:
		return query.Order("created_at DESC, id DESC")
	}
}

func populateQuotationSubmitterNames(db *gorm.DB, quotations []models.VendorQuotation) {
	if db == nil || len(quotations) == 0 {
		return
	}
	userIDSet := make(map[uint]struct{})
	for i := range quotations {
		if quotations[i].SubmittedByUserID != nil && *quotations[i].SubmittedByUserID > 0 {
			userIDSet[*quotations[i].SubmittedByUserID] = struct{}{}
		}
		if quotations[i].ContractorID != nil && *quotations[i].ContractorID > 0 {
			userIDSet[*quotations[i].ContractorID] = struct{}{}
		}
	}
	if len(userIDSet) == 0 {
		return
	}

	ids := make([]uint, 0, len(userIDSet))
	for id := range userIDSet {
		ids = append(ids, id)
	}

	var users []models.User
	if err := db.Select("id, full_name, email, company_logo_url").Where("id IN ?", ids).Find(&users).Error; err != nil {
		return
	}

	nameByID := make(map[uint]string, len(users))
	logoByID := make(map[uint]string, len(users))
	for _, u := range users {
		name := strings.TrimSpace(u.FullName)
		if name == "" {
			name = strings.TrimSpace(u.Email)
		}
		if name != "" {
			nameByID[u.ID] = name
		}
		if strings.TrimSpace(u.CompanyLogoURL) != "" {
			logoByID[u.ID] = u.CompanyLogoURL
		}
	}

	for i := range quotations {
		if quotations[i].SubmittedByUserID != nil {
			if logo, ok := logoByID[*quotations[i].SubmittedByUserID]; ok {
				quotations[i].VendorLogoURL = logo
			}
		}
		if quotations[i].VendorLogoURL == "" && quotations[i].ContractorID != nil {
			if logo, ok := logoByID[*quotations[i].ContractorID]; ok {
				quotations[i].VendorLogoURL = logo
			}
		}
		if strings.TrimSpace(quotations[i].SubmittedByUsername) != "" {
			continue
		}
		if quotations[i].SubmittedByUserID != nil {
			if name, ok := nameByID[*quotations[i].SubmittedByUserID]; ok {
				quotations[i].SubmittedByUsername = name
				continue
			}
		}
		if quotations[i].ContractorID != nil {
			if name, ok := nameByID[*quotations[i].ContractorID]; ok {
				quotations[i].SubmittedByUsername = name
			}
		}
	}
}

// autoReconcileOwnerQuotationInTx runs fuzzy BOQ matching automatically when the tender owner submits a quotation.
func autoReconcileOwnerQuotationInTx(
	tx *gorm.DB,
	project *models.ProcurementProject,
	quotation *models.VendorQuotation,
	userID uint,
	role string,
) (int, error) {
	if project == nil || quotation == nil || project.OwnerID == nil || *project.OwnerID != userID || role == models.RoleContractor {
		return 0, nil
	}
	if len(quotation.QuotationItems) == 0 {
		return 0, nil
	}

	var boqItems []models.MasterBOQItem
	if err := tx.Where("procurement_project_id = ?", project.ID).Find(&boqItems).Error; err != nil {
		return 0, err
	}
	if len(boqItems) == 0 {
		return 0, nil
	}

	records, err := services.ReconcileWithValidationMatcher(quotation.QuotationItems, boqItems)
	if err != nil {
		return 0, err
	}

	reconciledCount := 0
	recByItemID := make(map[uint]*models.ReconciliationRecord, len(records))
	toUpsert := make([]models.ReconciliationRecord, 0, len(records))
	for i := range records {
		if records[i].IsHumanVerified {
			continue
		}
		toUpsert = append(toUpsert, records[i])
	}
	if len(toUpsert) > 0 {
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "quotation_item_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"master_boq_item_id", "reconciliation_id", "confidence_score", "match_status", "is_human_verified", "deleted_at"}),
		}).CreateInBatches(&toUpsert, 100).Error; err != nil {
			return 0, err
		}
		for i := range toUpsert {
			recCopy := toUpsert[i]
			recByItemID[toUpsert[i].QuotationItemID] = &recCopy
			reconciledCount++
		}
	}

	for i := range quotation.QuotationItems {
		if rec, ok := recByItemID[quotation.QuotationItems[i].ID]; ok {
			quotation.QuotationItems[i].ReconciliationRecord = rec
		}
	}

	return reconciledCount, nil
}

// CreateQuotation creates a vendor quotation via JSON payload and notifies the tender owner in-transaction.
func CreateQuotation(c *fiber.Ctx) error {
	projectIDParam := c.Params("projectId")
	projectID, err := strconv.ParseUint(projectIDParam, 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	userID, role := currentActor(c)
	project, err := services.LoadProjectForUser(config.DB, userID, role, uint(projectID), services.AccessParticipantOrOwner)
	if err != nil {
		return err
	}

	if role == models.RoleContractor {
		if capErr := checkContractorQuotationCap(project.ID, userID); capErr != nil {
			return capErr
		}
	}

	var req CreateQuotationRequest
	if err := c.BodyParser(&req); err != nil {
		return apperrors.BadRequest(messages.ErrInvalidJSON)
	}

	vendorName := strings.TrimSpace(req.VendorName)
	if role == models.RoleContractor {
		vendorName = resolveContractorVendorName(config.DB, userID, vendorName)
	}

	if vendorName == "" || len(req.Items) == 0 {
		return apperrors.BadRequest("vendor_name and at least one item are required")
	}

	var totalAmount int64
	for _, it := range req.Items {
		uom := strings.TrimSpace(it.UnitOfMeasure)
		if uom == "" {
			uom = strings.TrimSpace(it.RawUnit)
		}
		if strings.TrimSpace(it.RawDescription) == "" || uom == "" || it.Quantity <= 0 || it.QuotedUnitPrice < 0 {
			return apperrors.BadRequest(messages.ErrValidationFailed)
		}
		totalAmount += lineTotalMinor(it.Quantity, toMinorUnits(it.QuotedUnitPrice))
	}

	rawSummary := fmt.Sprintf("%d|%s|%d|%d", project.ID, vendorName, len(req.Items), totalAmount)
	fileHash := services.ComputeSHA256([]byte(rawSummary))
	subDate := parseSubmissionTime(req.SubmissionDate)
	submitterID := userID
	var contractorID *uint
	if role == models.RoleContractor {
		cid := userID
		contractorID = &cid
	}
	submitterUsername := resolveSubmitterUsername(config.DB, userID)

	var createdQuotation models.VendorQuotation
	err = config.DB.Transaction(func(tx *gorm.DB) error {
		createdQuotation = models.VendorQuotation{
			ProcurementProjectID: project.ID,
			ContractorID:         contractorID,
			SubmittedByUserID:    &submitterID,
			SubmittedByRole:      role,
			SubmittedByUsername:  submitterUsername,
			QuotationID:          fmt.Sprintf("QUO-P%d-%s", project.ID, fileHash[:8]),
			VendorName:           vendorName,
			DocumentHashSHA256:   fileHash,
			SubmissionDate:       subDate,
			TotalQuotedAmount:    totalAmount,
			ExtractionStatus:     "Completed",
		}

		if err := tx.Create(&createdQuotation).Error; err != nil {
			return err
		}

		qItems := make([]models.QuotationItem, 0, len(req.Items))
		for idx, it := range req.Items {
			uom := strings.TrimSpace(it.UnitOfMeasure)
			if uom == "" {
				uom = strings.TrimSpace(it.RawUnit)
			}
			qItems = append(qItems, models.QuotationItem{
				VendorQuotationID: createdQuotation.ID,
				QuoteItemID:       fmt.Sprintf("QI-%d-%d", createdQuotation.ID, idx+1),
				RawDescription:    neutralizeFormulaCell(strings.TrimSpace(it.RawDescription)),
				Quantity:          it.Quantity,
				UnitOfMeasure:     neutralizeFormulaCell(uom),
				QuotedUnitPrice:   toMinorUnits(it.QuotedUnitPrice),
				IsTaxIncluded:     it.IsTaxIncluded,
			})
		}

		if err := tx.Create(&qItems).Error; err != nil {
			return err
		}

		createdQuotation.QuotationItems = qItems
		if _, recErr := autoReconcileOwnerQuotationInTx(tx, project, &createdQuotation, userID, role); recErr != nil {
			return recErr
		}
		return CreateQuotationNotificationsInTx(tx, project, &createdQuotation)
	})

	if err != nil {
		return apperrors.Internal("Failed to save vendor quotation", err)
	}

	PublishQuotationNotifications(project, &createdQuotation)
	qid := createdQuotation.ID
	RecordProjectActivity(config.DB, project.ID, models.ActivityBidAdded, &qid, createdQuotation.VendorName, userID, role,
		"Bid added from "+createdQuotation.VendorName+" ("+strconv.Itoa(len(createdQuotation.QuotationItems))+" items).")
	return c.Status(fiber.StatusCreated).JSON(createdQuotation)
}

// UploadQuotationFile validates, stores privately, extracts, saves, and notifies the landowner in one transaction.
func UploadQuotationFile(c *fiber.Ctx) error {
	projectIDParam := c.Params("projectId")
	projectID, err := strconv.ParseUint(projectIDParam, 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	userID, role := currentActor(c)
	project, err := services.LoadProjectForUser(config.DB, userID, role, uint(projectID), services.AccessParticipantOrOwner)
	if err != nil {
		return err
	}

	fileHeader, err := c.FormFile("file")
	if err != nil {
		return apperrors.BadRequest(messages.ErrFileRequired)
	}

	res, appErr := processSingleQuotationUpload(
		c.UserContext(),
		config.DB,
		project,
		userID,
		role,
		fileHeader,
		c.FormValue("vendor_name"),
		c.FormValue("submission_date"),
	)
	if appErr != nil {
		return appErr
	}

	if res.Cached {
		return c.Status(fiber.StatusOK).JSON(fiber.Map{
			"cached":    true,
			"quotation": res.Quotation,
		})
	}

	return c.Status(fiber.StatusCreated).JSON(fiber.Map{
		"cached":          false,
		"auto_reconciled": res.AutoReconciled,
		"quotation":       res.Quotation,
	})
}

// UploadQuotationBatch validates and processes multiple quotation files in a single request.
func UploadQuotationBatch(c *fiber.Ctx) error {
	return uploadQuotationBatchWithDB(config.DB, c)
}

func uploadQuotationBatchWithDB(db *gorm.DB, c *fiber.Ctx) error {
	projectIDParam := c.Params("projectId")
	projectID, err := strconv.ParseUint(projectIDParam, 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	userID, role := currentActor(c)
	project, err := services.LoadProjectForUser(db, userID, role, uint(projectID), services.AccessParticipantOrOwner)
	if err != nil {
		return err
	}

	form, err := c.MultipartForm()
	if err != nil || form == nil {
		return apperrors.BadRequest(messages.ErrFileRequired)
	}

	files := form.File["files"]
	if len(files) == 0 {
		files = form.File["file"]
	}
	if len(files) == 0 {
		return apperrors.BadRequest(messages.ErrFileRequired)
	}
	if len(files) > defaultMaxBatchFiles {
		return apperrors.BadRequest(fmt.Sprintf("Batch upload supports at most %d files per request.", defaultMaxBatchFiles))
	}

	requestedVendor := c.FormValue("vendor_name")
	submissionDate := c.FormValue("submission_date")

	reqCtx := c.UserContext()
	results := make([]BatchQuotationFileResult, len(files))
	const maxConcurrentUploads = 3
	sem := make(chan struct{}, maxConcurrentUploads)
	var wg sync.WaitGroup
	var mu sync.Mutex
	succeeded := 0
	failed := 0

	for idx, fileHeader := range files {
		wg.Add(1)
		go func(i int, fh *multipart.FileHeader) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()

			itemRes, appErr := processSingleQuotationUpload(
				reqCtx,
				db,
				project,
				userID,
				role,
				fh,
				requestedVendor,
				submissionDate,
			)
			mu.Lock()
			defer mu.Unlock()
			if appErr != nil {
				failed++
				results[i] = BatchQuotationFileResult{
					Filename: fh.Filename,
					Error:    appErr.Message,
					Code:     appErr.Code,
				}
				return
			}
			succeeded++
			results[i] = *itemRes
		}(idx, fileHeader)
	}
	wg.Wait()

	if succeeded == 0 {
		firstErr := "All files in the batch failed validation."
		firstCode := apperrors.CodeValidationFailed
		if len(results) > 0 && results[0].Error != "" {
			firstErr = results[0].Error
			if results[0].Code != "" {
				firstCode = results[0].Code
			}
		}
		return apperrors.New(fiber.StatusUnprocessableEntity, firstCode, firstErr)
	}

	return apperrors.WriteSuccess(c, fiber.StatusCreated, fiber.Map{
		"total":     len(files),
		"succeeded": succeeded,
		"failed":    failed,
		"results":   results,
	}, fmt.Sprintf("Processed %d of %d quotation files.", succeeded, len(files)))
}

func processSingleQuotationUpload(
	ctx context.Context,
	db *gorm.DB,
	project *models.ProcurementProject,
	userID uint,
	role string,
	fileHeader *multipart.FileHeader,
	requestedVendorName string,
	submissionDateRaw string,
) (*BatchQuotationFileResult, *apperrors.AppError) {
	if fileHeader == nil || fileHeader.Size <= 0 || fileHeader.Size > defaultUploadMaxBytes {
		return nil, apperrors.BadRequest("Uploaded file size is invalid or exceeds limit")
	}

	f, err := fileHeader.Open()
	if err != nil {
		return nil, apperrors.Internal("Failed to open uploaded file", err)
	}
	defer f.Close()

	rawBytes, err := io.ReadAll(io.LimitReader(f, defaultUploadMaxBytes+1))
	if err != nil {
		return nil, apperrors.Internal("Failed to read uploaded file", err)
	}

	validated, appErr := services.ValidateUpload(fileHeader.Filename, rawBytes, "quotation")
	if appErr != nil {
		return nil, appErr
	}

	fileHash := validated.SHA256
	if fileHash == "" {
		fileHash = services.ComputeSHA256(rawBytes)
	}

	// Return cached quotation if identical document was already uploaded to this project,
	// while backfilling a missing owner notification if none exists yet.
	var existingQuotation models.VendorQuotation
	if err := db.Preload("QuotationItems").
		Where("procurement_project_id = ? AND document_hash_sha256 = ?", project.ID, fileHash).
		First(&existingQuotation).Error; err == nil {
		if notifyErr := ensureOwnerNotificationForQuotation(project, &existingQuotation); notifyErr != nil {
			return nil, apperrors.Internal("Failed to deliver quotation notification", notifyErr)
		}
		return &BatchQuotationFileResult{
			Filename:  fileHeader.Filename,
			Cached:    true,
			Quotation: &existingQuotation,
		}, nil
	}

	if role == models.RoleContractor {
		if capErr := checkContractorQuotationCap(project.ID, userID); capErr != nil {
			return nil, capErr
		}
	}

	vendorName := strings.TrimSpace(requestedVendorName)
	submissionDate := strings.TrimSpace(submissionDateRaw)
	if role == models.RoleContractor {
		vendorName = resolveContractorVendorName(db, userID, vendorName)
	}

	ext := strings.ToLower(filepath.Ext(validated.SanitizedName))
	if ext == "" {
		ext = strings.ToLower(filepath.Ext(fileHeader.Filename))
	}
	if ext == ".jpg" {
		ext = ".jpeg"
	}

	storedPath, storeErr := savePrivateUpload(ext, rawBytes)
	if storeErr != nil {
		return nil, apperrors.Internal("Failed to store uploaded file", storeErr)
	}

	var totalAmount int64
	var qItems []models.QuotationItem
	extractionStatus := "Completed"
	subDate := parseSubmissionTime(submissionDate)

	switch ext {
	case ".csv":
		if vendorName == "" {
			_ = os.Remove(storedPath)
			return nil, apperrors.BadRequest("vendor_name form field is required for CSV uploads")
		}
		parsedItems, parseErr := parseQuotationCSV(rawBytes)
		if parseErr != nil {
			_ = os.Remove(storedPath)
			return nil, apperrors.BadRequest(parseErr.Error())
		}
		qItems = make([]models.QuotationItem, 0, len(parsedItems))
		for _, p := range parsedItems {
			unitPriceMinor := toMinorUnits(p.UnitPrice)
			totalAmount += lineTotalMinor(p.Quantity, unitPriceMinor)
			qItems = append(qItems, models.QuotationItem{
				RawDescription:  p.Description,
				Quantity:        p.Quantity,
				UnitOfMeasure:   p.Unit,
				QuotedUnitPrice: unitPriceMinor,
				IsTaxIncluded:   p.IsTaxIncluded,
			})
		}

	case ".pdf", ".png", ".jpeg":
		if !services.HasAIProviderConfigured() {
			_ = os.Remove(storedPath)
			return nil, apperrors.BadRequest("AI provider API key is required to extract PDF/PNG/JPEG quotations")
		}
		extracted, aiErr := services.ExtractQuotationDocument(ctx, rawBytes, ext)
		if aiErr != nil {
			_ = os.Remove(storedPath)
			return nil, apperrors.BadRequest(aiErr.Error())
		}
		if vendorName == "" {
			vendorName = strings.TrimSpace(extracted.VendorName)
		}
		if submissionDate == "" && !extracted.QuotationDate.IsZero() {
			subDate = extracted.QuotationDate
		}
		extractionStatus = normalizeExtractionStatus(extracted.Status)
		totalAmount = extracted.TotalMinor
		qItems = make([]models.QuotationItem, 0, len(extracted.Items))
		for _, it := range extracted.Items {
			qItems = append(qItems, models.QuotationItem{
				RawDescription:  neutralizeFormulaCell(it.RawDescription),
				Quantity:        it.Quantity,
				UnitOfMeasure:   neutralizeFormulaCell(it.UnitOfMeasure),
				QuotedUnitPrice: it.QuotedUnitPriceMinor,
				IsTaxIncluded:   it.IsTaxIncluded,
			})
		}

	default:
		_ = os.Remove(storedPath)
		return nil, apperrors.BadRequest("Unsupported file format. Please upload a .pdf, .png, .jpg, or .csv vendor quotation")
	}

	if vendorName == "" {
		_ = os.Remove(storedPath)
		return nil, apperrors.BadRequest("vendor_name is required")
	}

	submitterID := userID
	var contractorID *uint
	if role == models.RoleContractor {
		cid := userID
		contractorID = &cid
	}
	submitterUsername := resolveSubmitterUsername(db, userID)
	autoReconciledCount := 0
	var createdQuotation models.VendorQuotation
	txErr := db.Transaction(func(tx *gorm.DB) error {
		createdQuotation = models.VendorQuotation{
			ProcurementProjectID: project.ID,
			ContractorID:         contractorID,
			SubmittedByUserID:    &submitterID,
			SubmittedByRole:      role,
			SubmittedByUsername:  submitterUsername,
			QuotationID:          fmt.Sprintf("QUO-P%d-%s", project.ID, fileHash[:8]),
			VendorName:           vendorName,
			DocumentHashSHA256:   fileHash,
			SubmissionDate:       subDate,
			TotalQuotedAmount:    totalAmount,
			ExtractionStatus:     extractionStatus,
		}

		if err := tx.Create(&createdQuotation).Error; err != nil {
			return err
		}

		for idx := range qItems {
			qItems[idx].VendorQuotationID = createdQuotation.ID
			qItems[idx].QuoteItemID = fmt.Sprintf("QI-%d-%d", createdQuotation.ID, idx+1)
		}

		if len(qItems) > 0 {
			if err := tx.Create(&qItems).Error; err != nil {
				return err
			}
		}

		createdQuotation.QuotationItems = qItems
		var recErr error
		autoReconciledCount, recErr = autoReconcileOwnerQuotationInTx(tx, project, &createdQuotation, userID, role)
		if recErr != nil {
			return recErr
		}
		return CreateQuotationNotificationsInTx(tx, project, &createdQuotation)
	})

	if txErr != nil {
		_ = os.Remove(storedPath)
		return nil, apperrors.Internal("Failed to save uploaded vendor quotation", txErr)
	}

	PublishQuotationNotifications(project, &createdQuotation)
	qid := createdQuotation.ID
	RecordProjectActivity(db, project.ID, models.ActivityBidAdded, &qid, createdQuotation.VendorName, userID, role,
		"Bid uploaded from "+createdQuotation.VendorName+" ("+fileHeader.Filename+", "+strconv.Itoa(len(createdQuotation.QuotationItems))+" items).")
	return &BatchQuotationFileResult{
		Filename:       fileHeader.Filename,
		Cached:         false,
		AutoReconciled: autoReconciledCount > 0,
		Quotation:      &createdQuotation,
	}, nil
}

// GetQuotationsByProject lists vendor quotations for a given project scoped to the caller.
func GetQuotationsByProject(c *fiber.Ctx) error {
	projectIDParam := c.Params("projectId")
	projectID, err := strconv.ParseUint(projectIDParam, 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	userID, role := currentActor(c)
	project, err := services.LoadProjectForUser(config.DB, userID, role, uint(projectID), services.AccessParticipantOrOwner)
	if err != nil {
		return err
	}

	query := applyQuotationSort(
		config.DB.Preload("QuotationItems.ReconciliationRecord").
			Where("procurement_project_id = ?", project.ID),
		c.Query("sort"),
	)

	if role == models.RoleContractor {
		query = query.Where("submitted_by_user_id = ? OR contractor_id = ?", userID, userID)
	}

	var quotations []models.VendorQuotation
	if err := query.Find(&quotations).Error; err != nil {
		return apperrors.Internal("Failed to fetch quotations", err)
	}
	populateQuotationSubmitterNames(config.DB, quotations)

	return c.JSON(quotations)
}

// GetQuotationByID returns a single quotation with its items and reconciliation records.
func GetQuotationByID(c *fiber.Ctx) error {
	idParam := c.Params("id")
	id, err := strconv.ParseUint(idParam, 10, 64)
	if err != nil {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	var quotation models.VendorQuotation
	if err := config.DB.Preload("QuotationItems.ReconciliationRecord").
		First(&quotation, uint(id)).Error; err != nil {
		return apperrors.NotFound(messages.ErrQuotationNotFound)
	}

	userID, role := currentActor(c)
	if _, err := services.LoadProjectForUser(config.DB, userID, role, quotation.ProcurementProjectID, services.AccessParticipantOrOwner); err != nil {
		return err
	}

	if role == models.RoleContractor {
		actor, _ := c.Locals(middleware.ContextUserKey).(*models.User)
		matchesCompany := actor != nil && strings.TrimSpace(actor.CompanyName) != "" &&
			strings.EqualFold(strings.TrimSpace(quotation.VendorName), strings.TrimSpace(actor.CompanyName))
		matchesSubmitter := quotation.SubmittedByUserID != nil && *quotation.SubmittedByUserID == userID
		if !matchesCompany && !matchesSubmitter {
			return apperrors.New(fiber.StatusForbidden, apperrors.CodeAuthForbidden, messages.ErrForbidden)
		}
	}

	return c.JSON(quotation)
}

// DeleteQuotation permanently removes a vendor quotation and its child items/reconciliations.
func DeleteQuotation(c *fiber.Ctx) error {
	return deleteQuotationWithDB(config.DB, c)
}

func deleteQuotationWithDB(db *gorm.DB, c *fiber.Ctx) error {
	id, err := strconv.ParseUint(c.Params("id"), 10, 64)
	if err != nil || id == 0 {
		return apperrors.BadRequest(messages.ErrInvalidID)
	}

	var quotation models.VendorQuotation
	if err := db.Select("id, procurement_project_id, vendor_name").First(&quotation, uint(id)).Error; err != nil {
		return apperrors.NotFound(messages.ErrQuotationNotFound)
	}

	userID, role := currentActor(c)
	if _, err := services.LoadProjectForUser(db, userID, role, quotation.ProcurementProjectID, services.AccessOwnerOrAdmin); err != nil {
		return err
	}

	deletedVendor := quotation.VendorName
	deletedID := quotation.ID
	deletedProjectID := quotation.ProcurementProjectID

	err = db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec(`
			DELETE FROM reconciliation_records
			WHERE quotation_item_id IN (
				SELECT id FROM quotation_items WHERE vendor_quotation_id = ?
			)
		`, quotation.ID).Error; err != nil {
			return err
		}
		if err := tx.Unscoped().Where("vendor_quotation_id = ?", quotation.ID).Delete(&models.QuotationItem{}).Error; err != nil {
			return err
		}
		if err := tx.Where("quotation_id = ?", quotation.ID).Delete(&models.Notification{}).Error; err != nil {
			return err
		}
		return tx.Unscoped().Delete(&quotation).Error
	})
	if err != nil {
		return apperrors.Internal("Failed to delete vendor quotation.", err)
	}

	RecordProjectActivity(db, deletedProjectID, models.ActivityBidDeleted, &deletedID, deletedVendor, userID, role,
		"Bid deleted from "+deletedVendor+".")

	return apperrors.WriteSuccess(c, fiber.StatusOK, fiber.Map{"id": quotation.ID}, "Vendor quotation deleted successfully.")
}
