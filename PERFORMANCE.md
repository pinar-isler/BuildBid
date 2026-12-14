# BuildBid Performance Baseline & Optimization Log

## Environment & Test Dataset
- **Database**: Remote PostgreSQL (`aws-1-ap-southeast-2.pooler.supabase.com:5432`) with ~330 ms baseline single-query network RTT from local host.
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

## Top 10 Slowest Items & Hypotheses

1. **Remote DB Round-Trip Cost Multiplied by Query Count (`~330–500 ms` per SQL query)**: Because Supabase `ap-southeast-2` has ~350 ms RTT, every extra query adds ~350 ms+. Reducing a handler from 8–10 queries to 1–3 queries (and caching `RequireAuth` user lookups) cuts seconds off every endpoint.
2. **`GET /projects/:id` (`3,851 ms` p50, `8` DB queries, `111 KB`)**: Preloads full `QuotationItems.ReconciliationRecord` for all quotations plus `MasterBOQItems` and `TitleDeedRecord.ShareholderEquities`. Using lean `Select`, `LoadProjectForUser` reuse, and gzip compression will cut payload & DB round-trips dramatically.
3. **`GET /chat/threads` (`2,695 ms` p50 / `4,754 ms` p95, `8–10` DB queries, `36.8 KB`)**: Multiple sequential queries for participant projects, contractor threads, read states, unread counts, and last messages. Can be consolidated into 2–3 indexed queries.
4. **`GET /projects/:id/comparison-matrix` (`2,778 ms` p50, `6` DB queries, `29.6 KB`)**: Recomputes full matrix from scratch on every view without ETag/in-memory cache, and `/comparison-matrix/[projectId]` also fetches full `/projects/:id` (`111 KB`) just for `status`.
5. **`GET /projects/:id/quotations` (`1,844 ms` p50, `5` DB queries, `106.9 KB`)**: Unpaginated `Preload("QuotationItems.ReconciliationRecord")` transfers 107 KB+ for 10 quotations. Adding pagination + HTTP compression cuts transfer & DB work.
6. **`proxy.ts` + `TopNav.tsx` Auth Waterfall (`~1.0–2.0 s` on every click)**: `proxy.ts` hits `/auth/me` on every navigation, then `TopNav` hits `/auth/me` again sequentially before notifications & review summary. Local HMAC JWT verification + 30s TTL cache in `proxy.ts` and `RequireAuth`, plus parallel fetches + client cache, eliminates this overhead.
7. **Startup `AutoMigrate` Latency (`~105 s` on remote DB)**: GORM `AutoMigrate` introspects `information_schema` & `pg_catalog` on all 13 tables on every boot. Skipping redundant schema introspection unless `RUN_MIGRATIONS=true` or first-run marker (while keeping idempotent indexes/startup fast) eliminates slow boots.
8. **Missing Composite Indexes on Hot Filters**: `notifications(user_id, is_read, created_at)`, `chat_messages(procurement_project_id, contractor_id, id)`, `vendor_quotations(procurement_project_id, deleted_at)`, `reconciliation_records(match_status, quotation_item_id)`.
9. **No HTTP Compression / ETag Caching / Keep-Alive**: `111 KB` JSON payloads sent uncompressed over HTTP; read endpoints lack `ETag` + `304 Not Modified`.
10. **Client-Side Refetching & Unpaginated/Unvirtualized UI**: Revisiting pages refetches everything from scratch; `AdminPage`, `Projects`, `Notifications` lack client-side caching/debouncing/lazy-loading, and `ComparisonTable`/`ReconcileItemsTable` render all rows eagerly.
