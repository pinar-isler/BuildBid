# BuildBid API Reference

All endpoints are served under `/api/v1` with cookie-based JWT authentication (`buildbid_token`) unless noted otherwise. Successful responses use the `{ "data": ..., "message": "...", "meta"?: ... }` envelope; errors use `{ "error": { "code", "message", "details"?, "request_id" } }`.

## Tender Lifecycle & Deadlines

- `POST /api/v1/projects/:id/publish` (Owner / Admin)
  - Transitions `DRAFT` -> `OPEN`. Requires at least 1 Master BOQ item and `submission_deadline` (RFC3339 UTC) at least 1 hour in the future.
  - Body: `{ "submission_deadline": "2026-07-01T12:00:00Z" }`
- `PATCH /api/v1/projects/:id/deadline` (Owner / Admin)
  - Extends `submission_deadline` on an `OPEN` tender (must be later than current deadline). Emits `DEADLINE_EXTENDED` notifications to participants.
  - Body: `{ "submission_deadline": "2026-07-10T12:00:00Z" }`
- `POST /api/v1/projects/:id/close` (Owner / Admin)
  - Transitions `OPEN` -> `CLOSED` immediately and sends `TENDER_CLOSED` notification to owner.
- `POST /api/v1/projects/:id/reopen` (Owner / Admin)
  - Transitions `CLOSED` -> `OPEN` with a new future `submission_deadline`.
  - Body: `{ "submission_deadline": "2026-07-15T12:00:00Z" }`
- `POST /api/v1/projects/:id/award` (Owner / Admin)
  - Transitions `CLOSED` -> `AWARDED` (final). Blocks with `409 REVIEW_INCOMPLETE` (with `open_review_items` count in `details`) if the selected quotation has `PendingReview`, unmatched, or `NeedsReview` items.
  - Body: `{ "quotation_id": 12, "note": "Lowest compliant bid" }`
  - Notifies the winning contractor (`QUOTATION_AWARDED`) and other submitters (`QUOTATION_NOT_SELECTED` without revealing winner or prices).
- `GET /api/v1/projects/:id/events` (Owner / Admin)
  - Returns the last 50 `ProjectEvent` records (`TENDER_PUBLISHED`, `DEADLINE_EXTENDED`, `TENDER_CLOSED`, `TENDER_REOPENED`, `TENDER_AWARDED`).

## Contractor Bids

- `GET /api/v1/my-bids` (Contractor only)
  - Query params: `state` (`SUBMITTED`, `UNDER_REVIEW`, `AWARDED`, `NOT_SELECTED`), `project_id`, `q`, `page`, `page_size` (max 50).
  - Returns only the authenticated contractor's own quotations and derived outcomes.

## Review Queue (Landowner / Admin)

- `GET /api/v1/review-queue`
  - Lists `PENDING_MATCH`, `UNMATCHED`, and `EXTRACTION_REVIEW` items across owned `OPEN` and `CLOSED` tenders.
  - Query params: `project_id`, `quotation_id`, `kind`, `vendor`, `reason` (`AMBIGUOUS`, `LOW_CONFIDENCE`, `UNMATCHED`, `MISSING_FIELDS`), `sort` (`oldest` | `confidence_asc`), `page`, `page_size` (max 100).
- `GET /api/v1/review-queue/summary`
  - Returns `{ total, by_kind, by_project }` counts for navigation and tender card badges.
- `POST /api/v1/review-queue/actions`
  - Applies up to 100 independent decisions (`approve`, `override` with `master_boq_item_id`, `discard`) using shared `services.ApplyReconciliationAction` rules.
  - Returns `{ results: [ { id, ok, error_code?, message? } ] }` without rolling back valid items when another item fails.

## Lifecycle Error Codes

- `TENDER_NOT_OPEN` (409): Submission or join attempted when tender is not `OPEN`.
- `DEADLINE_PASSED` (409): Submission or join attempted at or after `submission_deadline`.
- `INVALID_STATE_TRANSITION` (409): Disallowed tender status change.
- `REVIEW_INCOMPLETE` (409): Tender award blocked because selected quotation has open review items.
