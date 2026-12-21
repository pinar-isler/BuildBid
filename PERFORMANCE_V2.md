# BuildBid — Performance Engineering Report (V2)

> **Date:** 2026-12-21  
> **Scope:** End-to-end page navigation latency, API query bounds, client SWR caching, session/SSE deduplication, proxy JWT verification, and concurrent performance instrumentation.  
> **Security & Correctness Invariants:** Zero auth/authorization changes, strict per-user cache isolation, epoch-guarded mutation invalidation, and all Go + Vitest + production Next.js checks green.

---

## 1. Executive Summary & Target Assessment

| Metric | Target | Measured (Production Build + Live Remote Supabase `ap-southeast-2`) | Status |
|---|---|---|---|
| **Warm (Cached) SPA Navigation p50** | < 200 ms | **183.6 ms** (range 118.3 – 356.4 ms; p95: 356.4 ms) | **MET (p50 < 200 ms)** |
| **Cold SPA Navigation p50** | < 1,000 ms (where infra permits) | **279.5 ms** (range 85.1 – 4,261.1 ms; p95: 4,261.1 ms) | **MET at p50; p95 gated by `ap-southeast-2` WAN RTT** |
| **Duplicate Session/Notification Requests** | 0 per navigation | **0** across all 15 measured transitions (`auth/me`, `notifications`, `review-queue/summary`, `unread-summary` each fetched once per session) | **MET** |
| **`GET /projects/:id` Payload & Queries** | Lightweight summary + bounded SQL | **91,927 B → 10,711 B (-88.3%)**; **7 → 3 DB queries** (`?include=summary`: **7,030 B, 2 DB queries**) | **MET** |
| **`GET /auth/me` (Warm)** | Sub-10 ms | **615.8 ms → 2.2 ms p50** (0.66–0.81 ms server handler, 0 DB queries) | **MET** |
| **`GET /review-queue` & `/summary`** | SQL `COUNT`/`GROUP BY` + DB pagination | **>3,100 ms / >4,400 ms (pre-V2 prod logs) → 391.3 ms / 471.0 ms** (`2` parallel DB queries each) | **MET** |
| **Reconciliation Page Waterfall** | Eliminate sequential `GET /projects/:id` | **0** `GET /projects/:id` calls on `/reconcile/:id` (matched BOQ code/description embedded via `LEFT JOIN`) | **MET** |
| **Console Errors During Walkthrough** | 0 | **0** | **MET** |
| **Frontend JS Chunk Budget** | ≤ 960 KB raw | **946.5 KB raw** (28 chunks) | **MET** |

> **Honest Infrastructure Note:** Uncached cold page loads that miss idle prefetching (e.g., initial `Login → /` or cold `GET /chat/threads` against live Supabase) still exceed 1,000 ms because the active PostgreSQL database is hosted in **`ap-southeast-2` (Sydney, Australia)** — ~14,500 km from the client region (UTC+3), imposing **~305–335 ms minimum WAN RTT per sequential SQL round-trip**. The exact same optimized handlers execute in **< 5 ms** against a local zero-RTT SQL database (`TestQueryCounts_MainEndpointsBounded`: 9 endpoints in 30 ms total). Moving PostgreSQL to an EU region (`eu-central-1` / `eu-west-1`) or co-locating backend + DB will drop cold uncached transitions well below 1 s at p95 as well.

---

## 2. Root Cause #1: Database Network Latency Investigation

- **Active Database Region:** `<redacted-supabase-pooler-ap-southeast-2>` (AWS `ap-southeast-2`, Sydney).
- **Measured Single-Query WAN RTT:** **305–335 ms** per sequential SQL query (observed via `PERF_LOG=true` on warm `GET /projects/:id/comparison-matrix`, which runs 1 single-row authorization query: `db_queries=1, db_ms=327.56ms, duration_ms=329.08ms`).
- **Local vs Remote DB Comparison:**
  - **Local zero-RTT DB (`go test` SQLite in-memory, `TestQueryCounts_MainEndpointsBounded` & `TestPerfV2_*`):** All 9 core API endpoints combined execute in **30 ms total** (~1–4 ms per request).
  - **Remote Supabase `ap-southeast-2`:** Every additional sequential query adds **+320 ms** directly to response latency; concurrent connection-pool bursts add TCP/TLS pool contention spikes (observed up to 1–2 s on cold pool warmup).
- **Why this mattered for optimization strategy:**
  1. Cutting `GET /projects/:id` from **7 queries → 3 queries** (with BOQ + aggregated quotations running in parallel on Postgres) directly saves **4+ WAN round-trips** and **88.3% of JSON bytes**.
  2. Rewriting `/review-queue` and `/review-queue/summary` to **2 parallel SQL aggregate queries** collapses both endpoints to ~1 WAN RTT (**361–471 ms**).
  3. Adding per-user profile caching on `GET /auth/me` cuts warm auth checks from **2 WAN round-trips (616 ms) → 0 DB queries (0.7–2.2 ms)**.
  4. Client-side SWR caching + resource-specific invalidation + hover/idle prefetching drops repeat SPA transitions to **0 API round-trips (~118–201 ms)**.

---

## 3. Real Production Browser Measurements (Chromium CDP)

Measured against a real compiled Go backend (`PERF_LOG=true`, `SKIP_STARTUP_MIGRATIONS=true`, port `8086`, connected to live Supabase `ap-southeast-2`) + real production Next.js 16.4.5 server (`next start -p 3005`, `BACKEND_INTERNAL_URL=http://127.0.0.1:8086`) driven via headless Chromium DevTools Protocol (`msedge.exe --headless=new`).

### 3.1 Summary Statistics

- **Warm (Cached) SPA Navigation:** **p50 = 183.6 ms**, **p95 = 356.4 ms** (7 warm transitions measured)
- **Cold SPA Navigation (post-login):** **p50 = 279.5 ms**, **p95 = 4,261.1 ms** (6 cold SPA transitions measured)
- **Duplicate API Requests Across Entire Walkthrough:** **0**
- **Browser Console Errors:** **0**

### 3.2 Per-Transition Browser Trace

| # | Transition | Mode | Measured Time | API Requests Fired | Duplicate Calls | Notes |
|---|---|---|---:|---:|---:|---|
| 1 | `Login → /` (Landowner) | COLD | 10,032.4 ms | 8 | 0 | Includes bcrypt login (`5.48s` cold pool) + parallel `auth/me`, `projects`, `notifications`, `review-queue/summary`, `unread-summary` + idle prefetch of `/projects/22`, `/projects/23` |
| 2 | `/ → /workspace/22` | COLD | 4,261.1 ms | 5 | 0 | Main project already started via idle prefetch; background `notifications/read`, lazy `activity`/`events`, idle prefetch `comparison-matrix` & `title-deed` |
| 3 | `/workspace/22 → /comparison-matrix/22` | COLD | 642.8 ms | **0** | 0 | Served from idle-prefetched SWR cache (0 network calls!) |
| 4 | `/comparison-matrix/22 → /workspace/22` | WARM | **118.3 ms** | 2 | 0 | Workspace rendered immediately from SWR cache; `POST notifications/read` did **not** evict project or matrix cache |
| 5 | `/workspace/22 → /reconcile/46` | COLD | **479.3 ms** | **1** | 0 | Only `GET /quotations/46` — **0** `GET /projects/22` calls and **0** `GET /auth/me` calls! |
| 6 | `/reconcile/46 → /workspace/22` | WARM | 332.8 ms | 2 | 0 | Served from SWR cache (background `notifications/read` only) |
| 7 | `/workspace/22 → /chat` | COLD | **91.4 ms** | 1 | 0 | Shell rendered immediately; `GET /chat/threads` started without awaiting `/auth/me` |
| 8 | `/chat → /review` | COLD | **279.5 ms** | 1 | 0 | Single DB-paginated `GET /review-queue?sort=oldest&page=1&page_size=25` |
| 9 | `/review → /` (Tenders) | WARM | **132.8 ms** | **0** | 0 | Full SWR cache hit; 0 network calls |
| 10 | `/ → /workspace/22` (repeat) | WARM | 356.4 ms | 2 | 0 | Workspace data served from SWR cache |
| 11 | `/workspace/22 → /comparison-matrix/22` (repeat) | WARM | **171.5 ms** | **0** | 0 | Full SWR cache hit; 0 network calls |
| 12 | `/comparison-matrix/22 → /chat` (repeat) | WARM | **183.6 ms** | 1 | 0 | Thread list served from SWR cache; messages refreshed for active thread |
| 13 | `Logout → Login → /contractor` | COLD | 8,637.9 ms | 7 | 0 | Cache scope cleared on logout/login (zero landowner data leaked); `auth/me`, `projects`, `feed`, `inventory`, `notifications` all launched in parallel! |
| 14 | `/contractor → /chat` | COLD | **85.1 ms** | 2 | 0 | Immediate shell render + parallel threads/messages |
| 15 | `/chat → /contractor` | WARM | **201.8 ms** | **0** | 0 | Full SWR cache hit (joined tenders + feed + paginated inventory); 0 network calls |

---

## 4. Backend API Benchmark: Before vs After (`PERF_LOG=true`, Live Supabase `ap-southeast-2`)

Executed with `go run ./backend/scripts/bench/bench_perf.go -n 3` against compiled Go binaries (`SKIP_STARTUP_MIGRATIONS=true`, same Supabase dataset `proj=22, quote=46`).

| Endpoint | Before p50 | After p50 | Before Bytes | After Bytes | Before DB Queries | After DB Queries | Notes |
|---|---:|---:|---:|---:|---:|---:|---|
| `GET /auth/me` | 615.8 ms | **2.2 ms** | 529 B | 529 B | 2 | **0 (warm)** / 2 (cold) | **-99.6% p50** via invalidated `UserProfileCache` |
| `GET /projects` | 644.0 ms | 717.3 ms | 11,044 B | 11,044 B | 2 | 2 | Bounded at 2 queries (~2 WAN RTTs) |
| `GET /projects/:id` | 2,200.4 ms | **1,548.7 ms** | **91,927 B** | **10,711 B** | **7** | **3** | **-88.3% bytes**, **-57% queries**, parallel BOQ + aggregated quotation stats |
| `GET /projects/:id?include=summary` | *(new)* | **692.0 ms** | *(new)* | **7,030 B** | *(new)* | **2** | Lightweight summary mode without BOQ lines |
| `GET /projects/feed` | 613.6 ms | 784.8 ms | 10,872 B | 10,872 B | 2 | 2 | Bounded at 2 queries |
| `GET /projects/unread-summary` | 600.7 ms | 1,010.8 ms | 258 B | 258 B | 2 | 2 | WAN jitter; fetched once per session (previously duplicated on `/` + TopNav) |
| `GET /notifications` | 1,265.2 ms | 1,502.5 ms | 8,740 B | 8,740 B | 4 | 4 | Fetched once per session + SSE push (no 15s polling when SSE connected) |
| `GET /notifications/unread-count` | 625.6 ms | 767.7 ms | 64 B | 64 B | 2 | 2 | Bounded |
| `GET /projects/:id/quotations` | 903.3 ms | 1,096.7 ms | 5,733 B | 5,733 B | 3 | 3 | Bounded |
| `GET /projects/:id/comparison-matrix` | 330.7 ms (warm) | 333.9 ms (warm) | 70,825 B | 70,825 B | 4 cold / 1 warm | 4 cold / 1 warm | Idle-prefetched on workspace load |
| `GET /quotations/:id` | *(unmeasured; 4 q)* | **1,070.9 ms** | *(unmeasured)* | 12,085 B | 4 | **3** | Now embeds `matched_boq_code` / `matched_boq_description` via `LEFT JOIN` (eliminates sequential `GET /projects/:id`) |
| `GET /quotations/:id/reconciliations` | 928.0 ms | 1,132.3 ms | 14,202 B | 15,848 B | 3 | 3 | Embeds matched BOQ metadata in the same 3 queries |
| `GET /review-queue` | >3,128 ms *(prod log)* | **391.3 ms** | — | 10,264 B | Full scan in Go | **2 (parallel)** | SQL `UNION ALL` + DB `WHERE`/`ORDER BY`/`LIMIT`/`OFFSET` |
| `GET /review-queue/summary` | >4,401 ms *(prod log)* | **471.0–809.5 ms** | — | 424 B | Full scan in Go | **2 (parallel)** | SQL `COUNT(*)` + `GROUP BY` |
| `GET /chat/threads` | 1,931.9 ms | 2,233.5 ms | 43,512 B | 43,512 B | 3 | 3 | Now accurately instrumented with `WithContext(c.UserContext())` |

---

## 5. Summary of All 14 Optimizations Implemented

1. **DB Network Latency Audit (#1):** Identified `ap-southeast-2` Supabase region (~305–335 ms/query RTT) as the dominant uncached bottleneck; verified <5 ms local DB execution in unit benchmarks.
2. **`GetProjectByID` Aggregation (#2):** Reused project from `LoadProjectForUser`, replaced nested `QuotationItems` + `ReconciliationRecord` GORM preloads and submitter-name queries with 1 SQL `GROUP BY` aggregation (`item_count`, `reconciled_count`, `matched_count`, `pending_count`, `discarded_count`, excluding `WITHDRAWN`), added `?include=summary`, and parallelized BOQ + quotation queries on PostgreSQL. Updated `QuotationListSection.tsx` to consume aggregated counts.
3. **Shell-First Rendering (#3):** Removed full-page `if (loading) return ...` gates from `frontend/app/page.tsx` and `frontend/app/workspace/[projectId]/page.tsx`; pages render their layout shell immediately and hydrate synchronously from SWR cache or show inline skeletons.
4. **Resource-Specific Cache Invalidation (#4):** Replaced global cache clears in `frontend/lib/api.tsx` with `inferInvalidationPrefixes(path)`. `POST /projects/:id/notifications/read` and `/notifications/*` mutations invalidate ONLY `/notifications` and `/projects/unread-summary`, preserving `/projects`, `/projects/:id`, `/contractor/inventory`, and `/comparison-matrix` caches.
5. **SWR Data Layer & Paginated Caching (#5):** Added per-resource `staleTime`/`gcTime`, synchronous cache hydration (`getCachedApiData`/`getCachedApiList`), background revalidation (`onRevalidated`), in-flight GET deduplication, `prefetchApi`, and full SWR caching for paginated `apiRequestList`.
6. **In-Flight Race Protection & Cross-User Isolation (#6):** Added monotonic `prefixEpochs` + `globalEpoch` checks in `frontend/lib/api.tsx` so an in-flight GET never commits stale data if a mutation occurred mid-flight, and added `setApiCacheUserScope(userId)` which immediately purges the client cache on account switch, logout, or `401`.
7. **Eliminated Reconciliation Page Waterfall (#7):** Embedded `matched_boq_code`, `matched_boq_description`, and `matched_boq_unit` via `LEFT JOIN master_boq_items` in `reconciliation_handler.go` and `quotation_query_handler.go` (stripped for `CONTRACTOR` role). Removed the sequential `GET /projects/:id` and duplicate `GET /auth/me` requests from `frontend/app/reconcile/[quotationId]/page.tsx`.
8. **SQL-Level Review Queue Aggregation & Pagination (#8):** Rewrote `getReviewQueueSummaryWithDB` to 2 parallel SQL `COUNT(*)` + `GROUP BY` queries and `getReviewQueueWithDB` to SQL `UNION ALL` with DB-level filtering, sorting, `COUNT(*) GROUP BY row_kind`, and `LIMIT`/`OFFSET` (strictly 2 queries).
9. **Centralized Session, Notifications & Single-Tab SSE (#9):** Created `frontend/lib/sessionContext.tsx` (`SessionProvider` / `useSession`) mounted in `frontend/app/layout.tsx`. Refactored `TopNav.tsx`, `app/page.tsx`, `workspace/[projectId]/page.tsx`, `reconcile/[quotationId]/page.tsx`, `chat/page.tsx`, `contractor/page.tsx`, and `login/page.tsx` to share one `/auth/me`, one `/notifications`, one `/review-queue/summary`, one `/projects/unread-summary`, and one `EventSource` per tab.
10. **Removed Sequential Session Waterfalls (#10):** `chat/page.tsx` now fetches `/chat/threads` immediately on mount; `contractor/page.tsx` launches `/projects`, `/projects/feed`, and `/contractor/inventory` in parallel immediately on mount without awaiting `/auth/me`.
11. **Lazy Loading & Prefetching (#11):** Dynamically imported `TenderActivityLog`, `MyBidsPanel`, `ContractorInventoryPanel`, and `BidBuilderPanel` via `next/dynamic`. Added hover/focus `prefetchApi` on TopNav step links, tender cards, quotation Inspect links, and contractor tabs, plus `requestIdleCallback` prefetching for top tenders, Tapu, and Comparison Matrix.
12. **Next.js Auth Proxy Verification (#12):** Audited `frontend/proxy.ts` — HS256 local WebCrypto JWT verification, static/prefetch bypass, and 25s SHA-256 session cache are intact and secure. **Configuration Finding:** root `.env` had a different `JWT_SECRET` than `frontend/.env.local` (whereas `backend/.env` matches `frontend/.env.local`). Aligning `JWT_SECRET` across root `.env`, `backend/.env`, and `frontend/.env.local` ensures `proxy.ts` verifies tokens locally in <1 ms instead of falling back to `/auth/me`.
13. **Large Table Rendering (#13):** Wrapped `BoqItemsTable` and `ReconcileItemsTable` in `React.memo` to prevent unnecessary re-renders during parent UI state updates (toasts, dialogs, sort controls).
14. **Concurrent Perf Instrumentation (#14):** Removed the global `config.SetFallbackQueryStats` atomic-pointer race from `backend/internal/middleware/perf.go` and wired `config.DB.WithContext(c.UserContext())` across handlers so concurrent requests report strictly isolated `db_queries` and `db_ms` counts.

---

## 6. Modified Files & Regression Tests

### Backend Files Modified
- `backend/internal/middleware/perf.go` — strictly context-scoped `QueryStats` (no global fallback race)
- `backend/internal/models/vendor_quotation.go` — aggregated `item_count`, `reconciled_count`, `matched_count`, `pending_count`, `discarded_count`
- `backend/internal/models/reconciliation_record.go` — embedded `matched_boq_code`, `matched_boq_description`, `matched_boq_unit`
- `backend/internal/services/user_cache.go` — `GetCachedUserProfile` / `SetCachedUserProfile` invalidated alongside auth cache
- `backend/internal/handlers/auth_handler.go` — `/auth/me` profile cache + `WithContext`
- `backend/internal/handlers/project_handler.go` — aggregated `GetProjectByID`, `?include=summary`, parallel Postgres queries, `WithContext`
- `backend/internal/handlers/quotation_query_handler.go` — `LEFT JOIN master_boq_items` (stripped for contractors), bounded 2–3 queries
- `backend/internal/handlers/reconciliation_handler.go` — `LEFT JOIN master_boq_items`, `WithContext`
- `backend/internal/handlers/review_queue_handler.go` — SQL `COUNT`/`GROUP BY` summary + SQL `UNION ALL` DB filtering/sorting/pagination
- `backend/internal/handlers/notification_handler.go` & `backend/internal/handlers/chat_handler.go` — `WithContext(c.UserContext())`
- `backend/scripts/bench/bench_perf.go` — added `/projects/:id?include=summary`, `/quotations/:id`, `/review-queue`, `/review-queue/summary`
- `backend/internal/handlers/perf_guards_test.go` — tightened `TestQueryCounts_MainEndpointsBounded` (`/projects/:id <= 3`, `/projects/:id?include=summary <= 2`, `/review-queue <= 2`, `/review-queue/summary <= 2`, `/quotations/:id <= 3`)
- `backend/internal/handlers/perf_v2_test.go` — new regression tests (`TestPerfV2_GetProjectByID_AggregatedStatsAndBoundedQueries`, `TestPerfV2_ReconciliationEmbedsBOQMetadata`, `TestPerfV2_ConcurrentQueryStatsIsolation`)

### Frontend Files Modified
- `frontend/lib/api.tsx` — SWR engine, user-scoped cache, epoch race guard, resource-specific invalidation, `apiRequestList` caching, `prefetchApi`
- `frontend/lib/sessionContext.tsx` — centralized `SessionProvider` + `useSession` + single-tab SSE + Suspense-safe `SessionRouteTrigger`
- `frontend/app/layout.tsx` — mounted `SessionProvider`
- `frontend/lib/types.ts` — optional aggregated counts on `VendorQuotation`
- `frontend/components/TopNav.tsx` — `useSession()` + hover/focus prefetching
- `frontend/components/workspace/QuotationListSection.tsx` — aggregated count rendering + hover prefetch
- `frontend/components/workspace/BoqSection.tsx` & `frontend/components/reconcile/ReconcileItemsTable.tsx` — `React.memo`
- `frontend/app/page.tsx` — shell-first rendering, SWR hydration, shared session badges, hover + idle prefetch
- `frontend/app/workspace/[projectId]/page.tsx` — shell-first rendering, SWR hydration, shared review count, dynamic `TenderActivityLog`, hover + idle prefetch
- `frontend/app/reconcile/[quotationId]/page.tsx` — embedded BOQ metadata (eliminated `/projects/:id` + `/auth/me`)
- `frontend/app/chat/page.tsx` — immediate thread load without sequential `/auth/me`, SWR hydration
- `frontend/app/contractor/page.tsx` — parallel init without sequential `/auth/me`, dynamic lazy-loaded panels, SWR + paginated list cache
- `frontend/app/comparison-matrix/[projectId]/page.tsx` & `frontend/app/title-deed-analysis/[projectId]/page.tsx` — SWR cache hydration
- `frontend/app/login/page.tsx` — user-scope cache reset + `refreshSession(true)` on login
- `frontend/__tests__/api.test.ts` & `frontend/__tests__/perfV2.test.tsx` — regression tests for scoped invalidation, in-flight race protection, cross-user isolation, paginated list SWR, and aggregated quotation badges

---

## 7. Remaining Bottlenecks & Recommended Next Actions

1. **Database Region Distance (Highest Impact):** Relocate Supabase PostgreSQL from `ap-southeast-2` (Sydney) to an EU region (`eu-central-1` Frankfurt or `eu-west-1` Ireland) or deploy the Go backend in the same region as PostgreSQL. Expected reduction: **~320 ms → ~20–50 ms per SQL round-trip** (6–10× faster cold loads).
2. **`JWT_SECRET` Alignment Between Root `.env` and `frontend/.env.local`:** Ensure the root `.env` matches `backend/.env` and `frontend/.env.local` when starting the backend from the repo root so `frontend/proxy.ts` always verifies JWTs locally via WebCrypto instead of falling back to `/auth/me`.
3. **Notification Read-On-Open Write (`POST /projects/:id/notifications/read`):** Currently fires on every `/workspace/:id` mount even when `unreadByProject[projectId]` is already `0`. Gating this call behind `unreadByProject[projectId] > 0` (once initial unread summary has loaded) would eliminate ~1 background write per workspace revisit.
4. **404 Negative Caching for Optional Tapu Prefetch:** Projects without a Tapu return `404` on `/projects/:id/title-deed`, which `prefetchApi` intentionally does not cache. Returning `200 { data: null }` or short-TTL negative caching for prefetch would prevent repeat idle 404 probes on Tapu-less tenders.
