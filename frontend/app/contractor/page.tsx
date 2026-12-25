'use client';

import dynamic from 'next/dynamic';
import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import type { InventoryItem } from '@/components/contractor/ContractorInventoryPanel';
import { ContractorUploadCard } from '@/components/contractor/ContractorUploadCard';
import { LiveTenderFeed } from '@/components/contractor/LiveTenderFeed';
import { ButtonSpinner, Toast, type ToastVariant } from '@/components/ui';
import { usePolling } from '@/hooks/usePolling';
import {
  apiRequest,
  apiRequestList,
  getCachedApiData,
  getCachedApiList,
  invalidateApiCache,
  prefetchApi,
} from '@/lib/api';
import { uploadQuotationBatch } from '@/lib/uploadQuotations';
import { useI18n } from '@/lib/i18n';
import { formatAccessError } from '@/lib/messages';
import { useSession } from '@/lib/sessionContext';
import type { TenderSummary } from '@/lib/types';

// PERF #11: Lazy-load heavy secondary contractor tabs & guided bid builder.
const MyBidsPanel = dynamic(
  () => import('@/components/contractor/MyBidsPanel').then((m) => m.MyBidsPanel),
  {
    ssr: false,
    loading: () => (
      <div className="rounded-2xl border border-slate-800 bg-slate-900 p-6 animate-pulse h-48" />
    ),
  }
);

const ContractorInventoryPanel = dynamic(
  () =>
    import('@/components/contractor/ContractorInventoryPanel').then(
      (m) => m.ContractorInventoryPanel
    ),
  {
    ssr: false,
    loading: () => (
      <div className="rounded-2xl border border-slate-800 bg-slate-900 p-6 animate-pulse h-48" />
    ),
  }
);

const BidBuilderPanel = dynamic(
  () => import('@/components/contractor/BidBuilderPanel').then((m) => m.BidBuilderPanel),
  {
    ssr: false,
    loading: () => (
      <div className="rounded-2xl border border-slate-800 bg-slate-900 p-6 animate-pulse h-40" />
    ),
  }
);

const FEED_POLL_MS = 15_000;

function normalizeTender(raw: Record<string, unknown>, idx = 0): TenderSummary {
  return {
    id: Number(raw.id ?? raw.ID ?? idx + 1),
    project_id: String(raw.project_id ?? raw.ProjectID ?? ''),
    title: String(raw.title ?? raw.Title ?? 'Untitled Tender'),
    client_name: String(raw.client_name ?? raw.ClientName ?? ''),
    location: String(raw.location ?? raw.Location ?? ''),
    currency: String(raw.currency ?? raw.Currency ?? 'TRY'),
    status: String(raw.status ?? raw.Status ?? 'OPEN'),
    submission_deadline: raw.submission_deadline ? String(raw.submission_deadline) : null,
    created_at: raw.created_at ? String(raw.created_at) : undefined,
    joined: Boolean(raw.joined),
  };
}

export default function ContractorPortalPage() {
  const { t: tr } = useI18n();
  const { user: sessionUser } = useSession();
  const [activeTab, setActiveTab] = useState<'submit' | 'my-bids' | 'inventory'>('submit');
  const [searchCode, setSearchCode] = useState('');
  const [joinedTenders, setJoinedTenders] = useState<TenderSummary[]>([]);
  const [selectedTender, setSelectedTender] = useState<TenderSummary | null>(null);

  const [feed, setFeed] = useState<TenderSummary[]>([]);
  const [feedLoading, setFeedLoading] = useState(true);
  const [feedRefreshing, setFeedRefreshing] = useState(false);
  const [feedError, setFeedError] = useState<string | null>(null);
  const [lastUpdated, setLastUpdated] = useState('');
  const [newFeedIds, setNewFeedIds] = useState<number[]>([]);
  const knownFeedIdsRef = useRef<Set<number> | null>(null);

  const [joiningId, setJoiningId] = useState<number | null>(null);
  const [selectedVendorName, setSelectedVendorName] = useState('');
  const companies = useMemo(() => {
    if (!sessionUser) return [] as Array<{ id: number; name: string; is_default: boolean }>;
    const rawCompanies = Array.isArray(sessionUser.companies) ? sessionUser.companies : [];
    if (rawCompanies.length > 0) return rawCompanies;
    const preferredName = (sessionUser.company_name || sessionUser.full_name || '').trim();
    return preferredName ? [{ id: 0, name: preferredName, is_default: true }] : [];
  }, [sessionUser]);

  const vendorName = useMemo(() => {
    if (selectedVendorName) {
      if (companies.length === 0 || companies.some((c) => c.name === selectedVendorName)) {
        return selectedVendorName;
      }
    }
    if (companies.length > 0) {
      return (companies.find((c) => c.is_default) ?? companies[0]).name;
    }
    return '';
  }, [selectedVendorName, companies]);
  const [inventory, setInventory] = useState<InventoryItem[]>([]);
  const [inventoryTotal, setInventoryTotal] = useState(0);
  const [inventoryPage, setInventoryPage] = useState(1);
  const [inventoryTotalPages, setInventoryTotalPages] = useState(1);
  const [inventorySearch, setInventorySearch] = useState('');
  const [inventoryVersion, setInventoryVersion] = useState(0);
  const [invLoading, setInvLoading] = useState(false);
  const [loading, setLoading] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [toast, setToast] = useState<{ message: string; variant: ToastVariant } | null>(null);

  const notify = (message: string, variant: ToastVariant = 'info') => {
    setToast({ message, variant });
  };

  const loadJoinedTenders = useCallback(async (force = false) => {
    const cached = !force ? getCachedApiData<Record<string, unknown>[]>('/projects') : null;
    if (cached && Array.isArray(cached.data)) {
      const normalized = cached.data.map((item, idx) => ({
        ...normalizeTender(item, idx),
        joined: true,
      }));
      setJoinedTenders(normalized);
      setSelectedTender((prev) =>
        prev ? normalized.find((t) => t.id === prev.id) ?? prev : normalized[0] ?? null
      );
    }
    try {
      const listRaw = await apiRequest<Record<string, unknown>[]>('/projects', {
        forceRefresh: force,
        onRevalidated: (fresh) => {
          if (Array.isArray(fresh)) {
            const normalized = (fresh as Record<string, unknown>[]).map((item, idx) => ({
              ...normalizeTender(item, idx),
              joined: true,
            }));
            setJoinedTenders(normalized);
          }
        },
      });
      if (Array.isArray(listRaw)) {
        const normalized = listRaw.map((item, idx) => ({
          ...normalizeTender(item, idx),
          joined: true,
        }));
        setJoinedTenders(normalized);
        setSelectedTender((prev) =>
          prev ? normalized.find((t) => t.id === prev.id) ?? prev : normalized[0] ?? null
        );
      }
    } catch {
      // ignore on initial load if unauthenticated
    }
  }, []);

  const loadInventory = useCallback(async (page = 1, q = '', bumpVersion = false) => {
    const params = new URLSearchParams({
      page: String(page),
      page_size: '50',
    });
    if (q.trim()) params.set('q', q.trim());
    const invPath = `/contractor/inventory?${params.toString()}`;
    const cached = !bumpVersion ? getCachedApiList<InventoryItem>(invPath) : null;
    if (cached?.data) {
      setInventory(cached.data.data);
      setInventoryTotal(cached.data.meta.total);
      setInventoryPage(cached.data.meta.page);
      setInventoryTotalPages(cached.data.meta.total_pages ?? 1);
      setInvLoading(false);
    } else {
      setInvLoading(true);
    }
    try {
      const res = await apiRequestList<InventoryItem>(invPath, {
        forceRefresh: bumpVersion,
        onRevalidated: (freshRaw) => {
          const fresh = freshRaw as {
            data: InventoryItem[];
            meta: { total: number; page: number; total_pages?: number };
          };
          setInventory(fresh.data);
          setInventoryTotal(fresh.meta.total);
          setInventoryPage(fresh.meta.page);
          setInventoryTotalPages(fresh.meta.total_pages ?? 1);
        },
      });
      setInventory(res.data);
      setInventoryTotal(res.meta.total);
      setInventoryPage(res.meta.page);
      setInventoryTotalPages(res.meta.total_pages ?? 1);
      if (bumpVersion) {
        setInventoryVersion((v) => v + 1);
      }
    } catch {
      // ignore if unauthenticated or empty
    } finally {
      setInvLoading(false);
    }
  }, []);

  const searchTimerRef = useRef<number | null>(null);
  const handleInventorySearchChange = (q: string) => {
    setInventorySearch(q);
    if (searchTimerRef.current) window.clearTimeout(searchTimerRef.current);
    searchTimerRef.current = window.setTimeout(() => {
      void loadInventory(1, q, false);
    }, 250);
  };

  const handleInventoryPageChange = (nextPage: number) => {
    void loadInventory(nextPage, inventorySearch, false);
  };

  const handleInventoryMutated = async () => {
    await loadInventory(inventoryPage, inventorySearch, true);
  };

  const loadFeed = useCallback(async (force = false, showRefreshing = false) => {
    const path = '/projects/feed?limit=50';
    if (showRefreshing) {
      setFeedRefreshing(true);
      invalidateApiCache('/projects/feed');
    }
    const cached = !force ? getCachedApiData<Record<string, unknown>[]>(path) : null;
    if (cached && Array.isArray(cached.data)) {
      setFeed(cached.data.map(normalizeTender));
      setFeedLoading(false);
    }
    try {
      const rawFeed = await apiRequest<Record<string, unknown>[]>(path, {
        forceRefresh: force,
        onRevalidated: (fresh) => {
          if (Array.isArray(fresh)) {
            setFeed((fresh as Record<string, unknown>[]).map(normalizeTender));
          }
        },
      });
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
      if (showRefreshing) {
        setFeedRefreshing(false);
      }
    }
  }, []);

  // PERF #10: Launch joined tenders, live feed, and inventory immediately without waiting for /auth/me.
  useEffect(() => {
    const timer = window.setTimeout(() => {
      void Promise.all([loadJoinedTenders(), loadFeed(), loadInventory()]);
    }, 0);
    return () => window.clearTimeout(timer);
  }, [loadFeed, loadInventory, loadJoinedTenders]);

  const pollFeed = useCallback(() => {
    void loadFeed(true);
  }, [loadFeed]);

  usePolling(pollFeed, FEED_POLL_MS);

  const joinAndSelectTender = async (tender: TenderSummary) => {
    setNewFeedIds((prev) => prev.filter((id) => id !== tender.id));

    if (!tender.joined) {
      setJoiningId(tender.id);
      try {
        await apiRequest(`/projects/${tender.id}/join`, { method: 'POST' });
        const joinedTender: TenderSummary = { ...tender, joined: true };
        setFeed((prev) => prev.map((item) => (item.id === tender.id ? joinedTender : item)));
        setJoinedTenders((prev) => [joinedTender, ...prev.filter((item) => item.id !== tender.id)]);
        setSelectedTender(joinedTender);
        notify(`Joined tender "${tender.title}" (${tender.project_id}).`, 'success');
      } catch (err) {
        notify(formatAccessError(err, 'Unable to join tender.'), 'error');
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
    try {
      const rawTender = await apiRequest<Record<string, unknown>>(
        `/projects/lookup/${encodeURIComponent(code)}`
      );
      const tender = normalizeTender(rawTender);
      await apiRequest(`/projects/${tender.id}/join`, { method: 'POST' });
      const joinedTender: TenderSummary = { ...tender, joined: true };

      setJoinedTenders((prev) => [joinedTender, ...prev.filter((t) => t.id !== joinedTender.id)]);
      setFeed((prev) => prev.map((item) => (item.id === joinedTender.id ? joinedTender : item)));
      setSelectedTender(joinedTender);
      setSearchCode('');
      notify(`Joined tender "${joinedTender.title}" (${joinedTender.project_id}).`, 'success');
    } catch (err) {
      notify(formatAccessError(err, 'Tender not found.'), 'error');
    } finally {
      setLoading(false);
    }
  };

  const handleUploadQuotations = async (quoteFiles: File[]): Promise<boolean> => {
    if (!selectedTender) return false;
    if (!vendorName.trim() || quoteFiles.length === 0) {
      notify(
        'Enter your company name and select one or more quotation documents (.pdf, .png, .jpg, .jpeg, or .csv).',
        'error'
      );
      return false;
    }

    setSubmitting(true);
    try {
      if (quoteFiles.length === 1) {
        const formData = new FormData();
        formData.append('vendor_name', vendorName.trim());
        formData.append('file', quoteFiles[0]);

        const res = await apiRequest<{ cached: boolean; quotation: { quotation_id: string } }>(
          `/projects/${selectedTender.id}/quotations/upload`,
          { method: 'POST', body: formData }
        );

        notify(
          res.cached
            ? `Document already uploaded for this tender (loaded from SHA-256 cache: ${res.quotation.quotation_id}).`
            : `Uploaded "${quoteFiles[0].name}" (${res.quotation.quotation_id}) to ${selectedTender.title}.`,
          'success'
        );
      } else {
        const res = await uploadQuotationBatch(selectedTender.id, quoteFiles, vendorName);

        const failed = (res.results || []).filter((r) => Boolean(r.error));
        if (failed.length > 0) {
          notify(
            `Uploaded ${res.succeeded}/${res.total}. Failed: ${failed.map((f) => `${f.filename}: ${f.error}`).join('; ')}`,
            'error'
          );
        } else {
          notify(
            `Batch upload complete: ${res.succeeded} of ${res.total} quotation(s) uploaded to ${selectedTender.title}.`,
            'success'
          );
        }
      }
      return true;
    } catch (err) {
      notify(formatAccessError(err, 'Failed to upload quotation.'), 'error');
      return false;
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <main className="w-full px-3 sm:px-5 py-6">
      <div className="grid grid-cols-1 lg:grid-cols-[340px_minmax(0,1fr)] xl:grid-cols-[380px_minmax(0,1fr)] gap-6 items-start">
        <LiveTenderFeed
          feed={feed}
          feedLoading={feedLoading}
          refreshing={feedRefreshing}
          feedError={feedError}
          lastUpdated={lastUpdated}
          selectedTenderId={selectedTender?.id}
          newFeedIds={newFeedIds}
          joiningId={joiningId}
          onRefresh={() => {
            void Promise.all([loadFeed(true, true), loadJoinedTenders(true)]);
          }}
          onSelectTender={(t) => void joinAndSelectTender(t)}
        />

        <section className="space-y-6 min-w-0">
          <div className="flex flex-wrap items-center justify-between gap-4">
            <div>
              <h1 className="text-2xl font-bold text-white">{tr('contractor.title')}</h1>
              <p className="text-sm text-slate-400 mt-1">
                {tr('contractor.subtitle')}
              </p>
            </div>
            <div className="inline-flex rounded-xl border border-slate-800 bg-slate-900 p-1">
              <button
                type="button"
                onClick={() => setActiveTab('submit')}
                className={`rounded-lg px-3 py-1.5 text-xs font-semibold transition ${
                  activeTab === 'submit'
                    ? 'bg-amber-500 text-slate-950'
                    : 'text-slate-300 hover:text-white'
                }`}
              >
                {tr('contractor.uploadBid')}
              </button>
              <button
                type="button"
                onMouseEnter={() => prefetchApi('/contractor/my-bids')}
                onFocus={() => prefetchApi('/contractor/my-bids')}
                onClick={() => setActiveTab('my-bids')}
                className={`rounded-lg px-3 py-1.5 text-xs font-semibold transition ${
                  activeTab === 'my-bids'
                    ? 'bg-amber-500 text-slate-950'
                    : 'text-slate-300 hover:text-white'
                }`}
              >
                {tr('contractor.myBids')}
              </button>
              <button
                type="button"
                onClick={() => setActiveTab('inventory')}
                className={`rounded-lg px-3 py-1.5 text-xs font-semibold transition ${
                  activeTab === 'inventory'
                    ? 'bg-amber-500 text-slate-950'
                    : 'text-slate-300 hover:text-white'
                }`}
              >
                {tr('contractor.inventory')} ({inventoryTotal})
              </button>
            </div>
          </div>

          {activeTab === 'my-bids' ? (
            <MyBidsPanel />
          ) : activeTab === 'inventory' ? (
            <ContractorInventoryPanel
              inventory={inventory}
              totalCount={inventoryTotal}
              page={inventoryPage}
              totalPages={inventoryTotalPages}
              searchQuery={inventorySearch}
              onSearchChange={handleInventorySearchChange}
              onPageChange={handleInventoryPageChange}
              loading={invLoading}
              onRefresh={handleInventoryMutated}
              onNotify={notify}
            />
          ) : (
            <>
              <form
            onSubmit={handleLookup}
            className="rounded-2xl border border-slate-800 bg-slate-900 p-5 flex flex-col sm:flex-row gap-3"
          >
            <input
              type="text"
              value={searchCode}
              onChange={(e) => setSearchCode(e.target.value)}
              placeholder={tr('contractor.lookupCode')}
              className="flex-1 rounded-xl border border-slate-700 bg-slate-950 px-4 py-2.5 text-sm text-white placeholder-slate-500 focus:border-blue-500 focus:outline-none"
            />
            <button
              type="submit"
              disabled={loading}
              aria-busy={loading || undefined}
              className="inline-flex items-center justify-center rounded-xl bg-blue-600 hover:bg-blue-500 disabled:opacity-50 px-5 py-2.5 text-sm font-semibold text-white transition"
            >
              {loading ? <ButtonSpinner /> : tr('contractor.joinTender')}
            </button>
          </form>

          {joinedTenders.length > 0 && (
            <div className="space-y-3">
              <h2 className="text-sm font-semibold uppercase tracking-wider text-slate-400">
                {tr('contractor.joinedTenders')} ({joinedTenders.length})
              </h2>
              <div className="grid gap-3 sm:grid-cols-2">
                {joinedTenders.map((t) => {
                  const active = selectedTender?.id === t.id;
                  return (
                    <button
                      key={t.id}
                      type="button"
                      onClick={() => setSelectedTender(t)}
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
            <>
              <ContractorUploadCard
                selectedTender={selectedTender}
                vendorName={vendorName}
                companies={companies}
                inventoryCount={inventoryTotal}
                inventoryVersion={inventoryVersion}
                onVendorNameChange={setSelectedVendorName}
                submitting={submitting}
                onSubmit={handleUploadQuotations}
                onValidationError={(msg) => msg && notify(msg, 'error')}
              />
              <BidBuilderPanel
                tender={selectedTender}
                vendorName={vendorName}
                onSubmitted={(sha) => {
                  notify(
                    sha ? `Bid submitted (receipt SHA-256: ${sha.slice(0, 12)}...).` : 'Bid submitted.',
                    'success'
                  );
                  setActiveTab('my-bids');
                }}
                onNotify={notify}
              />
            </>
          )}
            </>
          )}
        </section>
      </div>

      <Toast
        message={toast?.message ?? null}
        variant={toast?.variant ?? 'info'}
        onDismiss={() => setToast(null)}
      />
    </main>
  );
}
