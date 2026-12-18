'use client';

import { useCallback, useEffect, useRef, useState } from 'react';
import { usePolling } from './usePolling';
import type { NotificationItem } from '@/lib/types';

const API_BASE = process.env.NEXT_PUBLIC_API_URL || 'http://localhost:8080/api/v1';

export function useNotificationStream(userId?: number) {
  const [notifications, setNotifications] = useState<NotificationItem[]>([]);
  const [unreadCount, setUnreadCount] = useState(0);
  const [liveToast, setLiveToast] = useState<NotificationItem | null>(null);
  const [sseConnected, setSseConnected] = useState(false);
  const toastTimerRef = useRef<number | null>(null);

  const showLiveToast = useCallback((item: NotificationItem) => {
    setLiveToast(item);
    if (toastTimerRef.current !== null) {
      window.clearTimeout(toastTimerRef.current);
    }
    toastTimerRef.current = window.setTimeout(() => {
      setLiveToast(null);
      toastTimerRef.current = null;
    }, 8000);
  }, []);

  const fetchNotifications = useCallback(async () => {
    try {
      const res = await fetch(`${API_BASE}/notifications`, { credentials: 'include' });
      if (!res.ok) return;
      const json = await res.json();
      const items: NotificationItem[] = Array.isArray(json?.data) ? json.data : [];
      setNotifications(items);
      const computedUnread = items.filter((item) => !item.is_read).length;
      const metaUnread = json?.meta?.unread_count;
      setUnreadCount(typeof metaUnread === 'number' ? metaUnread : computedUnread);
    } catch {
      // ignore transient network errors
    }
  }, []);

  const resetNotifications = useCallback(() => {
    setNotifications([]);
    setUnreadCount(0);
    setLiveToast(null);
  }, []);

  const dismissLiveToast = useCallback(() => {
    setLiveToast(null);
  }, []);

  useEffect(() => {
    if (!userId) return;

    let es: EventSource | null = null;
    try {
      es = new EventSource(`${API_BASE}/notifications/stream`, { withCredentials: true });
      es.onopen = () => setSseConnected(true);
      es.onerror = () => setSseConnected(false);
      es.addEventListener('notification', (event: MessageEvent) => {
        try {
          const incoming = JSON.parse(event.data) as NotificationItem;
          setNotifications((prev) => {
            if (prev.some((n) => n.id === incoming.id)) return prev;
            const next = [incoming, ...prev].slice(0, 50);
            setUnreadCount(next.filter((n) => !n.is_read).length);
            return next;
          });
          showLiveToast(incoming);
          window.dispatchEvent(new Event('notifications:refresh'));
          window.dispatchEvent(new CustomEvent('notifications:incoming', { detail: incoming }));
        } catch {
          // ignore malformed SSE payload
        }
      });
      for (const evtName of ['chat.message', 'chat.read', 'chat.typing'] as const) {
        es.addEventListener(evtName, (event: MessageEvent) => {
          try {
            const payload = JSON.parse(event.data);
            window.dispatchEvent(
              new CustomEvent(evtName.replace('.', ':'), { detail: payload })
            );
          } catch {
            // ignore malformed event payload
          }
        });
      }
    } catch {
      // SSE unsupported or blocked; fallback poll still runs
    }

    const onRefresh = () => {
      void fetchNotifications();
    };
    window.addEventListener('notifications:refresh', onRefresh);

    return () => {
      es?.close();
      setSseConnected(false);
      window.removeEventListener('notifications:refresh', onRefresh);
    };
  }, [userId, fetchNotifications, showLiveToast]);

  // Back off polling to 60s when SSE is connected; poll faster when disconnected.
  usePolling(fetchNotifications, sseConnected ? 60_000 : 15_000, Boolean(userId));

  useEffect(() => {
    return () => {
      if (toastTimerRef.current !== null) {
        window.clearTimeout(toastTimerRef.current);
      }
    };
  }, []);

  const markRead = useCallback(
    (id: number) => {
      const prevNotifications = notifications;
      const prevUnread = unreadCount;

      const target = notifications.find((n) => n.id === id);
      if (target && !target.is_read) {
        setNotifications((curr) =>
          curr.map((n) => (n.id === id ? { ...n, is_read: true } : n))
        );
        setUnreadCount((c) => Math.max(0, c - 1));
      }

      void fetch(`${API_BASE}/notifications/${id}/read`, {
        method: 'PATCH',
        credentials: 'include',
      })
        .then((res) => {
          if (!res.ok) {
            setNotifications(prevNotifications);
            setUnreadCount(prevUnread);
            return;
          }
          window.dispatchEvent(new Event('notifications:refresh'));
        })
        .catch(() => {
          setNotifications(prevNotifications);
          setUnreadCount(prevUnread);
        });
    },
    [notifications, unreadCount]
  );

  const markAllRead = useCallback(() => {
    const prevNotifications = notifications;
    const prevUnread = unreadCount;

    setNotifications((curr) => curr.map((n) => ({ ...n, is_read: true })));
    setUnreadCount(0);

    void fetch(`${API_BASE}/notifications/read-all`, {
      method: 'PATCH',
      credentials: 'include',
    })
      .then((res) => {
        if (!res.ok) {
          setNotifications(prevNotifications);
          setUnreadCount(prevUnread);
          return;
        }
        window.dispatchEvent(new Event('notifications:refresh'));
      })
      .catch(() => {
        setNotifications(prevNotifications);
        setUnreadCount(prevUnread);
      });
  }, [notifications, unreadCount]);

  return {
    notifications,
    unreadCount,
    liveToast,
    fetchNotifications,
    resetNotifications,
    dismissLiveToast,
    markRead,
    markAllRead,
  };
}
