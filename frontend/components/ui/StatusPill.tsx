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

export function StatusPill({ status, className = '' }: StatusPillProps) {
  const displayLabel = formatStatusLabel(status);
  const key = String(displayLabel || '').replace(/[\s_-]+/g, '').toUpperCase();
  const style =
    STATUS_STYLE[String(displayLabel || '').trim().toUpperCase()] ||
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
