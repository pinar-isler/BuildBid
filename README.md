# BuildBid

BuildBid is a construction procurement and tender management platform built as a university graduation project. It helps landowners and project owners publish structured tenders, collect and normalize contractor quotations from PDFs, images, or CSVs, reconcile vendor line items against a Master Bill of Quantities (BOQ), analyze Turkish land title deeds (Tapu) with KVKK-compliant personal data masking, and compare bids transparently before awarding a tender.

---

## Project Overview

### The Problem
In residential and commercial construction procurement, landowners typically receive subcontractor quotations in inconsistent PDFs, scanned images, and spreadsheets using mixed Turkish and English terminology, varying units of measure (`m²`, `m³`, `ton`, `kg`, `adet`), differing VAT treatments (`KDV Dahil` vs. `KDV Hariç`), and partial scope coverage. Manually normalizing these quotations against a Master BOQ is slow and error-prone, while verifying co-owner land shares on Turkish Tapu documents requires careful handling of sensitive national identification numbers under Turkish Personal Data Protection Law (KVKK Law No. 6698).

### The Solution
BuildBid provides a role-isolated procurement workspace that:
1. Standardizes tender lifecycles from Master BOQ upload through bidding deadlines and final award.
2. Uses schema-validated multimodal AI extraction (plus direct CSV and guided bid-builder inputs) to parse vendor quotations and Tapu records into structured data.
3. Reconciles vendor line items against Master BOQ codes using deterministic technical-specification guards and routes ambiguous or low-confidence lines to a human review queue.
4. Normalizes VAT and surfaces currency mismatches, quantity shortfalls, and financial discrepancies in a side-by-side Comparison Matrix.

---

## Main Features

- **Landowner, Contractor & Admin Accounts**: Email OTP-verified signup, cookie-based HS256 JWT authentication, password reset, multi-company user profiles with company logo upload, and an Admin moderation console.
- **Tender Creation & Lifecycle Management**: Full `DRAFT → OPEN → CLOSED → AWARDED` state machine with UTC submission deadlines, deadline extensions, automated 60-second expiration/reminder jobs, and a persistent tender activity log.
- **Master Bill of Quantities (BOQ) Management**: CSV upload and validation of canonical project BOQ items with item codes, descriptions, units, estimated quantities, and baseline unit prices.
- **AI-Powered Quotation Extraction**: Structured multimodal extraction for `.pdf`, `.png`, and `.jpeg` quotations via Google Gemini or OpenAI (with strict Draft 2020-12 JSON Schema validation and SHA-256 extraction caching), alongside CSV upload and a guided line-by-line Bid Builder with auto-saved private drafts and SHA-256 submission receipts.
- **Material Inventory Management**: Contractor-private material warehouse table with CRUD, server-side search/pagination, CSV import, unit normalization/conversion, aggregated requirement validation, and pre-submission stock checks.
- **BOQ Reconciliation & Review Queue**: Deterministic specification-aware matching (preventing grade/dimension/material conflicts such as `C30` vs. `C25` or `PVC` vs. `Aluminium`), bulk Smart Match, and a dedicated Review Queue that preserves human-verified decisions.
- **Contractor Quotation Comparison**: Side-by-side Comparison Matrix with VAT normalization, currency mismatch warnings, item & quantity coverage percentages, financial discrepancy flags, and CSV/PDF export.
- **Property Ownership Document (Tapu) Analysis**: Extracts cadastral metadata (province, district, block/ada, parcel/parsel, total area) and shareholder equity fractions, computes allocated area per owner, and tracks document revisions.
- **Personal Information Masking (KVKK)**: Detects and validates 11-digit Turkish National IDs (TCKN) and masks them (e.g., `100******46`) before caching, database storage, or logging.
- **Messaging & Real-Time Notifications**: Private landowner–contractor chat threads per tender with attachments, replies, edits/soft-deletes, read-only tender announcements, mute/archive controls, and a single-tab Server-Sent Events (SSE) stream for live alerts and chat updates.
- **Tender Awarding**: Enforces closed-tender and completed-review gates before awarding a winning quotation, automatically notifying the winner and notifying non-selected contractors without exposing competitor bids or identities.

---

## Technology Stack

| Layer | Technologies |
|---|---|
| **Frontend** | Next.js 16 (App Router, Turbopack), React 19, TypeScript 5, Tailwind CSS 4, Lucide Icons |
| **Backend** | Go 1.25, Fiber v2, GORM, PostgreSQL driver (`pgx`), SQLite driver (offline tests) |
| **Database** | PostgreSQL 15 / 16 |
| **AI & Document Validation** | Google Gemini API, OpenAI Responses API, Draft 2020-12 JSON Schema (`jsonschema/v6`), standalone `validation/` Go module |
| **Testing & Quality** | Go `testing` & benchmarks, Vitest + React Testing Library, Playwright (E2E smoke), Lighthouse CI, ESLint |
| **Infrastructure** | Docker, Docker Compose, GitHub Actions CI |

---

## System Architecture

BuildBid follows a **three-tier architecture** backed by a **modular monolithic Go service**:

1. **Presentation Tier (`frontend/`)**: Next.js App Router application with role-aware route protection (`proxy.ts` performing HS256 JWT verification and short-lived session caching), a centralized `SessionProvider` for auth/notifications/SSE, and an SWR-enabled API client (`lib/api.tsx`).
2. **Application Tier (`backend/` & `validation/`)**: A Go Fiber REST + SSE API organized into clear layers:
   - **`routes/`**: Registers versioned `/api/v1` endpoints, CORS policy, compression, ETag, and role-based route groups.
   - **`middleware/`**: Enforces cookie/bearer JWT authentication (`RequireAuth`), role checks (`RequireRole`), and request/SQL performance logging (`PerfLogger`).
   - **`handlers/`**: Parses HTTP requests, enforces project/contractor authorization boundaries, coordinates transactions, and emits standardized JSON envelopes (`internal/errors`).
   - **`services/`**: Encapsulates domain logic — authentication, email OTP delivery, AI document extraction, KVKK TCKN masking, strict minor-unit money parsing, unit normalization, specification-aware BOQ reconciliation, inventory validation, tender state transitions, matrix caching, and SSE notification brokering.
   - **`models/`**: GORM entity definitions and relational constraints for users, companies, projects, BOQ items, quotations, reconciliations, title deeds, inventory, chat, notifications, and activity logs.
3. **Data & External Services Tier**: PostgreSQL stores all persistent application data; external multimodal AI providers (Gemini / OpenAI) and optional email providers (SMTP / Resend) are invoked server-side behind strict validation and timeouts.

### Repository Structure

```text
BuildBid/
├── backend/
│   ├── cmd/server/              # Application entrypoint and server bootstrap
│   ├── internal/
│   │   ├── config/              # PostgreSQL connection, migrations, indexes, query stats
│   │   ├── errors/              # Standard API response and error envelopes
│   │   ├── handlers/            # HTTP/SSE route handlers and handler integration tests
│   │   ├── messages/            # Centralized API error/status message catalogs
│   │   ├── middleware/          # Auth, RBAC, and performance instrumentation middleware
│   │   ├── models/              # GORM database models
│   │   ├── routes/              # API v1 route registration and CORS setup
│   │   └── services/            # Business logic, AI extraction, KVKK, matching, caching
│   ├── scripts/                 # Local performance seed and HTTP benchmark utilities
│   ├── .env.example             # Backend environment template (placeholders only)
│   └── Dockerfile
├── frontend/
│   ├── app/                     # Next.js App Router pages (tenders, workspace, matrix, tapu, reconcile, review, chat, contractor, admin, auth)
│   ├── components/              # Feature panels and shared UI primitives
│   ├── e2e/                     # Playwright end-to-end smoke suite
│   ├── hooks/                   # Countdown, polling, and notification stream hooks
│   ├── lib/                     # API SWR client, session context, i18n, formatting, export helpers
│   ├── scripts/                 # JS bundle budget check script
│   ├── __tests__/               # Vitest unit and component tests
│   ├── .env.local.example       # Frontend environment template (placeholders only)
│   └── Dockerfile
├── validation/                  # Standalone Go module for offline extraction/matching validation & corpus v1
│   ├── benchmark/               # Extraction and matching evaluation runners
│   ├── cmd/                     # CLI tools (extract, evaluate-extraction, evaluate-matching)
│   ├── corpus/v1/               # Frozen synthetic PDF/PNG fixtures, ground truth, and SHA256SUMS
│   ├── extraction/              # Schema compiler, pipeline, mock & Gemini/OpenAI providers
│   ├── matching/                # Deterministic Turkish/English BOQ matcher and spec parser
│   └── README.md                # Detailed validation corpus & CLI documentation
├── Schemas/                     # Canonical Draft 2020-12 JSON Schemas (Quotation & Title Deed)
├── .github/workflows/ci.yml     # CI pipeline (Go, Validation, Frontend, Playwright, Lighthouse)
├── API.md                       # REST & SSE API reference
├── docker-compose.yml           # Local full-stack Docker Compose setup
└── README.md
```

---

## Installation and Configuration

### Prerequisites
- **Go** `1.25+`
- **Node.js** `22+` and **npm**
- **PostgreSQL** `15+` (or **Docker** with Docker Compose)
- An API key for **Google Gemini** (`GEMINI_API_KEY`) or **OpenAI** (`OPENAI_API_KEY`) if using live PDF/image AI extraction (CSV uploads and offline tests work without API keys).

### Environment Variables

Copy the example templates and replace placeholder values with your own local settings:

```bash
cp backend/.env.example backend/.env
cp frontend/.env.local.example frontend/.env.local
```

Key backend variables (`backend/.env`):
- `DATABASE_URL`: PostgreSQL connection string (e.g., `postgres://postgres:postgres@localhost:5432/buildbid?sslmode=disable`)
- `PORT`: Backend HTTP port (default `8080`)
- `APP_ENV`: `development` or `production` (production enforces strong `JWT_SECRET`, `COOKIE_SECURE`, and configured email delivery)
- `CORS_ORIGIN`: Comma-separated allowed frontend origins (e.g., `http://localhost:3000`)
- `JWT_SECRET`: Long random HS256 signing secret — **must match `JWT_SECRET` in `frontend/.env.local`** so Next.js `proxy.ts` can verify tokens locally
- `ADMIN_EMAIL` / `ADMIN_PASSWORD`: Initial admin bootstrap credentials
- `AI_PROVIDER` (`gemini` or `openai`), `GEMINI_API_KEY`, `OPENAI_API_KEY`, `AI_FALLBACK_PROVIDER`
- `SMTP_HOST`, `SMTP_PORT`, `SMTP_USER`, `SMTP_PASSWORD`, `SMTP_FROM` (or `RESEND_API_KEY` / `RESEND_FROM`) for verification emails; set `OTP_DEV_LOG=true` in development to print OTP codes to server stdout when SMTP is unset
- `CACHE_ENABLED`, `USER_CACHE_TTL_SECONDS`, `MATRIX_CACHE_TTL_SECONDS`, `SKIP_STARTUP_MIGRATIONS`

Key frontend variables (`frontend/.env.local`):
- `NEXT_PUBLIC_API_URL=/api/v1`
- `BACKEND_INTERNAL_URL=http://127.0.0.1:8080`
- `JWT_SECRET`: Same value as backend `JWT_SECRET`

### Running Locally (Without Docker)

1. **Start PostgreSQL** and ensure a database named `buildbid` exists.
2. **Start the Backend** (automatically runs GORM schema migrations and performance index setup on startup):
   ```bash
   cd backend
   go run ./cmd/server
   ```
3. **Start the Frontend**:
   ```bash
   cd frontend
   npm ci --legacy-peer-deps
   npm run dev
   ```
4. Open `http://localhost:3000` in your browser.

### Running with Docker Compose

To run PostgreSQL, the Go backend, and the Next.js production frontend together:

```bash
docker compose up --build
```

> For non-local deployments, replace the `.env.example` references in `docker-compose.yml` with real environment files containing strong secrets and API keys.

---

## Testing

### Backend Unit, Integration & Query-Count Tests
Runs completely offline using in-memory SQLite (includes authorization, inventory validation, VAT/currency financial checks, Tapu KVKK masking, tender deadline concurrency, and bounded SQL query-count regression guards):

```bash
cd backend
gofmt -l .
go vet ./...
go build ./...
go test -count=1 ./...
```

### Offline Document Extraction & Matching Validation Module
Runs against the frozen synthetic fixture corpus (`validation/corpus/v1`) without network access or API keys. See [validation/README.md](validation/README.md) for full CLI and corpus benchmark details:

```bash
go -C validation vet ./...
go -C validation test -count=1 ./...
```

### Frontend Linting, Typechecking, Unit Tests & Production Build

```bash
cd frontend
npm run lint
npx tsc --noEmit
npm test
npm run build
npm run check-bundle
```

### End-to-End Browser Smoke Tests (Playwright)
With PostgreSQL, the backend (`:8080`), and the frontend (`:3000`) running:

```bash
cd frontend
npm install --no-save @playwright/test
npx playwright install chromium
npx playwright test --project=chromium
```

### Verification Scope & Known Limitations
- **Verified offline in automated tests**: RBAC and cross-contractor data isolation, email OTP verification enforcement, inventory stock/unit/spec validation, minor-unit financial reconciliation and VAT/currency comparison rules, Tapu equity calculation and KVKK TCKN masking, chat permissions/attachments, bounded DB query counts, frontend unit/component tests, ESLint, TypeScript checks, production Next.js build, and JS bundle budget (`<= 960 KB`).
- **Live external provider dependency**: Automated validation tests use deterministic mock/fake HTTP transports for Gemini and OpenAI. Live extraction quality and latency on arbitrary real-world scans depend on the configured external AI model, API quota, and scan legibility; quotations with missing fields or arithmetic discrepancies are routed to human review (`NeedsReview`).
- **Per-instance caches & local storage**: Auth user caching, comparison matrix caching, and local uploaded files (`UPLOAD_DIR`) are scoped per backend instance; multi-replica production deployments would require shared object storage and a distributed cache such as Redis.
- **Database region latency**: When using a remote managed PostgreSQL instance in a distant cloud region, uncached page loads incur network RTT per SQL round-trip; co-locating PostgreSQL and the Go backend is recommended for production latency.

---

## API & Validation Documentation

- [API.md](API.md) — Versioned `/api/v1` REST and SSE endpoint reference and error codes.
- [validation/README.md](validation/README.md) — Synthetic fixture corpus, schema validation pipeline, and BOQ matching benchmark documentation.

---

## Contributors

Developed as a university graduation project by:
- **Malek El Mouzayen**
- **Pınar İşler** (`pinar`)
- **Onur Can Dolu**
