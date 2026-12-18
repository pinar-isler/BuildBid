'use client';

import Link from 'next/link';
import { useParams, useRouter } from 'next/navigation';
import { useCallback, useEffect, useState } from 'react';
import { ButtonSpinner, ConfirmDialog, StatusPill, Toast, type ToastVariant } from '@/components/ui';
import { DeadlineBadge } from '@/components/ui/DeadlineBadge';
import { BoqItemsTable, BoqUploadCard } from '@/components/workspace/BoqSection';
import { QuotationListSection } from '@/components/workspace/QuotationListSection';
import { QuotationUploadCard } from '@/components/workspace/QuotationUploadCard';
import { TenderActivityLog } from '@/components/workspace/TenderActivityLog';
import { TenderLifecycleControls } from '@/components/workspace/TenderLifecycleControls';
import { apiRequest } from '@/lib/api';
import { formatAccessError } from '@/lib/messages';
import type { MasterBOQItem, ProjectDetail, VendorQuotation } from '@/lib/types';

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
  const router = useRouter();
  const projectId = String(params?.projectId || '');

  const [project, setProject] = useState<ProjectDetail | null>(null);
  const [loading, setLoading] = useState(true);
  const [toast, setToast] = useState<{ message: string; variant: ToastVariant } | null>(null);
  const [reconcilingId, setReconcilingId] = useState<number | null>(null);
  const [uploadingBoq, setUploadingBoq] = useState(false);
  const [uploadingQuote, setUploadingQuote] = useState(false);
  const [confirmDeleteOpen, setConfirmDeleteOpen] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [deletingQuoteId, setDeletingQuoteId] = useState<number | null>(null);
  const [reviewCount, setReviewCount] = useState(0);
  const [smartMatchingAll, setSmartMatchingAll] = useState(false);
  const [quotationSort, setQuotationSort] = useState<
    'newest' | 'oldest' | 'name_asc' | 'total_asc' | 'total_desc'
  >('newest');

  const notify = (message: string, variant: ToastVariant = 'info') => {
    setToast({ message, variant });
  };

  const loadProject = useCallback(async () => {
    if (!projectId) {
      setLoading(false);
      return;
    }
    setLoading(true);
    try {
      const [data, reviewSum] = await Promise.all([
        apiRequest<Record<string, unknown>>(
          `/projects/${projectId}?sort=${encodeURIComponent(quotationSort)}`
        ),
        apiRequest<{ by_project?: Record<string, number> }>('/review-queue/summary').catch(() => null),
      ]);
      setProject(normalizeProjectDetail(data));
      setReviewCount(Number(reviewSum?.by_project?.[String(projectId)] ?? 0));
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
  }, [projectId, quotationSort]);

  useEffect(() => {
    const timer = setTimeout(() => {
      void loadProject();
    }, 0);
    return () => clearTimeout(timer);
  }, [loadProject]);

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
      await loadProject();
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
        const formData = new FormData();
        if (vendorName.trim()) formData.append('vendor_name', vendorName.trim());
        for (const file of files) formData.append('files', file);

        const res = await apiRequest<{
          total: number;
          succeeded: number;
          results: { filename: string; auto_reconciled?: boolean; error?: string }[];
        }>(`/projects/${projectId}/quotations/upload-batch`, {
          method: 'POST',
          body: formData,
        });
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
      await loadProject();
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
      await loadProject();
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
      await loadProject();
    } catch (err) {
      notify(formatAccessError(err, 'Failed to remove quotation'), 'error');
    } finally {
      setDeletingQuoteId(null);
    }
  };

  if (loading) {
    return (
      <main className="max-w-7xl mx-auto px-6 py-12 text-slate-400 text-sm">
        Loading project workspace...
      </main>
    );
  }

  if (!project) {
    return (
      <main className="max-w-7xl mx-auto px-6 py-12 space-y-4">
        <div className="rounded-xl border border-red-500/40 bg-red-950/50 p-4 text-sm text-red-200">
          {toast?.message || 'Project not found'}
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

  const ownerQuotations = project.vendor_quotations.filter((q) => !isContractorQuotation(q));
  const contractorQuotations = project.vendor_quotations.filter((q) => isContractorQuotation(q));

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
              onUpdated={loadProject}
              onNotify={notify}
            />
            <Link
              href={`/title-deed-analysis/${project.id}`}
              className="rounded-xl border border-slate-700 bg-slate-900 hover:bg-slate-800 px-4 py-2 text-xs font-semibold text-slate-200 transition"
            >
              Tapu Analysis
            </Link>
            <Link
              href={`/comparison-matrix/${project.id}`}
              className="rounded-xl bg-amber-500 hover:bg-amber-400 px-4 py-2 text-xs font-semibold text-slate-950 transition"
            >
              Open Comparison Matrix &rarr;
            </Link>
            <button
              type="button"
              onClick={() => setConfirmDeleteOpen(true)}
              disabled={deleting}
              aria-busy={deleting || undefined}
              className="inline-flex items-center justify-center rounded-xl border border-red-500/40 bg-red-950/40 hover:bg-red-900/50 disabled:opacity-50 px-4 py-2 text-xs font-semibold text-red-200 transition"
            >
              {deleting ? <ButtonSpinner /> : 'Delete Tender'}
            </button>
          </div>
        </div>
      </div>

      {project.vendor_quotations.length > 0 && (
        <div className="flex items-center justify-end gap-2">
          <label htmlFor="quotation-sort" className="text-xs font-medium text-slate-400">
            Sort quotations:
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
            <option value="newest">Newest first</option>
            <option value="oldest">Oldest first</option>
            <option value="name_asc">Vendor name (A–Z)</option>
            <option value="total_asc">Total (lowest first)</option>
            <option value="total_desc">Total (highest first)</option>
          </select>
        </div>
      )}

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
            Sort quotations:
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
            <option value="newest">Newest first</option>
            <option value="oldest">Oldest first</option>
            <option value="name_asc">Vendor name (A–Z)</option>
            <option value="total_asc">Total (lowest first)</option>
            <option value="total_desc">Total (highest first)</option>
          </select>
        </div>
      )}

      <div className="grid gap-6 lg:grid-cols-2">
        <QuotationListSection
          title="Owner-Uploaded Quotations"
          subtitle={`Uploaded by you in this workspace. Automatically smart-matched against the ${project.master_boq_items.length} Master BOQ items on upload.`}
          emptyText="No owner-uploaded quotations yet."
          source="owner"
          quotations={ownerQuotations}
          currency={project.currency}
          reconcilingId={reconcilingId}
          deletingQuoteId={deletingQuoteId}
          onRunReconcile={handleRunReconcile}
          onDeleteQuotation={handleDeleteQuotation}
        />
        <QuotationListSection
          title="Contractor-Submitted Quotations"
          subtitle={
            <>
              Submitted by contractors via the Contractor Portal. Click{' '}
              <span className="text-emerald-400 font-medium">Run Smart Match</span> to reconcile
              against the {project.master_boq_items.length} Master BOQ items.
            </>
          }
          emptyText="No contractor quotations submitted yet."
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
                {smartMatchingAll ? <ButtonSpinner /> : 'Smart Match All'}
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
        title="Delete Tender"
        description={`Delete tender "${project.title}" (${project.project_id}) and all its BOQ items, quotations, and Tapu records?`}
        confirmLabel="Delete Tender"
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
