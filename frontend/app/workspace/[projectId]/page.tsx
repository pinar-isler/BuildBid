'use client';

import dynamic from 'next/dynamic';
import Link from 'next/link';
import { useParams, useRouter } from 'next/navigation';
import { useCallback, useEffect, useState } from 'react';
import { ButtonSpinner, ConfirmDialog, StatusPill, Toast, type ToastVariant } from '@/components/ui';
import { DeadlineBadge } from '@/components/ui/DeadlineBadge';
import { BoqItemsTable, BoqUploadCard } from '@/components/workspace/BoqSection';
import { QuotationListSection } from '@/components/workspace/QuotationListSection';
import { QuotationUploadCard } from '@/components/workspace/QuotationUploadCard';
import { TenderLifecycleControls } from '@/components/workspace/TenderLifecycleControls';
import { apiRequest, getCachedApiData, prefetchApi } from '@/lib/api';
import { uploadQuotationBatch } from '@/lib/uploadQuotations';
import { useI18n } from '@/lib/i18n';
import { formatAccessError } from '@/lib/messages';
import { useSession } from '@/lib/sessionContext';
import type { MasterBOQItem, ProjectDetail, VendorQuotation } from '@/lib/types';

// PERF #11: Lazy-load secondary activity log panel so it never blocks workspace first paint.
const TenderActivityLog = dynamic(
  () => import('@/components/workspace/TenderActivityLog').then((m) => m.TenderActivityLog),
  {
    ssr: false,
    loading: () => (
      <div className="rounded-2xl border border-slate-800 bg-slate-900 p-6 animate-pulse">
        <div className="h-4 w-36 rounded bg-slate-800" />
      </div>
    ),
  }
);

function normalizeBOQItem(raw: Record<string, unknown>, idx: number): MasterBOQItem {
  return {
    id: Number(raw.id ?? raw.ID ?? idx + 1),
    item_code: String(raw.item_code ?? raw.ItemCode ?? ''),
    description: String(raw.description ?? raw.Description ?? ''),
    unit_of_measure: String(raw.unit_of_measure ?? raw.UnitOfMeasure ?? ''),
    estimated_quantity: Number(raw.estimated_quantity ?? raw.EstimatedQuantity ?? 0),
    estimated_unit_price: Number(raw.estimated_unit_price ?? raw.EstimatedUnitPrice ?? 0),
  };
}

function normalizeQuotation(raw: Record<string, unknown>, idx: number): VendorQuotation {
  const itemsRaw = (raw.quotation_items ?? raw.QuotationItems) as
    | {
        id?: number;
        ID?: number;
        reconciliation_record?: Record<string, unknown> | null;
        ReconciliationRecord?: Record<string, unknown> | null;
      }[]
    | undefined;
  const subUserRaw = raw.submitted_by_user_id ?? raw.SubmittedByUserID;
  const contractorRaw = raw.contractor_id ?? raw.ContractorID;
  const itemCountRaw = raw.item_count ?? raw.ItemCount;
  const reconciledCountRaw = raw.reconciled_count ?? raw.ReconciledCount;
  const matchedCountRaw = raw.matched_count ?? raw.MatchedCount;
  const pendingCountRaw = raw.pending_count ?? raw.PendingCount;
  const discardedCountRaw = raw.discarded_count ?? raw.DiscardedCount;
  return {
    id: Number(raw.id ?? raw.ID ?? idx + 1),
    quotation_id: String(raw.quotation_id ?? raw.QuotationID ?? ''),
    vendor_name: String(raw.vendor_name ?? raw.VendorName ?? ''),
    total_quoted_amount: Number(raw.total_quoted_amount ?? raw.TotalQuotedAmount ?? 0),
    extraction_status: String(raw.extraction_status ?? raw.ExtractionStatus ?? 'Completed'),
    submitted_by_user_id: subUserRaw != null ? Number(subUserRaw) : null,
    contractor_id: contractorRaw != null ? Number(contractorRaw) : null,
    submitted_by_role: String(raw.submitted_by_role ?? raw.SubmittedByRole ?? '').toUpperCase(),
    submitted_by_username: String(raw.submitted_by_username ?? raw.SubmittedByUsername ?? ''),
    item_count: itemCountRaw != null ? Number(itemCountRaw) : undefined,
    reconciled_count: reconciledCountRaw != null ? Number(reconciledCountRaw) : undefined,
    matched_count: matchedCountRaw != null ? Number(matchedCountRaw) : undefined,
    pending_count: pendingCountRaw != null ? Number(pendingCountRaw) : undefined,
    discarded_count: discardedCountRaw != null ? Number(discardedCountRaw) : undefined,
    quotation_items: Array.isArray(itemsRaw)
      ? itemsRaw.map((it, i) => {
          const rec = it.reconciliation_record ?? it.ReconciliationRecord;
          const status = rec
            ? String(rec.match_status ?? rec.MatchStatus ?? 'PendingReview')
            : null;
          return {
            id: Number(it.id ?? it.ID ?? i + 1),
            match_status: status,
          };
        })
      : [],
  };
}

function normalizeProjectDetail(raw: Record<string, unknown>): ProjectDetail {
  const boqRaw = (raw.master_boq_items ?? raw.MasterBOQItems) as
    | Record<string, unknown>[]
    | undefined;
  const quotesRaw = (raw.vendor_quotations ?? raw.VendorQuotations) as
    | Record<string, unknown>[]
    | undefined;

  const ownerRaw = raw.owner_id ?? raw.OwnerID;
  return {
    id: Number(raw.id ?? raw.ID ?? 0),
    owner_id: ownerRaw != null ? Number(ownerRaw) : null,
    project_id: String(raw.project_id ?? raw.ProjectID ?? ''),
    title: String(raw.title ?? raw.Title ?? 'Untitled Tender'),
    client_name: String(raw.client_name ?? raw.ClientName ?? ''),
    location: String(raw.location ?? raw.Location ?? ''),
    currency: String(raw.currency ?? raw.Currency ?? 'TRY'),
    status: String(raw.status ?? raw.Status ?? 'DRAFT'),
    submission_deadline: raw.submission_deadline ? String(raw.submission_deadline) : null,
    published_at: raw.published_at ? String(raw.published_at) : null,
    closed_at: raw.closed_at ? String(raw.closed_at) : null,
    awarded_quotation_id:
      raw.awarded_quotation_id != null ? Number(raw.awarded_quotation_id) : null,
    awarded_at: raw.awarded_at ? String(raw.awarded_at) : null,
    award_note: raw.award_note ? String(raw.award_note) : undefined,
    master_boq_items: Array.isArray(boqRaw) ? boqRaw.map(normalizeBOQItem) : [],
    vendor_quotations: Array.isArray(quotesRaw) ? quotesRaw.map(normalizeQuotation) : [],
  };
}

export default function ProjectWorkspacePage() {
  const params = useParams();
  const { t } = useI18n();
  const router = useRouter();
  const projectId = String(params?.projectId || '');

  const { reviewSummary } = useSession();
  const reviewCount = Number(reviewSummary.by_project?.[String(projectId)] ?? 0);

  const [project, setProject] = useState<ProjectDetail | null>(null);
  const [loading, setLoading] = useState(true);
  const [toast, setToast] = useState<{ message: string; variant: ToastVariant } | null>(null);
  const [reconcilingId, setReconcilingId] = useState<number | null>(null);
  const [uploadingBoq, setUploadingBoq] = useState(false);
  const [uploadingQuote, setUploadingQuote] = useState(false);
  const [confirmDeleteOpen, setConfirmDeleteOpen] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [deletingQuoteId, setDeletingQuoteId] = useState<number | null>(null);
  const [smartMatchingAll, setSmartMatchingAll] = useState(false);
  const [quotationSort, setQuotationSort] = useState<
    'newest' | 'oldest' | 'name_asc' | 'total_asc' | 'total_desc'
  >('newest');

  const notify = (message: string, variant: ToastVariant = 'info') => {
    setToast({ message, variant });
  };

  const loadProject = useCallback(async (force = false) => {
    if (!projectId) {
      setLoading(false);
      return;
    }
    const path = `/projects/${projectId}`;
    const cached = !force ? getCachedApiData<Record<string, unknown>>(path) : null;
    if (cached && cached.data) {
      setProject(normalizeProjectDetail(cached.data));
      setLoading(false);
    } else {
      setLoading((prev) => prev && !project);
    }
    try {
      const data = await apiRequest<Record<string, unknown>>(path, {
        forceRefresh: force,
        onRevalidated: (fresh) => {
          if (fresh && typeof fresh === 'object') {
            setProject(normalizeProjectDetail(fresh as Record<string, unknown>));
          }
        },
      });
      setProject(normalizeProjectDetail(data));
      try {
        localStorage.setItem('buildbid_active_project', projectId);
        localStorage.setItem('buildbid_active_project_id', projectId);
      } catch {
        // ignore storage errors
      }
    } catch (err) {
      notify(formatAccessError(err, 'Failed to load workspace'), 'error');
    } finally {
      setLoading(false);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [projectId]);

  useEffect(() => {
    const timer = setTimeout(() => {
      void loadProject();
    }, 0);
    return () => clearTimeout(timer);
  }, [loadProject]);

  // PERF #11: Prefetch Tapu and Comparison Matrix during browser idle time once workspace loads.
  useEffect(() => {
    if (!project?.id) return;
    const pid = project.id;
    const win = window as Window & {
      requestIdleCallback?: (cb: () => void, opts?: { timeout: number }) => number;
      cancelIdleCallback?: (id: number) => void;
    };
    const run = () => {
      prefetchApi(`/projects/${pid}/comparison-matrix`);
      prefetchApi(`/projects/${pid}/title-deed`);
    };
    if (typeof win.requestIdleCallback === 'function') {
      const id = win.requestIdleCallback(run, { timeout: 2500 });
      return () => win.cancelIdleCallback?.(id);
    }
    const timer = window.setTimeout(run, 1200);
    return () => window.clearTimeout(timer);
  }, [project?.id]);

  useEffect(() => {
    if (!projectId) return;
    let active = true;
    (async () => {
      try {
        await apiRequest(`/projects/${projectId}/notifications/read`, { method: 'POST' });
        if (active) {
          window.dispatchEvent(new Event('notifications:refresh'));
        }
      } catch {
        // ignore if user is not the tender owner or session expired
      }
    })();
    return () => {
      active = false;
    };
  }, [projectId]);

  const handleDeleteProject = async () => {
    if (!project) return;
    setDeleting(true);
    try {
      await apiRequest(`/projects/${project.id}`, { method: 'DELETE' });
      try {
        if (localStorage.getItem('buildbid_active_project') === String(project.id)) {
          localStorage.removeItem('buildbid_active_project');
        }
        if (localStorage.getItem('buildbid_active_project_id') === String(project.id)) {
          localStorage.removeItem('buildbid_active_project_id');
        }
      } catch {
        // ignore storage errors
      }
      router.push('/');
    } catch (err) {
      notify(formatAccessError(err, 'Failed to delete tender'), 'error');
      setDeleting(false);
      setConfirmDeleteOpen(false);
    }
  };

  const handleUploadBoq = async (file: File): Promise<boolean> => {
    if (!projectId) return false;
    setUploadingBoq(true);
    try {
      const formData = new FormData();
      formData.append('file', file);
      const res = await apiRequest<Record<string, unknown>>(`/projects/${projectId}/boq-items/upload`, {
        method: 'POST',
        body: formData,
      });
      const uploadedCount = Number(res?.uploaded ?? res?.count ?? 0);
      notify(
        uploadedCount > 0
          ? `Imported ${uploadedCount} Master BOQ items from "${file.name}".`
          : `Uploaded Master BOQ from "${file.name}".`,
        'success'
      );
      await loadProject(true);
      return true;
    } catch (err) {
      notify(formatAccessError(err, 'Failed to upload Master BOQ'), 'error');
      return false;
    } finally {
      setUploadingBoq(false);
    }
  };

  const handleUploadQuotations = async (files: File[], vendorName: string): Promise<boolean> => {
    if (!projectId || files.length === 0) return false;
    setUploadingQuote(true);
    try {
      if (files.length === 1) {
        const formData = new FormData();
        if (vendorName.trim()) formData.append('vendor_name', vendorName.trim());
        formData.append('file', files[0]);

        const res = await apiRequest<Record<string, unknown>>(`/projects/${projectId}/quotations/upload`, {
          method: 'POST',
          body: formData,
        });
        const nested = (res?.quotation as Record<string, unknown> | undefined) ?? res;
        const qCode = String(nested?.quotation_id ?? nested?.QuotationID ?? '');
        const isCached = Boolean(res?.cached);
        const isAutoReconciled = Boolean(res?.auto_reconciled);

        notify(
          isCached
            ? `Identical document already exists in this project${qCode ? ` (${qCode})` : ''}.`
            : isAutoReconciled
            ? `Uploaded and automatically smart-matched quotation "${files[0].name}"${qCode ? ` (${qCode})` : ''}.`
            : `Uploaded quotation "${files[0].name}"${qCode ? ` (${qCode})` : ''}.`,
          'success'
        );
      } else {
        const res = await uploadQuotationBatch(projectId, files, vendorName);
        const failed = (res.results || []).filter((r) => Boolean(r.error));
        const autoMatched = (res.results || []).filter((r) => r.auto_reconciled).length;
        if (failed.length > 0) {
          notify(
            `Uploaded ${res.succeeded}/${res.total}. Failed: ${failed.map((f) => `${f.filename}: ${f.error}`).join('; ')}`,
            'error'
          );
        } else {
          notify(
            `Batch upload complete: ${res.succeeded} of ${res.total} quotation(s) uploaded${
              autoMatched > 0 ? ` (${autoMatched} auto-smart-matched)` : ''
            }.`,
            'success'
          );
        }
      }
      await loadProject(true);
      return true;
    } catch (err) {
      notify(formatAccessError(err, 'Failed to upload vendor quotation'), 'error');
      return false;
    } finally {
      setUploadingQuote(false);
    }
  };

  const handleRunReconcile = async (quotationId: number) => {
    setReconcilingId(quotationId);
    try {
      await apiRequest(`/quotations/${quotationId}/reconcile`, { method: 'POST' });
      router.push(`/reconcile/${quotationId}`);
    } catch (err) {
      notify(formatAccessError(err, 'Reconciliation failed'), 'error');
      setReconcilingId(null);
    }
  };

  const handleSmartMatchAll = async () => {
    if (!project || smartMatchingAll) return;
    setSmartMatchingAll(true);
    try {
      const res = await apiRequest<{
        processed_quotations?: number;
        total_items?: number;
        matched_items?: number;
      }>(`/projects/${project.id}/smart-match`, { method: 'POST' });
      notify(
        `Smart Match complete across ${res?.processed_quotations ?? 0} quotation(s): ${res?.matched_items ?? 0} item(s) matched.`,
        'success'
      );
      await loadProject(true);
    } catch (err) {
      notify(formatAccessError(err, 'Bulk Smart Match failed'), 'error');
    } finally {
      setSmartMatchingAll(false);
    }
  };

  const handleDeleteQuotation = async (quotationId: number) => {
    setDeletingQuoteId(quotationId);
    try {
      await apiRequest(`/quotations/${quotationId}`, { method: 'DELETE' });
      notify('Quotation removed.', 'success');
      await loadProject(true);
    } catch (err) {
      notify(formatAccessError(err, 'Failed to remove quotation'), 'error');
    } finally {
      setDeletingQuoteId(null);
    }
  };

  if (!project && loading) {
    return (
      <main className="max-w-7xl mx-auto px-6 py-8 space-y-8" aria-busy="true">
        <div className="space-y-4 border-b border-slate-800 pb-6">
          <div>
            <Link
              href="/"
              className="inline-flex items-center gap-1.5 rounded-xl border border-slate-700 bg-slate-900 hover:bg-slate-800 px-3.5 py-1.5 text-xs font-medium text-slate-200 transition"
            >
              &larr; Back to Tenders
            </Link>
          </div>
          <div className="space-y-2 animate-pulse">
            <div className="flex items-center gap-3">
              <div className="h-5 w-28 rounded-md bg-slate-800" />
              <div className="h-5 w-16 rounded-full bg-slate-800" />
            </div>
            <div className="h-7 w-72 rounded bg-slate-800" />
            <div className="h-3.5 w-64 rounded bg-slate-800/80" />
          </div>
        </div>
        <div className="grid gap-6 lg:grid-cols-2 animate-pulse">
          <div className="h-56 rounded-2xl border border-slate-800 bg-slate-900" />
          <div className="h-56 rounded-2xl border border-slate-800 bg-slate-900" />
        </div>
        <div className="grid gap-6 lg:grid-cols-2 animate-pulse">
          <div className="h-44 rounded-2xl border border-slate-800 bg-slate-900" />
          <div className="h-44 rounded-2xl border border-slate-800 bg-slate-900" />
        </div>
      </main>
    );
  }

  if (!project) {
    return (
      <main className="max-w-7xl mx-auto px-6 py-12 space-y-4">
        <div className="rounded-xl border border-red-500/40 bg-red-950/50 p-4 text-sm text-red-200">
          {toast?.message || t('ws.notFound')}
        </div>
        <Link href="/" className="text-sm text-amber-400 hover:underline">
          &larr; Back to Tenders
        </Link>
      </main>
    );
  }

  const isContractorQuotation = (q: VendorQuotation): boolean => {
    if (q.submitted_by_role === 'CONTRACTOR') return true;
    if (q.submitted_by_role === 'LANDOWNER' || q.submitted_by_role === 'ADMIN') return false;
    if (q.contractor_id != null && q.contractor_id > 0) return true;
    return project.owner_id != null && q.submitted_by_user_id != null && q.submitted_by_user_id !== project.owner_id;
  };

  const sortQuotations = (list: VendorQuotation[]): VendorQuotation[] => {
    const copy = [...list];
    switch (quotationSort) {
      case 'oldest':
        return copy.sort((a, b) => a.id - b.id);
      case 'name_asc':
        return copy.sort((a, b) =>
          a.vendor_name.localeCompare(b.vendor_name, undefined, { sensitivity: 'base' }) ||
          b.id - a.id
        );
      case 'total_asc':
        return copy.sort((a, b) => a.total_quoted_amount - b.total_quoted_amount || b.id - a.id);
      case 'total_desc':
        return copy.sort((a, b) => b.total_quoted_amount - a.total_quoted_amount || b.id - a.id);
      case 'newest':
      default:
        return copy.sort((a, b) => b.id - a.id);
    }
  };

  const ownerQuotations = sortQuotations(
    project.vendor_quotations.filter((q) => !isContractorQuotation(q))
  );
  const contractorQuotations = sortQuotations(
    project.vendor_quotations.filter((q) => isContractorQuotation(q))
  );

  return (
    <main className="max-w-7xl mx-auto px-6 py-8 space-y-8">
      <div className="space-y-4 border-b border-slate-800 pb-6">
        <div>
          <Link
            href="/"
            className="inline-flex items-center gap-1.5 rounded-xl border border-slate-700 bg-slate-900 hover:bg-slate-800 px-3.5 py-1.5 text-xs font-medium text-slate-200 transition"
          >
            &larr; Back to Tenders
          </Link>
        </div>

        <div className="flex flex-wrap items-start justify-between gap-4">
          <div className="space-y-1">
            <div className="flex flex-wrap items-center gap-3">
              <span className="rounded-md bg-amber-500/15 border border-amber-500/30 px-2.5 py-0.5 font-mono text-xs font-semibold text-amber-300">
                {project.project_id}
              </span>
              <StatusPill status={project.status} />
              <DeadlineBadge deadline={project.submission_deadline} status={project.status} />
              {reviewCount > 0 && (
                <Link
                  href={`/review?project_id=${project.id}`}
                  className="rounded-full border border-amber-500/40 bg-amber-500/15 px-2.5 py-0.5 text-[11px] font-semibold text-amber-300 hover:bg-amber-500/25"
                >
                  {reviewCount} to review
                </Link>
              )}
            </div>
            <h1 className="text-2xl font-bold text-white">{project.title}</h1>
            <p className="text-xs text-slate-400">
              Client: <span className="text-slate-200">{project.client_name || '-'}</span>
              {project.location ? ` · Location: ${project.location}` : ''} · Currency:{' '}
              <span className="font-mono text-slate-200">{project.currency}</span>
            </p>
          </div>

          <div className="flex flex-wrap items-center gap-3">
            <TenderLifecycleControls
              project={project}
              onUpdated={() => void loadProject(true)}
              onNotify={notify}
            />
            <Link
              href={`/title-deed-analysis/${project.id}`}
              onMouseEnter={() => prefetchApi(`/projects/${project.id}/title-deed`)}
              onFocus={() => prefetchApi(`/projects/${project.id}/title-deed`)}
              className="rounded-xl border border-slate-700 bg-slate-900 hover:bg-slate-800 px-4 py-2 text-xs font-semibold text-slate-200 transition"
            >
              {t('ws.tapuAnalysis')}
            </Link>
            <Link
              href={`/comparison-matrix/${project.id}`}
              onMouseEnter={() => prefetchApi(`/projects/${project.id}/comparison-matrix`)}
              onFocus={() => prefetchApi(`/projects/${project.id}/comparison-matrix`)}
              className="rounded-xl bg-amber-500 hover:bg-amber-400 px-4 py-2 text-xs font-semibold text-slate-950 transition"
            >
              {t('ws.openMatrix')}
            </Link>
            <button
              type="button"
              onClick={() => setConfirmDeleteOpen(true)}
              disabled={deleting}
              aria-busy={deleting || undefined}
              className="inline-flex items-center justify-center rounded-xl border border-red-500/40 bg-red-950/40 hover:bg-red-900/50 disabled:opacity-50 px-4 py-2 text-xs font-semibold text-red-200 transition"
            >
              {deleting ? <ButtonSpinner /> : t('ws.deleteTender')}
            </button>
          </div>
        </div>
      </div>

      <div className="grid gap-6 lg:grid-cols-2">
        <BoqUploadCard
          uploadingBoq={uploadingBoq}
          onUploadBoq={handleUploadBoq}
          onValidationError={(msg) => msg && notify(msg, 'error')}
        />
        <QuotationUploadCard
          uploadingQuote={uploadingQuote}
          onUploadQuotations={handleUploadQuotations}
          onValidationError={(msg) => msg && notify(msg, 'error')}
        />
      </div>

      {project.vendor_quotations.length > 0 && (
        <div className="flex items-center justify-end gap-2">
          <label htmlFor="quotation-sort" className="text-xs font-medium text-slate-400">
            {t('ws.sortBids')}
          </label>
          <select
            id="quotation-sort"
            value={quotationSort}
            onChange={(e) =>
              setQuotationSort(
                e.target.value as 'newest' | 'oldest' | 'name_asc' | 'total_asc' | 'total_desc'
              )
            }
            className="rounded-xl border border-slate-700 bg-slate-900 px-3 py-1.5 text-xs text-slate-200 focus:border-amber-500 focus:outline-none"
          >
            <option value="newest">{t('ws.sortNewest')}</option>
            <option value="oldest">{t('ws.sortOldest')}</option>
            <option value="name_asc">{t('ws.sortNameAsc')}</option>
            <option value="total_asc">{t('ws.sortTotalAsc')}</option>
            <option value="total_desc">{t('ws.sortTotalDesc')}</option>
          </select>
        </div>
      )}

      <div className="grid gap-6 lg:grid-cols-2">
        <QuotationListSection
          title={t('ws.ownerQuotes')}
          subtitle={t('ws.matchingHint', { count: project.master_boq_items.length })}
          emptyText={t('ws.noOwnerQuotes')}
          source="owner"
          quotations={ownerQuotations}
          currency={project.currency}
          reconcilingId={reconcilingId}
          deletingQuoteId={deletingQuoteId}
          onRunReconcile={handleRunReconcile}
          onDeleteQuotation={handleDeleteQuotation}
        />
        <QuotationListSection
          title={t('ws.contractorQuotes')}
          subtitle={t('ws.matchingHint', { count: project.master_boq_items.length })}
          emptyText={t('ws.noContractorQuotes')}
          source="contractor"
          quotations={contractorQuotations}
          currency={project.currency}
          reconcilingId={reconcilingId}
          deletingQuoteId={deletingQuoteId}
          headerAction={
            project.vendor_quotations.length > 0 ? (
              <button
                type="button"
                onClick={() => void handleSmartMatchAll()}
                disabled={smartMatchingAll || project.master_boq_items.length === 0}
                aria-busy={smartMatchingAll || undefined}
                className="inline-flex items-center justify-center shrink-0 rounded-xl bg-emerald-600 hover:bg-emerald-500 disabled:opacity-50 px-3.5 py-2 text-xs font-semibold text-white transition"
              >
                {smartMatchingAll ? <ButtonSpinner /> : t('ws.smartMatchAll')}
              </button>
            ) : null
          }
          onRunReconcile={handleRunReconcile}
          onDeleteQuotation={handleDeleteQuotation}
        />
      </div>

      <BoqItemsTable boqItems={project.master_boq_items} currency={project.currency} />

      <TenderActivityLog
        projectId={project.id}
        refreshKey={`${project.status}-${project.submission_deadline ?? ''}-${project.awarded_quotation_id ?? ''}`}
      />

      <ConfirmDialog
        open={confirmDeleteOpen}
        title={t('ws.deleteTender')}
        description={t('ws.deleteTenderDesc', { title: project.title, code: project.project_id })}
        confirmLabel={t('ws.deleteTender')}
        busy={deleting}
        onConfirm={handleDeleteProject}
        onCancel={() => setConfirmDeleteOpen(false)}
      />

      <Toast
        message={toast?.message ?? null}
        variant={toast?.variant ?? 'info'}
        onDismiss={() => setToast(null)}
      />
    </main>
  );
}
