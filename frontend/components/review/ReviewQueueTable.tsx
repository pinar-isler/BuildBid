'use client';

import Link from 'next/link';
import { useEffect, useState } from 'react';
import { Button, ConfirmDialog, EmptyState, StatusPill } from '@/components/ui';
import { formatMoneyFromMinor } from '@/lib/format';
import { useI18n } from '@/lib/i18n';
import type { MasterBOQItem, ReviewQueueItem } from '@/lib/types';

export interface ReviewQueueFilters {
  projectId: string;
  vendor: string;
  reason: string;
  sort: 'oldest' | 'confidence_asc';
}

interface ReviewQueueTableProps {
  items: ReviewQueueItem[];
  total: number;
  page: number;
  pageSize: number;
  filters: ReviewQueueFilters;
  projects: { id: number; code: string; title: string }[];
  boqByProject: Record<number, MasterBOQItem[]>;
  loading: boolean;
  busy: boolean;
  onFiltersChange: (next: ReviewQueueFilters) => void;
  onPageChange: (nextPage: number) => void;
  onLoadProjectBoq: (projectId: number) => void;
  onAction: (
    reconciliationId: number,
    action: 'approve' | 'override' | 'discard',
    masterBoqItemId?: number
  ) => Promise<void> | void;
  onBulkApprove: (reconciliationIds: number[]) => Promise<void> | void;
}

export function ReviewQueueTable({
  items,
  total,
  page,
  pageSize,
  filters,
  projects,
  boqByProject,
  loading,
  busy,
  onFiltersChange,
  onPageChange,
  onLoadProjectBoq,
  onAction,
  onBulkApprove,
}: ReviewQueueTableProps) {
  const { t } = useI18n();
  const [selectedIds, setSelectedIds] = useState<number[]>([]);
  const [activeIndex, setActiveIndex] = useState<number>(0);
  const [overrideOpenId, setOverrideOpenId] = useState<number | null>(null);
  const [boqSearch, setBoqSearch] = useState('');
  const [selectedBoqId, setSelectedBoqId] = useState<number>(0);
  const [bulkConfirmOpen, setBulkConfirmOpen] = useState(false);

  const approvableIds = items
    .filter((it) => it.reconciliation_id && it.suggested_boq)
    .map((it) => Number(it.reconciliation_id));

  const selectedApprovable = selectedIds.filter((id) => approvableIds.includes(id));

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      const tag = (e.target as HTMLElement | null)?.tagName;
      if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return;
      if (items.length === 0 || busy) return;

      const key = e.key.toLowerCase();
      if (key === 'j') {
        e.preventDefault();
        setActiveIndex((prev) => Math.min(items.length - 1, prev + 1));
      } else if (key === 'k') {
        e.preventDefault();
        setActiveIndex((prev) => Math.max(0, prev - 1));
      } else if (key === 'a') {
        const current = items[activeIndex];
        if (current?.reconciliation_id && current.suggested_boq) {
          e.preventDefault();
          void onAction(current.reconciliation_id, 'approve');
        }
      } else if (key === 'd') {
        const current = items[activeIndex];
        if (current?.reconciliation_id) {
          e.preventDefault();
          void onAction(current.reconciliation_id, 'discard');
        }
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [items, activeIndex, busy, onAction]);

  const toggleSelect = (recId: number) => {
    setSelectedIds((prev) =>
      prev.includes(recId) ? prev.filter((id) => id !== recId) : [...prev, recId]
    );
  };

  const toggleSelectAll = () => {
    if (selectedApprovable.length === approvableIds.length && approvableIds.length > 0) {
      setSelectedIds([]);
    } else {
      setSelectedIds(approvableIds);
    }
  };

  const totalPages = Math.max(1, Math.ceil(total / pageSize));

  return (
    <div className="space-y-4">
      <div className="rounded-2xl border border-slate-800 bg-slate-900 p-4 flex flex-wrap items-end gap-3 justify-between">
        <div className="flex flex-wrap items-end gap-3">
          <div>
            <label className="block text-[11px] text-slate-400 mb-1">{t('review.tender')}</label>
            <select
              aria-label={t('review.tender')}
              value={filters.projectId}
              onChange={(e) => onFiltersChange({ ...filters, projectId: e.target.value })}
              className="rounded-xl border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white"
            >
              <option value="">{t('review.allTenders')}</option>
              {projects.map((p) => (
                <option key={p.id} value={String(p.id)}>
                  {p.code} — {p.title}
                </option>
              ))}
            </select>
          </div>

          <div>
            <label className="block text-[11px] text-slate-400 mb-1">{t('review.vendor')}</label>
            <input
              type="text"
              aria-label={t('review.vendor')}
              value={filters.vendor}
              onChange={(e) => onFiltersChange({ ...filters, vendor: e.target.value })}
              placeholder={t('review.searchVendor')}
              className="rounded-xl border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white placeholder-slate-500"
            />
          </div>

          <div>
            <label className="block text-[11px] text-slate-400 mb-1">{t('review.reason')}</label>
            <select
              aria-label={t('review.reason')}
              value={filters.reason}
              onChange={(e) => onFiltersChange({ ...filters, reason: e.target.value })}
              className="rounded-xl border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white"
            >
              <option value="">{t('review.allReasons')}</option>
              <option value="AMBIGUOUS">{t('review.reasonAmbiguous')}</option>
              <option value="LOW_CONFIDENCE">{t('review.reasonLowConfidence')}</option>
              <option value="UNMATCHED">{t('review.reasonUnmatched')}</option>
              <option value="MISSING_FIELDS">{t('review.reasonMissingFields')}</option>
            </select>
          </div>

          <div>
            <label className="block text-[11px] text-slate-400 mb-1">{t('review.sort')}</label>
            <select
              aria-label={t('review.sort')}
              value={filters.sort}
              onChange={(e) =>
                onFiltersChange({
                  ...filters,
                  sort: e.target.value === 'confidence_asc' ? 'confidence_asc' : 'oldest',
                })
              }
              className="rounded-xl border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white"
            >
              <option value="oldest">{t('review.sortOldest')}</option>
              <option value="confidence_asc">{t('review.sortLowestConf')}</option>
            </select>
          </div>
        </div>

        <div className="flex items-center gap-2">
          {approvableIds.length > 0 && (
            <Button type="button" variant="secondary" size="sm" onClick={toggleSelectAll}>
              {selectedApprovable.length === approvableIds.length ? t('review.deselectAll') : t('review.selectAll')}
            </Button>
          )}
          <Button
            type="button"
            variant="primary"
            size="sm"
            disabled={selectedApprovable.length === 0 || busy}
            onClick={() => setBulkConfirmOpen(true)}
          >
            {t('review.bulkApprove', { count: selectedApprovable.length })}
          </Button>
        </div>
      </div>

      <p className="text-[11px] text-slate-500">{t('review.shortcutsHint')}</p>

      {loading ? (
        <div className="rounded-2xl border border-slate-800 bg-slate-900 p-8 text-center text-sm text-slate-400">
          {t('review.loading')}
        </div>
      ) : items.length === 0 ? (
        <EmptyState
          title={t('review.allCaughtUpTitle')}
          description={t('review.allCaughtUpBody')}
        />
      ) : (
        <div className="space-y-3">
          {items.map((item, idx) => {
            const recId = item.reconciliation_id ?? null;
            const isSelected = recId !== null && selectedIds.includes(recId);
            const isActive = idx === activeIndex;
            const projectBoq = boqByProject[item.project.id] || [];
            const filteredBoq = projectBoq.filter((b) =>
              `${b.item_code} ${b.description}`.toLowerCase().includes(boqSearch.toLowerCase())
            );

            return (
              <div
                key={item.id}
                onClick={() => setActiveIndex(idx)}
                className={`rounded-2xl border p-4 transition space-y-3 ${
                  isActive
                    ? 'border-amber-500/50 bg-slate-900'
                    : 'border-slate-800 bg-slate-900/80 hover:border-slate-700'
                }`}
              >
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex flex-wrap items-center gap-2">
                    {recId !== null && item.suggested_boq && (
                      <input
                        type="checkbox"
                        aria-label={`Select ${item.vendor_line?.description || item.id}`}
                        checked={isSelected}
                        onChange={() => toggleSelect(recId)}
                        className="h-4 w-4 rounded border-slate-600 bg-slate-950"
                      />
                    )}
                    <span className="font-mono text-xs font-semibold text-amber-300">
                      {item.project.code}
                    </span>
                    <span className="text-xs text-slate-300 font-medium">
                      {item.quotation.vendor_name}
                    </span>
                    <StatusPill status={item.kind} />
                    <StatusPill status={item.reason} />
                    {item.confidence != null && (
                      <span className="text-[11px] font-mono text-slate-400">
                        {t('review.conf', { pct: (item.confidence <= 1 ? item.confidence * 100 : item.confidence).toFixed(0) })}
                      </span>
                    )}
                    {item.price_diff_percent != null && (
                      <span
                        className={`text-[11px] font-mono font-semibold ${
                          item.price_diff_percent > 10
                            ? 'text-red-400'
                            : item.price_diff_percent < -5
                            ? 'text-emerald-400'
                            : 'text-slate-300'
                        }`}
                      >
                        {t('review.vsBoq', {
                          pct:
                            item.price_diff_percent > 0
                              ? `+${item.price_diff_percent.toFixed(1)}`
                              : item.price_diff_percent.toFixed(1),
                        })}
                      </span>
                    )}
                  </div>

                  <div className="flex flex-wrap items-center gap-2">
                    {item.kind === 'EXTRACTION_REVIEW' ? (
                      <Link
                        href={`/workspace/${item.project.id}`}
                        className="rounded-lg border border-amber-500/40 bg-amber-500/10 px-3 py-1.5 text-xs font-semibold text-amber-300 hover:bg-amber-500/20"
                      >
                        {t('review.inspectQuotation')}
                      </Link>
                    ) : recId !== null ? (
                      <>
                        {item.suggested_boq && (
                          <Button
                            type="button"
                            variant="primary"
                            size="sm"
                            disabled={busy}
                            onClick={() => void onAction(recId, 'approve')}
                          >
                            {t('review.approve')}
                          </Button>
                        )}
                        <Button
                          type="button"
                          variant="secondary"
                          size="sm"
                          disabled={busy}
                          onClick={() => {
                            onLoadProjectBoq(item.project.id);
                            setOverrideOpenId(overrideOpenId === recId ? null : recId);
                            setSelectedBoqId(item.suggested_boq?.id ?? 0);
                            setBoqSearch('');
                          }}
                        >
                          {t('review.override')}
                        </Button>
                        <Button
                          type="button"
                          variant="danger"
                          size="sm"
                          disabled={busy}
                          onClick={() => void onAction(recId, 'discard')}
                        >
                          {t('review.discard')}
                        </Button>
                      </>
                    ) : (
                      <Link
                        href={`/reconcile/${item.quotation.id}`}
                        className="rounded-lg border border-slate-700 bg-slate-800 px-3 py-1.5 text-xs font-semibold text-slate-200 hover:bg-slate-700"
                      >
                        {t('review.runMatcher')}
                      </Link>
                    )}
                  </div>
                </div>

                {item.kind === 'EXTRACTION_REVIEW' ? (
                  <div className="rounded-xl border border-amber-500/30 bg-amber-950/20 p-3 text-xs text-amber-200">
                    {t('review.extractionNotice')}{' '}
                    <span className="font-mono">
                      {(item.unavailable_fields || ['line_items_or_totals']).join(', ')}
                    </span>
                  </div>
                ) : (
                  <div className="grid gap-3 md:grid-cols-2">
                    <div className="rounded-xl border border-slate-800 bg-slate-950/70 p-3 space-y-1">
                      <div className="text-[10px] font-semibold uppercase tracking-wider text-slate-400">
                        {t('review.vendorLine')}
                      </div>
                      <p className="text-sm font-medium text-white">
                        {item.vendor_line?.description}
                      </p>
                      <p className="text-xs text-slate-400 font-mono">
                        {t('review.qtyLabel')}: {item.vendor_line?.quantity} {item.vendor_line?.unit} • {t('review.unitPriceLabel')}:{' '}
                        {formatMoneyFromMinor(
                          item.vendor_line?.unit_price_minor ?? 0,
                          item.quotation.currency
                        )}
                      </p>
                    </div>

                    <div className="rounded-xl border border-slate-800 bg-slate-950/70 p-3 space-y-1">
                      <div className="text-[10px] font-semibold uppercase tracking-wider text-slate-400">
                        {t('review.suggestedBoq')}
                      </div>
                      {item.suggested_boq ? (
                        <>
                          <p className="text-sm font-medium text-emerald-300">
                            <span className="font-mono">{item.suggested_boq.code}</span> —{' '}
                            {item.suggested_boq.description}
                          </p>
                          <p className="text-xs text-slate-400 font-mono">
                            {t('review.unitLabel')}: {item.suggested_boq.unit} • {t('review.estPriceLabel')}:{' '}
                            {formatMoneyFromMinor(
                              item.suggested_boq.estimated_unit_price_minor,
                              item.quotation.currency
                            )}
                          </p>
                        </>
                      ) : (
                        <p className="text-xs text-slate-500 italic">
                          {t('review.noSuggestion')}
                        </p>
                      )}
                    </div>
                  </div>
                )}

                {recId !== null && overrideOpenId === recId && (
                  <div className="rounded-xl border border-slate-700 bg-slate-950 p-3 space-y-2">
                    <input
                      type="text"
                      value={boqSearch}
                      onChange={(e) => setBoqSearch(e.target.value)}
                      placeholder={t('review.searchBoqPlaceholder')}
                      className="w-full rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs text-white"
                    />
                    <div className="flex flex-wrap items-center gap-2">
                      <select
                        value={selectedBoqId}
                        onChange={(e) => setSelectedBoqId(Number(e.target.value))}
                        className="flex-1 rounded-lg border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs text-white"
                      >
                        <option value={0}>{t('review.selectBoqPlaceholder')}</option>
                        {filteredBoq.map((b) => (
                          <option key={b.id} value={b.id}>
                            {b.item_code} — {b.description} ({b.unit_of_measure})
                          </option>
                        ))}
                      </select>
                      <Button
                        type="button"
                        variant="primary"
                        size="sm"
                        disabled={!selectedBoqId || busy}
                        onClick={async () => {
                          await onAction(recId, 'override', selectedBoqId);
                          setOverrideOpenId(null);
                        }}
                      >
                        {t('review.applyOverride')}
                      </Button>
                    </div>
                  </div>
                )}
              </div>
            );
          })}
        </div>
      )}

      {totalPages > 1 && (
        <div className="flex items-center justify-between pt-2 text-xs text-slate-400">
          <span>
            {t('review.pageOf', { page, totalPages, total })}
          </span>
          <div className="flex gap-2">
            <Button
              type="button"
              variant="secondary"
              size="sm"
              disabled={page <= 1}
              onClick={() => onPageChange(page - 1)}
            >
              {t('review.previous')}
            </Button>
            <Button
              type="button"
              variant="secondary"
              size="sm"
              disabled={page >= totalPages}
              onClick={() => onPageChange(page + 1)}
            >
              {t('review.next')}
            </Button>
          </div>
        </div>
      )}

      <ConfirmDialog
        open={bulkConfirmOpen}
        title={t('review.bulkApproveTitle')}
        description={t('review.bulkApproveDesc', { count: selectedApprovable.length })}
        confirmLabel={t('review.bulkApproveConfirm', { count: selectedApprovable.length })}
        busy={busy}
        onConfirm={async () => {
          await onBulkApprove(selectedApprovable);
          setSelectedIds([]);
          setBulkConfirmOpen(false);
        }}
        onCancel={() => !busy && setBulkConfirmOpen(false)}
      />
    </div>
  );
}
