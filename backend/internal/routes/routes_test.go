package routes

import (
	"net/http/httptest"
	"testing"

	"github.com/gofiber/fiber/v2"
)

func TestCORS_AllowsExactOriginWithCredentialsForSSE(t *testing.T) {
	t.Setenv("CORS_ORIGIN", "https://app.buildbid.local/")

	app := fiber.New()
	SetupRoutes(app)

	req := httptest.NewRequest("OPTIONS", "/api/v1/notifications/stream", nil)
	req.Header.Set("Origin", "https://app.buildbid.local")
	req.Header.Set("Access-Control-Request-Method", "GET")

	resp, err := app.Test(req, -1)
	if err != nil {
		t.Fatalf("app.Test: %v", err)
	}
	defer resp.Body.Close()

	if got := resp.Header.Get("Access-Control-Allow-Origin"); got != "https://app.buildbid.local" {
		t.Fatalf("Access-Control-Allow-Origin = %q, want %q", got, "https://app.buildbid.local")
	}
	if got := resp.Header.Get("Access-Control-Allow-Credentials"); got != "true" {
		t.Fatalf("Access-Control-Allow-Credentials = %q, want true", got)
	}

	// Disallowed origin must not receive an Allow-Origin header.
	badReq := httptest.NewRequest("OPTIONS", "/api/v1/notifications/stream", nil)
	badReq.Header.Set("Origin", "https://evil.example.com")
	badReq.Header.Set("Access-Control-Request-Method", "GET")

	badResp, err := app.Test(badReq, -1)
	if err != nil {
		t.Fatalf("app.Test bad origin: %v", err)
	}
	defer badResp.Body.Close()

	if got := badResp.Header.Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("expected empty Access-Control-Allow-Origin for disallowed origin, got %q", got)
	}

	// Production Vercel origins must stay allowed even if CORS_ORIGIN is set to another origin.
	for _, allowed := range []string{
		"https://build-bid-rho.vercel.app",
		"https://build-bid-buidlbid.vercel.app",
	} {
		vReq := httptest.NewRequest("OPTIONS", "/api/v1/projects/1/quotations/upload-batch", nil)
		vReq.Header.Set("Origin", allowed)
		vReq.Header.Set("Access-Control-Request-Method", "POST")
		vReq.Header.Set("Access-Control-Request-Headers", "authorization")
		vResp, vErr := app.Test(vReq, -1)
		if vErr != nil {
			t.Fatalf("app.Test %s: %v", allowed, vErr)
		}
		got := vResp.Header.Get("Access-Control-Allow-Origin")
		vResp.Body.Close()
		if got != allowed {
			t.Fatalf("Access-Control-Allow-Origin for %s = %q, want %q", allowed, got, allowed)
		}
	}
}
