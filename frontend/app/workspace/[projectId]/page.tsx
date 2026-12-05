'use client';

import Link from 'next/link';
import { useParams, useRouter } from 'next/navigation';
import { useCallback, useEffect, useState } from 'react';
import { apiRequest } from '@/lib/api';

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
  quotation_items?: { id: number }[];
}

interface ProjectDetail {
  id: number;
  project_id: string;
  title: string;
  client_name: string;
  location: string;
  currency: string;
  status: string;
  master_boq_items?: MasterBOQItem[];
  vendor_quotations?: VendorQuotation[];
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

  // Master BOQ upload state
  const [boqFile, setBoqFile] = useState<File | null>(null);
  const [uploadingBoq, setUploadingBoq] = useState(false);

  // Vendor Quotation upload state
  const [vendorName, setVendorName] = useState('');
  const [quoteFile, setQuoteFile] = useState<File | null>(null);
  const [uploadingQuote, setUploadingQuote] = useState(false);
  const [deleting, setDeleting] = useState(false);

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
      if (localStorage.getItem('buildbid_active_project_id') === String(project.id)) {
        localStorage.removeItem('buildbid_active_project_id');
      }
      router.push('/');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to delete tender');
      setDeleting(false);
    }
  };

  const loadProject = useCallback(async () => {
    if (!projectId) return;
    setLoading(true);
    setError(null);
    try {
      const data = await apiRequest<ProjectDetail>(`/api/v1/projects/${projectId}`);
      setProject(data);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load workspace');
    } finally {
      setLoading(false);
    }
  }, [projectId]);

  useEffect(() => {
    loadProject();
  }, [loadProject]);

  const handleUploadBoq = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!boqFile) return;

    setUploadingBoq(true);
    setError(null);
    setInfoBanner(null);
    try {
      const formData = new FormData();
      formData.append('file', boqFile);

      const res = await apiRequest<{ uploaded: number }>(
        `/api/v1/projects/${projectId}/boq-items/upload`,
        {
          method: 'POST',
          body: formData,
        }
      );
      setInfoBanner(`Imported ${res.uploaded} Master BOQ items from "${boqFile.name}".`);
      setBoqFile(null);
      const input = document.getElementById('workspace-boq-file') as HTMLInputElement | null;
      if (input) input.value = '';
      await loadProject();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to upload Master BOQ');
    } finally {
      setUploadingBoq(false);
    }
  };

  const handleUploadQuotation = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!vendorName.trim() || !quoteFile) return;

    setUploadingQuote(true);
    setError(null);
    setInfoBanner(null);
    try {
      const formData = new FormData();
      formData.append('vendor_name', vendorName.trim());
      formData.append('file', quoteFile);

      const res = await apiRequest<{ cached: boolean; quotation: { quotation_id: string } }>(
        `/api/v1/projects/${projectId}/quotations/upload`,
        {
          method: 'POST',
          body: formData,
        }
      );
      setInfoBanner(
        res.cached
          ? `Identical document already exists in this project (${res.quotation.quotation_id}).`
          : `Uploaded quotation "${quoteFile.name}" (${res.quotation.quotation_id}).`
      );
      setVendorName('');
      setQuoteFile(null);
      const input = document.getElementById('workspace-quote-file') as HTMLInputElement | null;
      if (input) input.value = '';
      await loadProject();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to upload vendor quotation');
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
      setError(err instanceof Error ? err.message : 'Reconciliation failed');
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
          ← Back to Tenders
        </Link>
      </main>
    );
  }

  const boqItems = project.master_boq_items || [];
  const quotations = project.vendor_quotations || [];
  const baselineTotal = boqItems.reduce(
    (sum, item) => sum + item.estimated_quantity * item.estimated_unit_price,
    0
  );

  return (
    <main className="max-w-7xl mx-auto px-6 py-8 space-y-8">
      {/* Header */}
      <div className="flex flex-wrap items-start justify-between gap-4 border-b border-slate-800 pb-6">
        <div>
          <div className="flex items-center gap-3">
            <span className="rounded-md bg-amber-500/15 border border-amber-500/30 px-2.5 py-0.5 font-mono text-xs font-semibold text-amber-400">
              {project.project_id}
            </span>
            <span className="text-xs text-slate-400">
              Client: <strong className="text-slate-200">{project.client_name}</strong>
            </span>
            <span className="text-xs text-slate-400">
              Currency: <strong className="text-slate-200">{project.currency}</strong>
            </span>
          </div>
          <h1 className="text-2xl font-bold text-white mt-2">{project.title}</h1>
        </div>

        <div className="flex flex-wrap gap-3">
          <Link
            href={`/title-deed-analysis/${project.id}`}
            className="rounded-xl border border-slate-700 bg-slate-900 hover:bg-slate-800 px-4 py-2 text-xs font-semibold text-white transition"
          >
            Tapu / Title Deed →
          </Link>
          <Link
            href={`/comparison-matrix/${project.id}`}
            className="rounded-xl bg-amber-500 hover:bg-amber-400 px-4 py-2 text-xs font-semibold text-slate-950 transition"
          >
            Open Comparison Matrix →
          </Link>
          <button
            type="button"
            onClick={handleDeleteProject}
            disabled={deleting}
            className="rounded-xl border border-red-500/40 bg-red-950/40 hover:bg-red-900/60 disabled:opacity-50 px-4 py-2 text-xs font-semibold text-red-200 transition"
          >
            {deleting ? 'Deleting...' : 'Delete Tender'}
          </button>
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

      {/* Section 1: Master BOQ Upload & Table */}
      <section className="rounded-2xl border border-slate-800 bg-slate-900 p-6 space-y-5">
        <div>
          <h2 className="text-lg font-bold text-white">1. Master Bill of Quantities (BOQ)</h2>
          <p className="text-xs text-slate-400">
            Upload your baseline BOQ file (CSV: item_code, description, unit_of_measure,
            estimated_quantity, estimated_unit_price) • {boqItems.length} items • Baseline:{' '}
            {baselineTotal.toLocaleString()} {project.currency}
          </p>
        </div>

        <form onSubmit={handleUploadBoq} className="flex flex-col sm:flex-row gap-3 items-center">
          <input
            id="workspace-boq-file"
            type="file"
            required
            accept=".csv"
            onChange={(e) => setBoqFile(e.target.files?.[0] || null)}
            className="flex-1 w-full rounded-xl border border-dashed border-slate-700 bg-slate-950 px-4 py-2.5 text-sm text-slate-300 file:mr-4 file:rounded-lg file:border-0 file:bg-amber-500 file:px-3 file:py-1.5 file:text-xs file:font-bold file:text-slate-950 hover:file:bg-amber-400"
          />
          <button
            type="submit"
            disabled={uploadingBoq || !boqFile}
            className="w-full sm:w-auto rounded-xl bg-amber-500 hover:bg-amber-400 disabled:opacity-50 px-5 py-2.5 text-xs font-bold text-slate-950 transition"
          >
            {uploadingBoq ? 'Uploading...' : 'Upload Master BOQ'}
          </button>
        </form>

        <div className="overflow-x-auto">
          <table className="w-full text-left text-sm">
            <thead className="border-b border-slate-800 text-xs uppercase text-slate-400">
              <tr>
                <th className="py-2.5 pr-4">Code</th>
                <th className="py-2.5 pr-4">Description</th>
                <th className="py-2.5 pr-4">Unit</th>
                <th className="py-2.5 pr-4 text-right">Est. Qty</th>
                <th className="py-2.5 pr-4 text-right">Baseline Unit</th>
                <th className="py-2.5 text-right">Baseline Total</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-800/70 text-slate-200">
              {boqItems.length === 0 ? (
                <tr>
                  <td colSpan={6} className="py-6 text-center text-xs text-slate-500">
                    No Master BOQ uploaded yet. Choose a CSV file above to populate baseline items.
                  </td>
                </tr>
              ) : (
                boqItems.map((item) => (
                  <tr key={item.id}>
                    <td className="py-2.5 pr-4 font-mono text-xs text-amber-400">{item.item_code}</td>
                    <td className="py-2.5 pr-4">{item.description}</td>
                    <td className="py-2.5 pr-4 text-slate-400">{item.unit_of_measure}</td>
                    <td className="py-2.5 pr-4 text-right">{item.estimated_quantity}</td>
                    <td className="py-2.5 pr-4 text-right">
                      {item.estimated_unit_price.toLocaleString()}
                    </td>
                    <td className="py-2.5 text-right font-semibold">
                      {(item.estimated_quantity * item.estimated_unit_price).toLocaleString()}{' '}
                      {project.currency}
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </section>

      {/* Section 2: Vendor Quotation Documents */}
      <section className="rounded-2xl border border-slate-800 bg-slate-900 p-6 space-y-5">
        <div>
          <h2 className="text-lg font-bold text-white">2. Vendor Quotations ({quotations.length})</h2>
          <p className="text-xs text-slate-400">
            Upload contractor quotation documents (PDF, Excel, or CSV) or receive submissions via
            tender code <span className="font-mono text-amber-400">{project.project_id}</span>.
          </p>
        </div>

        <form
          onSubmit={handleUploadQuotation}
          className="grid grid-cols-1 md:grid-cols-12 gap-3 items-center"
        >
          <input
            type="text"
            required
            placeholder="Vendor / Contractor Name"
            value={vendorName}
            onChange={(e) => setVendorName(e.target.value)}
            className="md:col-span-4 rounded-xl border border-slate-700 bg-slate-950 px-3.5 py-2.5 text-sm text-white placeholder-slate-500"
          />
          <input
            id="workspace-quote-file"
            type="file"
            required
            accept=".pdf,.xlsx,.xls,.csv"
            onChange={(e) => setQuoteFile(e.target.files?.[0] || null)}
            className="md:col-span-6 rounded-xl border border-dashed border-slate-700 bg-slate-950 px-3.5 py-2 text-sm text-slate-300 file:mr-3 file:rounded-lg file:border-0 file:bg-blue-600 file:px-3 file:py-1.5 file:text-xs file:font-semibold file:text-white hover:file:bg-blue-500"
          />
          <button
            type="submit"
            disabled={uploadingQuote || !quoteFile}
            className="md:col-span-2 rounded-xl bg-blue-600 hover:bg-blue-500 disabled:opacity-50 px-4 py-2.5 text-xs font-bold text-white transition"
          >
            {uploadingQuote ? 'Uploading...' : 'Upload Quote'}
          </button>
        </form>

        <div className="overflow-x-auto">
          <table className="w-full text-left text-sm">
            <thead className="border-b border-slate-800 text-xs uppercase text-slate-400">
              <tr>
                <th className="py-2.5 pr-4">Quotation ID</th>
                <th className="py-2.5 pr-4">Vendor</th>
                <th className="py-2.5 pr-4">Status / Items</th>
                <th className="py-2.5 pr-4 text-right">Total Quoted</th>
                <th className="py-2.5 text-right">Actions</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-800/70 text-slate-200">
              {quotations.length === 0 ? (
                <tr>
                  <td colSpan={5} className="py-6 text-center text-xs text-slate-500">
                    No quotations uploaded yet. Upload a document above or share code{' '}
                    <span className="font-mono text-amber-400">{project.project_id}</span>.
                  </td>
                </tr>
              ) : (
                quotations.map((q) => (
                  <tr key={q.id}>
                    <td className="py-3 pr-4 font-mono text-xs text-blue-400">{q.quotation_id}</td>
                    <td className="py-3 pr-4 font-medium text-white">{q.vendor_name}</td>
                    <td className="py-3 pr-4 text-xs text-slate-400">
                      {q.extraction_status} • {q.quotation_items?.length ?? 0} line(s)
                    </td>
                    <td className="py-3 pr-4 text-right font-semibold">
                      {q.total_quoted_amount.toLocaleString()} {project.currency}
                    </td>
                    <td className="py-3 text-right space-x-2">
                      <button
                        type="button"
                        onClick={() => handleRunReconcile(q.id)}
                        disabled={
                          reconcilingId === q.id ||
                          boqItems.length === 0 ||
                          (q.quotation_items?.length ?? 0) === 0
                        }
                        className="rounded-lg bg-emerald-600 hover:bg-emerald-500 disabled:opacity-40 px-3 py-1.5 text-xs font-semibold text-white transition"
                      >
                        {reconcilingId === q.id ? 'Matching...' : 'Run Fuzzy Match'}
                      </button>
                      <Link
                        href={`/reconcile/${q.id}`}
                        className="inline-block rounded-lg border border-slate-700 bg-slate-800 hover:bg-slate-700 px-3 py-1.5 text-xs font-medium text-slate-200"
                      >
                        Review Matches
                      </Link>
                    </td>
                  </tr>
                ))
              )}
            </tbody>
          </table>
        </div>
      </section>
    </main>
  );
}