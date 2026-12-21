'use client';

import Link from 'next/link';
import { useState } from 'react';
import { ButtonSpinner, Card } from '@/components/ui';
import { prefetchApi } from '@/lib/api';
import { formatMoneyFromMinor } from '@/lib/format';
import { useI18n } from '@/lib/i18n';
import type { VendorQuotation } from '@/lib/types';

interface QuotationListSectionProps {
  title: string;
  subtitle: React.ReactNode;
  emptyText: string;
  source: 'owner' | 'contractor';
  quotations: VendorQuotation[];
  currency: string;
  reconcilingId: number | null;
  deletingQuoteId: number | null;
  headerAction?: React.ReactNode;
  onRunReconcile: (quotationId: number) => void;
  onDeleteQuotation: (quotationId: number) => Promise<void>;
}

export function QuotationListSection({
  title,
  subtitle,
  emptyText,
  source,
  quotations,
  currency,
  reconcilingId,
  deletingQuoteId,
  headerAction,
  onRunReconcile,
  onDeleteQuotation,
}: QuotationListSectionProps) {
  const { t } = useI18n();
  const [confirmDeleteQuoteId, setConfirmDeleteQuoteId] = useState<number | null>(null);

  return (
    <Card className="p-6 space-y-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div>
          <h2 className="text-base font-bold text-white">
            {title} ({quotations.length})
          </h2>
          <p className="text-xs text-slate-400">{subtitle}</p>
        </div>
        {headerAction}
      </div>

      {quotations.length === 0 ? (
        <p className="text-sm text-slate-400 py-4">{emptyText}</p>
      ) : (
        <div className="divide-y divide-slate-800">
          {quotations.map((q) => {
            const hasAggregates = typeof q.item_count === 'number';
            const lineItemCount = hasAggregates ? (q.item_count ?? 0) : q.quotation_items.length;
            const reconciledCount = hasAggregates
              ? (q.reconciled_count ?? 0)
              : q.quotation_items.filter((item) => item.match_status !== null).length;
            const pendingCount = hasAggregates
              ? (q.pending_count ?? 0)
              : q.quotation_items.filter((item) => item.match_status === 'PendingReview').length;

            const hasAnyRecord = reconciledCount > 0;
            const isMatched =
              lineItemCount > 0 && reconciledCount === lineItemCount && pendingCount === 0;
            const hasPendingReview = hasAnyRecord && pendingCount > 0;

            return (
              <div
                key={q.id}
                className="py-3.5 flex flex-wrap items-center justify-between gap-4"
              >
                <div>
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="font-semibold text-sm text-white">{q.vendor_name}</span>
                    <span className="font-mono text-xs text-slate-400">{q.quotation_id}</span>
                    <span
                      className={`rounded px-2 py-0.5 text-[11px] font-medium ${
                        source === 'owner'
                          ? 'bg-amber-500/15 border border-amber-500/30 text-amber-300'
                          : 'bg-blue-500/15 border border-blue-500/30 text-blue-300'
                      }`}
                    >
                      {source === 'owner' ? t('ws.uploadedByOwner') : t('ws.submittedByContractor')}
                    </span>
                    {source === 'contractor' && q.submitted_by_username && (
                      <span className="rounded bg-slate-800 border border-slate-700 px-2 py-0.5 text-[11px] text-blue-200">
                        @{q.submitted_by_username}
                      </span>
                    )}
                    <span className="rounded bg-slate-800 px-2 py-0.5 text-[11px] text-slate-300">
                      {q.extraction_status}
                    </span>
                    {isMatched && (
                      <span className="rounded bg-emerald-500/15 border border-emerald-500/30 px-2 py-0.5 text-[11px] font-medium text-emerald-300">
                        {t('ws.smartMatched')}
                      </span>
                    )}
                    {hasPendingReview && (
                      <span className="rounded bg-amber-500/15 border border-amber-500/30 px-2 py-0.5 text-[11px] font-medium text-amber-300">
                        {t('ws.pendingReview')}
                      </span>
                    )}
                  </div>
                  <p className="text-xs text-slate-400 mt-0.5">
                    {t('ws.lineItems', { count: lineItemCount })} · {t('common.total')}:{' '}
                    <span className="font-mono text-slate-200">
                      {formatMoneyFromMinor(q.total_quoted_amount, currency)}
                    </span>
                  </p>
                </div>

                <div className="flex items-center gap-2">
                  <button
                    type="button"
                    onClick={() => onRunReconcile(q.id)}
                    disabled={reconcilingId === q.id}
                    aria-busy={reconcilingId === q.id || undefined}
                    className={`inline-flex items-center justify-center rounded-xl disabled:opacity-50 px-4 py-2 text-xs font-semibold transition ${
                      isMatched
                        ? 'border border-emerald-500/40 bg-emerald-950/40 hover:bg-emerald-900/50 text-emerald-200'
                        : 'bg-emerald-600 hover:bg-emerald-500 text-white'
                    }`}
                  >
                    {reconcilingId === q.id ? (
                      <ButtonSpinner />
                    ) : isMatched ? (
                      t('ws.rerunSmartMatch')
                    ) : (
                      t('quote.runSmartMatch')
                    )}
                  </button>
                  <Link
                    href={`/reconcile/${q.id}`}
                    onMouseEnter={() => prefetchApi(`/quotations/${q.id}`)}
                    onFocus={() => prefetchApi(`/quotations/${q.id}`)}
                    className="rounded-xl border border-slate-700 bg-slate-950 hover:bg-slate-800 px-3.5 py-2 text-xs font-medium text-slate-200 transition"
                  >
                    {t('common.inspect')}
                  </Link>
                  {confirmDeleteQuoteId === q.id ? (
                    <div className="inline-flex items-center gap-1.5 rounded-xl border border-red-500/40 bg-red-950/60 px-2.5 py-1.5">
                      <button
                        type="button"
                        onClick={async () => {
                          await onDeleteQuotation(q.id);
                          setConfirmDeleteQuoteId(null);
                        }}
                        disabled={deletingQuoteId === q.id}
                        aria-busy={deletingQuoteId === q.id || undefined}
                        className="inline-flex items-center justify-center rounded-lg bg-red-600 hover:bg-red-500 disabled:opacity-50 px-2.5 py-1 text-[11px] font-semibold text-white"
                      >
                        {deletingQuoteId === q.id ? <ButtonSpinner className="h-3 w-3" /> : t('lifecycle.confirm')}
                      </button>
                      <button
                        type="button"
                        onClick={() => setConfirmDeleteQuoteId(null)}
                        disabled={deletingQuoteId === q.id}
                        className="rounded-lg bg-slate-800 hover:bg-slate-700 px-2 py-1 text-[11px] text-slate-200"
                      >
                        {t('common.cancel')}
                      </button>
                    </div>
                  ) : (
                    <button
                      type="button"
                      onClick={() => setConfirmDeleteQuoteId(q.id)}
                      className="rounded-xl border border-red-500/40 bg-red-950/40 hover:bg-red-900/50 px-3 py-2 text-xs font-semibold text-red-200 transition"
                    >
                      {t('common.remove')}
                    </button>
                  )}
                </div>
              </div>
            );
          })}
        </div>
      )}
    </Card>
  );
}
