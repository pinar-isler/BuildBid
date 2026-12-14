import type { ApiError } from '@/lib/api';

export const ALLOWED_QUOTATION_EXTENSIONS = ['.pdf', '.png', '.jpg', '.jpeg', '.csv'] as const;
export const ALLOWED_BOQ_EXTENSIONS = ['.csv'] as const;
export const MAX_UPLOAD_BYTES = 25 * 1024 * 1024;

export const TENDER_MESSAGES = {
  submissionClosedOrExpired:
    'Submissions are closed for this tender because it is not open or the deadline has passed.',
  publishTitle: 'Publish Tender',
  extendTitle: 'Extend Submission Deadline',
  closeTitle: 'Close Tender Now',
  closeConfirm: 'Close this tender now? Contractors will no longer be able to submit quotations.',
  reopenTitle: 'Reopen Tender',
  awardTitle: 'Award Tender',
  awardConfirm: 'Award this tender to the selected vendor? This action is final.',
  myBidsEmpty: 'You have not submitted any bids yet.',
  activityEmpty: 'No lifecycle events recorded yet.',
} as const;

export const REVIEW_MESSAGES = {
  title: 'Review Queue',
  subtitle: 'Resolve ambiguous matches, unmatched lines, and quotations needing extraction review.',
  allCaughtUpTitle: 'All caught up',
  allCaughtUpBody: 'No pending review items remain across your open and closed tenders.',
  bulkApproveTitle: 'Bulk Approve Selected Matches',
  shortcutsHint: 'Shortcuts: J / K to move row · A to approve · D to discard',
} as const;

export function formatAccessError(err: unknown, fallback: string): string {
  const status = (err as ApiError | undefined)?.status;
  if (status === 401) return 'Session expired or unauthenticated. Please sign in again.';
  if (status === 403) return 'You do not have permission to perform this action on this project.';
  return err instanceof Error ? err.message : fallback;
}

export function validateUploadFile(
  file: File,
  allowedExtensions: readonly string[] = ALLOWED_QUOTATION_EXTENSIONS,
  maxBytes = MAX_UPLOAD_BYTES
): string | null {
  if (!file || file.size <= 0) {
    return `"${file?.name || 'file'}" is empty.`;
  }
  if (file.size > maxBytes) {
    return `"${file.name}" exceeds the ${Math.round(maxBytes / (1024 * 1024))} MB size limit.`;
  }
  const lower = file.name.toLowerCase();
  const hasAllowedExt = allowedExtensions.some((ext) => lower.endsWith(ext));
  if (!hasAllowedExt) {
    return `"${file.name}" has an unsupported format. Allowed: ${allowedExtensions.join(', ')}.`;
  }
  return null;
}
