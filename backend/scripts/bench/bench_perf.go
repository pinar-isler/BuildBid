package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/cookiejar"
	"sort"
	"time"
)

func mustLogin(base, email, password string) *http.Client {
	jar, _ := cookiejar.New(nil)
	client := &http.Client{Jar: jar, Timeout: 30 * time.Second}
	body, _ := json.Marshal(map[string]string{"email": email, "password": password})
	resp, err := client.Post(base+"/api/v1/auth/login", "application/json", bytes.NewReader(body))
	if err != nil {
		panic(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(resp.Body)
		panic(fmt.Sprintf("login %s failed: %d %s", email, resp.StatusCode, string(b)))
	}
	return client
}

func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(math.Ceil(p/100.0*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

func main() {
	base := flag.String("base", "http://127.0.0.1:8080", "Backend base URL")
	n := flag.Int("n", 5, "Iterations per endpoint")
	flag.Parse()

	owner := mustLogin(*base, "perf.owner@buildbid.local", "PerfTest123!")
	contractor := mustLogin(*base, "perf.contractor1@buildbid.local", "PerfTest123!")

	// Discover PERF-2026-001 project ID and quotation ID
	resp, err := owner.Get(*base + "/api/v1/projects")
	if err != nil {
		panic(err)
	}
	var projEnv struct {
		Data []struct {
			ID        uint   `json:"id"`
			ProjectID string `json:"project_id"`
		} `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&projEnv)
	resp.Body.Close()

	var perfProjID uint
	for _, p := range projEnv.Data {
		if p.ProjectID == "PERF-2026-001" {
			perfProjID = p.ID
			break
		}
	}
	if perfProjID == 0 && len(projEnv.Data) > 0 {
		perfProjID = projEnv.Data[0].ID
	}

	resp, err = owner.Get(fmt.Sprintf("%s/api/v1/projects/%d/quotations", *base, perfProjID))
	if err != nil {
		panic(err)
	}
	var qList []struct {
		ID uint `json:"id"`
	}
	bodyBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	_ = json.Unmarshal(bodyBytes, &qList)
	var perfQuoteID uint
	if len(qList) > 0 {
		perfQuoteID = qList[0].ID
	}

	type target struct {
		name   string
		client *http.Client
		path   string
	}
	targets := []target{
		{"GET /auth/me", owner, "/api/v1/auth/me"},
		{"GET /projects", owner, "/api/v1/projects"},
		{"GET /projects/:id", owner, fmt.Sprintf("/api/v1/projects/%d", perfProjID)},
		{"GET /projects/:id?include=summary", owner, fmt.Sprintf("/api/v1/projects/%d?include=summary", perfProjID)},
		{"GET /projects/feed", contractor, "/api/v1/projects/feed"},
		{"GET /projects/unread-summary", owner, "/api/v1/projects/unread-summary"},
		{"GET /notifications", owner, "/api/v1/notifications"},
		{"GET /notifications/unread-count", owner, "/api/v1/notifications/unread-count"},
		{"GET /projects/:id/quotations", owner, fmt.Sprintf("/api/v1/projects/%d/quotations", perfProjID)},
		{"GET /projects/:id/comparison-matrix", owner, fmt.Sprintf("/api/v1/projects/%d/comparison-matrix", perfProjID)},
		{"GET /quotations/:id", owner, fmt.Sprintf("/api/v1/quotations/%d", perfQuoteID)},
		{"GET /quotations/:id/reconciliations", owner, fmt.Sprintf("/api/v1/quotations/%d/reconciliations", perfQuoteID)},
		{"GET /review-queue", owner, "/api/v1/review-queue"},
		{"GET /review-queue/summary", owner, "/api/v1/review-queue/summary"},
		{"GET /chat/threads", owner, "/api/v1/chat/threads"},
	}

	fmt.Printf("Benchmarking %d endpoints (%d iterations each) against %s (proj=%d, quote=%d)\n", len(targets), *n, *base, perfProjID, perfQuoteID)
	for _, t := range targets {
		durs := make([]float64, 0, *n)
		lastStatus := 0
		var lastBytes int
		for i := 0; i < *n; i++ {
			start := time.Now()
			r, err := t.client.Get(*base + t.path)
			elapsed := float64(time.Since(start)) / float64(time.Millisecond)
			if err != nil {
				fmt.Printf("%s ERROR: %v\n", t.name, err)
				continue
			}
			b, _ := io.ReadAll(r.Body)
			r.Body.Close()
			lastStatus = r.StatusCode
			lastBytes = len(b)
			durs = append(durs, elapsed)
		}
		sort.Float64s(durs)
		fmt.Printf("%-36s status=%d bytes=%-7d p50=%7.1fms p95=%7.1fms\n",
			t.name, lastStatus, lastBytes, percentile(durs, 50), percentile(durs, 95))
	}
}
