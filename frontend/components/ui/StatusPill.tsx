'use client';

import { useI18n, type TranslationKey } from '@/lib/i18n';

interface StatusPillProps {
  status: string;
  className?: string;
}

const STATUS_STYLE: Record<string, string> = {
  OPEN: 'bg-emerald-500/15 text-emerald-300 border-emerald-500/30',
  READY: 'bg-emerald-500/15 text-emerald-300 border-emerald-500/30',
  COMPLETED: 'bg-emerald-500/15 text-emerald-300 border-emerald-500/30',
  AUTOMATCHED: 'bg-emerald-500/15 text-emerald-300 border-emerald-500/30',
  DRAFT: 'bg-slate-700/40 text-slate-300 border-slate-600/40',
  NEEDS_VERIFICATION: 'bg-amber-500/15 text-amber-300 border-amber-500/30',
  NEEDSREVIEW: 'bg-amber-500/15 text-amber-300 border-amber-500/30',
  PENDINGREVIEW: 'bg-amber-500/15 text-amber-300 border-amber-500/30',
  SUBMITTED: 'bg-emerald-500/15 text-emerald-300 border-emerald-500/30',
  UNDERREVIEW: 'bg-amber-500/15 text-amber-300 border-amber-500/30',
  NOTSELECTED: 'bg-slate-700/50 text-slate-300 border-slate-600/40',
  AWARDED: 'bg-blue-500/15 text-blue-300 border-blue-500/30',
  CLOSED: 'bg-red-500/15 text-red-300 border-red-500/30',
  DISCARDEDORUNCATALOGED: 'bg-red-500/15 text-red-300 border-red-500/30',
};

function formatStatusLabel(raw: string): string {
  const exactKey = String(raw || '').trim().toUpperCase();
  if (exactKey === 'NEEDS_VERIFICATION' || exactKey === 'READY') return 'OPEN';
  if (raw.includes('_')) {
    return raw
      .split('_')
      .filter(Boolean)
      .map((part) => part.charAt(0).toUpperCase() + part.slice(1).toLowerCase())
      .join(' ');
  }
  return raw;
}

const STATUS_KEY_MAP: Record<string, TranslationKey> = {
  OPEN: 'status.OPEN',
  READY: 'status.OPEN',
  NEEDSVERIFICATION: 'status.OPEN',
  DRAFT: 'status.DRAFT',
  CLOSED: 'status.CLOSED',
  AWARDED: 'status.AWARDED',
  COMPLETED: 'status.COMPLETED',
  SUBMITTED: 'status.SUBMITTED',
  UNDERREVIEW: 'status.UNDER_REVIEW',
  NOTSELECTED: 'status.NOT_SELECTED',
  NEEDSREVIEW: 'status.NEEDS_REVIEW',
  PENDINGREVIEW: 'status.PENDING_REVIEW',
  AUTOMATCHED: 'status.AUTO_MATCHED',
  DISCARDEDORUNCATALOGED: 'status.DISCARDED',
  CANCELLED: 'status.CANCELLED',
  CANCELED: 'status.CANCELLED',
  EXTRACTIONREVIEW: 'status.EXTRACTION_REVIEW',
  RECONCILIATIONREVIEW: 'status.RECONCILIATION_REVIEW',
  AMBIGUOUS: 'status.AMBIGUOUS',
  LOWCONFIDENCE: 'status.LOW_CONFIDENCE',
  UNMATCHED: 'status.UNMATCHED',
  MISSINGFIELDS: 'status.MISSING_FIELDS',
};

export function StatusPill({ status, className = '' }: StatusPillProps) {
  const { t } = useI18n();
  const rawLabel = formatStatusLabel(status);
  const key = String(rawLabel || '').replace(/[\s_-]+/g, '').toUpperCase();
  const translationKey = STATUS_KEY_MAP[key];
  const displayLabel = translationKey ? t(translationKey) : rawLabel;
  const style =
    STATUS_STYLE[String(rawLabel || '').trim().toUpperCase()] ||
    STATUS_STYLE[key] ||
    'bg-slate-800 text-slate-300 border-slate-700';

  return (
    <span
      className={`inline-flex items-center whitespace-nowrap rounded-md border px-2 py-0.5 text-[11px] font-semibold ${style} ${className}`}
    >
      {displayLabel}
    </span>
  );
}
