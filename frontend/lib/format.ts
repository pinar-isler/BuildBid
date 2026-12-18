export function getCurrencySymbol(currency: string): string {
  switch (String(currency || '').toUpperCase()) {
    case 'USD':
      return '$';
    case 'EUR':
      return '\u20AC';
    default:
      return '\u20BA';
  }
}

export function formatMoneyFromMinor(minorUnits: number, currency = 'TRY'): string {
  const symbol = getCurrencySymbol(currency);
  const major = (Number(minorUnits) || 0) / 100;
  return `${symbol}${major.toLocaleString(undefined, {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  })}`;
}

export function formatMoneyMajor(majorAmount: number, currency = 'TRY'): string {
  const symbol = getCurrencySymbol(currency);
  return `${symbol}${(Number(majorAmount) || 0).toLocaleString(undefined, {
    minimumFractionDigits: 2,
    maximumFractionDigits: 2,
  })}`;
}

export function formatTime(iso?: string): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  return d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
}

export function formatDate(iso?: string): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  return d.toLocaleDateString();
}

export function formatRelativeTime(iso?: string): string {
  if (!iso) return 'Recently';
  const ts = Date.parse(iso);
  if (Number.isNaN(ts)) return 'Recently';
  const diffSec = Math.max(0, Math.floor((Date.now() - ts) / 1000));
  if (diffSec < 60) return 'Just now';
  if (diffSec < 3600) return `${Math.floor(diffSec / 60)}m ago`;
  if (diffSec < 86400) return `${Math.floor(diffSec / 3600)}h ago`;
  return `${Math.floor(diffSec / 86400)}d ago`;
}
