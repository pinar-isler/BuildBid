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

interface UserCompany {
  id: number;
  name: string;
  logo_url?: string;
  is_default: boolean;
}

interface AuthUser {
  id?: number | string;
  email?: string;
  full_name?: string;
  company_name?: string;
  company_logo_url?: string;
  companies?: UserCompany[];
}

interface InventoryItem {
  id: number;
  item_code: string;
  item_name: string;
  category?: string;
  unit: string;
  stock_quantity: number;
  unit_price: number;
  currency: string;
  is_available: boolean;
}

interface PrecheckResult {
  filename: string;
  extraction_source: string;
  inventory_size: number;
  total_items: number;
  matched_count: number;
  missing_count: number;
  can_submit: boolean;
  requires_inventory: boolean;
  items: {
    raw_description: string;
    quantity: number;
    unit: string;
    in_inventory: boolean;
    match_type: string;
    matched_item_name?: string;
    stock_quantity?: number;
  }[];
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
  const [authUser, setAuthUser] = useState<AuthUser | null>(null);
  const [vendorName, setVendorName] = useState('');
  const [quoteFiles, setQuoteFiles] = useState<File[]>([]);
  const [loading, setLoading] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [successMsg, setSuccessMsg] = useState<string | null>(null);
  const feedInFlightRef = useRef(false);

  // Contractor Warehouse / Material Inventory state
  const [inventory, setInventory] = useState<InventoryItem[]>([]);
  const [invLoading, setInvLoading] = useState(false);
  const [invCode, setInvCode] = useState('');
  const [invName, setInvName] = useState('');
  const [invUnit, setInvUnit] = useState('adet');
  const [invStock, setInvStock] = useState('');
  const [invPrice, setInvPrice] = useState('');
  const [invMsg, setInvMsg] = useState<string | null>(null);
  const [invErr, setInvErr] = useState<string | null>(null);
  const [prechecking, setPrechecking] = useState(false);
  const [precheckResult, setPrecheckResult] = useState<PrecheckResult | null>(null);

  const loadInventory = useCallback(async () => {
    setInvLoading(true);
    try {
      const items = await apiRequest<InventoryItem[]>('/api/v1/contractor/inventory');
      setInventory(Array.isArray(items) ? items : []);
    } catch {
      // ignore initial error if unauthenticated
    } finally {
      setInvLoading(false);
    }
  }, []);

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
    if (feedInFlightRef.current) return;
    feedInFlightRef.current = true;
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
      feedInFlightRef.current = false;
      setFeedLoading(false);
    }
  }, []);

  useEffect(() => {
    let active = true;

    (async () => {
      try {
        const me = await apiRequest<AuthUser>('/api/v1/auth/me');
        if (!active) return;
        setAuthUser(me);
        const companies = Array.isArray(me.companies) ? me.companies : [];
        const preferredName =
          companies.length > 0
            ? (companies.find((c) => c.is_default)?.name || companies[0].name).trim()
            : (me.company_name || me.full_name || '').trim();
        if (preferredName) {
          setVendorName((prev) => prev || preferredName);
        }
      } catch {
        // ignore
      }
      if (!active) return;
      await Promise.all([loadJoinedTenders(), loadFeed(), loadInventory()]);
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

  const handleAddInventoryItem = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!invName.trim()) {
      setInvErr('Material name is required.');
      return;
    }
    setInvErr(null);
    setInvMsg(null);
    try {
      await apiRequest<InventoryItem>('/api/v1/contractor/inventory', {
        method: 'POST',
        body: JSON.stringify({
          item_code: invCode.trim(),
          item_name: invName.trim(),
          unit: invUnit.trim() || 'adet',
          stock_quantity: Number(invStock) || 0,
          unit_price: Number(invPrice) || 0,
          currency: 'TRY',
          is_available: true,
        }),
      });
      setInvCode('');
      setInvName('');
      setInvStock('');
      setInvPrice('');
      setInvMsg('Material saved to your warehouse table.');
      setPrecheckResult(null);
      await loadInventory();
    } catch (err) {
      setInvErr(err instanceof Error ? err.message : 'Failed to save material.');
    }
  };

  const handleDeleteInventoryItem = async (id: number) => {
    setInvErr(null);
    try {
      await apiRequest(`/api/v1/contractor/inventory/${id}`, { method: 'DELETE' });
      setPrecheckResult(null);
      await loadInventory();
    } catch (err) {
      setInvErr(err instanceof Error ? err.message : 'Failed to delete material.');
    }
  };

  const handleUploadInventoryCSV = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    setInvErr(null);
    setInvMsg(null);
    try {
      const fd = new FormData();
      fd.append('file', file);
      const res = await apiRequest<{ imported: number }>('/api/v1/contractor/inventory/upload-csv', {
        method: 'POST',
        body: fd,
      });
      setInvMsg(`Imported ${res.imported} material row(s) from ${file.name}.`);
      setPrecheckResult(null);
      await loadInventory();
    } catch (err) {
      setInvErr(err instanceof Error ? err.message : 'Failed to import CSV.');
    }
  };

  const handlePrecheckDocument = async () => {
    if (quoteFiles.length === 0) return;
    setPrechecking(true);
    setError(null);
    setPrecheckResult(null);
    try {
      const fd = new FormData();
      fd.append('file', quoteFiles[0]);
      const res = await apiRequest<PrecheckResult>('/api/v1/contractor/inventory/precheck', {
        method: 'POST',
        body: fd,
      });
      setPrecheckResult(res);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Pre-check failed.');
    } finally {
      setPrechecking(false);
    }
  };

  const handleUploadQuotation = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!selectedTender) return;

    if (!vendorName.trim() || quoteFiles.length === 0) {
      setError('Select your company and one or more quotation documents (.pdf, .png, .jpg, .jpeg, or .csv).');
      return;
    }

    if (inventory.length > 0 && precheckResult && !precheckResult.can_submit) {
      setError('Some items in this document are missing from your warehouse material table. Add missing items before submitting.');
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
                {(() => {
                  const companies = Array.isArray(authUser?.companies) ? authUser.companies : [];
                  if (companies.length > 1) {
                    return (
                      <div className="flex items-center gap-2">
                        {authUser?.company_logo_url ? (
                          // eslint-disable-next-line @next/next/no-img-element
                          <img
                            src={authUser.company_logo_url}
                            alt={vendorName}
                            className="h-9 w-9 rounded-lg object-cover border border-slate-700 shrink-0"
                          />
                        ) : null}
                        <select
                          value={vendorName}
                          onChange={(e) => setVendorName(e.target.value)}
                          className="w-full rounded-xl border border-slate-700 bg-slate-950 px-4 py-2.5 text-sm text-white focus:border-blue-500 focus:outline-none"
                        >
                          {companies.map((c) => (
                            <option key={c.id || c.name} value={c.name}>
                              {c.name}{c.is_default ? ' (Default)' : ''}
                            </option>
                          ))}
                        </select>
                      </div>
                    );
                  }
                  return (
                    <div className="flex items-center gap-2">
                      {authUser?.company_logo_url ? (
                        // eslint-disable-next-line @next/next/no-img-element
                        <img
                          src={authUser.company_logo_url}
                          alt={vendorName}
                          className="h-9 w-9 rounded-lg object-cover border border-slate-700 shrink-0"
                        />
                      ) : null}
                      <input
                        type="text"
                        required
                        readOnly
                        value={vendorName}
                        placeholder="Auto-filled from your account"
                        className="w-full rounded-xl border border-slate-700 bg-slate-950/70 px-4 py-2.5 text-sm text-slate-200 focus:outline-none cursor-not-allowed"
                      />
                    </div>
                  );
                })()}
                <p className="text-[11px] text-slate-500 mt-1">
                  Auto-populated from your account ({(authUser?.companies?.length ?? 0) > 1 ? 'choose among your registered companies' : 'manage company & logo in Profile'}).
                </p>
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
                        onClick={() => {
                          setQuoteFiles([]);
                          setPrecheckResult(null);
                        }}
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
                          onClick={() => {
                            setQuoteFiles((prev) => prev.filter((_, i) => i !== idx));
                            setPrecheckResult(null);
                          }}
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

              {/* Inventory pre-check results */}
              {quoteFiles.length > 0 && (
                <div className="rounded-xl border border-slate-800 bg-slate-950/70 p-4 space-y-3">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <div>
                      <p className="text-xs font-semibold text-white">
                        Warehouse Pre-Check ({inventory.length} items in your inventory)
                      </p>
                      <p className="text-[11px] text-slate-400">
                        Verify whether items in <span className="text-slate-200">{quoteFiles[0].name}</span> exist in your material table before submitting.
                      </p>
                    </div>
                    <button
                      type="button"
                      onClick={() => void handlePrecheckDocument()}
                      disabled={prechecking}
                      className="rounded-lg bg-blue-600 hover:bg-blue-500 disabled:opacity-50 px-3.5 py-1.5 text-xs font-semibold text-white transition"
                    >
                      {prechecking ? 'Checking...' : 'Check Against My Inventory'}
                    </button>
                  </div>

                  {precheckResult && (
                    <div className="space-y-2">
                      <div
                        className={`rounded-lg border px-3 py-2 text-xs ${
                          precheckResult.can_submit
                            ? 'border-emerald-500/40 bg-emerald-950/40 text-emerald-200'
                            : 'border-amber-500/40 bg-amber-950/40 text-amber-200'
                        }`}
                      >
                        {precheckResult.can_submit
                          ? `All ${precheckResult.total_items} item(s) found in your warehouse table. Ready to submit!`
                          : `${precheckResult.matched_count} of ${precheckResult.total_items} item(s) matched; ${precheckResult.missing_count} missing from your inventory.`}
                      </div>
                      <div className="max-h-44 overflow-y-auto divide-y divide-slate-800 text-[11px]">
                        {precheckResult.items.map((item, idx) => (
                          <div key={idx} className="py-1.5 flex items-center justify-between gap-2">
                            <span className="text-slate-200 truncate">{item.raw_description}</span>
                            {item.in_inventory ? (
                              <span className="shrink-0 rounded bg-emerald-500/15 border border-emerald-500/30 px-2 py-0.5 text-emerald-300">
                                In stock ({item.matched_item_name})
                              </span>
                            ) : (
                              <span className="shrink-0 rounded bg-red-500/15 border border-red-500/30 px-2 py-0.5 text-red-300">
                                Missing
                              </span>
                            )}
                          </div>
                        ))}
                      </div>
                    </div>
                  )}
                </div>
              )}

              <div className="flex justify-end">
                <button
                  type="submit"
                  disabled={
                    submitting ||
                    quoteFiles.length === 0 ||
                    (inventory.length > 0 && precheckResult !== null && !precheckResult.can_submit)
                  }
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

      {/* Contractor Warehouse / Material Inventory Table */}
      <section className="rounded-2xl border border-slate-800 bg-slate-900 p-6 space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-800 pb-4">
          <div>
            <h2 className="text-lg font-bold text-white">
              My Material Inventory / Warehouse ({inventory.length})
            </h2>
            <p className="text-xs text-slate-400">
              Your private material table. Uploaded PDF/CSV bid items are checked against this table before submission.
            </p>
          </div>
          <label className="cursor-pointer rounded-xl border border-slate-700 bg-slate-800 hover:bg-slate-700 px-3.5 py-2 text-xs font-semibold text-slate-200 transition">
            Import CSV
            <input
              type="file"
              accept=".csv"
              onChange={(e) => void handleUploadInventoryCSV(e)}
              className="hidden"
            />
          </label>
        </div>

        {invErr && (
          <div className="rounded-xl border border-red-500/40 bg-red-950/50 px-3.5 py-2 text-xs text-red-200">
            {invErr}
          </div>
        )}
        {invMsg && (
          <div className="rounded-xl border border-emerald-500/40 bg-emerald-950/40 px-3.5 py-2 text-xs text-emerald-200">
            {invMsg}
          </div>
        )}

        <form onSubmit={handleAddInventoryItem} className="grid grid-cols-1 sm:grid-cols-6 gap-2.5">
          <input
            type="text"
            value={invCode}
            onChange={(e) => setInvCode(e.target.value)}
            placeholder="Code (optional)"
            className="rounded-xl border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white placeholder-slate-500 focus:border-blue-500 focus:outline-none"
          />
          <input
            type="text"
            required
            value={invName}
            onChange={(e) => setInvName(e.target.value)}
            placeholder="Material name (e.g. C30 Beton)"
            className="sm:col-span-2 rounded-xl border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white placeholder-slate-500 focus:border-blue-500 focus:outline-none"
          />
          <input
            type="text"
            value={invUnit}
            onChange={(e) => setInvUnit(e.target.value)}
            placeholder="Unit (m3, ton, adet)"
            className="rounded-xl border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white placeholder-slate-500 focus:border-blue-500 focus:outline-none"
          />
          <input
            type="number"
            step="any"
            value={invStock}
            onChange={(e) => setInvStock(e.target.value)}
            placeholder="Stock qty"
            className="rounded-xl border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white placeholder-slate-500 focus:border-blue-500 focus:outline-none"
          />
          <button
            type="submit"
            className="rounded-xl bg-amber-500 hover:bg-amber-400 px-3 py-2 text-xs font-semibold text-slate-950 transition"
          >
            + Add Material
          </button>
        </form>

        {invLoading ? (
          <p className="text-xs text-slate-400 py-3">Loading inventory...</p>
        ) : inventory.length === 0 ? (
          <p className="text-xs text-slate-500 py-3">
            Your warehouse table is empty. Add materials manually above or import a CSV file.
          </p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs text-slate-300">
              <thead className="border-b border-slate-800 text-slate-400 uppercase">
                <tr>
                  <th className="py-2 pr-3">Code</th>
                  <th className="py-2 pr-3">Material Name</th>
                  <th className="py-2 pr-3">Unit</th>
                  <th className="py-2 pr-3 text-right">Stock</th>
                  <th className="py-2 text-right">Action</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-800/70">
                {inventory.map((it) => (
                  <tr key={it.id}>
                    <td className="py-2 pr-3 font-mono text-amber-300">{it.item_code || '—'}</td>
                    <td className="py-2 pr-3 font-medium text-white">{it.item_name}</td>
                    <td className="py-2 pr-3">{it.unit}</td>
                    <td className="py-2 pr-3 text-right font-mono">{it.stock_quantity}</td>
                    <td className="py-2 text-right">
                      <button
                        type="button"
                        onClick={() => void handleDeleteInventoryItem(it.id)}
                        className="text-red-300 hover:text-red-200 text-[11px] hover:underline"
                      >
                        Delete
                      </button>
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
