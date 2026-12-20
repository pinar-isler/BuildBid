'use client';

import { useCallback, useEffect, useState } from 'react';
import { Card, EmptyState, StatusPill } from '@/components/ui';
import { DeadlineBadge } from '@/components/ui/DeadlineBadge';
import { apiRequest } from '@/lib/api';
import { formatMoneyFromMinor } from '@/lib/format';
import { useI18n, type TranslationKey } from '@/lib/i18n';
import { TENDER_MESSAGES } from '@/lib/messages';
import type { MyBidItem } from '@/lib/types';

const STATE_FILTERS: Array<{ value: string; labelKey: TranslationKey }> = [
  { value: '', labelKey: 'bids.filterAll' },
  { value: 'SUBMITTED', labelKey: 'bids.filterSubmitted' },
  { value: 'UNDER_REVIEW', labelKey: 'bids.filterUnderReview' },
  { value: 'AWARDED', labelKey: 'bids.filterAwarded' },
  { value: 'NOT_SELECTED', labelKey: 'bids.filterNotSelected' },
];

interface ReceiptInfo {
  quotation_id: string;
  vendor_name?: string;
  project_id?: number;
  version?: number;
  bid_status?: string;
  submitted_at?: string;
  line_count: number;
  total_minor?: number;
  validity_days?: number;
  delivery_days?: number;
  receipt_sha256: string;
  generated_at_utc?: string;
}

function csvCell(val: unknown): string {
  const s = String(val ?? '');
  return `"${s.replaceAll('"', '""')}"`;
}

function downloadReceiptCSV(rec: ReceiptInfo) {
  const rows: Array<[string, unknown]> = [
    ['Field', 'Value'],
    ['Quotation Reference', rec.quotation_id],
    ['Vendor Name', rec.vendor_name ?? ''],
    ['Tender Project ID', rec.project_id ?? ''],
    ['Version', rec.version ?? 1],
    ['Bid Status', rec.bid_status ?? ''],
    ['Line Items', rec.line_count],
    ['Total (Minor Units)', rec.total_minor ?? ''],
    ['Validity (Days)', rec.validity_days ?? ''],
    ['Delivery (Days)', rec.delivery_days ?? ''],
    ['Submitted At', rec.submitted_at ?? ''],
    ['Receipt Generated At (UTC)', rec.generated_at_utc ?? new Date().toISOString()],
    ['SHA-256 Fingerprint', rec.receipt_sha256],
  ];
  const csv = rows.map(([k, v]) => `${csvCell(k)},${csvCell(v)}`).join('\r\n');
  const blob = new Blob([csv], { type: 'text/csv;charset=utf-8;' });
  const url = URL.createObjectURL(blob);
  const a = document.createElement('a');
  a.href = url;
  a.download = `receipt-${rec.quotation_id}.csv`;
  document.body.appendChild(a);
  a.click();
  document.body.removeChild(a);
  URL.revokeObjectURL(url);
}

export function MyBidsPanel() {
  const { t } = useI18n();
  const [bids, setBids] = useState<MyBidItem[]>([]);
  const [stateFilter, setStateFilter] = useState<string>('');
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [withdrawingId, setWithdrawingId] = useState<number | null>(null);
  const [receiptInfo, setReceiptInfo] = useState<ReceiptInfo | null>(null);

  const loadBids = useCallback(async () => {
    setLoading(true);
    setError(null);
    try {
      const qs = stateFilter ? `?state=${encodeURIComponent(stateFilter)}` : '';
      const list = await apiRequest<MyBidItem[]>(`/my-bids${qs}`);
      setBids(Array.isArray(list) ? list : []);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Unable to load your bids.');
    } finally {
      setLoading(false);
    }
  }, [stateFilter]);

  const handleWithdraw = async (quotationId: number) => {
    setWithdrawingId(quotationId);
    setError(null);
    try {
      await apiRequest(`/quotations/${quotationId}/withdraw`, { method: 'POST' });
      setBids((prev) => prev.filter((b) => b.quotation_id !== quotationId));
      await loadBids();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Unable to withdraw quotation.');
    } finally {
      setWithdrawingId(null);
    }
  };

  const handleViewReceipt = async (quotationId: number) => {
    setError(null);
    try {
      const rec = await apiRequest<ReceiptInfo>(`/quotations/${quotationId}/receipt`);
      setReceiptInfo(rec);
      downloadReceiptCSV(rec);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Unable to load submission receipt.');
    }
  };

  useEffect(() => {
    const timer = window.setTimeout(() => {
      void loadBids();
    }, 0);
    return () => window.clearTimeout(timer);
  }, [loadBids]);

  return (
    <Card className="p-6 space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-800 pb-4">
        <div>
          <h2 className="text-lg font-bold text-white">{t('contractor.myBids')}</h2>
          <p className="text-xs text-slate-400">
            {t('bids.subtitle')}
          </p>
        </div>

        <div className="flex flex-wrap gap-1.5">
          {STATE_FILTERS.map((st) => (
            <button
              key={st.value || 'ALL'}
              type="button"
              onClick={() => setStateFilter(st.value)}
              className={`rounded-lg px-2.5 py-1 text-xs font-semibold transition ${
                stateFilter === st.value
                  ? 'bg-amber-500 text-slate-950'
                  : 'border border-slate-700 bg-slate-900 text-slate-300 hover:bg-slate-800'
              }`}
            >
              {t(st.labelKey)}
            </button>
          ))}
        </div>
      </div>

      {error && (
        <div className="rounded-xl border border-red-500/40 bg-red-950/50 px-4 py-3 text-sm text-red-200">
          {error}
        </div>
      )}

      {receiptInfo && (
        <div className="rounded-xl border border-emerald-500/40 bg-emerald-950/30 px-4 py-3 text-xs text-emerald-100 flex flex-wrap items-center justify-between gap-2">
          <div className="min-w-0">
            <p className="font-semibold">Receipt: {receiptInfo.quotation_id} ({receiptInfo.line_count} lines)</p>
            <p className="font-mono text-[10px] text-emerald-300 break-all">
              SHA-256: {receiptInfo.receipt_sha256}
            </p>
          </div>
          <div className="flex items-center gap-3 shrink-0">
            <button
              type="button"
              onClick={() => downloadReceiptCSV(receiptInfo)}
              className="rounded-lg border border-emerald-400/50 bg-emerald-500/15 hover:bg-emerald-500/25 px-2.5 py-1 text-[11px] font-semibold text-emerald-200 transition"
            >
              Download CSV
            </button>
            <button
              type="button"
              onClick={() => setReceiptInfo(null)}
              className="text-emerald-300 hover:text-white underline text-[11px]"
            >
              Dismiss
            </button>
          </div>
        </div>
      )}

      {loading ? (
        <p className="text-xs text-slate-400">{t('bids.loading')}</p>
      ) : bids.length === 0 ? (
        <EmptyState title={t('bids.empty')} description={TENDER_MESSAGES.myBidsEmpty} />
      ) : (
        <div className="space-y-3">
          {bids.map((b) => (
            <div
              key={b.quotation_id}
              className="rounded-xl border border-slate-800 bg-slate-950/70 p-4 flex flex-wrap items-center justify-between gap-4"
            >
              <div className="space-y-1 min-w-0">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-mono text-xs font-semibold text-amber-300">
                    {b.project_code}
                  </span>
                  <StatusPill status={b.state} />
                  <StatusPill status={b.extraction_status} />
                  <DeadlineBadge deadline={b.submission_deadline} status={b.tender_status} />
                </div>
                <p className="text-sm font-semibold text-white truncate">{b.project_title}</p>
                <p className="text-[11px] text-slate-400">
                  Quotation {b.quotation_code} • Submitted {new Date(b.submitted_at).toLocaleString()}
                </p>
              </div>
              <div className="text-right space-y-1.5">
                <div className="text-sm font-mono font-bold text-white">
                  {formatMoneyFromMinor(b.total_quoted_amount, b.currency)}
                </div>
                <div className="flex items-center justify-end gap-2">
                  <button
                    type="button"
                    onClick={() => void handleViewReceipt(b.quotation_id)}
                    className="text-[11px] text-amber-400 hover:text-amber-300 underline"
                  >
                    {t('bids.receipt')}
                  </button>
                  {b.state === 'SUBMITTED' && b.tender_status === 'OPEN' && (
                    <button
                      type="button"
                      disabled={withdrawingId === b.quotation_id}
                      onClick={() => void handleWithdraw(b.quotation_id)}
                      className="text-[11px] text-red-400 hover:text-red-300 underline disabled:opacity-50"
                    >
                      {withdrawingId === b.quotation_id ? t('bids.withdrawing') : t('bids.withdraw')}
                    </button>
                  )}
                </div>
              </div>
            </div>
          ))}
        </div>
      )}
    </Card>
  );
}
