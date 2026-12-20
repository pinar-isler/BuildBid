'use client';

import { useEffect, useRef } from 'react';
import type { NotificationItem } from '@/lib/types';
import { useI18n } from '@/lib/i18n';

export function getNotificationBody(n: NotificationItem): string {
  return n.body || n.message || '';
}

export function getNotificationLink(n: NotificationItem): string | undefined {
  return n.link || n.link_path || (n.project_id ? `/workspace/${n.project_id}` : undefined);
}

interface NotificationBellProps {
  notifications: NotificationItem[];
  unreadCount: number;
  open: boolean;
  onToggle: () => void;
  onClose?: () => void;
  onMarkRead: (id: number) => void;
  onMarkAllRead: () => void;
  onNavigate: (link: string) => void;
}

export function NotificationBell({
  notifications,
  unreadCount,
  open,
  onToggle,
  onClose,
  onMarkRead,
  onMarkAllRead,
  onNavigate,
}: NotificationBellProps) {
  const { t } = useI18n();
  const containerRef = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open || !onClose) return;
    const handlePointerDown = (e: MouseEvent | TouchEvent) => {
      if (containerRef.current && !containerRef.current.contains(e.target as Node)) {
        onClose();
      }
    };
    const handleKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        onClose();
      }
    };
    document.addEventListener('mousedown', handlePointerDown);
    document.addEventListener('touchstart', handlePointerDown);
    document.addEventListener('keydown', handleKeyDown);
    return () => {
      document.removeEventListener('mousedown', handlePointerDown);
      document.removeEventListener('touchstart', handlePointerDown);
      document.removeEventListener('keydown', handleKeyDown);
    };
  }, [open, onClose]);

  return (
    <div ref={containerRef} className="relative">
      <button
        type="button"
        onClick={onToggle}
        className={`relative rounded-lg border px-2.5 py-1 text-xs whitespace-nowrap shrink-0 transition ${
          unreadCount > 0
            ? 'border-red-500/60 bg-red-950/50 text-red-200 hover:bg-red-900/60'
            : 'border-slate-700 bg-slate-800/80 text-slate-200 hover:bg-slate-700'
        }`}
      >
        {t('nav.alerts')}
        {unreadCount > 0 && (
          <span className="ml-1.5 inline-flex items-center justify-center rounded-full bg-red-600 px-1.5 py-0.2 text-[10px] font-bold text-white">
            {unreadCount}
          </span>
        )}
      </button>

      {open && (
        <div className="absolute right-0 top-10 w-80 rounded-xl border border-slate-700 bg-slate-900 p-3 shadow-2xl z-50">
          <div className="flex items-center justify-between pb-2 mb-2 border-b border-slate-800">
            <span className="text-xs font-semibold text-white">{t('nav.notifications')}</span>
            {unreadCount > 0 && (
              <button
                type="button"
                onClick={onMarkAllRead}
                className="text-[11px] text-amber-400 hover:underline"
              >
                {t('common.markAllRead')}
              </button>
            )}
          </div>
          <div className="max-h-72 overflow-y-auto space-y-2">
            {notifications.length === 0 ? (
              <p className="text-xs text-slate-400 py-2">{t('nav.noNotifications')}</p>
            ) : (
              notifications.map((n) => {
                const body = getNotificationBody(n);
                const link = getNotificationLink(n);
                return (
                  <div
                    key={n.id}
                    className={`rounded-lg p-2.5 text-xs transition ${
                      n.is_read
                        ? 'bg-slate-950/50 text-slate-400'
                        : 'bg-slate-800/80 text-slate-100 border border-amber-500/20'
                    }`}
                  >
                    <div className="flex items-start justify-between gap-2">
                      <span className="font-semibold">{n.title}</span>
                      {!n.is_read && (
                        <span className="mt-1 h-2 w-2 shrink-0 rounded-full bg-red-500" />
                      )}
                    </div>
                    {body && <div className="mt-0.5 text-[11px] text-slate-300">{body}</div>}
                    <div className="mt-1.5 flex items-center gap-3">
                      {!n.is_read && (
                        <button
                          type="button"
                          onClick={() => onMarkRead(n.id)}
                          className="text-[11px] font-medium text-amber-400 hover:underline"
                        >
                          {t('common.markRead')}
                        </button>
                      )}
                      {link && (
                        <button
                          type="button"
                          onClick={() => {
                            if (!n.is_read) onMarkRead(n.id);
                            onNavigate(link);
                          }}
                          className="text-[11px] text-blue-400 hover:underline"
                        >
                          {t('nav.openTender')}
                        </button>
                      )}
                    </div>
                  </div>
                );
              })
            )}
          </div>
        </div>
      )}
    </div>
  );
}
