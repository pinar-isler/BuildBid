package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"buildbid/backend/internal/config"
	"buildbid/backend/internal/models"
	"buildbid/backend/internal/services"

	"github.com/joho/godotenv"
	"golang.org/x/crypto/bcrypt"
)

func main() {
	run := flag.Bool("run", false, "Confirm seeding realistic performance dataset")
	flag.Parse()
	if !*run {
		log.Fatal("Refusing to seed without -run flag. Usage: go run ./scripts/seed_perf.go -run")
	}

	for _, p := range []string{".env", filepath.Join("backend", ".env")} {
		if _, err := os.Stat(p); err == nil {
			_ = godotenv.Load(p)
			break
		}
	}

	config.ConnectDatabase()
	db := config.DB

	var existing int64
	db.Model(&models.ProcurementProject{}).Where("project_id LIKE 'PERF-%'").Count(&existing)
	if existing >= 30 {
		log.Printf("Performance dataset already seeded (%d PERF-* projects). Skipping.", existing)
		return
	}

	pwHash, err := bcrypt.GenerateFromPassword([]byte("PerfTest123!"), bcrypt.DefaultCost)
	if err != nil {
		log.Fatalf("bcrypt: %v", err)
	}

	owner := models.User{
		FullName:    "Perf Landowner",
		Email:       "perf.owner@buildbid.local",
		Role:        models.RoleLandowner,
		CompanyName: "Perf Holdings",
		IsActive:    true,
	}
	owner.PasswordHash = string(pwHash)
	db.Where("email = ?", owner.Email).FirstOrCreate(&owner)

	contractors := make([]models.User, 0, 5)
	for i := 1; i <= 5; i++ {
		c := models.User{
			FullName:    fmt.Sprintf("Perf Contractor %d", i),
			Email:       fmt.Sprintf("perf.contractor%d@buildbid.local", i),
			Role:        models.RoleContractor,
			CompanyName: fmt.Sprintf("Perf Builders %d", i),
			IsActive:    true,
		}
		c.PasswordHash = string(pwHash)
		db.Where("email = ?", c.Email).FirstOrCreate(&c)
		contractors = append(contractors, c)
	}

	now := time.Now().UTC()
	deadline := now.Add(20 * 24 * time.Hour)

	// 1. 30 Tenders
	projects := make([]models.ProcurementProject, 0, 30)
	for i := 1; i <= 30; i++ {
		status := models.ProjectStatusOpen
		if i > 24 {
			status = models.ProjectStatusClosed
		}
		projects = append(projects, models.ProcurementProject{
			OwnerID:            &owner.ID,
			ProjectID:          fmt.Sprintf("PERF-2026-%03d", i),
			Title:              fmt.Sprintf("Perf Tender Project %03d", i),
			ClientName:         "Perf Real Estate",
			Location:           "Istanbul",
			Currency:           "TRY",
			Status:             status,
			SubmissionDeadline: &deadline,
			PublishedAt:        &now,
		})
	}
	if err := db.CreateInBatches(&projects, 30).Error; err != nil {
		log.Fatalf("seed projects: %v", err)
	}

	// Participants & 15 Master BOQ items per project (450 BOQ items)
	var participants []models.ProjectParticipant
	var boqItems []models.MasterBOQItem
	for _, p := range projects {
		for _, c := range contractors {
			participants = append(participants, models.ProjectParticipant{
				ProjectID: p.ID,
				UserID:    c.ID,
			})
		}
		for b := 1; b <= 15; b++ {
			boqItems = append(boqItems, models.MasterBOQItem{
				ProcurementProjectID: p.ID,
				ItemCode:             fmt.Sprintf("BOQ-%02d", b),
				Description:          fmt.Sprintf("Concrete & Steel Work Package %02d", b),
				UnitOfMeasure:        "m3",
				EstimatedQuantity:    100,
				EstimatedUnitPrice:   250.0,
			})
		}
	}
	if err := db.CreateInBatches(&participants, 200).Error; err != nil {
		log.Fatalf("seed participants: %v", err)
	}
	if err := db.CreateInBatches(&boqItems, 250).Error; err != nil {
		log.Fatalf("seed boq: %v", err)
	}

	// Map projectID -> BOQ items
	boqByProj := make(map[uint][]models.MasterBOQItem)
	for _, b := range boqItems {
		boqByProj[b.ProcurementProjectID] = append(boqByProj[b.ProcurementProjectID], b)
	}

	// 2. 300 Quotations (10 per project)
	quotations := make([]models.VendorQuotation, 0, 300)
	for idx, p := range projects {
		for q := 1; q <= 10; q++ {
			c := contractors[(q-1)%len(contractors)]
			cid := c.ID
			quotations = append(quotations, models.VendorQuotation{
				ProcurementProjectID: p.ID,
				ContractorID:         &cid,
				SubmittedByUserID:    &cid,
				SubmittedByRole:      models.RoleContractor,
				SubmittedByUsername:  c.FullName,
				QuotationID:          fmt.Sprintf("PERF-Q-%03d-%02d", idx+1, q),
				VendorName:           c.CompanyName,
				DocumentHashSHA256:   fmt.Sprintf("perfhash%04d%02d", idx+1, q),
				SubmissionDate:       now,
				TotalQuotedAmount:    4500000,
				ExtractionStatus:     "Completed",
			})
		}
	}
	if err := db.CreateInBatches(&quotations, 150).Error; err != nil {
		log.Fatalf("seed quotations: %v", err)
	}

	// 3. ~5,000 Quotation Items (~17 per quotation -> 5,100)
	qItems := make([]models.QuotationItem, 0, 5100)
	for _, q := range quotations {
		for it := 1; it <= 17; it++ {
			qItems = append(qItems, models.QuotationItem{
				VendorQuotationID: q.ID,
				QuoteItemID:       fmt.Sprintf("PERF-QI-%d-%d", q.ID, it),
				RawDescription:    fmt.Sprintf("Concrete & Steel Work Package %02d", ((it-1)%15)+1),
				Quantity:          100,
				UnitOfMeasure:     "m3",
				QuotedUnitPrice:   26000,
			})
		}
	}
	if err := db.CreateInBatches(&qItems, 500).Error; err != nil {
		log.Fatalf("seed quotation items: %v", err)
	}

	// 4. 2,000 Reconciliation Records
	qProjByID := make(map[uint]uint, len(quotations))
	for _, q := range quotations {
		qProjByID[q.ID] = q.ProcurementProjectID
	}

	recs := make([]models.ReconciliationRecord, 0, 2000)
	for i := 0; i < 2000 && i < len(qItems); i++ {
		qi := qItems[i]
		pid := qProjByID[qi.VendorQuotationID]
		boqs := boqByProj[pid]
		if len(boqs) == 0 {
			continue
		}
		boq := boqs[i%len(boqs)]
		status := "AutoMatched"
		conf := 0.92
		if i%4 == 0 {
			status = "PendingReview"
			conf = 0.62
		}
		recs = append(recs, models.ReconciliationRecord{
			QuotationItemID:  qi.ID,
			MasterBOQItemID:  boq.ID,
			ReconciliationID: fmt.Sprintf("PERF-REC-%d", qi.ID),
			ConfidenceScore:  conf,
			MatchStatus:      status,
			IsHumanVerified:  false,
		})
	}
	if err := db.CreateInBatches(&recs, 500).Error; err != nil {
		log.Fatalf("seed reconciliations: %v", err)
	}

	// 5. 500 Chat Messages across projects
	msgs := make([]models.ChatMessage, 0, 500)
	for i := 0; i < 500; i++ {
		p := projects[i%len(projects)]
		c := contractors[i%len(contractors)]
		senderID := owner.ID
		senderName := owner.FullName
		senderRole := models.RoleLandowner
		if i%2 == 1 {
			senderID = c.ID
			senderName = c.FullName
			senderRole = models.RoleContractor
		}
		msgs = append(msgs, models.ChatMessage{
			ProcurementProjectID: p.ID,
			ContractorID:         c.ID,
			SenderID:             senderID,
			SenderName:           senderName,
			SenderRole:           senderRole,
			Body:                 fmt.Sprintf("Perf chat message %d regarding tender %s", i+1, p.ProjectID),
		})
	}
	if err := db.CreateInBatches(&msgs, 250).Error; err != nil {
		log.Fatalf("seed chat messages: %v", err)
	}

	// Seed a few unread notifications for owner
	notifs := make([]models.Notification, 0, 30)
	for i := 0; i < 30; i++ {
		pid := projects[i].ID
		notifs = append(notifs, models.Notification{
			UserID:    owner.ID,
			ProjectID: &pid,
			Type:      models.NotificationQuotationSubmitted,
			Title:     "Perf quotation submitted",
			Body:      "A contractor submitted a perf quotation.",
			Link:      fmt.Sprintf("/workspace/%d", pid),
		})
	}
	if err := db.CreateInBatches(&notifs, 30).Error; err != nil {
		log.Fatalf("seed notifications: %v", err)
	}

	_ = services.GetJWTSecret
	log.Printf("Seeded perf dataset: %d projects, %d quotations, %d quotation_items, %d reconciliations, %d chat_messages",
		len(projects), len(quotations), len(qItems), len(recs), len(msgs))
}
