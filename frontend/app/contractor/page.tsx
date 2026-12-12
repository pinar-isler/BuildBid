'use client';

import { useCallback, useEffect, useState } from 'react';
import { apiRequest, type ApiError } from '@/lib/api';

interface TenderSummary {
  id: number;
  project_id: string;
  title: string;
  client_name: string;
  currency: string;
  status: string;
}

interface AuthUser {
  id?: number | string;
  email?: string;
}

const LEGACY_STORAGE_KEY = 'buildbid_contractor_tenders';

function getStorageKey(user: AuthUser | null): string | null {
  if (!user) return null;
  const identifier = String(user.id ?? user.email ?? '').trim().toLowerCase();
  return identifier ? `buildbid_contractor_tenders:${identifier}` : null;
}

function formatAccessError(err: unknown, fallback: string): string {
  const status = (err as ApiError | undefined)?.status;
  if (status === 401) return 'Session expired or unauthenticated. Please sign in again.';
  if (status === 403) return 'You do not have permission to perform this action on this project.';
  return err instanceof Error ? err.message : fallback;
}
export default function ContractorPortalPage() {
  const [storageKey, setStorageKey] = useState<string | null>(null);
  const [searchCode, setSearchCode] = useState('');
  const [joinedTenders, setJoinedTenders] = useState<TenderSummary[]>([]);
  const [selectedTender, setSelectedTender] = useState<TenderSummary | null>(null);
  const [vendorName, setVendorName] = useState('');
  const [quoteFile, setQuoteFile] = useState<File | null>(null);
  const [loading, setLoading] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [successMsg, setSuccessMsg] = useState<string | null>(null);

  useEffect(() => {
    let active = true;

    try {
      localStorage.removeItem(LEGACY_STORAGE_KEY);
    } catch {
      // ignore storage errors
    }

    (async () => {
      try {
        const me = await apiRequest<AuthUser>('/api/v1/auth/me');
        if (!active) return;

        const key = getStorageKey(me);
        setStorageKey(key);
        setJoinedTenders([]);
        setSelectedTender(null);

        if (key) {
          const saved = localStorage.getItem(key);
          if (saved) {
            const parsed = JSON.parse(saved);
            if (Array.isArray(parsed)) {
              setJoinedTenders(parsed);
            }
          }
        }
      } catch {
        if (!active) return;
        setStorageKey(null);
        setJoinedTenders([]);
        setSelectedTender(null);
      }
    })();

    return () => {
      active = false;
    };
  }, []);

  const persistTenders = useCallback(
    (list: TenderSummary[]) => {
      setJoinedTenders(list);
      if (!storageKey) return;
      try {
        localStorage.setItem(storageKey, JSON.stringify(list));
      } catch {
        // ignore storage errors
      }
    },
    [storageKey]
  );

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
      setError(formatAccessError(err, ''));
    } finally {
      setLoading(false);
    }
  };

  const handleUploadQuotation = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!selectedTender) return;

    if (!vendorName.trim() || !quoteFile) {
      setError('Enter your company name and select a quotation document (PDF, XLSX, or CSV).');
      return;
    }

    setSubmitting(true);
    setError(null);
    setSuccessMsg(null);

    try {
      const formData = new FormData();
      formData.append('vendor_name', vendorName.trim());
      formData.append('file', quoteFile);

      const res = await apiRequest<{
        cached: boolean;
        quotation: { quotation_id: string };
      }>(`/api/v1/projects/${selectedTender.id}/quotations/upload`, {
        method: 'POST',
        body: formData,
      });

      setSuccessMsg(
        res.cached
          ? `Document already uploaded for this tender (loaded from SHA-256 cache: ${res.quotation.quotation_id}).`
          : `Uploaded "${quoteFile.name}" (${res.quotation.quotation_id}) to ${selectedTender.title}.`
      );
      setQuoteFile(null);
      const fileInput = document.getElementById('contractor-quote-file') as HTMLInputElement | null;
      if (fileInput) fileInput.value = '';
    } catch (err) {
      setError(formatAccessError(err, ''));
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <main className="max-w-5xl mx-auto px-6 py-10 space-y-8">
      <div>
        <h1 className="text-2xl font-bold text-white">Contractor Bid Portal</h1>
        <p className="text-sm text-slate-400 mt-1">
          Enter the tender code shared by the landowner to join and upload your quotation document.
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
          onSubmit={handleUploadQuotation}
          className="rounded-2xl border border-slate-800 bg-slate-900 p-6 space-y-5"
        >
          <div className="border-b border-slate-800 pb-4">
            <h2 className="text-lg font-bold text-white">
              Upload Quotation â€” {selectedTender.title}
            </h2>
            <p className="text-xs text-slate-400">
              Code: {selectedTender.project_id} â€¢ Currency: {selectedTender.currency}
            </p>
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
              placeholder="e.g. YÄ±lmaz Ä°nÅŸaat A.Åž."
              className="w-full rounded-xl border border-slate-700 bg-slate-950 px-4 py-2.5 text-sm text-white placeholder-slate-500 focus:border-blue-500 focus:outline-none"
            />
          </div>

          <div>
            <label className="block text-xs font-medium text-slate-400 mb-1">
              Quotation Document (PDF, Excel, or CSV)
            </label>
            <input
              id="contractor-quote-file"
              type="file"
              required
              accept=".pdf,.xlsx,.xls,.csv"
              onChange={(e) => setQuoteFile(e.target.files?.[0] || null)}
              className="w-full rounded-xl border border-dashed border-slate-700 bg-slate-950 px-4 py-4 text-sm text-slate-300 file:mr-4 file:rounded-lg file:border-0 file:bg-blue-600 file:px-4 file:py-2 file:text-xs file:font-semibold file:text-white hover:file:bg-blue-500"
            />
          </div>

          <div className="flex justify-end">
            <button
              type="submit"
              disabled={submitting}
              className="rounded-xl bg-emerald-600 hover:bg-emerald-500 disabled:opacity-50 px-6 py-2.5 text-sm font-semibold text-white transition"
            >
              {submitting ? 'Uploading...' : 'Upload Quotation Document'}
            </button>
          </div>
        </form>
      )}
    </main>
  );
}