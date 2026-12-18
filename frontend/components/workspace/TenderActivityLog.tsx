'use client';

import { useEffect, useState } from 'react';
import { Card } from '@/components/ui';
import { apiRequest } from '@/lib/api';
import { useI18n, type TranslationKey } from '@/lib/i18n';
import type { ProjectEventItem } from '@/lib/types';

const ACTIVITY_KEY_MAP: Record<string, TranslationKey> = {
  BID_ADDED: 'activity.BID_ADDED',
  BID_DELETED: 'activity.BID_DELETED',
  QUOTATION_UPLOADED: 'activity.QUOTATION_UPLOADED',
  QUOTATION_DELETED: 'activity.QUOTATION_DELETED',
  SMART_MATCH_RUN: 'activity.SMART_MATCH_RUN',
  BOQ_UPLOADED: 'activity.BOQ_UPLOADED',
  TENDER_PUBLISHED: 'activity.TENDER_PUBLISHED',
  TENDER_CLOSED: 'activity.TENDER_CLOSED',
  TENDER_REOPENED: 'activity.TENDER_REOPENED',
  TENDER_AWARDED: 'activity.TENDER_AWARDED',
  DEADLINE_EXTENDED: 'activity.DEADLINE_EXTENDED',
};

interface UnifiedActivityItem {
  key: string;
  label: string;
  detail: string;
  actor?: string;
  created_at: string;
}

interface ActivityLogRow {
  id: number;
  action: string;
  vendor_name?: string;
  actor_name?: string;
  actor_role?: string;
  summary?: string;
  created_at: string;
}

export function TenderActivityLog({
  projectId,
  refreshKey,
}: {
  projectId: string | number;
  refreshKey?: string | number;
}) {
  const { t } = useI18n();
  const [items, setItems] = useState<UnifiedActivityItem[]>([]);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    let active = true;
    (async () => {
      try {
        const [activityRows, eventRows] = await Promise.all([
          apiRequest<ActivityLogRow[]>(`/projects/${projectId}/activity`).catch(() => []),
          apiRequest<ProjectEventItem[]>(`/projects/${projectId}/events`).catch(() => []),
        ]);
        if (!active) return;

        const merged: UnifiedActivityItem[] = [];
        if (Array.isArray(activityRows)) {
          for (const row of activityRows) {
            merged.push({
              key: `act-${row.id}`,
              label: row.action,
              detail: row.summary || row.vendor_name || '',
              actor: row.actor_name
                ? `${row.actor_name}${row.actor_role ? ` (${row.actor_role})` : ''}`
                : undefined,
              created_at: row.created_at,
            });
          }
        }
        if (Array.isArray(eventRows)) {
          for (const ev of eventRows) {
            merged.push({
              key: `evt-${ev.id}`,
              label: ev.type,
              detail: ev.payload && ev.payload !== '{}' ? ev.payload : '',
              created_at: ev.created_at,
            });
          }
        }
        merged.sort(
          (a, b) => new Date(b.created_at).getTime() - new Date(a.created_at).getTime()
        );
        setItems(merged);
      } catch {
        if (active) setItems([]);
      } finally {
        if (active) setLoading(false);
      }
    })();
    return () => {
      active = false;
    };
  }, [projectId, refreshKey]);

  return (
    <Card className="p-5 space-y-3">
      <h2 className="text-sm font-semibold text-white">{t('ws.activityLog')}</h2>
      {loading ? (
        <p className="text-xs text-slate-400">{t('common.loading')}</p>
      ) : items.length === 0 ? (
        <p className="text-xs text-slate-400">{t('activity.empty')}</p>
      ) : (
        <ul className="space-y-2 max-h-60 overflow-y-auto pr-1">
          {items.map((item) => {
            const labelKey = ACTIVITY_KEY_MAP[item.label.toUpperCase()];
            const displayLabel = labelKey ? t(labelKey) : item.label;
            return (
            <li
              key={item.key}
              className="flex items-center justify-between gap-3 rounded-xl border border-slate-800 bg-slate-950/60 px-3 py-2 text-xs"
            >
              <div className="min-w-0">
                <div className="flex items-center gap-2">
                  <span className="font-mono font-semibold text-amber-300">{displayLabel}</span>
                  {item.actor && <span className="text-[11px] text-slate-400">{item.actor}</span>}
                </div>
                {item.detail && <p className="text-[11px] text-slate-300 truncate">{item.detail}</p>}
              </div>
              <span className="text-[11px] text-slate-500 shrink-0">
                {new Date(item.created_at).toLocaleString()}
              </span>
            </li>
            );
          })}
        </ul>
      )}
    </Card>
  );
}
