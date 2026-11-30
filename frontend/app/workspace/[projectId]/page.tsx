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

async function computeSha256(text: string): Promise<string> {
  const data = new TextEncoder().encode(text);
  const hashBuffer = await crypto.subtle.digest('SHA-256', data);
  return Array.from(new Uint8Array(hashBuffer))
    .map((b) => b.toString(16).padStart(2, '0'))
    .join('');
}

export default function ProjectWorkspacePage() {
  const params = useParams();
  const router = useRouter();
  const projectId = String(params?.projectId || '');

  const [project, setProject] = useState<ProjectDetail | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [reconcilingId, setReconcilingId] = useState<number | null>(null);

  // Add BOQ Item form state
  const [itemCode, setItemCode] = useState('');
  const [description, setDescription] = useState('');
  const [unit, setUnit] = useState('m3');
  const [estQty, setEstQty] = useState('');
  const [estPrice, setEstPrice] = useState('');
  const [savingBoq, setSavingBoq] = useState(false);

  // Add Manual Vendor Quotation form state
  const [vendorName, setVendorName] = useState('');
  const [quoteDesc, setQuoteDesc] = useState('');
  const [quoteUnit, setQuoteUnit] = useState('m3');
  const [quoteQty, setQuoteQty] = useState('');
  const [quotePrice, setQuotePrice] = useState('');
  const [savingQuote, setSavingQuote] = useState(false);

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

  const handleAddBoq = async (e: React.FormEvent) => {
    e.preventDefault();
    setSavingBoq(true);
    setError(null);
    try {
      await apiRequest(`/api/v1/projects/${projectId}/boq-items`, {
        method: 'POST',
        body: JSON.stringify({
          item_code: itemCode.trim(),
          description: description.trim(),
          unit_of_measure: unit.trim(),
          estimated_quantity: Number(estQty),
          estimated_unit_price: Number(estPrice) || 0,
        }),
      });
      setItemCode('');
      setDescription('');
      setEstQty('');
      setEstPrice('');
      await loadProject();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to add BOQ item');
    } finally {
      setSavingBoq(false);
    }
  };

  const handleAddQuotation = async (e: React.FormEvent) => {
    e.preventDefault();
    setSavingQuote(true);
    setError(null);
    try {
      const itemPayload = {
        quote_item_id: `QI-${Date.now()}`,
        raw_description: quoteDesc.trim(),
        unit_of_measure: quoteUnit.trim(),
        quantity: Number(quoteQty),
        quoted_unit_price: Number(quotePrice),
        is_tax_included: false,
      };
      const hash = await computeSha256(
        JSON.stringify({ projectId, vendor: vendorName.trim(), itemPayload })
      );

      await apiRequest(`/api/v1/projects/${projectId}/quotations`, {
        method: 'POST',
        body: JSON.stringify({
          quotation_id: `QT-${Date.now()}`,
          vendor_name: vendorName.trim(),
          document_hash_sha256: hash,
          extraction_status: 'Parsed',
          items: [itemPayload],
        }),
      });
      setVendorName('');
      setQuoteDesc('');
      setQuoteQty('');
      setQuotePrice('');
      await loadProject();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to add quotation');
    } finally {
      setSavingQuote(false);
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
        </div>
      </div>

      {error && (
        <div className="rounded-xl border border-red-500/40 bg-red-950/50 px-4 py-3 text-sm text-red-200">
          {error}
        </div>
      )}

      {/* Section 1: Master BOQ Items */}
      <section className="rounded-2xl border border-slate-800 bg-slate-900 p-6 space-y-5">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h2 className="text-lg font-bold text-white">1. Master Bill of Quantities (BOQ)</h2>
            <p className="text-xs text-slate-400">
              Baseline reference items used to benchmark contractor quotes ({boqItems.length} items •
              Baseline: {baselineTotal.toLocaleString()} {project.currency})
            </p>
          </div>
        </div>

        <form onSubmit={handleAddBoq} className="grid grid-cols-1 md:grid-cols-12 gap-2">
          <input
            type="text"
            required
            placeholder="Code (e.g. POZ-01)"
            value={itemCode}
            onChange={(e) => setItemCode(e.target.value)}
            className="md:col-span-2 rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white placeholder-slate-500"
          />
          <input
            type="text"
            required
            placeholder="Description (e.g. C30/37 Beton Dökümü)"
            value={description}
            onChange={(e) => setDescription(e.target.value)}
            className="md:col-span-4 rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white placeholder-slate-500"
          />
          <input
            type="text"
            required
            placeholder="Unit (m3)"
            value={unit}
            onChange={(e) => setUnit(e.target.value)}
            className="md:col-span-1 rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white placeholder-slate-500"
          />
          <input
            type="number"
            step="any"
            min="0.01"
            required
            placeholder="Est. Qty"
            value={estQty}
            onChange={(e) => setEstQty(e.target.value)}
            className="md:col-span-2 rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white placeholder-slate-500"
          />
          <input
            type="number"
            step="any"
            min="0"
            required
            placeholder={`Est. Unit Price (${project.currency})`}
            value={estPrice}
            onChange={(e) => setEstPrice(e.target.value)}
            className="md:col-span-2 rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white placeholder-slate-500"
          />
          <button
            type="submit"
            disabled={savingBoq}
            className="md:col-span-1 rounded-lg bg-amber-500 hover:bg-amber-400 disabled:opacity-50 px-3 py-2 text-xs font-bold text-slate-950"
          >
            {savingBoq ? '...' : '+ Add'}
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
                    No Master BOQ items yet. Add at least one reference item above.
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

      {/* Section 2: Vendor Quotations */}
      <section className="rounded-2xl border border-slate-800 bg-slate-900 p-6 space-y-5">
        <div>
          <h2 className="text-lg font-bold text-white">2. Vendor Quotations ({quotations.length})</h2>
          <p className="text-xs text-slate-400">
            Quotations submitted by contractors or entered manually. Run fuzzy reconciliation to map
            line items to your Master BOQ.
          </p>
        </div>

        <form onSubmit={handleAddQuotation} className="grid grid-cols-1 md:grid-cols-12 gap-2">
          <input
            type="text"
            required
            placeholder="Vendor Name"
            value={vendorName}
            onChange={(e) => setVendorName(e.target.value)}
            className="md:col-span-3 rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white placeholder-slate-500"
          />
          <input
            type="text"
            required
            placeholder="Quoted Item Description"
            value={quoteDesc}
            onChange={(e) => setQuoteDesc(e.target.value)}
            className="md:col-span-3 rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white placeholder-slate-500"
          />
          <input
            type="text"
            required
            placeholder="Unit"
            value={quoteUnit}
            onChange={(e) => setQuoteUnit(e.target.value)}
            className="md:col-span-1 rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white placeholder-slate-500"
          />
          <input
            type="number"
            step="any"
            min="0.01"
            required
            placeholder="Qty"
            value={quoteQty}
            onChange={(e) => setQuoteQty(e.target.value)}
            className="md:col-span-2 rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white placeholder-slate-500"
          />
          <input
            type="number"
            step="any"
            min="0"
            required
            placeholder="Unit Price"
            value={quotePrice}
            onChange={(e) => setQuotePrice(e.target.value)}
            className="md:col-span-2 rounded-lg border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white placeholder-slate-500"
          />
          <button
            type="submit"
            disabled={savingQuote}
            className="md:col-span-1 rounded-lg bg-blue-600 hover:bg-blue-500 disabled:opacity-50 px-3 py-2 text-xs font-bold text-white"
          >
            {savingQuote ? '...' : '+ Add'}
          </button>
        </form>

        <div className="overflow-x-auto">
          <table className="w-full text-left text-sm">
            <thead className="border-b border-slate-800 text-xs uppercase text-slate-400">
              <tr>
                <th className="py-2.5 pr-4">Quotation ID</th>
                <th className="py-2.5 pr-4">Vendor</th>
                <th className="py-2.5 pr-4">Items</th>
                <th className="py-2.5 pr-4 text-right">Total Quoted</th>
                <th className="py-2.5 text-right">Actions</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-800/70 text-slate-200">
              {quotations.length === 0 ? (
                <tr>
                  <td colSpan={5} className="py-6 text-center text-xs text-slate-500">
                    No quotations received yet. Share tender code{' '}
                    <span className="font-mono text-amber-400">{project.project_id}</span> with
                    contractors or add one above.
                  </td>
                </tr>
              ) : (
                quotations.map((q) => (
                  <tr key={q.id}>
                    <td className="py-3 pr-4 font-mono text-xs text-blue-400">{q.quotation_id}</td>
                    <td className="py-3 pr-4 font-medium text-white">{q.vendor_name}</td>
                    <td className="py-3 pr-4 text-slate-400">
                      {q.quotation_items?.length ?? 0} line(s)
                    </td>
                    <td className="py-3 pr-4 text-right font-semibold">
                      {q.total_quoted_amount.toLocaleString()} {project.currency}
                    </td>
                    <td className="py-3 text-right space-x-2">
                      <button
                        type="button"
                        onClick={() => handleRunReconcile(q.id)}
                        disabled={reconcilingId === q.id || boqItems.length === 0}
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