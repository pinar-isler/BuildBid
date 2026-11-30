'use client';

import { useEffect, useState } from 'react';
import { apiRequest } from '@/lib/api';

interface TenderSummary {
  id: number;
  project_id: string;
  title: string;
  client_name: string;
  currency: string;
  status: string;
}

interface QuoteLineInput {
  raw_description: string;
  unit_of_measure: string;
  quantity: string;
  quoted_unit_price: string;
}

async function computeSha256(text: string): Promise<string> {
  const data = new TextEncoder().encode(text);
  const hashBuffer = await crypto.subtle.digest('SHA-256', data);
  return Array.from(new Uint8Array(hashBuffer))
    .map((b) => b.toString(16).padStart(2, '0'))
    .join('');
}

export default function ContractorPortalPage() {
  const [searchCode, setSearchCode] = useState('');
  const [joinedTenders, setJoinedTenders] = useState<TenderSummary[]>([]);
  const [selectedTender, setSelectedTender] = useState<TenderSummary | null>(null);
  const [vendorName, setVendorName] = useState('');
  const [lines, setLines] = useState<QuoteLineInput[]>([
    { raw_description: '', unit_of_measure: 'm3', quantity: '', quoted_unit_price: '' },
  ]);
  const [loading, setLoading] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [successMsg, setSuccessMsg] = useState<string | null>(null);

  useEffect(() => {
    try {
      const saved = localStorage.getItem('buildbid_contractor_tenders');
      if (saved) setJoinedTenders(JSON.parse(saved));
    } catch {
      // ignore corrupted storage
    }
  }, []);

  const persistTenders = (list: TenderSummary[]) => {
    setJoinedTenders(list);
    localStorage.setItem('buildbid_contractor_tenders', JSON.stringify(list));
  };

  const handleLookup = async (e: React.FormEvent) => {
    e.preventDefault();
    const code = searchCode.trim().toUpperCase();
    if (!code) return;

    setLoading(true);
    setError(null);
    setSuccessMsg(null);
    try {
      const tender = await apiRequest<TenderSummary>(
        `/api/v1/projects/lookup/${encodeURIComponent(code)}`
      );
      const updated = [tender, ...joinedTenders.filter((t) => t.id !== tender.id)];
      persistTenders(updated);
      setSelectedTender(tender);
      setSearchCode('');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Tender not found');
    } finally {
      setLoading(false);
    }
  };

  const updateLine = (idx: number, field: keyof QuoteLineInput, value: string) => {
    setLines((prev) => prev.map((line, i) => (i === idx ? { ...line, [field]: value } : line)));
  };

  const addLine = () => {
    setLines((prev) => [
      ...prev,
      { raw_description: '', unit_of_measure: 'm3', quantity: '', quoted_unit_price: '' },
    ]);
  };

  const removeLine = (idx: number) => {
    if (lines.length === 1) return;
    setLines((prev) => prev.filter((_, i) => i !== idx));
  };

  const handleSubmitQuotation = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!selectedTender) return;

    const validItems = lines
      .filter((l) => l.raw_description.trim() && Number(l.quantity) > 0 && Number(l.quoted_unit_price) >= 0)
      .map((l, i) => ({
        quote_item_id: `QI-${Date.now()}-${i + 1}`,
        raw_description: l.raw_description.trim(),
        unit_of_measure: l.unit_of_measure.trim() || 'adet',
        quantity: Number(l.quantity),
        quoted_unit_price: Number(l.quoted_unit_price),
        is_tax_included: false,
      }));

    if (!vendorName.trim() || validItems.length === 0) {
      setError('Enter your company name and at least one valid line item.');
      return;
    }

    setSubmitting(true);
    setError(null);
    setSuccessMsg(null);

    try {
      const payloadSignature = JSON.stringify({
        projectId: selectedTender.id,
        vendor: vendorName.trim(),
        items: validItems,
      });
      const hash = await computeSha256(payloadSignature);

      const res = await apiRequest<{ cached: boolean; quotation: { quotation_id: string } }>(
        `/api/v1/projects/${selectedTender.id}/quotations`,
        {
          method: 'POST',
          body: JSON.stringify({
            quotation_id: `QT-${Date.now()}`,
            vendor_name: vendorName.trim(),
            document_hash_sha256: hash,
            extraction_status: 'Parsed',
            items: validItems,
          }),
        }
      );

      setSuccessMsg(
        res.cached
          ? 'Identical quotation already submitted (loaded from project cache).'
          : `Quotation ${res.quotation.quotation_id} submitted to ${selectedTender.title}.`
      );
      setLines([{ raw_description: '', unit_of_measure: 'm3', quantity: '', quoted_unit_price: '' }]);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to submit quotation');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <main className="max-w-5xl mx-auto px-6 py-10 space-y-8">
      <div>
        <h1 className="text-2xl font-bold text-white">Contractor Bid Portal</h1>
        <p className="text-sm text-slate-400 mt-1">
          Enter the tender code shared by the landowner to join and submit your itemized quotation.
        </p>
      </div>

      {error && (
        <div className="rounded-xl border border-red-500/40 bg-red-950/50 px-4 py-3 text-sm text-red-200">
          {error}
        </div>
      )}

      {successMsg && (
        <div className="rounded-xl border border-emerald-500/40 bg-emerald-950/50 px-4 py-3 text-sm text-emerald-200">
          {successMsg}
        </div>
      )}

      <form
        onSubmit={handleLookup}
        className="rounded-2xl border border-slate-800 bg-slate-900 p-6 flex flex-col sm:flex-row gap-3"
      >
        <input
          type="text"
          value={searchCode}
          onChange={(e) => setSearchCode(e.target.value)}
          placeholder="Enter Tender Code (e.g. BB-2026-4821)"
          className="flex-1 rounded-xl border border-slate-700 bg-slate-950 px-4 py-2.5 text-sm text-white placeholder-slate-500 focus:border-blue-500 focus:outline-none"
        />
        <button
          type="submit"
          disabled={loading}
          className="rounded-xl bg-blue-600 hover:bg-blue-500 disabled:opacity-50 px-5 py-2.5 text-sm font-semibold text-white transition"
        >
          {loading ? 'Searching...' : 'Join Tender'}
        </button>
      </form>

      {joinedTenders.length > 0 && (
        <section className="space-y-3">
          <h2 className="text-sm font-semibold uppercase tracking-wider text-slate-400">
            Your Joined Tenders
          </h2>
          <div className="grid gap-3 sm:grid-cols-2">
            {joinedTenders.map((t) => {
              const active = selectedTender?.id === t.id;
              return (
                <button
                  key={t.id}
                  type="button"
                  onClick={() => {
                    setSelectedTender(t);
                    setError(null);
                    setSuccessMsg(null);
                  }}
                  className={`text-left rounded-xl border p-4 transition ${
                    active
                      ? 'border-blue-500 bg-blue-950/30'
                      : 'border-slate-800 bg-slate-900 hover:border-slate-700'
                  }`}
                >
                  <div className="flex items-center justify-between">
                    <span className="font-mono text-xs text-blue-400">{t.project_id}</span>
                    <span className="text-xs text-slate-400">{t.currency}</span>
                  </div>
                  <p className="font-semibold text-white mt-1">{t.title}</p>
                  <p className="text-xs text-slate-400 mt-0.5">Client: {t.client_name}</p>
                </button>
              );
            })}
          </div>
        </section>
      )}

      {selectedTender && (
        <form
          onSubmit={handleSubmitQuotation}
          className="rounded-2xl border border-slate-800 bg-slate-900 p-6 space-y-5"
        >
          <div className="flex items-center justify-between border-b border-slate-800 pb-4">
            <div>
              <h2 className="text-lg font-bold text-white">
                Submit Bid — {selectedTender.title}
              </h2>
              <p className="text-xs text-slate-400">
                Code: {selectedTender.project_id} • Currency: {selectedTender.currency}
              </p>
            </div>
            <button
              type="button"
              onClick={addLine}
              className="rounded-lg border border-slate-700 bg-slate-800 hover:bg-slate-700 px-3 py-1.5 text-xs font-medium text-white"
            >
              + Add Line Item
            </button>
          </div>

          <div>
            <label className="block text-xs font-medium text-slate-400 mb-1">
              Contractor / Company Name
            </label>
            <input
              type="text"
              required
              value={vendorName}
              onChange={(e) => setVendorName(e.target.value)}
              placeholder="e.g. Yılmaz İnşaat A.Ş."
              className="w-full rounded-xl border border-slate-700 bg-slate-950 px-4 py-2.5 text-sm text-white placeholder-slate-500 focus:border-blue-500 focus:outline-none"
            />
          </div>

          <div className="space-y-3">
            {lines.map((line, idx) => (
              <div
                key={idx}
                className="grid grid-cols-1 md:grid-cols-12 gap-2 items-center rounded-xl border border-slate-800 bg-slate-950/70 p-3"
              >
                <input
                  type="text"
                  required
                  placeholder="Work item description (e.g. C30/37 Hazır Beton)"
                  value={line.raw_description}
                  onChange={(e) => updateLine(idx, 'raw_description', e.target.value)}
                  className="md:col-span-5 rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-sm text-white placeholder-slate-500"
                />
                <input
                  type="text"
                  required
                  placeholder="Unit (m3, ton, m2)"
                  value={line.unit_of_measure}
                  onChange={(e) => updateLine(idx, 'unit_of_measure', e.target.value)}
                  className="md:col-span-2 rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-sm text-white placeholder-slate-500"
                />
                <input
                  type="number"
                  step="any"
                  min="0.01"
                  required
                  placeholder="Quantity"
                  value={line.quantity}
                  onChange={(e) => updateLine(idx, 'quantity', e.target.value)}
                  className="md:col-span-2 rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-sm text-white placeholder-slate-500"
                />
                <input
                  type="number"
                  step="any"
                  min="0"
                  required
                  placeholder={`Unit Price (${selectedTender.currency})`}
                  value={line.quoted_unit_price}
                  onChange={(e) => updateLine(idx, 'quoted_unit_price', e.target.value)}
                  className="md:col-span-2 rounded-lg border border-slate-700 bg-slate-900 px-3 py-2 text-sm text-white placeholder-slate-500"
                />
                <button
                  type="button"
                  onClick={() => removeLine(idx)}
                  disabled={lines.length === 1}
                  className="md:col-span-1 text-xs text-slate-400 hover:text-red-400 disabled:opacity-30 py-2"
                >
                  Remove
                </button>
              </div>
            ))}
          </div>

          <div className="flex justify-end">
            <button
              type="submit"
              disabled={submitting}
              className="rounded-xl bg-emerald-600 hover:bg-emerald-500 disabled:opacity-50 px-6 py-2.5 text-sm font-semibold text-white transition"
            >
              {submitting ? 'Submitting...' : 'Submit Quotation to Tender'}
            </button>
          </div>
        </form>
      )}
    </main>
  );
}