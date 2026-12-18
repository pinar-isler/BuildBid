# Changelog

## Unreleased

### Added — Security, Matrix, Chat, Contractor & UX Upgrades (Parts 1–4)
- **Auth & OTP**: Removed legacy `POST /api/v1/auth/signup` bypass (handler returns `410 Gone`), added `EmailVerifiedAt` with one-time backfill migration, rejected unverified accounts on login (`403 EMAIL_NOT_VERIFIED`), removed `dev_code` from API responses, gated dev console OTP logging behind `OTP_DEV_LOG=true`, and required SMTP in production at startup.
- **Inventory**: Removed raw error leaks (`503 EXTRACTION_UNAVAILABLE`, `502 EXTRACTION_FAILED`, `422 EXTRACTION_NEEDS_REVIEW`), converted `UnitPrice` to integer minor units, required non-empty `unit` (removed `adet` default), validated non-negative stock/price, paginated listing, and restricted `/contractor/inventory/*` to `CONTRACTOR` only.
- **Caches & Hygiene**: Added `CACHE_ENABLED`, `USER_CACHE_TTL_SECONDS` (capped at 30s), `MATRIX_CACHE_TTL_SECONDS`, and `PROXY_SESSION_CACHE_TTL_SECONDS`; added `InvalidateMatrixCache` on BOQ mutations; untracked `.vscode/settings.json`; redacted remote DB hostname in `PERFORMANCE.md`; tightened query-count limits (`<= 3` on `/chat/threads` and `/quotations/:id/reconciliations`).
- **Comparison Matrix**: Included `PendingReview` items as `"pending"` (not omitted), exposed `coverage_pct`, `tax_mode` (`included`/`excluded`/`mixed`), and `has_mixed_tax` warning banner.
- **Playwright & Lighthouse CI**: Added `frontend/playwright.config.ts`, `frontend/e2e/smoke.spec.ts`, `frontend/lighthouserc.json`, and the `e2e-and-lighthouse` job in `.github/workflows/ci.yml`.
- **Chat Messaging (Part 2)**: Added named SSE events (`chat.message`, `chat.read`, `chat.typing`) on the shared SSE stream with 60s fallback polling when connected; `client_id` idempotency; reply-to, 10-minute edit, soft delete, in-thread filter, safe URL auto-linking, date separators, system messages, validated attachments (up to 3, 10 MB each) with access re-checks, mute, report + admin read-only view, tender announcements, quick replies, and notification preferences.
- **Contractor Features (Part 3)**: Added watchlist (`POST/DELETE /projects/:id/watch`, `GET /contractor/watchlist`), CSV bid template (`GET /projects/:id/bid-template.csv`), private auto-saved bid drafts (`GET/PUT /projects/:id/bid-draft`, `POST /projects/:id/bid-draft/submit`) with exact `item_code` matching and SHA-256 receipt, `POST /quotations/:id/withdraw`, `GET /quotations/:id/receipt`, extended `UserCompany` profile fields, `BidBuilderPanel` (20s auto-save + preview + checklist), and Withdraw/Receipt actions in `MyBidsPanel`.
- **UX Foundations (Part 4)**: Added CSS dark/light theme tokens, `:focus-visible` outlines, `prefers-reduced-motion`, EN/TR i18n helper (`lib/i18n.ts`), `CommandPalette` (`Ctrl/Cmd+K`), and dismissible `OnboardingChecklist`.

### Added — Performance Optimization & Regression Guards
- Added request/DB query instrumentation (`PERF_LOG=true`), 50 ms slow-query logging, performance seed (`backend/scripts/seed_perf.go`), benchmark (`backend/scripts/bench/bench_perf.go`), and `PERFORMANCE.md` baseline/after report.
- Added 25s TTL user auth cache (`services/user_cache.go`) with immediate invalidation on role/status/password changes, 5-minute comparison matrix cache (`services/matrix_cache.go`), 6 idempotent composite DB indexes (`EnsurePerfIndexes`), `PrepareStmt: true`, and Fiber `compress` + `etag` middleware.
- Optimized `GetProjects`, `GetProjectByID`, `GetQuotationsByProject`, `GetComparisonMatrix`, and `ListChatThreads` with lean column selection, joined queries, and pagination.
- Added Next.js `output: "standalone"` Dockerfile, `proxy.ts` prefetch skip + local HS256 JWT verification + 25s cookie cache, `apiRequest` 15s GET cache/deduplication, parallel fetches in `TopNav`/`reconcile`, debounced admin search, and route `loading.tsx` skeletons.
- Added Go query-count regression test (`TestQueryCounts_MainEndpointsBounded`), `BenchmarkComputeComparisonMatrix`, and CI bundle budget check (`npm run check-bundle`).

### Added — Tender Deadline & Award Workflow (Part A)
- Added UTC lifecycle fields to `ProcurementProject` (`submission_deadline`, `published_at`, `closed_at`, `awarded_quotation_id`, `awarded_at`, `award_note`, `deadline_reminder_sent_at`) and `ProjectEvent` audit log model.
- Added centralized state machine and submission guard (`backend/internal/services/tender_state.go`) with `CanTransition` and `TenderAcceptsSubmissions`.
- Enforced submission deadlines at the start of `JoinProject`, `CreateQuotation`, `UploadQuotationFile`, and `UploadQuotationBatch` (`409 DEADLINE_PASSED` / `TENDER_NOT_OPEN`).
- Added lifecycle endpoints: `POST /projects/:id/publish`, `PATCH /projects/:id/deadline`, `POST /projects/:id/close`, `POST /projects/:id/reopen`, `POST /projects/:id/award`, `GET /projects/:id/events`, and contractor-only `GET /my-bids`.
- Added idempotent 60-second background deadline job (`services.ProcessTenderDeadlines`) auto-closing expired tenders and sending `TENDER_CLOSED` and ~24h `DEADLINE_SOON` reminders.
- Added `useCountdown` hook, `DeadlineBadge`, `TenderLifecycleControls`, `TenderActivityLog`, Comparison Matrix per-vendor `Award` buttons, and Contractor `My Bids` panel with disabled upload dropzone when closed/expired.

### Added — Review Queue (Part B)
- Added `GET /api/v1/review-queue`, `GET /api/v1/review-queue/summary`, and `POST /api/v1/review-queue/actions` for Landowner/Admin roles (`403` for contractors).
- Extracted shared `services.ApplyReconciliationAction` and `services.FilterHumanVerifiedItemIDs` so `VerifyReconciliation`, `BulkVerifyReconciliations`, and `/review-queue/actions` share identical rules and re-running matching preserves human-resolved items.
- Updated `QUOTATION_NEEDS_REVIEW` notifications to link directly to `/review?quotation_id=...`.
- Added `/review` page (`ReviewQueueTable`), `TopNav` Review badge, per-tender review badges, J/K/A/D keyboard shortcuts, bulk-approve `ConfirmDialog`, `usePolling` (30s) + SSE refresh.

### Changed / Compatibility
- Legacy tender statuses `NEEDS_VERIFICATION` and `READY` are retained as constants for backward compatibility and mapped equal to `OPEN` for display only.
- Added idempotent migration `MigrateDraftTendersWithQuotations` promoting existing `DRAFT` tenders with quotations to `OPEN`, and seeded sample tenders as `OPEN` with 14–30 day UTC deadlines.
