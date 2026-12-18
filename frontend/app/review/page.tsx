'use client';

import { Suspense, useCallback, useEffect, useState } from 'react';
import { useSearchParams } from 'next/navigation';
import { Toast, type ToastVariant } from '@/components/ui';
import {
  ReviewQueueTable,
  type ReviewQueueFilters,
} from '@/components/review/ReviewQueueTable';
import { usePolling } from '@/hooks/usePolling';
import { apiRequest } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { formatAccessError, REVIEW_MESSAGES } from '@/lib/messages';
import type {
  MasterBOQItem,
  ReviewQueueActionResult,
  ReviewQueueItem,
  ReviewQueueSummary,
} from '@/lib/types';

function ReviewQueuePageInner() {
  const { t } = useI18n();
  const searchParams = useSearchParams();
  const initialProjectId = searchParams?.get('project_id') || '';
  const initialQuotationId = searchParams?.get('quotation_id') || '';

  const [items, setItems] = useState<ReviewQueueItem[]>([]);
  const [summary, setSummary] = useState<ReviewQueueSummary | null>(null);
  const [projects, setProjects] = useState<{ id: number; code: string; title: string }[]>([]);
  const [boqByProject, setBoqByProject] = useState<Record<number, MasterBOQItem[]>>({});
  const [page, setPage] = useState(1);
  const pageSize = 25;
  const [filters, setFilters] = useState<ReviewQueueFilters>({
    projectId: initialProjectId,
    vendor: '',
    reason: '',
    sort: 'oldest',
  });
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState(false);
  const [toast, setToast] = useState<{ message: string; variant: ToastVariant } | null>(null);

  const loadQueue = useCallback(async () => {
    try {
      const qs = new URLSearchParams();
      if (filters.projectId) qs.set('project_id', filters.projectId);
      if (initialQuotationId) qs.set('quotation_id', initialQuotationId);
      if (filters.vendor.trim()) qs.set('vendor', filters.vendor.trim());
      if (filters.reason) qs.set('reason', filters.reason);
      qs.set('sort', filters.sort);
      qs.set('page', String(page));
      qs.set('page_size', String(pageSize));

      const [list, sum, projRaw] = await Promise.all([
        apiRequest<ReviewQueueItem[]>(`/review-queue?${qs.toString()}`),
        apiRequest<ReviewQueueSummary>('/review-queue/summary'),
        apiRequest<Record<string, unknown>[]>('/projects'),
      ]);

      setItems(Array.isArray(list) ? list : []);
      setSummary(sum ?? null);
      if (Array.isArray(projRaw)) {
        setProjects(
          projRaw.map((p, idx) => ({
            id: Number(p.id ?? p.ID ?? idx + 1),
            code: String(p.project_id ?? p.ProjectID ?? ''),
            title: String(p.title ?? p.Title ?? ''),
          }))
        );
      }
    } catch (err) {
      setToast({
        message: formatAccessError(err, 'Unable to load review queue.'),
        variant: 'error',
      });
    } finally {
      setLoading(false);
    }
  }, [filters, initialQuotationId, page]);

  useEffect(() => {
    const timer = window.setTimeout(() => {
      void loadQueue();
    }, 0);
    const onRefresh = () => {
      void loadQueue();
    };
    window.addEventListener('notifications:refresh', onRefresh);
    return () => {
      window.clearTimeout(timer);
      window.removeEventListener('notifications:refresh', onRefresh);
    };
  }, [loadQueue]);

  usePolling(loadQueue, 30_000, true);

  const handleLoadProjectBoq = useCallback(
    async (projectId: number) => {
      if (boqByProject[projectId]) return;
      try {
        const proj = await apiRequest<{ master_boq_items?: MasterBOQItem[] }>(
          `/projects/${projectId}`
        );
        setBoqByProject((prev) => ({
          ...prev,
          [projectId]: Array.isArray(proj?.master_boq_items) ? proj.master_boq_items : [],
        }));
      } catch {
        // ignore transient error
      }
    },
    [boqByProject]
  );

  const executeActions = async (
    actions: { reconciliation_id: number; action: string; master_boq_item_id?: number }[]
  ) => {
    setBusy(true);
    try {
      const res = await apiRequest<{ results?: ReviewQueueActionResult[] }>(
        '/review-queue/actions',
        {
          method: 'POST',
          body: JSON.stringify({ actions }),
        }
      );
      const results = res?.results || [];
      const failed = results.filter((r) => !r.ok);
      if (failed.length > 0) {
        setToast({
          message: `${results.length - failed.length}/${results.length} succeeded. Error: ${failed[0].message || failed[0].error_code}`,
          variant: 'error',
        });
      } else {
        setToast({
          message: `Updated ${results.length} review item(s).`,
          variant: 'success',
        });
      }
      window.dispatchEvent(new Event('review-queue:refresh'));
      await loadQueue();
    } catch (err) {
      setToast({
        message: formatAccessError(err, 'Failed to process review action.'),
        variant: 'error',
      });
    } finally {
      setBusy(false);
    }
  };

  const totalCount = summary?.total ?? items.length;

  return (
    <main className="max-w-7xl mx-auto px-6 py-8 space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4 border-b border-slate-800 pb-6">
        <div>
          <h1 className="text-2xl font-bold text-white">
            {t('review.title')} ({totalCount})
          </h1>
          <p className="text-xs text-slate-400 mt-1">{t('review.subtitle')}</p>
        </div>

        {summary && (
          <div className="flex flex-wrap items-center gap-2 text-xs">
            <span className="rounded-lg border border-amber-500/30 bg-amber-500/10 px-2.5 py-1 text-amber-300 font-semibold">
              Pending Match: {summary.by_kind?.PENDING_MATCH ?? 0}
            </span>
            <span className="rounded-lg border border-red-500/30 bg-red-500/10 px-2.5 py-1 text-red-300 font-semibold">
              Unmatched: {summary.by_kind?.UNMATCHED ?? 0}
            </span>
            <span className="rounded-lg border border-blue-500/30 bg-blue-500/10 px-2.5 py-1 text-blue-300 font-semibold">
              Extraction Review: {summary.by_kind?.EXTRACTION_REVIEW ?? 0}
            </span>
          </div>
        )}
      </div>

      <ReviewQueueTable
        items={items}
        total={totalCount}
        page={page}
        pageSize={pageSize}
        filters={filters}
        projects={projects}
        boqByProject={boqByProject}
        loading={loading}
        busy={busy}
        onFiltersChange={(next) => {
          setPage(1);
          setFilters(next);
        }}
        onPageChange={setPage}
        onLoadProjectBoq={(pid) => void handleLoadProjectBoq(pid)}
        onAction={(recId, action, boqId) =>
          executeActions([
            {
              reconciliation_id: recId,
              action,
              ...(boqId ? { master_boq_item_id: boqId } : {}),
            },
          ])
        }
        onBulkApprove={(recIds) =>
          executeActions(recIds.map((id) => ({ reconciliation_id: id, action: 'approve' })))
        }
      />

      <Toast
        message={toast?.message ?? null}
        variant={toast?.variant ?? 'info'}
        onDismiss={() => setToast(null)}
      />
    </main>
  );
}

export default function ReviewQueuePage() {
  return (
    <Suspense
      fallback={
        <main className="max-w-7xl mx-auto px-6 py-12 text-slate-400 text-sm">
          Loading review queue...
        </main>
      }
    >
      <ReviewQueuePageInner />
    </Suspense>
  );
}
