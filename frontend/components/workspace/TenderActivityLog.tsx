'use client';

import { useEffect, useState } from 'react';
import { Card } from '@/components/ui';
import { apiRequest } from '@/lib/api';
import { TENDER_MESSAGES } from '@/lib/messages';
import type { ProjectEventItem } from '@/lib/types';

export function TenderActivityLog({
  projectId,
  refreshKey,
}: {
  projectId: string | number;
  refreshKey?: string | number;
}) {
  const [events, setEvents] = useState<ProjectEventItem[]>([]);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    let active = true;
    (async () => {
      try {
        const list = await apiRequest<ProjectEventItem[]>(`/projects/${projectId}/events`);
        if (active) setEvents(Array.isArray(list) ? list : []);
      } catch {
        if (active) setEvents([]);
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
      <h2 className="text-sm font-semibold text-white">Tender Activity Log</h2>
      {loading ? (
        <p className="text-xs text-slate-400">Loading activity...</p>
      ) : events.length === 0 ? (
        <p className="text-xs text-slate-400">{TENDER_MESSAGES.activityEmpty}</p>
      ) : (
        <ul className="space-y-2 max-h-60 overflow-y-auto pr-1">
          {events.map((ev) => (
            <li
              key={ev.id}
              className="flex items-center justify-between gap-3 rounded-xl border border-slate-800 bg-slate-950/60 px-3 py-2 text-xs"
            >
              <div className="min-w-0">
                <span className="font-mono font-semibold text-amber-300">{ev.type}</span>
                {ev.payload && ev.payload !== '{}' && (
                  <p className="text-[11px] text-slate-400 truncate">{ev.payload}</p>
                )}
              </div>
              <span className="text-[11px] text-slate-500 shrink-0">
                {new Date(ev.created_at).toLocaleString()}
              </span>
            </li>
          ))}
        </ul>
      )}
    </Card>
  );
}
