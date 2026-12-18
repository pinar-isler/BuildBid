'use client';

import Link from 'next/link';
import { useParams, useRouter } from 'next/navigation';
import { useCallback, useEffect, useState } from 'react';
import { apiRequest, type ApiError } from '@/lib/api';

interface MasterBOQItem {
  id: number;
  item_code: string;
  description: string;
  unit_of_measure: string;
  estimated_quantity: number;
  estimated_unit_price: number;
}

interface ActivityLogEntry {
  id: number;
  project_id: number;
  action: string;
  quotation_id?: number;
  vendor_name: string;
  actor_name: string;
  actor_role: string;
  summary: string;
  created_at: string;
}

interface VendorQuotation {
  id: number;
  quotation_id: string;
  vendor_name: string;
  vendor_logo_url?: string;
  created_at?: string;
  total_quoted_amount: number;
  extraction_status: string;
  submitted_by_user_id: number | null;
  contractor_id: number | null;
  submitted_by_role: string;
  submitted_by_username: string;
  quotation_items: { id: number; match_status: string | null }[];
}

interface ProjectDetail {
  id: number;
  owner_id: number | null;
  project_id: string;
  title: string;
  client_name: string;
  location: string;
  currency: string;
  status: string;
  master_boq_items: MasterBOQItem[];
  vendor_quotations: VendorQuotation[];
}

function normalizeBOQItem(raw: Record<string, unknown>, idx: number): MasterBOQItem {
  return {
    id: Number(raw.id ?? raw.ID ?? idx + 1),
    item_code: String(raw.item_code ?? raw.ItemCode ?? ''),
    description: String(raw.description ?? raw.Description ?? ''),
    unit_of_measure: String(raw.unit_of_measure ?? raw.UnitOfMeasure ?? 'adet'),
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
    vendor_name: String(raw.vendor_name ?? raw.VendorName ?? 'Unknown Vendor'),
    vendor_logo_url: raw.vendor_logo_url ? String(raw.vendor_logo_url) : undefined,
    created_at: raw.created_at ? String(raw.created_at) : raw.CreatedAt ? String(raw.CreatedAt) : undefined,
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
    status: String(raw.status ?? raw.Status ?? 'Open'),
    master_boq_items: Array.isArray(boqRaw) ? boqRaw.map(normalizeBOQItem) : [],
    vendor_quotations: Array.isArray(quotesRaw) ? quotesRaw.map(normalizeQuotation) : [],
  };
}

function formatAccessError(err: unknown, fallback: string): string {
  const status = (err as ApiError | undefined)?.status;
  if (status === 401) return 'Session expired or unauthenticated. Please sign in again.';
  if (status === 403) return 'You do not have permission to perform this action on this project.';
  return err instanceof Error ? err.message : fallback;
}

function getCurrencySymbol(currency: string): string {
  switch (currency.toUpperCase()) {
    case 'USD':
      return '$';
    case 'EUR':
      return '\u20AC';
    default:
      return '\u20BA';
  }
}

export default function ProjectWorkspacePage() {
  const params = useParams();
  const router = useRouter();
  const projectId = String(params?.projectId || '');

  const [project, setProject] = useState<ProjectDetail | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [infoBanner, setInfoBanner] = useState<string | null>(null);
  const [reconcilingId, setReconcilingId] = useState<number | null>(null);
  const [smartMatchingAll, setSmartMatchingAll] = useState(false);
  const [sortBy, setSortBy] = useState<'newest' | 'oldest' | 'name_asc' | 'total_asc' | 'total_desc'>('newest');
  const [activityLogs, setActivityLogs] = useState<ActivityLogEntry[]>([]);

  const [boqFile, setBoqFile] = useState<File | null>(null);
  const [uploadingBoq, setUploadingBoq] = useState(false);

  const [vendorName, setVendorName] = useState('');
  const [quoteFiles, setQuoteFiles] = useState<File[]>([]);
  const [uploadingQuote, setUploadingQuote] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [confirmDeleteQuoteId, setConfirmDeleteQuoteId] = useState<number | null>(null);
  const [deletingQuoteId, setDeletingQuoteId] = useState<number | null>(null);

  const loadProject = useCallback(async () => {
    if (!projectId) {
      setLoading(false);
      return;
    }
    setLoading(true);
    setError(null);
    try {
      const [data, actData] = await Promise.all([
        apiRequest<Record<string, unknown>>(`/api/v1/projects/${projectId}`),
        apiRequest<ActivityLogEntry[]>(`/api/v1/projects/${projectId}/activity`).catch(() => []),
      ]);
      setProject(normalizeProjectDetail(data));
      setActivityLogs(Array.isArray(actData) ? actData : []);
      try {
        localStorage.setItem('buildbid_active_project', projectId);
        localStorage.setItem('buildbid_active_project_id', projectId);
      } catch {
        // ignore storage errors
      }
    } catch (err) {
      setError(formatAccessError(err, 'Failed to load workspace'));
    } finally {
      setLoading(false);
    }
  }, [projectId]);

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
        await apiRequest(`/api/v1/projects/${projectId}/notifications/read`, { method: 'POST' });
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
    const confirmed = window.confirm(
      `Delete tender "${project.title}" (${project.project_id}) and all its BOQ items, quotations, and Tapu records?`
    );
    if (!confirmed) return;

    setDeleting(true);
    setError(null);
    try {
      await apiRequest(`/api/v1/projects/${project.id}`, {
        method: 'DELETE',
      });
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
      setError(formatAccessError(err, 'Failed to delete tender'));
      setDeleting(false);
    }
  };

  const handleUploadBoq = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!boqFile || !projectId) return;

    setUploadingBoq(true);
    setError(null);
    setInfoBanner(null);
    try {
      const formData = new FormData();
      formData.append('file', boqFile);

      const res = await apiRequest<Record<string, unknown>>(
        `/api/v1/projects/${projectId}/boq-items/upload`,
        {
          method: 'POST',
          body: formData,
        }
      );
      const uploadedCount = Number(res?.uploaded ?? res?.count ?? 0);
      setInfoBanner(
        uploadedCount > 0
          ? `Imported ${uploadedCount} Master BOQ items from "${boqFile.name}".`
          : `Uploaded Master BOQ from "${boqFile.name}".`
      );
      setBoqFile(null);
      const input = document.getElementById('workspace-boq-file') as HTMLInputElement | null;
      if (input) input.value = '';
      await loadProject();
    } catch (err) {
      setError(formatAccessError(err, 'Failed to upload Master BOQ'));
    } finally {
      setUploadingBoq(false);
    }
  };

  const handleSelectQuoteFiles = (fileList: FileList | null) => {
    setError(null);
    if (!fileList || fileList.length === 0) return;

    const allowed = ['.pdf', '.png', '.jpg', '.jpeg', '.csv'];
    const valid: File[] = [];
    const rejected: string[] = [];

    for (const file of Array.from(fileList)) {
      const lower = file.name.toLowerCase();
      if (!allowed.some((ext) => lower.endsWith(ext))) {
        rejected.push(`${file.name} (unsupported type)`);
        continue;
      }
      if (file.size <= 0 || file.size > 25 * 1024 * 1024) {
        rejected.push(`${file.name} (invalid or > 25 MB)`);
        continue;
      }
      valid.push(file);
    }

    if (rejected.length > 0) {
      setError(`Skipped invalid file(s): ${rejected.join(', ')}.`);
    }
    if (valid.length > 0) {
      setQuoteFiles((prev) => {
        const seen = new Set(prev.map((f) => `${f.name}:${f.size}`));
        const next = [...prev];
        for (const f of valid) {
          const key = `${f.name}:${f.size}`;
          if (!seen.has(key)) {
            next.push(f);
            seen.add(key);
          }
        }
        return next.slice(0, 20);
      });
    }
  };

  const handleUploadQuotation = async (e: React.FormEvent) => {
    e.preventDefault();
    if (quoteFiles.length === 0 || !projectId) return;

    setUploadingQuote(true);
    setError(null);
    setInfoBanner(null);
    try {
      if (quoteFiles.length === 1) {
        const single = quoteFiles[0];
        const formData = new FormData();
        if (vendorName.trim()) {
          formData.append('vendor_name', vendorName.trim());
        }
        formData.append('file', single);

        const res = await apiRequest<Record<string, unknown>>(
          `/api/v1/projects/${projectId}/quotations/upload`,
          {
            method: 'POST',
            body: formData,
          }
        );
        const nestedQuotation = (res?.quotation as Record<string, unknown> | undefined) ?? res;
        const qCode = String(
          nestedQuotation?.quotation_id ?? nestedQuotation?.QuotationID ?? ''
        );
        const isCached = Boolean(res?.cached);
        const isAutoReconciled = Boolean(res?.auto_reconciled);

        setInfoBanner(
          isCached
            ? `Identical document already exists in this project${qCode ? ` (${qCode})` : ''}.`
            : isAutoReconciled
            ? `Uploaded and automatically fuzzy-matched quotation "${single.name}"${qCode ? ` (${qCode})` : ''}.`
            : `Uploaded quotation "${single.name}"${qCode ? ` (${qCode})` : ''}.`
        );
      } else {
        const formData = new FormData();
        if (vendorName.trim()) {
          formData.append('vendor_name', vendorName.trim());
        }
        for (const file of quoteFiles) {
          formData.append('files', file);
        }

        const res = await apiRequest<{
          total: number;
          succeeded: number;
          failed: number;
          results: { filename: string; auto_reconciled?: boolean; error?: string }[];
        }>(`/api/v1/projects/${projectId}/quotations/upload-batch`, {
          method: 'POST',
          body: formData,
        });

        const failedItems = (res.results || []).filter((r) => Boolean(r.error));
        if (failedItems.length > 0) {
          setError(
            `Some files failed: ${failedItems.map((f) => `${f.filename}: ${f.error}`).join('; ')}`
          );
        }
        const autoMatched = (res.results || []).filter((r) => r.auto_reconciled).length;
        setInfoBanner(
          `Batch upload complete: ${res.succeeded} of ${res.total} quotation(s) uploaded${
            autoMatched > 0 ? ` (${autoMatched} auto-fuzzy-matched)` : ''
          }.`
        );
      }

      setVendorName('');
      setQuoteFiles([]);
      const input = document.getElementById('workspace-quote-file') as HTMLInputElement | null;
      if (input) input.value = '';
      await loadProject();
    } catch (err) {
      setError(formatAccessError(err, 'Failed to upload vendor quotation'));
    } finally {
      setUploadingQuote(false);
    }
  };

  const handleSmartMatchAll = async () => {
    if (!projectId) return;
    setSmartMatchingAll(true);
    setError(null);
    setInfoBanner(null);
    try {
      const res = await apiRequest<{
        quotations_processed: number;
        items_matched: number;
        items_pending_review: number;
        items_unmatched: number;
      }>(`/api/v1/projects/${projectId}/smart-match`, { method: 'POST' });
      setInfoBanner(
        `Smart Match complete across ${res.quotations_processed} bid(s): ${res.items_matched} matched, ${res.items_pending_review} pending review, ${res.items_unmatched} unmatched.`
      );
      await loadProject();
    } catch (err) {
      setError(formatAccessError(err, 'Smart Match failed'));
    } finally {
      setSmartMatchingAll(false);
    }
  };

  const handleRunReconcile = async (quotationId: number) => {
    setReconcilingId(quotationId);
    setError(null);
    try {
      await apiRequest(`/api/v1/quotations/${quotationId}/reconcile`, {
        method: 'POST',
      });
      router.push(`/reconcile/${quotationId}`);
    } catch (err) {
      setError(formatAccessError(err, 'Smart Match failed'));
      setReconcilingId(null);
    }
  };

  const handleDeleteQuotation = async (quotationId: number) => {
    setDeletingQuoteId(quotationId);
    setError(null);
    setInfoBanner(null);
    try {
      await apiRequest(`/api/v1/quotations/${quotationId}`, {
        method: 'DELETE',
      });
      setConfirmDeleteQuoteId(null);
      setInfoBanner('Quotation removed.');
      await loadProject();
    } catch (err) {
      setError(formatAccessError(err, 'Failed to remove quotation'));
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
          {error || 'Project not found'}
        </div>
        <Link href="/" className="text-sm text-amber-400 hover:underline">
          &larr; Back to Tenders
        </Link>
      </main>
    );
  }

  const boqItems = project.master_boq_items;
  const quotations = project.vendor_quotations;
  const currencySymbol = getCurrencySymbol(project.currency);

  const isContractorQuotation = (q: VendorQuotation): boolean => {
    if (q.submitted_by_role === 'CONTRACTOR') return true;
    if (q.submitted_by_role === 'LANDOWNER' || q.submitted_by_role === 'ADMIN') return false;
    if (q.contractor_id != null && q.contractor_id > 0) return true;
    if (
      project.owner_id != null &&
      q.submitted_by_user_id != null &&
      q.submitted_by_user_id !== project.owner_id
    ) {
      return true;
    }
    return false;
  };

  const sortQuotations = (list: VendorQuotation[]): VendorQuotation[] => {
    const copy = [...list];
    copy.sort((a, b) => {
      switch (sortBy) {
        case 'oldest': {
          const ta = a.created_at ? new Date(a.created_at).getTime() : 0;
          const tb = b.created_at ? new Date(b.created_at).getTime() : 0;
          return ta !== tb ? ta - tb : a.id - b.id;
        }
        case 'name_asc':
          return a.vendor_name.localeCompare(b.vendor_name) || b.id - a.id;
        case 'total_asc':
          return a.total_quoted_amount - b.total_quoted_amount || b.id - a.id;
        case 'total_desc':
          return b.total_quoted_amount - a.total_quoted_amount || b.id - a.id;
        case 'newest':
        default: {
          const ta = a.created_at ? new Date(a.created_at).getTime() : 0;
          const tb = b.created_at ? new Date(b.created_at).getTime() : 0;
          return tb !== ta ? tb - ta : b.id - a.id;
        }
      }
    });
    return copy;
  };

  const ownerQuotations = sortQuotations(quotations.filter((q) => !isContractorQuotation(q)));
  const contractorQuotations = sortQuotations(quotations.filter((q) => isContractorQuotation(q)));

  const renderQuotationRow = (q: VendorQuotation, source: 'owner' | 'contractor') => {
    const hasAnyRecord = q.quotation_items.some((item) => item.match_status !== null);
    const isMatched =
      q.quotation_items.length > 0 &&
      q.quotation_items.every(
        (item) => item.match_status !== null && item.match_status !== 'PendingReview'
      );
    const hasPendingReview =
      hasAnyRecord &&
      q.quotation_items.some((item) => item.match_status === 'PendingReview');
    return (
      <div
        key={q.id}
        className="py-3.5 flex flex-wrap items-center justify-between gap-4"
      >
        <div>
          <div className="flex flex-wrap items-center gap-2">
            {q.vendor_logo_url ? (
              // eslint-disable-next-line @next/next/no-img-element
              <img
                src={q.vendor_logo_url}
                alt={q.vendor_name}
                className="h-6 w-6 rounded-full object-cover border border-slate-700"
              />
            ) : null}
            <span className="font-semibold text-sm text-white">{q.vendor_name}</span>
            <span className="font-mono text-xs text-slate-400">{q.quotation_id}</span>
            <span
              className={`rounded px-2 py-0.5 text-[11px] font-medium ${
                source === 'owner'
                  ? 'bg-amber-500/15 border border-amber-500/30 text-amber-300'
                  : 'bg-blue-500/15 border border-blue-500/30 text-blue-300'
              }`}
            >
              {source === 'owner' ? 'Uploaded by Owner' : 'Submitted by Contractor'}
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
                Smart Matched
              </span>
            )}
            {hasPendingReview && (
              <span className="rounded bg-amber-500/15 border border-amber-500/30 px-2 py-0.5 text-[11px] font-medium text-amber-300">
                Pending Review
              </span>
            )}
          </div>
          <p className="text-xs text-slate-400 mt-0.5">
            {q.quotation_items.length} line items · Total:{' '}
            <span className="font-mono text-slate-200">
              {currencySymbol}
              {(q.total_quoted_amount / 100).toLocaleString(undefined, {
                minimumFractionDigits: 2,
                maximumFractionDigits: 2,
              })}
            </span>
          </p>
        </div>

        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => handleRunReconcile(q.id)}
            disabled={reconcilingId === q.id}
            className={`rounded-xl disabled:opacity-50 px-4 py-2 text-xs font-semibold transition ${
              isMatched
                ? 'border border-emerald-500/40 bg-emerald-950/40 hover:bg-emerald-900/50 text-emerald-200'
                : 'bg-emerald-600 hover:bg-emerald-500 text-white'
            }`}
          >
            {reconcilingId === q.id
              ? 'Matching...'
              : isMatched
              ? 'Re-run Smart Match'
              : 'Smart Match'}
          </button>
          <Link
            href={`/reconcile/${q.id}`}
            className="rounded-xl border border-slate-700 bg-slate-950 hover:bg-slate-800 px-3.5 py-2 text-xs font-medium text-slate-200 transition"
          >
            Inspect
          </Link>
          {confirmDeleteQuoteId === q.id ? (
            <div className="inline-flex items-center gap-1.5 rounded-xl border border-red-500/40 bg-red-950/60 px-2.5 py-1.5">
              <button
                type="button"
                onClick={() => handleDeleteQuotation(q.id)}
                disabled={deletingQuoteId === q.id}
                className="rounded-lg bg-red-600 hover:bg-red-500 disabled:opacity-50 px-2.5 py-1 text-[11px] font-semibold text-white"
              >
                {deletingQuoteId === q.id ? 'Removing...' : 'Confirm'}
              </button>
              <button
                type="button"
                onClick={() => setConfirmDeleteQuoteId(null)}
                disabled={deletingQuoteId === q.id}
                className="rounded-lg bg-slate-800 hover:bg-slate-700 px-2 py-1 text-[11px] text-slate-200"
              >
                Cancel
              </button>
            </div>
          ) : (
            <button
              type="button"
              onClick={() => setConfirmDeleteQuoteId(q.id)}
              className="rounded-xl border border-red-500/40 bg-red-950/40 hover:bg-red-900/50 px-3 py-2 text-xs font-semibold text-red-200 transition"
            >
              Remove
            </button>
          )}
        </div>
      </div>
    );
  };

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
            <div className="flex items-center gap-3">
              <span className="rounded-md bg-amber-500/15 border border-amber-500/30 px-2.5 py-0.5 font-mono text-xs font-semibold text-amber-300">
                {project.project_id}
              </span>
              <span className="rounded-md bg-emerald-500/15 border border-emerald-500/30 px-2.5 py-0.5 text-xs font-medium text-emerald-300">
                {project.status}
              </span>
            </div>
            <h1 className="text-2xl font-bold text-white">{project.title}</h1>
            <p className="text-xs text-slate-400">
              Client: <span className="text-slate-200">{project.client_name || '-'}</span>
              {project.location ? ` · Location: ${project.location}` : ''} · Currency:{' '}
              <span className="font-mono text-slate-200">{project.currency}</span>
            </p>
          </div>

          <div className="flex flex-wrap items-center gap-3">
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
              onClick={handleDeleteProject}
              disabled={deleting}
              className="rounded-xl border border-red-500/40 bg-red-950/40 hover:bg-red-900/50 disabled:opacity-50 px-4 py-2 text-xs font-semibold text-red-200 transition"
            >
              {deleting ? 'Deleting...' : 'Delete Tender'}
            </button>
          </div>
        </div>
      </div>

      {error && (
        <div className="rounded-xl border border-red-500/40 bg-red-950/50 px-4 py-3 text-sm text-red-200">
          {error}
        </div>
      )}

      {infoBanner && (
        <div className="rounded-xl border border-emerald-500/40 bg-emerald-950/50 px-4 py-3 text-sm text-emerald-200">
          {infoBanner}
        </div>
      )}

      <div className="grid gap-6 lg:grid-cols-2">
        <form
          onSubmit={handleUploadBoq}
          className="rounded-2xl border border-slate-800 bg-slate-900 p-6 space-y-4"
        >
          <div>
            <h2 className="text-base font-bold text-white">1. Master BOQ Upload</h2>
            <p className="text-xs text-slate-400 mt-0.5">
              Upload a CSV file containing baseline bill of quantities items.
            </p>
          </div>
          <input
            id="workspace-boq-file"
            type="file"
            accept=".csv"
            onChange={(e) => setBoqFile(e.target.files?.[0] || null)}
            className="w-full rounded-xl border border-dashed border-slate-700 bg-slate-950 px-4 py-3 text-xs text-slate-300 file:mr-3 file:rounded-lg file:border-0 file:bg-amber-500 file:px-3 py-1.5 file:text-xs file:font-semibold file:text-slate-950"
          />
          <div className="flex justify-end">
            <button
              type="submit"
              disabled={!boqFile || uploadingBoq}
              className="rounded-xl bg-amber-500 hover:bg-amber-400 disabled:opacity-50 px-4 py-2 text-xs font-semibold text-slate-950 transition"
            >
              {uploadingBoq ? 'Uploading BOQ...' : 'Upload Master BOQ'}
            </button>
          </div>
        </form>

        <form
          onSubmit={handleUploadQuotation}
          className="rounded-2xl border border-slate-800 bg-slate-900 p-6 space-y-4"
        >
          <div>
            <h2 className="text-base font-bold text-white">2. Vendor Quotation Upload</h2>
            <p className="text-xs text-slate-400 mt-0.5">
              Upload one or multiple contractor quotations (.pdf, .png, .jpg, or .csv) for extraction &amp; auto-matching.
            </p>
          </div>
          <input
            type="text"
            value={vendorName}
            onChange={(e) => setVendorName(e.target.value)}
            placeholder="Vendor / Contractor Name (optional for AI PDF/image extraction)"
            className="w-full rounded-xl border border-slate-700 bg-slate-950 px-3.5 py-2 text-xs text-white placeholder-slate-500 focus:border-amber-500 focus:outline-none"
          />
          <input
            id="workspace-quote-file"
            type="file"
            multiple
            accept=".pdf,.png,.jpg,.jpeg,.csv"
            onChange={(e) => {
              handleSelectQuoteFiles(e.target.files);
              e.target.value = '';
            }}
            className="w-full rounded-xl border border-dashed border-slate-700 bg-slate-950 px-4 py-3 text-xs text-slate-300 file:mr-3 file:rounded-lg file:border-0 file:bg-blue-600 file:px-3 py-1.5 file:text-xs file:font-semibold file:text-white"
          />
          {quoteFiles.length > 0 && (
            <div className="space-y-1 rounded-xl border border-slate-800 bg-slate-950/70 p-3">
              <div className="flex items-center justify-between text-[11px] text-slate-400">
                <span>{quoteFiles.length} file(s) selected</span>
                <button
                  type="button"
                  onClick={() => setQuoteFiles([])}
                  className="text-red-300 hover:underline"
                >
                  Clear all
                </button>
              </div>
              {quoteFiles.map((file, idx) => (
                <div
                  key={`${file.name}-${file.size}-${idx}`}
                  className="flex items-center justify-between gap-2 text-xs text-slate-200"
                >
                  <span className="truncate">{file.name}</span>
                  <button
                    type="button"
                    onClick={() =>
                      setQuoteFiles((prev) => prev.filter((_, i) => i !== idx))
                    }
                    className="text-slate-400 hover:text-red-300 px-1"
                    aria-label={`Remove ${file.name}`}
                  >
                    &times;
                  </button>
                </div>
              ))}
            </div>
          )}
          <div className="flex justify-end">
            <button
              type="submit"
              disabled={quoteFiles.length === 0 || uploadingQuote}
              className="rounded-xl bg-blue-600 hover:bg-blue-500 disabled:opacity-50 px-4 py-2 text-xs font-semibold text-white transition"
            >
              {uploadingQuote
                ? 'Uploading Quotations...'
                : quoteFiles.length > 1
                ? `Upload ${quoteFiles.length} Quotations`
                : 'Upload Quotation'}
            </button>
          </div>
        </form>
      </div>

      {/* Single consistent toolbar: Smart Match All Bids + Bid List Sorting */}
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-slate-800 bg-slate-900/80 px-5 py-3.5">
        <div className="flex flex-wrap items-center gap-3">
          <button
            type="button"
            onClick={() => void handleSmartMatchAll()}
            disabled={smartMatchingAll || quotations.length === 0 || boqItems.length === 0}
            className="rounded-xl bg-emerald-600 hover:bg-emerald-500 disabled:opacity-40 px-4 py-2 text-xs font-semibold text-white transition"
          >
            {smartMatchingAll
              ? 'Running Smart Match...'
              : `Smart Match All Bids (${quotations.length})`}
          </button>
          <span className="text-xs text-slate-400">
            Matches every bid against the {boqItems.length} Master BOQ items in one click.
          </span>
        </div>

        <label className="flex items-center gap-2 text-xs text-slate-300">
          <span className="text-slate-400">Sort bids:</span>
          <select
            value={sortBy}
            onChange={(e) =>
              setSortBy(e.target.value as 'newest' | 'oldest' | 'name_asc' | 'total_asc' | 'total_desc')
            }
            className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-xs text-white focus:border-amber-500 focus:outline-none"
          >
            <option value="newest">Newest First</option>
            <option value="oldest">Oldest First</option>
            <option value="name_asc">Company Name (A–Z)</option>
            <option value="total_asc">Total Price (Low → High)</option>
            <option value="total_desc">Total Price (High → Low)</option>
          </select>
        </label>
      </div>

      <div className="grid gap-6 lg:grid-cols-2">
        <section className="rounded-2xl border border-slate-800 bg-slate-900 p-6 space-y-4">
          <div>
            <h2 className="text-base font-bold text-white">
              Owner-Uploaded Quotations ({ownerQuotations.length})
            </h2>
            <p className="text-xs text-slate-400">
              Uploaded by you in this workspace. Automatically matched against the{' '}
              {boqItems.length} Master BOQ items on upload.
            </p>
          </div>

          {ownerQuotations.length === 0 ? (
            <p className="text-sm text-slate-400 py-4">No owner-uploaded quotations yet.</p>
          ) : (
            <div className="divide-y divide-slate-800">
              {ownerQuotations.map((q) => renderQuotationRow(q, 'owner'))}
            </div>
          )}
        </section>

        <section className="rounded-2xl border border-slate-800 bg-slate-900 p-6 space-y-4">
          <div>
            <h2 className="text-base font-bold text-white">
              Contractor-Submitted Quotations ({contractorQuotations.length})
            </h2>
            <p className="text-xs text-slate-400">
              Submitted by contractors via the Contractor Portal. Click{' '}
              <span className="text-emerald-400 font-medium">Smart Match</span> above to match all
              bids at once.
            </p>
          </div>

          {contractorQuotations.length === 0 ? (
            <p className="text-sm text-slate-400 py-4">No contractor quotations submitted yet.</p>
          ) : (
            <div className="divide-y divide-slate-800">
              {contractorQuotations.map((q) => renderQuotationRow(q, 'contractor'))}
            </div>
          )}
        </section>
      </div>

      {/* Activity Log */}
      <section className="rounded-2xl border border-slate-800 bg-slate-900 p-6 space-y-4">
        <div className="flex items-center justify-between">
          <div>
            <h2 className="text-base font-bold text-white">Activity Log ({activityLogs.length})</h2>
            <p className="text-xs text-slate-400">
              Tracks which bids were added, deleted, or matched for this tender and when.
            </p>
          </div>
        </div>
        {activityLogs.length === 0 ? (
          <p className="text-sm text-slate-400 py-2">No bid activity recorded yet.</p>
        ) : (
          <div className="divide-y divide-slate-800 max-h-80 overflow-y-auto">
            {activityLogs.map((entry) => {
              const badgeClass =
                entry.action === 'BID_ADDED'
                  ? 'bg-emerald-500/15 text-emerald-300 border-emerald-500/30'
                  : entry.action === 'BID_DELETED'
                  ? 'bg-red-500/15 text-red-300 border-red-500/30'
                  : 'bg-amber-500/15 text-amber-300 border-amber-500/30';
              const label =
                entry.action === 'BID_ADDED'
                  ? 'Bid Added'
                  : entry.action === 'BID_DELETED'
                  ? 'Bid Deleted'
                  : 'Smart Match';
              return (
                <div key={entry.id} className="py-3 flex flex-wrap items-center justify-between gap-2 text-xs">
                  <div className="flex flex-wrap items-center gap-2 min-w-0">
                    <span className={`rounded border px-2 py-0.5 text-[10px] font-semibold ${badgeClass}`}>
                      {label}
                    </span>
                    <span className="text-slate-200 font-medium">{entry.summary}</span>
                    {entry.actor_name && (
                      <span className="text-slate-500">by {entry.actor_name}</span>
                    )}
                  </div>
                  <span className="text-[11px] text-slate-500 font-mono shrink-0">
                    {new Date(entry.created_at).toLocaleString()}
                  </span>
                </div>
              );
            })}
          </div>
        )}
      </section>

      <section className="rounded-2xl border border-slate-800 bg-slate-900 p-6 space-y-4">
        <h2 className="text-base font-bold text-white">Master BOQ Items ({boqItems.length})</h2>
        {boqItems.length === 0 ? (
          <p className="text-sm text-slate-400 py-4">No Master BOQ items imported yet.</p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs text-slate-300">
              <thead className="border-b border-slate-800 text-slate-400 uppercase">
                <tr>
                  <th className="py-2.5 pr-4">Code</th>
                  <th className="py-2.5 pr-4">Description</th>
                  <th className="py-2.5 pr-4">Qty</th>
                  <th className="py-2.5 pr-4">Unit</th>
                  <th className="py-2.5 text-right">Est. Unit Price</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-800/70">
                {boqItems.map((item) => (
                  <tr key={item.id}>
                    <td className="py-2.5 pr-4 font-mono text-amber-300">{item.item_code}</td>
                    <td className="py-2.5 pr-4 text-white">{item.description}</td>
                    <td className="py-2.5 pr-4 font-mono">{item.estimated_quantity}</td>
                    <td className="py-2.5 pr-4">{item.unit_of_measure}</td>
                    <td className="py-2.5 text-right font-mono">
                      {currencySymbol}
                      {item.estimated_unit_price.toLocaleString(undefined, {
                        minimumFractionDigits: 2,
                        maximumFractionDigits: 2,
                      })}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </main>
  );
}