'use client';

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useCallback, useEffect, useState } from 'react';
import { ButtonSpinner, StatusPill } from '@/components/ui';
import { DeadlineBadge } from '@/components/ui/DeadlineBadge';
import { apiRequest, getCachedApiData, prefetchApi } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { useSession } from '@/lib/sessionContext';

interface TenderSummary {
  id: number;
  project_id: string;
  title: string;
  client_name: string;
  location: string;
  currency: string;
  status: string;
  submission_deadline?: string | null;
}

function normalizeTender(raw: Record<string, unknown>, idx: number): TenderSummary {
  return {
    id: Number(raw.id ?? raw.ID ?? idx + 1),
    project_id: String(raw.project_id ?? raw.ProjectID ?? ''),
    title: String(raw.title ?? raw.Title ?? 'Untitled Tender'),
    client_name: String(raw.client_name ?? raw.ClientName ?? ''),
    location: String(raw.location ?? raw.Location ?? ''),
    currency: String(raw.currency ?? raw.Currency ?? 'TRY'),
    status: String(raw.status ?? raw.Status ?? 'DRAFT'),
    submission_deadline: raw.submission_deadline ? String(raw.submission_deadline) : null,
  };
}

function defaultDeadlineLocalInput(daysAhead = 14): string {
  const d = new Date(Date.now() + daysAhead * 24 * 60 * 60 * 1000);
  d.setHours(17, 0, 0, 0);
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

export default function TendersOverviewPage() {
  const router = useRouter();
  const { t: tr } = useI18n();
  const { unreadByProject, reviewSummary, refreshUnreadByProject } = useSession();
  const reviewByProject = reviewSummary.by_project;

  const [tenders, setTenders] = useState<TenderSummary[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [infoBanner, setInfoBanner] = useState<string | null>(null);

  const [showCreateForm, setShowCreateForm] = useState(false);
  const [newProjectCode, setNewProjectCode] = useState('');
  const [newTitle, setNewTitle] = useState('');
  const [newClientName, setNewClientName] = useState('');
  const [newLocation, setNewLocation] = useState('');
  const [newCurrency, setNewCurrency] = useState('TRY');
  const [newDeadline, setNewDeadline] = useState(() => defaultDeadlineLocalInput(14));
  const [creatingTender, setCreatingTender] = useState(false);

  const loadTenders = useCallback(async (force = false) => {
    const cached = !force ? getCachedApiData<Record<string, unknown>[]>('/projects') : null;
    if (cached && Array.isArray(cached.data)) {
      setTenders(cached.data.map(normalizeTender));
      setLoading(false);
    } else {
      setLoading((prev) => prev && tenders.length === 0);
    }
    setError(null);
    try {
      const listRaw = await apiRequest<Record<string, unknown>[]>('/projects', {
        forceRefresh: force,
        onRevalidated: (fresh) => {
          if (Array.isArray(fresh)) {
            setTenders((fresh as Record<string, unknown>[]).map(normalizeTender));
          }
        },
      });
      const list = Array.isArray(listRaw) ? listRaw.map(normalizeTender) : [];
      setTenders(list);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load tenders');
    } finally {
      setLoading(false);
    }
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    const timer = setTimeout(() => {
      void loadTenders();
    }, 0);
    const onVisibility = () => {
      if (document.visibilityState === 'visible') {
        void refreshUnreadByProject();
      }
    };
    document.addEventListener('visibilitychange', onVisibility);
    return () => {
      clearTimeout(timer);
      document.removeEventListener('visibilitychange', onVisibility);
    };
  }, [loadTenders, refreshUnreadByProject]);

  // PERF #11: Idle-prefetch top 2 tenders so clicking into a workspace feels instant.
  useEffect(() => {
    if (tenders.length === 0) return;
    const topIds = tenders.slice(0, 2).map((t) => t.id);
    const win = window as Window & {
      requestIdleCallback?: (cb: () => void, opts?: { timeout: number }) => number;
      cancelIdleCallback?: (id: number) => void;
    };
    const run = () => {
      for (const id of topIds) {
        prefetchApi(`/projects/${id}`);
      }
    };
    if (typeof win.requestIdleCallback === 'function') {
      const id = win.requestIdleCallback(run, { timeout: 2500 });
      return () => win.cancelIdleCallback?.(id);
    }
    const timer = window.setTimeout(run, 1200);
    return () => window.clearTimeout(timer);
  }, [tenders]);

  const handleOpenWorkspace = (id: number) => {
    try {
      localStorage.setItem('buildbid_active_project', String(id));
      localStorage.setItem('buildbid_active_project_id', String(id));
    } catch {
      // ignore storage errors
    }
    router.push(`/workspace/${id}`);
  };

  const handleCreateTender = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!newProjectCode.trim() || !newTitle.trim() || !newClientName.trim() || !newDeadline) return;

    const parsedDeadline = new Date(newDeadline);
    if (Number.isNaN(parsedDeadline.getTime()) || parsedDeadline.getTime() < Date.now() + 60 * 60 * 1000) {
      setError('Submission deadline must be at least 1 hour in the future.');
      return;
    }

    setCreatingTender(true);
    setError(null);
    setInfoBanner(null);
    try {
      const created = await apiRequest<Record<string, unknown>>('/projects', {
        method: 'POST',
        body: JSON.stringify({
          project_id: newProjectCode.trim().toUpperCase(),
          title: newTitle.trim(),
          client_name: newClientName.trim(),
          location: newLocation.trim(),
          currency: newCurrency,
          status: 'Open',
          submission_deadline: parsedDeadline.toISOString(),
        }),
      });
      const createdId = Number(created.id ?? created.ID ?? 0);
      setNewProjectCode('');
      setNewTitle('');
      setNewClientName('');
      setNewLocation('');
      setNewDeadline(defaultDeadlineLocalInput(14));
      setShowCreateForm(false);
      setInfoBanner(`Created tender "${created.title ?? ''}".`);
      if (createdId > 0) {
        try {
          localStorage.setItem('buildbid_active_project', String(createdId));
          localStorage.setItem('buildbid_active_project_id', String(createdId));
        } catch {
          // ignore storage errors
        }
      }
      await loadTenders(true);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to create tender');
    } finally {
      setCreatingTender(false);
    }
  };

  return (
    <main className="max-w-7xl mx-auto px-6 py-8 space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4 border-b border-slate-800 pb-6">
        <div>
          <h1 className="text-2xl font-bold text-white">
            {tr('home.title')} {loading && tenders.length === 0 ? '' : `(${tenders.length})`}
          </h1>
          <p className="text-xs text-slate-400 mt-1">
            {tr('home.subtitle')}
          </p>
        </div>

        <button
          type="button"
          onClick={() => setShowCreateForm((prev) => !prev)}
          className="rounded-xl bg-amber-500 hover:bg-amber-400 px-4 py-2 text-xs font-semibold text-slate-950 transition"
        >
          {showCreateForm ? tr('common.cancel') : tr('home.newTender')}
        </button>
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

      {showCreateForm && (
        <form
          onSubmit={handleCreateTender}
          className="rounded-2xl border border-slate-800 bg-slate-900 p-6 grid gap-4 sm:grid-cols-2 lg:grid-cols-12 items-end"
        >
          <div className="lg:col-span-2">
            <label className="block text-[11px] text-slate-400 mb-1">{tr('home.projectCode')}</label>
            <input
              type="text"
              required
              value={newProjectCode}
              onChange={(e) => setNewProjectCode(e.target.value)}
              placeholder="BB-2026-002"
              className="w-full rounded-xl border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white"
            />
          </div>
          <div className="lg:col-span-3">
            <label className="block text-[11px] text-slate-400 mb-1">{tr('home.projectTitle')}</label>
            <input
              type="text"
              required
              value={newTitle}
              onChange={(e) => setNewTitle(e.target.value)}
              placeholder={tr('home.projectTitle')}
              className="w-full rounded-xl border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white"
            />
          </div>
          <div className="lg:col-span-2">
            <label className="block text-[11px] text-slate-400 mb-1">{tr('home.clientName')}</label>
            <input
              type="text"
              required
              value={newClientName}
              onChange={(e) => setNewClientName(e.target.value)}
              placeholder={tr('home.clientName')}
              className="w-full rounded-xl border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white"
            />
          </div>
          <div className="lg:col-span-1">
            <label className="block text-[11px] text-slate-400 mb-1">{tr('home.currency')}</label>
            <select
              value={newCurrency}
              onChange={(e) => setNewCurrency(e.target.value)}
              className="w-full rounded-xl border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white"
            >
              <option value="TRY">TRY (₺)</option>
              <option value="USD">USD ($)</option>
              <option value="EUR">EUR (€)</option>
            </select>
          </div>
          <div className="lg:col-span-2">
            <label className="block text-[11px] text-slate-400 mb-1">{tr('home.deadline')}</label>
            <input
              type="datetime-local"
              required
              value={newDeadline}
              onChange={(e) => setNewDeadline(e.target.value)}
              className="w-full rounded-xl border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white"
            />
          </div>
          <div className="lg:col-span-2">
            <button
              type="submit"
              disabled={creatingTender}
              aria-busy={creatingTender || undefined}
              className="inline-flex items-center justify-center w-full rounded-xl bg-emerald-600 hover:bg-emerald-500 disabled:opacity-50 px-4 py-2 text-xs font-semibold text-white transition"
            >
              {creatingTender ? <ButtonSpinner /> : tr('home.createTender')}
            </button>
          </div>
        </form>
      )}

      {loading && tenders.length === 0 ? (
        <div className="grid gap-4 md:grid-cols-2 lg:grid-cols-3" aria-busy="true">
          {[0, 1, 2].map((idx) => (
            <div
              key={idx}
              className="rounded-2xl border border-slate-800 bg-slate-900 p-5 space-y-3 animate-pulse"
            >
              <div className="flex items-center justify-between gap-2">
                <div className="h-5 w-24 rounded-md bg-slate-800" />
                <div className="h-5 w-16 rounded-full bg-slate-800" />
              </div>
              <div className="h-5 w-3/4 rounded bg-slate-800" />
              <div className="h-3.5 w-2/3 rounded bg-slate-800/80" />
              <div className="pt-3 border-t border-slate-800 flex items-center justify-between">
                <div className="h-4 w-20 rounded bg-slate-800" />
                <div className="h-7 w-28 rounded-xl bg-slate-800" />
              </div>
            </div>
          ))}
        </div>
      ) : tenders.length === 0 ? (
        <div className="rounded-2xl border border-slate-800 bg-slate-900 p-6 text-sm text-slate-400">
          {tr('home.noTenders')} {tr('home.noTendersHint')}
        </div>
      ) : (
        <div className="grid gap-4 md:grid-cols-2 lg:grid-cols-3">
          {tenders.map((t) => {
            const unread = Number(unreadByProject[String(t.id)] ?? 0);
            const toReview = Number(reviewByProject[String(t.id)] ?? 0);
            return (
            <div
              key={t.id}
              onMouseEnter={() => prefetchApi(`/projects/${t.id}`)}
              className="rounded-2xl border border-slate-800 bg-slate-900 p-5 flex flex-col justify-between gap-4"
            >
              <div className="space-y-2">
                <div className="flex items-center justify-between gap-2">
                  <span className="shrink-0 whitespace-nowrap rounded-md bg-amber-500/15 border border-amber-500/30 px-2 py-0.5 font-mono text-xs font-semibold text-amber-300">
                    {t.project_id}
                  </span>
                  <StatusPill status={t.status} className="shrink-0 whitespace-nowrap" />
                </div>
                <h2 className="text-base font-bold text-white leading-snug">{t.title}</h2>
                <p className="text-xs text-slate-400">
                  {tr('home.clientName')}: <span className="text-slate-200">{t.client_name || '—'}</span>
                  {t.location ? ` • ${t.location}` : ''} •{' '}
                  <span className="font-mono text-slate-200">{t.currency}</span>
                </p>
                <div className="flex flex-wrap items-center gap-1.5 pt-0.5">
                  <DeadlineBadge deadline={t.submission_deadline} status={t.status} />
                  {toReview > 0 && (
                    <Link
                      href={`/review?project_id=${t.id}`}
                      className="whitespace-nowrap rounded-md bg-amber-500/15 border border-amber-500/35 px-2 py-0.5 text-[11px] font-semibold text-amber-300 hover:bg-amber-500/25 transition"
                    >
                      {toReview} {tr('ws.pendingReview')}
                    </Link>
                  )}
                  {unread > 0 && (
                    <span
                      title={`${unread} unread ${unread === 1 ? 'notification' : 'notifications'}`}
                      className="inline-flex h-5 min-w-5 items-center justify-center whitespace-nowrap rounded-full bg-red-600 px-1.5 text-[11px] font-bold text-white shadow-sm"
                    >
                      {unread}
                    </span>
                  )}
                </div>
              </div>

              <div className="flex items-center justify-between pt-3 border-t border-slate-800">
                <Link
                  href={`/title-deed-analysis/${t.id}`}
                  onMouseEnter={() => prefetchApi(`/projects/${t.id}/title-deed`)}
                  onFocus={() => prefetchApi(`/projects/${t.id}/title-deed`)}
                  className="text-xs text-slate-400 hover:text-white transition"
                >
                  {tr('ws.tapuAnalysis')}
                </Link>
                <button
                  type="button"
                  onMouseEnter={() => prefetchApi(`/projects/${t.id}`)}
                  onFocus={() => prefetchApi(`/projects/${t.id}`)}
                  onClick={() => handleOpenWorkspace(t.id)}
                  className="rounded-xl bg-amber-500 hover:bg-amber-400 px-4 py-1.5 text-xs font-semibold text-slate-950 transition"
                >
                  {tr('home.openWorkspace')} &rarr;
                </button>
              </div>
            </div>
            );
          })}
        </div>
      )}
    </main>
  );
}