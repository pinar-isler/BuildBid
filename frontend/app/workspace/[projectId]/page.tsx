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

interface VendorQuotation {
  id: number;
  quotation_id: string;
  vendor_name: string;
  total_quoted_amount: number;
  extraction_status: string;
  quotation_items: { id: number }[];
}

interface ProjectDetail {
  id: number;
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
    | { id?: number; ID?: number }[]
    | undefined;
  return {
    id: Number(raw.id ?? raw.ID ?? idx + 1),
    quotation_id: String(raw.quotation_id ?? raw.QuotationID ?? ''),
    vendor_name: String(raw.vendor_name ?? raw.VendorName ?? 'Unknown Vendor'),
    total_quoted_amount: Number(raw.total_quoted_amount ?? raw.TotalQuotedAmount ?? 0),
    extraction_status: String(raw.extraction_status ?? raw.ExtractionStatus ?? 'Completed'),
    quotation_items: Array.isArray(itemsRaw)
      ? itemsRaw.map((it, i) => ({ id: Number(it.id ?? it.ID ?? i + 1) }))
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

  return {
    id: Number(raw.id ?? raw.ID ?? 0),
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

  const [boqFile, setBoqFile] = useState<File | null>(null);
  const [uploadingBoq, setUploadingBoq] = useState(false);

  const [vendorName, setVendorName] = useState('');
  const [quoteFile, setQuoteFile] = useState<File | null>(null);
  const [uploadingQuote, setUploadingQuote] = useState(false);
  const [deleting, setDeleting] = useState(false);

  const loadProject = useCallback(async () => {
    if (!projectId) {
      setLoading(false);
      return;
    }
    setLoading(true);
    setError(null);
    try {
      const data = await apiRequest<Record<string, unknown>>(`/api/v1/projects/${projectId}`);
      setProject(normalizeProjectDetail(data));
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

  const handleUploadQuotation = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!quoteFile || !projectId) return;

    setUploadingQuote(true);
    setError(null);
    setInfoBanner(null);
    try {
      const formData = new FormData();
      if (vendorName.trim()) {
        formData.append('vendor_name', vendorName.trim());
      }
      formData.append('file', quoteFile);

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

      setInfoBanner(
        isCached
          ? `Identical document already exists in this project${qCode ? ` (${qCode})` : ''}.`
          : `Uploaded quotation "${quoteFile.name}"${qCode ? ` (${qCode})` : ''}.`
      );
      setVendorName('');
      setQuoteFile(null);
      const input = document.getElementById('workspace-quote-file') as HTMLInputElement | null;
      if (input) input.value = '';
      await loadProject();
    } catch (err) {
      setError(formatAccessError(err, 'Failed to upload vendor quotation'));
    } finally {
      setUploadingQuote(false);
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
      setError(formatAccessError(err, 'Reconciliation failed'));
      setReconcilingId(null);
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
              Upload a contractor quotation (.pdf, .png, .jpg, or .csv) for extraction.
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
            accept=".pdf,.png,.jpg,.jpeg,.csv"
            onChange={(e) => setQuoteFile(e.target.files?.[0] || null)}
            className="w-full rounded-xl border border-dashed border-slate-700 bg-slate-950 px-4 py-3 text-xs text-slate-300 file:mr-3 file:rounded-lg file:border-0 file:bg-blue-600 file:px-3 py-1.5 file:text-xs file:font-semibold file:text-white"
          />
          <div className="flex justify-end">
            <button
              type="submit"
              disabled={!quoteFile || uploadingQuote}
              className="rounded-xl bg-blue-600 hover:bg-blue-500 disabled:opacity-50 px-4 py-2 text-xs font-semibold text-white transition"
            >
              {uploadingQuote ? 'Uploading Quotation...' : 'Upload Quotation'}
            </button>
          </div>
        </form>
      </div>

      <section className="rounded-2xl border border-slate-800 bg-slate-900 p-6 space-y-4">
        <div className="flex items-center justify-between">
          <div>
            <h2 className="text-base font-bold text-white">
              Vendor Quotations ({quotations.length})
            </h2>
            <p className="text-xs text-slate-400">
              Run reconciliation to match extracted quote items against the {boqItems.length} Master
              BOQ items.
            </p>
          </div>
        </div>

        {quotations.length === 0 ? (
          <p className="text-sm text-slate-400 py-4">No vendor quotations uploaded yet.</p>
        ) : (
          <div className="divide-y divide-slate-800">
            {quotations.map((q) => (
              <div
                key={q.id}
                className="py-3.5 flex flex-wrap items-center justify-between gap-4"
              >
                <div>
                  <div className="flex items-center gap-2">
                    <span className="font-semibold text-sm text-white">{q.vendor_name}</span>
                    <span className="font-mono text-xs text-slate-400">{q.quotation_id}</span>
                    <span className="rounded bg-slate-800 px-2 py-0.5 text-[11px] text-slate-300">
                      {q.extraction_status}
                    </span>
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
                    className="rounded-xl bg-emerald-600 hover:bg-emerald-500 disabled:opacity-50 px-4 py-2 text-xs font-semibold text-white transition"
                  >
                    {reconcilingId === q.id ? 'Reconciling...' : 'Run Fuzzy Match'}
                  </button>
                  <Link
                    href={`/reconcile/${q.id}`}
                    className="rounded-xl border border-slate-700 bg-slate-950 hover:bg-slate-800 px-3.5 py-2 text-xs font-medium text-slate-200 transition"
                  >
                    Inspect
                  </Link>
                </div>
              </div>
            ))}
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