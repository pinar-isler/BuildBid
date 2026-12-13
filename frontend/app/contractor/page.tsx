'use client';

import { useCallback, useEffect, useRef, useState } from 'react';
import { apiRequest, type ApiError } from '@/lib/api';

interface TenderSummary {
  id: number;
  project_id: string;
  title: string;
  client_name: string;
  location?: string;
  currency: string;
  status: string;
  created_at?: string;
  joined?: boolean;
}

interface AuthUser {
  id?: number | string;
  email?: string;
  full_name?: string;
  company_name?: string;
}

const FEED_POLL_MS = 15_000;
const ALLOWED_QUOTATION_EXTENSIONS = ['.pdf', '.png', '.jpg', '.jpeg', '.csv'];
const MAX_UPLOAD_BYTES = 25 * 1024 * 1024;

function normalizeTender(raw: Record<string, unknown>, idx = 0): TenderSummary {
  return {
    id: Number(raw.id ?? raw.ID ?? idx + 1),
    project_id: String(raw.project_id ?? raw.ProjectID ?? ''),
    title: String(raw.title ?? raw.Title ?? 'Untitled Tender'),
    client_name: String(raw.client_name ?? raw.ClientName ?? ''),
    location: String(raw.location ?? raw.Location ?? ''),
    currency: String(raw.currency ?? raw.Currency ?? 'TRY'),
    status: String(raw.status ?? raw.Status ?? 'Open'),
    created_at: raw.created_at ? String(raw.created_at) : undefined,
    joined: Boolean(raw.joined),
  };
}

function formatAccessError(err: unknown, fallback: string): string {
  const status = (err as ApiError | undefined)?.status;
  if (status === 401) return 'Session expired or unauthenticated. Please sign in again.';
  if (status === 403) return 'You do not have permission to perform this action on this project.';
  return err instanceof Error ? err.message : fallback;
}

function formatRelativeTime(iso?: string): string {
  if (!iso) return 'Recently';
  const ts = Date.parse(iso);
  if (Number.isNaN(ts)) return 'Recently';
  const diffSec = Math.max(0, Math.floor((Date.now() - ts) / 1000));
  if (diffSec < 60) return 'Just now';
  if (diffSec < 3600) return `${Math.floor(diffSec / 60)}m ago`;
  if (diffSec < 86400) return `${Math.floor(diffSec / 3600)}h ago`;
  return `${Math.floor(diffSec / 86400)}d ago`;
}

export default function ContractorPortalPage() {
  const [searchCode, setSearchCode] = useState('');
  const [joinedTenders, setJoinedTenders] = useState<TenderSummary[]>([]);
  const [selectedTender, setSelectedTender] = useState<TenderSummary | null>(null);

  const [feed, setFeed] = useState<TenderSummary[]>([]);
  const [feedLoading, setFeedLoading] = useState(true);
  const [feedError, setFeedError] = useState<string | null>(null);
  const [lastUpdated, setLastUpdated] = useState<string>('');
  const [newFeedIds, setNewFeedIds] = useState<number[]>([]);
  const knownFeedIdsRef = useRef<Set<number> | null>(null);

  const [autoScroll, setAutoScroll] = useState(true);
  const [isHovered, setIsHovered] = useState(false);
  const [isOverflowing, setIsOverflowing] = useState(false);
  const feedScrollRef = useRef<HTMLDivElement | null>(null);

  const [joiningId, setJoiningId] = useState<number | null>(null);
  const [vendorName, setVendorName] = useState('');
  const [quoteFiles, setQuoteFiles] = useState<File[]>([]);
  const [loading, setLoading] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [successMsg, setSuccessMsg] = useState<string | null>(null);

  const loadJoinedTenders = useCallback(async () => {
    try {
      const listRaw = await apiRequest<Record<string, unknown>[]>('/api/v1/projects');
      if (Array.isArray(listRaw)) {
        const normalized = listRaw.map((item, idx) => ({
          ...normalizeTender(item, idx),
          joined: true,
        }));
        setJoinedTenders(normalized);
        setSelectedTender((prev) => {
          if (prev) {
            return normalized.find((t) => t.id === prev.id) ?? prev;
          }
          return normalized[0] ?? null;
        });
      }
    } catch {
      // ignore on initial load if unauthenticated
    }
  }, []);

  const loadFeed = useCallback(async () => {
    try {
      const rawFeed = await apiRequest<Record<string, unknown>[]>('/api/v1/projects/feed?limit=50');
      const items = Array.isArray(rawFeed) ? rawFeed.map(normalizeTender) : [];
      setFeed(items);
      setFeedError(null);
      setLastUpdated(
        new Date().toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' })
      );

      const currentIds = new Set(items.map((item) => item.id));
      if (knownFeedIdsRef.current === null) {
        knownFeedIdsRef.current = currentIds;
      } else {
        const discovered = items
          .filter((item) => !knownFeedIdsRef.current?.has(item.id))
          .map((item) => item.id);
        if (discovered.length > 0) {
          setNewFeedIds((prev) => Array.from(new Set([...discovered, ...prev])));
          discovered.forEach((id) => knownFeedIdsRef.current?.add(id));
        }
      }
    } catch (err) {
      setFeedError(formatAccessError(err, 'Unable to load live tender feed.'));
    } finally {
      setFeedLoading(false);
    }
  }, []);

  useEffect(() => {
    let active = true;

    (async () => {
      try {
        const me = await apiRequest<AuthUser>('/api/v1/auth/me');
        if (!active) return;
        const preferredName = (me.company_name || me.full_name || '').trim();
        if (preferredName) {
          setVendorName((prev) => prev || preferredName);
        }
      } catch {
        // ignore
      }
      if (!active) return;
      await Promise.all([loadJoinedTenders(), loadFeed()]);
    })();

    const pollTimer = window.setInterval(() => {
      if (document.visibilityState === 'visible') {
        void loadFeed();
      }
    }, FEED_POLL_MS);

    const onVisibilityChange = () => {
      if (document.visibilityState === 'visible') {
        void loadFeed();
      }
    };
    document.addEventListener('visibilitychange', onVisibilityChange);

    return () => {
      active = false;
      window.clearInterval(pollTimer);
      document.removeEventListener('visibilitychange', onVisibilityChange);
    };
  }, [loadFeed, loadJoinedTenders]);

  // Detect whether the feed overflows its container to enable seamless continuous looping.
  useEffect(() => {
    const el = feedScrollRef.current;
    if (!el) return;

    const measure = () => {
      const baseHeight = isOverflowing ? el.scrollHeight / 2 : el.scrollHeight;
      setIsOverflowing(feed.length > 1 && baseHeight > el.clientHeight + 4);
    };

    const rafId = window.requestAnimationFrame(measure);
    const observer = typeof ResizeObserver !== 'undefined' ? new ResizeObserver(measure) : null;
    observer?.observe(el);
    window.addEventListener('resize', measure);

    return () => {
      window.cancelAnimationFrame(rafId);
      observer?.disconnect();
      window.removeEventListener('resize', measure);
    };
  }, [feed, isOverflowing]);

  // Continuous smooth vertical scroll loop for the left-side live feed.
  useEffect(() => {
    const el = feedScrollRef.current;
    if (!el || !autoScroll || isHovered || !isOverflowing) return;

    let rafId = 0;
    let carry = 0;

    const step = () => {
      carry += 0.45;
      if (carry >= 1) {
        const delta = Math.floor(carry);
        carry -= delta;
        el.scrollTop += delta;
        const half = el.scrollHeight / 2;
        if (half > 0 && el.scrollTop >= half) {
          el.scrollTop -= half;
        }
      }
      rafId = window.requestAnimationFrame(step);
    };

    rafId = window.requestAnimationFrame(step);
    return () => window.cancelAnimationFrame(rafId);
  }, [autoScroll, isHovered, isOverflowing]);

  const joinAndSelectTender = async (tender: TenderSummary) => {
    setError(null);
    setSuccessMsg(null);
    setNewFeedIds((prev) => prev.filter((id) => id !== tender.id));

    if (!tender.joined) {
      setJoiningId(tender.id);
      try {
        await apiRequest(`/api/v1/projects/${tender.id}/join`, { method: 'POST' });
        const joinedTender: TenderSummary = { ...tender, joined: true };
        setFeed((prev) => prev.map((item) => (item.id === tender.id ? joinedTender : item)));
        setJoinedTenders((prev) => [
          joinedTender,
          ...prev.filter((item) => item.id !== tender.id),
        ]);
        setSelectedTender(joinedTender);
        setSuccessMsg(`Joined tender "${tender.title}" (${tender.project_id}).`);
      } catch (err) {
        setError(formatAccessError(err, 'Unable to join tender.'));
      } finally {
        setJoiningId(null);
      }
      return;
    }

    setJoinedTenders((prev) =>
      prev.some((item) => item.id === tender.id) ? prev : [tender, ...prev]
    );
    setSelectedTender(tender);
  };

  const handleLookup = async (e: React.FormEvent) => {
    e.preventDefault();
    const code = searchCode.trim().toUpperCase();
    if (!code) return;

    setLoading(true);
    setError(null);
    setSuccessMsg(null);
    try {
      const rawTender = await apiRequest<Record<string, unknown>>(
        `/api/v1/projects/lookup/${encodeURIComponent(code)}`
      );
      const tender = normalizeTender(rawTender);
      await apiRequest(`/api/v1/projects/${tender.id}/join`, { method: 'POST' });
      const joinedTender: TenderSummary = { ...tender, joined: true };

      setJoinedTenders((prev) => [joinedTender, ...prev.filter((t) => t.id !== joinedTender.id)]);
      setFeed((prev) => prev.map((item) => (item.id === joinedTender.id ? joinedTender : item)));
      setSelectedTender(joinedTender);
      setSearchCode('');
      setSuccessMsg(`Joined tender "${joinedTender.title}" (${joinedTender.project_id}).`);
    } catch (err) {
      setError(formatAccessError(err, 'Tender not found.'));
    } finally {
      setLoading(false);
    }
  };

  const handleFileChange = (fileList: FileList | null) => {
    setError(null);
    if (!fileList || fileList.length === 0) {
      return;
    }
    const valid: File[] = [];
    const rejected: string[] = [];

    for (const file of Array.from(fileList)) {
      const lowerName = file.name.toLowerCase();
      const hasValidExt = ALLOWED_QUOTATION_EXTENSIONS.some((ext) => lowerName.endsWith(ext));
      if (!hasValidExt) {
        rejected.push(`${file.name} (unsupported type)`);
        continue;
      }
      if (file.size <= 0 || file.size > MAX_UPLOAD_BYTES) {
        rejected.push(`${file.name} (invalid or > 25 MB)`);
        continue;
      }
      valid.push(file);
    }

    if (rejected.length > 0) {
      setError(`Skipped invalid file(s): ${rejected.join(', ')}. Allowed: .pdf, .png, .jpg, .jpeg, .csv (max 25 MB).`);
    }

    if (valid.length > 0) {
      setQuoteFiles((prev) => {
        const existingKeys = new Set(prev.map((f) => `${f.name}:${f.size}`));
        const merged = [...prev];
        for (const f of valid) {
          const key = `${f.name}:${f.size}`;
          if (!existingKeys.has(key)) {
            merged.push(f);
            existingKeys.add(key);
          }
        }
        return merged.slice(0, 20);
      });
    }
  };

  const handleUploadQuotation = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!selectedTender) return;

    if (!vendorName.trim() || quoteFiles.length === 0) {
      setError('Enter your company name and select one or more quotation documents (.pdf, .png, .jpg, .jpeg, or .csv).');
      return;
    }

    setSubmitting(true);
    setError(null);
    setSuccessMsg(null);

    try {
      if (quoteFiles.length === 1) {
        const single = quoteFiles[0];
        const formData = new FormData();
        formData.append('vendor_name', vendorName.trim());
        formData.append('file', single);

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
            : `Uploaded "${single.name}" (${res.quotation.quotation_id}) to ${selectedTender.title}.`
        );
      } else {
        const formData = new FormData();
        formData.append('vendor_name', vendorName.trim());
        for (const file of quoteFiles) {
          formData.append('files', file);
        }

        const res = await apiRequest<{
          total: number;
          succeeded: number;
          failed: number;
          results: { filename: string; cached: boolean; error?: string }[];
        }>(`/api/v1/projects/${selectedTender.id}/quotations/upload-batch`, {
          method: 'POST',
          body: formData,
        });

        const failedItems = (res.results || []).filter((r) => Boolean(r.error));
        if (failedItems.length > 0) {
          setError(
            `Some files failed: ${failedItems.map((f) => `${f.filename}: ${f.error}`).join('; ')}`
          );
        }
        setSuccessMsg(
          `Batch upload complete: ${res.succeeded} of ${res.total} quotation(s) uploaded to ${selectedTender.title}.`
        );
      }

      setQuoteFiles([]);
      const fileInput = document.getElementById('contractor-quote-file') as HTMLInputElement | null;
      if (fileInput) fileInput.value = '';
    } catch (err) {
      setError(formatAccessError(err, 'Failed to upload quotation.'));
    } finally {
      setSubmitting(false);
    }
  };

  const renderedFeedItems = isOverflowing ? [...feed, ...feed] : feed;

  return (
    <main className="w-full px-3 sm:px-5 py-6">
      <div className="grid grid-cols-1 lg:grid-cols-[340px_minmax(0,1fr)] xl:grid-cols-[380px_minmax(0,1fr)] gap-6 items-start">
        {/* Left side: Pseudo-live continuous scrolling feed of available landowner tenders */}
        <aside className="lg:sticky lg:top-20 rounded-2xl border border-slate-800 bg-slate-900/95 flex flex-col h-[500px] lg:h-[min(calc(100vh-7rem),640px)] overflow-hidden shadow-lg">
          <div className="px-4 py-3.5 border-b border-slate-800 bg-slate-900 flex items-center justify-between gap-2">
            <div className="flex items-center gap-2 min-w-0">
              <span className="relative flex h-2.5 w-2.5 shrink-0">
                <span className="animate-ping absolute inline-flex h-full w-full rounded-full bg-emerald-400 opacity-75" />
                <span className="relative inline-flex rounded-full h-2.5 w-2.5 bg-emerald-500" />
              </span>
              <h2 className="text-sm font-semibold text-white truncate">
                Live Landowner Tenders
              </h2>
              <span className="rounded-full bg-slate-800 px-2 py-0.5 text-[11px] font-medium text-slate-300">
                {feed.length}
              </span>
            </div>

            <div className="flex items-center gap-1.5 shrink-0">
              <button
                type="button"
                onClick={() => setAutoScroll((prev) => !prev)}
                className="rounded-lg border border-slate-700 bg-slate-800/80 hover:bg-slate-700 px-2 py-1 text-[11px] font-medium text-slate-200 transition"
                title={autoScroll ? 'Pause continuous scroll' : 'Resume continuous scroll'}
              >
                {autoScroll ? 'Pause' : 'Scroll'}
              </button>
              <button
                type="button"
                onClick={() => void loadFeed()}
                className="rounded-lg border border-slate-700 bg-slate-800/80 hover:bg-slate-700 px-2 py-1 text-[11px] font-medium text-slate-200 transition"
                title="Refresh tender feed"
              >
                Refresh
              </button>
            </div>
          </div>

          <div className="px-4 py-1.5 border-b border-slate-800/80 bg-slate-950/60 flex items-center justify-between text-[11px] text-slate-400">
            <span>{isHovered && autoScroll ? 'Paused on hover' : autoScroll && isOverflowing ? 'Streaming continuously' : 'Live 15s polling'}</span>
            <span>{lastUpdated ? `Updated ${lastUpdated}` : 'Syncing...'}</span>
          </div>

          <div
            ref={feedScrollRef}
            onMouseEnter={() => setIsHovered(true)}
            onMouseLeave={() => setIsHovered(false)}
            onFocus={() => setIsHovered(true)}
            onBlur={() => setIsHovered(false)}
            className="flex-1 overflow-y-auto scrollbar-hidden divide-y divide-slate-800/70"
          >
            {feedLoading ? (
              <div className="p-6 text-center text-xs text-slate-400">
                Loading live tenders...
              </div>
            ) : feedError ? (
              <div className="p-4 m-3 rounded-xl border border-red-500/30 bg-red-950/40 text-xs text-red-200">
                {feedError}
              </div>
            ) : feed.length === 0 ? (
              <div className="p-6 text-center text-xs text-slate-400">
                No open landowner tenders available right now. New tenders will appear here automatically.
              </div>
            ) : (
              renderedFeedItems.map((item, idx) => {
                const isSelected = selectedTender?.id === item.id;
                const isNew = newFeedIds.includes(item.id);
                const isJoining = joiningId === item.id;
                return (
                  <button
                    key={`${item.id}-${idx}`}
                    type="button"
                    disabled={isJoining}
                    onClick={() => void joinAndSelectTender(item)}
                    className={`w-full text-left px-4 py-3.5 transition block ${
                      isSelected
                        ? 'bg-blue-950/40 border-l-2 border-l-blue-400'
                        : 'hover:bg-slate-800/60'
                    }`}
                  >
                    <div className="flex items-center justify-between gap-2">
                      <div className="flex items-center gap-1.5 min-w-0">
                        <span className="font-mono text-xs font-semibold text-amber-400 truncate">
                          {item.project_id}
                        </span>
                        {isNew && (
                          <span className="rounded-full bg-red-600 px-1.5 py-0.5 text-[10px] font-semibold text-white">
                            NEW
                          </span>
                        )}
                      </div>
                      <div className="flex items-center gap-1.5 shrink-0">
                        <span className="rounded bg-slate-800 px-1.5 py-0.5 text-[10px] font-medium text-slate-300">
                          {item.currency}
                        </span>
                        <span
                          className={`rounded-full px-2 py-0.5 text-[10px] font-semibold ${
                            item.joined
                              ? 'bg-emerald-500/15 text-emerald-300 border border-emerald-500/30'
                              : 'bg-blue-500/15 text-blue-300 border border-blue-500/30'
                          }`}
                        >
                          {isJoining ? 'Joining...' : item.joined ? 'Joined' : 'Join & Bid'}
                        </span>
                      </div>
                    </div>

                    <p className="text-sm font-semibold text-white mt-1 line-clamp-1">
                      {item.title}
                    </p>
                    <div className="mt-1 flex items-center justify-between gap-2 text-xs text-slate-400">
                      <span className="truncate">
                        {item.client_name}
                        {item.location ? ` - ${item.location}` : ''}
                      </span>
                      <span className="shrink-0 text-[11px] text-slate-500">
                        {formatRelativeTime(item.created_at)}
                      </span>
                    </div>
                  </button>
                );
              })
            )}
          </div>
        </aside>

        {/* Right side: Code lookup, joined tenders, and quotation upload */}
        <section className="space-y-6 min-w-0">
          <div>
            <h1 className="text-2xl font-bold text-white">Contractor Bid Portal</h1>
            <p className="text-sm text-slate-400 mt-1">
              Pick an open landowner tender from the live feed on the left or enter a tender code to join and upload your quotation.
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
            className="rounded-2xl border border-slate-800 bg-slate-900 p-5 flex flex-col sm:flex-row gap-3"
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
              {loading ? 'Joining...' : 'Join by Code'}
            </button>
          </form>

          {joinedTenders.length > 0 && (
            <div className="space-y-3">
              <h2 className="text-sm font-semibold uppercase tracking-wider text-slate-400">
                Your Joined Tenders ({joinedTenders.length})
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
            </div>
          )}

          {selectedTender && (
            <form
              onSubmit={handleUploadQuotation}
              className="rounded-2xl border border-slate-800 bg-slate-900 p-6 space-y-5"
            >
              <div className="border-b border-slate-800 pb-4">
                <h2 className="text-lg font-bold text-white">
                  Upload Quotation — {selectedTender.title}
                </h2>
                <p className="text-xs text-slate-400">
                  Code: {selectedTender.project_id} • Currency: {selectedTender.currency}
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
                  placeholder="e.g. Kaya Construction Ltd."
                  className="w-full rounded-xl border border-slate-700 bg-slate-950 px-4 py-2.5 text-sm text-white placeholder-slate-500 focus:border-blue-500 focus:outline-none"
                />
              </div>

              <div>
                <label className="block text-xs font-medium text-slate-400 mb-1">
                  Quotation Documents (.pdf, .png, .jpg, .jpeg, or .csv — select one or multiple)
                </label>
                <input
                  id="contractor-quote-file"
                  type="file"
                  multiple
                  accept=".pdf,.png,.jpg,.jpeg,.csv"
                  onChange={(e) => {
                    handleFileChange(e.target.files);
                    e.target.value = '';
                  }}
                  className="w-full rounded-xl border border-dashed border-slate-700 bg-slate-950 px-4 py-4 text-sm text-slate-300 file:mr-4 file:rounded-lg file:border-0 file:bg-blue-600 file:px-4 file:py-2 file:text-xs file:font-semibold file:text-white hover:file:bg-blue-500"
                />
                {quoteFiles.length > 0 && (
                  <div className="mt-3 space-y-1.5 rounded-xl border border-slate-800 bg-slate-950/70 p-3">
                    <div className="flex items-center justify-between text-[11px] text-slate-400 mb-1">
                      <span>{quoteFiles.length} file(s) queued</span>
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
                          className="text-slate-400 hover:text-red-300 px-1.5"
                          aria-label={`Remove ${file.name}`}
                        >
                          &times;
                        </button>
                      </div>
                    ))}
                  </div>
                )}
              </div>

              <div className="flex justify-end">
                <button
                  type="submit"
                  disabled={submitting || quoteFiles.length === 0}
                  className="rounded-xl bg-emerald-600 hover:bg-emerald-500 disabled:opacity-50 px-6 py-2.5 text-sm font-semibold text-white transition"
                >
                  {submitting
                    ? 'Uploading...'
                    : quoteFiles.length > 1
                    ? `Upload ${quoteFiles.length} Quotations`
                    : 'Upload Quotation Document'}
                </button>
              </div>
            </form>
          )}
        </section>
      </div>
    </main>
  );
}
