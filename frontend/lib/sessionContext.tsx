'use client';

import React, { Suspense, createContext, useCallback, useContext, useEffect, useMemo, useRef, useState } from 'react';
import { usePathname } from 'next/navigation';
import { usePolling } from '@/hooks/usePolling';
import { apiRequest, invalidateApiCache, setApiCacheUserScope } from '@/lib/api';
import type { NotificationItem, ReviewQueueSummary, SessionUser } from '@/lib/types';

const API_BASE = process.env.NEXT_PUBLIC_API_URL || 'http://localhost:8080/api/v1';

export type SessionUserWithCompanies = SessionUser & {
  companies?: Array<{ id: number; name: string; is_default: boolean }>;
};

interface SessionContextValue {
  user: SessionUserWithCompanies | null;
  sessionLoading: boolean;
  notifications: NotificationItem[];
  unreadCount: number;
  unreadByProject: Record<string, number>;
  reviewSummary: ReviewQueueSummary;
  liveToast: NotificationItem | null;
  sseConnected: boolean;
  refreshSession: (force?: boolean) => Promise<SessionUserWithCompanies | null>;
  refreshNotifications: () => Promise<void>;
  refreshReviewSummary: () => Promise<void>;
  refreshUnreadByProject: () => Promise<void>;
  clearSession: () => void;
  dismissLiveToast: () => void;
  markRead: (id: number) => void;
  markAllRead: () => void;
}

const EMPTY_REVIEW_SUMMARY: ReviewQueueSummary = {
  total: 0,
  by_kind: {},
  by_project: {},
};

const SessionContext = createContext<SessionContextValue | null>(null);

function isAuthRoute(pathname: string | null): boolean {
  if (!pathname) return false;
  return (
    pathname.startsWith('/login') ||
    pathname.startsWith('/signup') ||
    pathname.startsWith('/forgot-password')
  );
}

function SessionRouteTrigger({
  hasUser,
  onNeedsSession,
}: {
  hasUser: boolean;
  onNeedsSession: () => void;
}) {
  const pathname = usePathname();
  useEffect(() => {
    if (isAuthRoute(pathname) || hasUser) return;
    const timer = window.setTimeout(() => {
      onNeedsSession();
    }, 0);
    return () => window.clearTimeout(timer);
  }, [pathname, hasUser, onNeedsSession]);
  return null;
}

/**
 * Centralized Session, Notifications, Review Summary, and single-tab SSE provider (PERF #9).
 * Eliminates duplicated /auth/me, /notifications, /review-queue/summary, and notifications:refresh listeners.
 */
export function SessionProvider({ children }: { children: React.ReactNode }) {
  const [user, setUser] = useState<SessionUserWithCompanies | null>(null);
  const [sessionLoading, setSessionLoading] = useState(false);
  const [notifications, setNotifications] = useState<NotificationItem[]>([]);
  const [unreadCount, setUnreadCount] = useState(0);
  const [unreadByProject, setUnreadByProject] = useState<Record<string, number>>({});
  const [reviewSummary, setReviewSummary] = useState<ReviewQueueSummary>(EMPTY_REVIEW_SUMMARY);
  const [liveToast, setLiveToast] = useState<NotificationItem | null>(null);
  const [sseConnected, setSseConnected] = useState(false);

  const toastTimerRef = useRef<number | null>(null);
  const initializedUserIdRef = useRef<number | null>(null);
  const notifInFlightRef = useRef<Promise<void> | null>(null);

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

  const dismissLiveToast = useCallback(() => {
    setLiveToast(null);
  }, []);

  const refreshNotifications = useCallback(async () => {
    if (notifInFlightRef.current) return notifInFlightRef.current;
    const run = (async () => {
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
    })().finally(() => {
      notifInFlightRef.current = null;
    });
    notifInFlightRef.current = run;
    return run;
  }, []);

  const refreshUnreadByProject = useCallback(async () => {
    try {
      const summary = await apiRequest<Record<string, number>>('/projects/unread-summary', {
        forceRefresh: true,
      });
      setUnreadByProject(summary && typeof summary === 'object' ? summary : {});
    } catch {
      // ignore transient errors
    }
  }, []);

  const refreshReviewSummary = useCallback(async () => {
    try {
      const sum = await apiRequest<ReviewQueueSummary>('/review-queue/summary', {
        forceRefresh: true,
      });
      if (sum && typeof sum === 'object') {
        setReviewSummary({
          total: Number(sum.total ?? 0),
          by_kind: sum.by_kind ?? {},
          by_project: sum.by_project ?? {},
        });
      }
    } catch {
      // contractors receive 403; ignore
    }
  }, []);

  const clearSession = useCallback(() => {
    initializedUserIdRef.current = null;
    setApiCacheUserScope(null);
    setUser(null);
    setNotifications([]);
    setUnreadCount(0);
    setUnreadByProject({});
    setReviewSummary(EMPTY_REVIEW_SUMMARY);
    setLiveToast(null);
    setSseConnected(false);
    setSessionLoading(false);
  }, []);

  const refreshSession = useCallback(
    async (force = false): Promise<SessionUserWithCompanies | null> => {
      try {
        const sessionUser = await apiRequest<SessionUserWithCompanies>('/auth/me', {
          forceRefresh: force,
        });
        if (!sessionUser || !sessionUser.id) {
          clearSession();
          return null;
        }
        setApiCacheUserScope(sessionUser.id);
        setUser(sessionUser);
        setSessionLoading(false);

        const roleUpper = String(sessionUser.role || '').toUpperCase();
        if (roleUpper === 'CONTRACTOR') {
          try {
            localStorage.removeItem('buildbid_active_project');
            localStorage.removeItem('buildbid_active_project_id');
          } catch {
            // ignore storage errors
          }
          setReviewSummary(EMPTY_REVIEW_SUMMARY);
        }

        // Load notifications and (for non-contractors) review summary + unread summary in parallel
        if (initializedUserIdRef.current !== sessionUser.id || force) {
          initializedUserIdRef.current = sessionUser.id;
          const jobs: Promise<unknown>[] = [refreshNotifications()];
          if (roleUpper !== 'CONTRACTOR') {
            jobs.push(refreshReviewSummary(), refreshUnreadByProject());
          }
          void Promise.all(jobs);
        }
        return sessionUser;
      } catch {
        clearSession();
        return null;
      }
    },
    [clearSession, refreshNotifications, refreshReviewSummary, refreshUnreadByProject]
  );

  const triggerInitialSession = useCallback(() => {
    void refreshSession(false);
  }, [refreshSession]);

  // Single shared SSE connection + single event listener per tab (PERF #9).
  useEffect(() => {
    if (!user?.id) return;
    const roleUpper = String(user.role || '').toUpperCase();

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
          if (incoming.project_id && !incoming.is_read) {
            setUnreadByProject((prev) => {
              const key = String(incoming.project_id);
              return { ...prev, [key]: (prev[key] ?? 0) + 1 };
            });
          }
          showLiveToast(incoming);
          window.dispatchEvent(new CustomEvent('notifications:incoming', { detail: incoming }));
        } catch {
          // ignore malformed SSE payload
        }
      });
      for (const evtName of ['chat.message', 'chat.read', 'chat.typing'] as const) {
        es.addEventListener(evtName, (event: MessageEvent) => {
          try {
            const payload = JSON.parse(event.data);
            window.dispatchEvent(new CustomEvent(evtName.replace('.', ':'), { detail: payload }));
          } catch {
            // ignore malformed payload
          }
        });
      }
    } catch {
      // SSE unsupported or blocked; fallback poll still runs
    }

    const onNotificationsRefresh = () => {
      invalidateApiCache(['/notifications', '/projects/unread-summary']);
      void refreshNotifications();
      if (roleUpper !== 'CONTRACTOR') {
        void refreshUnreadByProject();
      }
    };
    const onQueueRefresh = () => {
      invalidateApiCache('/review-queue');
      if (roleUpper !== 'CONTRACTOR') {
        void refreshReviewSummary();
      }
    };

    window.addEventListener('notifications:refresh', onNotificationsRefresh);
    window.addEventListener('review-queue:refresh', onQueueRefresh);

    return () => {
      es?.close();
      setSseConnected(false);
      window.removeEventListener('notifications:refresh', onNotificationsRefresh);
      window.removeEventListener('review-queue:refresh', onQueueRefresh);
    };
  }, [user?.id, user?.role, showLiveToast, refreshNotifications, refreshUnreadByProject, refreshReviewSummary]);

  // Fallback poll only at 60s when SSE is connected (15s when disconnected).
  usePolling(refreshNotifications, sseConnected ? 60_000 : 15_000, Boolean(user?.id));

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
          invalidateApiCache(['/notifications', '/projects/unread-summary']);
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
    setUnreadByProject({});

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
        invalidateApiCache(['/notifications', '/projects/unread-summary']);
      })
      .catch(() => {
        setNotifications(prevNotifications);
        setUnreadCount(prevUnread);
      });
  }, [notifications, unreadCount]);

  const value = useMemo<SessionContextValue>(
    () => ({
      user,
      sessionLoading,
      notifications,
      unreadCount,
      unreadByProject,
      reviewSummary,
      liveToast,
      sseConnected,
      refreshSession,
      refreshNotifications,
      refreshReviewSummary,
      refreshUnreadByProject,
      clearSession,
      dismissLiveToast,
      markRead,
      markAllRead,
    }),
    [
      user,
      sessionLoading,
      notifications,
      unreadCount,
      unreadByProject,
      reviewSummary,
      liveToast,
      sseConnected,
      refreshSession,
      refreshNotifications,
      refreshReviewSummary,
      refreshUnreadByProject,
      clearSession,
      dismissLiveToast,
      markRead,
      markAllRead,
    ]
  );

  return (
    <SessionContext.Provider value={value}>
      <Suspense fallback={null}>
        <SessionRouteTrigger
          hasUser={Boolean(user?.id)}
          onNeedsSession={triggerInitialSession}
        />
      </Suspense>
      {children}
    </SessionContext.Provider>
  );
}

export function useSession(): SessionContextValue {
  const ctx = useContext(SessionContext);
  if (!ctx) {
    return {
      user: null,
      sessionLoading: false,
      notifications: [],
      unreadCount: 0,
      unreadByProject: {},
      reviewSummary: EMPTY_REVIEW_SUMMARY,
      liveToast: null,
      sseConnected: false,
      refreshSession: async () => null,
      refreshNotifications: async () => {},
      refreshReviewSummary: async () => {},
      refreshUnreadByProject: async () => {},
      clearSession: () => {},
      dismissLiveToast: () => {},
      markRead: () => {},
      markAllRead: () => {},
    };
  }
  return ctx;
}
