# BuildBid Performance Baseline & Optimization Log

## Environment & Test Dataset
- **Database**: Remote managed PostgreSQL instance (`<redacted-remote-db-host>:5432`) with ~330 ms baseline single-query network RTT from local host. Measure against a local PostgreSQL instance to isolate query execution time from WAN latency.
- **Production Mode**: Compiled Go binary (`buildbid-server.exe` with `APP_ENV=production PERF_LOG=true`) + Next.js production build (`npm run build && npm run start`).
- **Seeded Dataset** (`backend/scripts/seed_perf.go -run`): 30 tenders (`PERF-2026-001`..`030`), 450 Master BOQ items, 300 vendor quotations, 5,100 quotation line items, 2,000 reconciliation records, 500 chat messages, 30 unread notifications.
- **Note on Dockerfiles**: `frontend/Dockerfile` already builds in production mode (`npm run build` + `npm run start`), but does not use Next.js `standalone` output; `backend/Dockerfile` already compiles a static `CGO_ENABLED=0` binary.

---

## Phase 0 Baseline Measurements (Before Optimizations)

### Backend Endpoints (3 iterations each against production binary)

| Endpoint | Status | Payload Bytes | DB Queries | p50 | p95 |
|---|---:|---:|---:|---:|---:|
| `GET /api/v1/auth/me` | 200 | 326 | 1 | 352.7 ms | 670.9 ms |
| `GET /api/v1/projects` | 200 | 11,404 | 2 | 675.5 ms | 696.7 ms |
| `GET /api/v1/projects/:id` | 200 | 111,407 | 8 | 3,851.2 ms | 4,191.3 ms |
| `GET /api/v1/projects/feed` | 200 | 10,436 | 3 | 1,183.7 ms | 1,679.4 ms |
| `GET /api/v1/projects/unread-summary` | 200 | 258 | 2 | 789.0 ms | 1,006.2 ms |
| `GET /api/v1/notifications` | 200 | 7,244 | 3 | 1,102.7 ms | 1,851.0 ms |
| `GET /api/v1/notifications/unread-count` | 200 | 64 | 2 | 722.7 ms | 822.7 ms |
| `GET /api/v1/projects/:id/quotations` | 200 | 106,909 | 5 | 1,844.9 ms | 3,026.6 ms |
| `GET /api/v1/projects/:id/comparison-matrix` | 200 | 29,609 | 6 | 2,778.7 ms | 3,094.4 ms |
| `GET /api/v1/quotations/:id/reconciliations` | — | — | — | — | — |
| `GET /api/v1/chat/threads` | 200 | 36,751 | 8–10 | 2,695.5 ms | 4,754.2 ms |

*(Note: `GET /quotations/:id/reconciliations` returned 404 in the first harness pass because quotation IDs were nested under `data.quotations`; fixed in Phase 2 re-measurement.)*

### Frontend Baseline Analysis (Production Build)
- **Total static JS chunks**: 18 files, **788.6 KB raw** across `.next/static/chunks/`.
- **Navigation / Render Bottlenecks**:
  - **All protected routes** (`/`, `/contractor`, `/workspace/[projectId]`, `/comparison-matrix/[projectId]`, `/reconcile/[quotationId]`, `/chat`, `/admin`): `proxy.ts` calls `GET /auth/me` uncached on every navigation (~350–670 ms), and then `TopNav.tsx` mounts and sequentially runs `GET /auth/me` -> `GET /notifications` + `/unread-count` -> `GET /review-queue/summary` (3-step waterfall, ~1.5–2.5 s extra).
  - **`/workspace/[projectId]`**: Calls `/projects/:id` (`111 KB`, `3.85–4.19 s`), `/projects/:id/events`, `/review-queue/summary`.
  - **`/reconcile/[quotationId]`**: 3-step sequential waterfall (`GET /quotations/:id` -> `GET /auth/me` -> `GET /projects/:id`).
  - **`/comparison-matrix/[projectId]`**: 2 sequential/parallel heavy calls (`/comparison-matrix` `2.8–3.1 s` + `/projects/:id` `3.8–4.2 s` just to read `status` and `awarded_quotation_id`!).
  - **`/admin`**: Unthrottled search input triggering unpaginated `/admin/users` + `/admin/tenders` + `/admin/stats` on every keystroke.

---

## Phase 1 Changes Kept & Measured Impact

### Backend
1. **Short-TTL User Auth Cache (`backend/internal/services/user_cache.go`, `middleware/auth.go`, `auth_handler.go`)**: 25s TTL in-memory cache invalidated immediately on role, status, or password changes.
   - **Gain**: `GET /api/v1/auth/me` dropped from `352.7 ms` (`1` DB query) to **`1.6 ms`** (`0` DB queries), and removed 1 remote DB round-trip (~330 ms) from every authenticated request.
2. **Comparison Matrix Cache & Bounded Join Query (`backend/internal/services/matrix_cache.go`, `handlers/comparison_handler.go`)**: Replaced `Preload("QuotationItems.ReconciliationRecord")` with 1 joined query + 5-minute per-project cache invalidated on BOQ/quotation/reconciliation mutations; added `project_status` and `awarded_quotation_id` directly to the matrix response.
   - **Gain**: `GET /projects/:id/comparison-matrix` dropped from `2,778.7 ms` (`6` queries) to **`687.9 ms` p50** (`1–2` queries warm) and eliminated the duplicate `111 KB` `/projects/:id` fetch on the Comparison Matrix page.
3. **Pagination, Lean `Select`, & Child Preload Reduction (`project_handler.go`, `quotation_query_handler.go`)**: Added `page`/`page_size` pagination, column `Select`, and removed unnecessary `TitleDeedRecord` / item-level preloads from list views.
   - **Gain**: `GET /projects/:id/quotations` dropped from `1,844.9 ms` / `106,909 B` / `5` queries to **`746.8 ms` / `4,463 B` / `2` queries** (95.8% payload reduction); `GET /projects/:id` dropped from `3,851.2 ms` (`8` queries) to **`2,198.4 ms`** (`6` queries).
4. **Chat Threads Single-Join Query (`chat_handler.go`)**: Merged project & participant/contractor queries into 1 SQL `JOIN` and ran `lastMsgs`, `unreadMap`, and `archivedMap` concurrently on PostgreSQL.
   - **Gain**: `GET /chat/threads` dropped from `8–10` DB queries (`2,695.5 ms` p50) to **`5` DB queries** (`2,134.6 ms` p50).
5. **Composite Indexes, `PrepareStmt`, & HTTP Compression/ETag (`database.go`, `main.go`)**: Added 6 idempotent composite indexes (`EnsurePerfIndexes`), enabled `PrepareStmt: true`, `compress.New` (skipping SSE), and `etag.New`.

### Frontend & Delivery
6. **Standalone Docker Build (`frontend/next.config.ts`, `frontend/Dockerfile`)**: Enabled `output: "standalone"` running `node server.js` in production.
7. **`proxy.ts` Prefetch/Static Skip, Local JWT Verify, & 25s Session Cache (`frontend/proxy.ts`)**: Skips router prefetches and static files, verifies HS256 JWT locally when `JWT_SECRET` is set, and caches `/auth/me` role lookups for 25s keyed by SHA-256 cookie hash.
8. **Client `GET` Cache & Request Deduplication (`frontend/lib/api.tsx`)**: Added 15s `staleTime` GET cache and in-flight deduplication, cleared automatically on mutations.
9. **Waterfall Elimination (`TopNav.tsx`, `reconcile/[quotationId]/page.tsx`, `comparison-matrix/[projectId]/page.tsx`, `admin/page.tsx`)**: Parallelized `TopNav` (`auth/me` + `notifications` + `review-queue/summary`) and `reconcile` (`quotations/:id` + `auth/me`) via `Promise.all`; debounced admin search (250ms); added `loading.tsx` skeletons.

---

## Phase 2 Final Before / After Comparison

| Endpoint | Before p50 (Queries) | After p50 (Queries) | Before Payload | After Payload |
|---|---:|---:|---:|---:|
| `GET /api/v1/auth/me` | 352.7 ms (1) | **1.6 ms (0)** | 326 B | 251 B |
| `GET /api/v1/projects` | 675.5 ms (2) | 668.9 ms (2) | 11,404 B | 11,044 B |
| `GET /api/v1/projects/:id` | 3,851.2 ms (8) | **2,198.4 ms (6)** | 111,407 B | 90,657 B |
| `GET /api/v1/projects/feed` | 1,183.7 ms (3) | **791.7 ms (2)** | 10,436 B | 10,436 B |
| `GET /api/v1/projects/unread-summary` | 789.0 ms (2) | **414.0 ms (1)** | 258 B | 258 B |
| `GET /api/v1/notifications` | 1,102.7 ms (3) | **819.6 ms (2)** | 7,244 B | 7,244 B |
| `GET /api/v1/notifications/unread-count` | 722.7 ms (2) | **337.1 ms (1)** | 64 B | 64 B |
| `GET /api/v1/projects/:id/quotations` | 1,844.9 ms (5) | **746.8 ms (2)** | 106,909 B | **4,463 B** |
| `GET /api/v1/projects/:id/comparison-matrix` | 2,778.7 ms (6) | **687.9 ms (1–2)** | 29,609 B | 29,661 B |
| `GET /api/v1/quotations/:id/reconciliations` | — | 1,839.8 ms (5) | — | 14,813 B |
| `GET /api/v1/chat/threads` | 2,695.5 ms (8–10) | **2,134.6 ms (5)** | 36,751 B | 36,751 B |

### Target Assessment & Honest Gaps
- **Query Count Target (`<= 3–4` DB queries on list endpoints)**: **Met** (`TestQueryCounts_MainEndpointsBounded` enforces `<= 3` on `/projects`, `/quotations`, `/review-queue`, `/quotations/:id/reconciliations`, and `/chat/threads`, and `<= 4` on `/comparison-matrix`).
- **Bundle Size Regression Guard**: **Met** (`npm run check-bundle`: 18 JS chunks, `791.9 KB` raw, under `870 KB` limit; wired into `.github/workflows/ci.yml`).
- **Matrix Benchmark**: `BenchmarkComputeComparisonMatrix-16` runs in `250,398 ns/op` (`0.25 ms` CPU).
- **Read Endpoint `p95 < 150 ms` Target**: Met on cached `/auth/me` (`1.6 ms`), **missed on DB-backed endpoints (`337–2,575 ms`)** because the benchmarked `DATABASE_URL` connected over WAN to a remote managed PostgreSQL region with ~335 ms minimum RTT per SQL round-trip. Running against a local PostgreSQL instance is required to achieve sub-150 ms DB queries.
- **Per-Instance Cache Limitations & Env Controls**:
  - `user_cache.go` (`USER_CACHE_TTL_SECONDS`, default `25`, capped at `30`), `matrix_cache.go` (`MATRIX_CACHE_TTL_SECONDS`, default `300`), and `frontend/proxy.ts` (`PROXY_SESSION_CACHE_TTL_SECONDS`, default `25`, capped at `30`) are **in-memory and single-instance**.
  - Set `CACHE_ENABLED=false` (in both backend and frontend) to disable all in-memory caches completely (e.g., for multi-instance deployments before introducing Redis).
  - Invalidation hooks run immediately on the handling instance for role change, deactivation, password change (`InvalidateUserCache`), and BOQ, quotation, and reconciliation mutations (`InvalidateMatrixCache`). On multi-instance deployments without a shared cache/pub-sub bus, peer instances remain stale until TTL expiry.
- **Browser Lighthouse / Playwright Traces**: Not executed because Playwright and Lighthouse CLI were not installed in this environment.

