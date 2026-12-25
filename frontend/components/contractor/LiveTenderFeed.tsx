'use client';

import { useEffect, useRef, useState } from 'react';
import { ButtonSpinner } from '@/components/ui';
import { DeadlineBadge } from '@/components/ui/DeadlineBadge';
import { formatRelativeTime } from '@/lib/format';
import { useI18n } from '@/lib/i18n';
import type { TenderSummary } from '@/lib/types';

interface LiveTenderFeedProps {
  feed: TenderSummary[];
  feedLoading: boolean;
  refreshing?: boolean;
  feedError: string | null;
  lastUpdated: string;
  selectedTenderId?: number;
  newFeedIds: number[];
  joiningId: number | null;
  onRefresh: () => void;
  onSelectTender: (tender: TenderSummary) => void;
}

export function LiveTenderFeed({
  feed,
  feedLoading,
  refreshing = false,
  feedError,
  lastUpdated,
  selectedTenderId,
  newFeedIds,
  joiningId,
  onRefresh,
  onSelectTender,
}: LiveTenderFeedProps) {
  const { t } = useI18n();
  const [autoScroll, setAutoScroll] = useState(true);
  const [isHovered, setIsHovered] = useState(false);
  const [isOverflowing, setIsOverflowing] = useState(false);
  const feedScrollRef = useRef<HTMLDivElement | null>(null);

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

  const renderedFeedItems = isOverflowing ? [...feed, ...feed] : feed;

  return (
    <aside className="lg:sticky lg:top-20 rounded-2xl border border-slate-800 bg-slate-900/95 flex flex-col h-[500px] lg:h-[min(calc(100vh-7rem),640px)] overflow-hidden shadow-lg">
      <div className="px-4 py-3.5 border-b border-slate-800 bg-slate-900 flex items-center justify-between gap-2">
        <div className="flex items-center gap-2 min-w-0">
          <span className="relative flex h-2.5 w-2.5 shrink-0">
            <span className="animate-ping absolute inline-flex h-full w-full rounded-full bg-emerald-400 opacity-75" />
            <span className="relative inline-flex rounded-full h-2.5 w-2.5 bg-emerald-500" />
          </span>
          <h2 className="text-sm font-semibold text-white truncate">{t('feed.title')}</h2>
          <span className="rounded-full bg-slate-800 px-2 py-0.5 text-[11px] font-medium text-slate-300">
            {feed.length}
          </span>
        </div>

        <div className="flex items-center gap-1.5 shrink-0">
          <button
            type="button"
            onClick={() => setAutoScroll((prev) => !prev)}
            className="rounded-lg border border-slate-700 bg-slate-800/80 hover:bg-slate-700 px-2 py-1 text-[11px] font-medium text-slate-200 transition"
            title={autoScroll ? t('feed.pause') : t('feed.scroll')}
          >
            {autoScroll ? t('feed.pause') : t('feed.scroll')}
          </button>
          <button
            type="button"
            disabled={refreshing}
            aria-busy={refreshing || undefined}
            onClick={() => {
              if (feedScrollRef.current) {
                feedScrollRef.current.scrollTop = 0;
              }
              onRefresh();
            }}
            className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-800/80 hover:bg-slate-700 disabled:opacity-60 px-2 py-1 text-[11px] font-medium text-slate-200 transition"
            title={t('common.refresh')}
          >
            {refreshing ? <ButtonSpinner className="h-3 w-3" /> : null}
            <span>{refreshing ? t('feed.syncing') : t('common.refresh')}</span>
          </button>
        </div>
      </div>

      <div className="px-4 py-1.5 border-b border-slate-800/80 bg-slate-950/60 flex items-center justify-between text-[11px] text-slate-400">
        <span>
          {isHovered && autoScroll
            ? t('feed.pausedHover')
            : autoScroll && isOverflowing
            ? t('feed.streaming')
            : t('feed.polling')}
        </span>
        <span>
          {refreshing
            ? t('feed.syncing')
            : lastUpdated
              ? `${t('feed.updated')} ${lastUpdated}`
              : t('feed.syncing')}
        </span>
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
          <div className="p-6 text-center text-xs text-slate-400">{t('feed.loading')}</div>
        ) : feedError ? (
          <div className="p-4 m-3 rounded-xl border border-red-500/30 bg-red-950/40 text-xs text-red-200">
            {feedError}
          </div>
        ) : feed.length === 0 ? (
          <div className="p-6 text-center text-xs text-slate-400">
            {t('feed.empty')}
          </div>
        ) : (
          renderedFeedItems.map((item, idx) => {
            const isSelected = selectedTenderId === item.id;
            const isNew = newFeedIds.includes(item.id);
            const isJoining = joiningId === item.id;
            return (
              <button
                key={`${item.id}-${idx}`}
                type="button"
                disabled={isJoining}
                onClick={() => onSelectTender(item)}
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
                          {t('feed.new')}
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
                      {isJoining ? (
                        <ButtonSpinner className="h-3 w-3" />
                      ) : item.joined ? (
                        t('contractor.joined')
                      ) : (
                        t('feed.joinBid')
                      )}
                    </span>
                  </div>
                </div>

                <p className="text-sm font-semibold text-white mt-1 line-clamp-1">{item.title}</p>
                <div className="mt-1 flex items-center justify-between gap-2 text-xs text-slate-400">
                  <span className="truncate">
                    {item.client_name}
                    {item.location ? ` - ${item.location}` : ''}
                  </span>
                  <span className="shrink-0 text-[11px] text-slate-500">
                    {formatRelativeTime(item.created_at)}
                  </span>
                </div>
                {item.submission_deadline && (
                  <div className="mt-1.5">
                    <DeadlineBadge deadline={item.submission_deadline} status={item.status} />
                  </div>
                )}
              </button>
            );
          })
        )}
      </div>
    </aside>
  );
}
