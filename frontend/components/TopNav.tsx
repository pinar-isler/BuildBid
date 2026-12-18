'use client';

import Link from 'next/link';
import { useParams, usePathname, useRouter } from 'next/navigation';
import { useCallback, useEffect, useRef, useState } from 'react';

const API_BASE = process.env.NEXT_PUBLIC_API_URL || 'http://localhost:8080/api/v1';

interface SessionUser {
  id: number;
  full_name: string;
  email: string;
  role: string;
  company_name?: string;
  company_logo_url?: string;
}

interface NotificationItem {
  id: number;
  project_id?: number;
  quotation_id?: number;
  type?: string;
  title: string;
  body?: string;
  message?: string;
  is_read: boolean;
  link?: string;
  link_path?: string;
  created_at?: string;
}

function getNotificationBody(n: NotificationItem): string {
  return n.body || n.message || '';
}

function getNotificationLink(n: NotificationItem): string | undefined {
  return n.link || n.link_path || (n.project_id ? `/workspace/${n.project_id}` : undefined);
}

export default function TopNav() {
  const pathname = usePathname();
  const params = useParams();
  const router = useRouter();

  const [user, setUser] = useState<SessionUser | null>(null);
  const [activeProjectId, setActiveProjectId] = useState<string | null>(null);
  const [notifications, setNotifications] = useState<NotificationItem[]>([]);
  const [unreadCount, setUnreadCount] = useState(0);
  const [notifOpen, setNotifOpen] = useState(false);
  const [liveToast, setLiveToast] = useState<NotificationItem | null>(null);
  const toastTimerRef = useRef<number | null>(null);
  const notifInFlightRef = useRef(false);
  const userRoleRef = useRef<string>('');
  const lastFetchedPathRef = useRef<string>('');

  const showToast = useCallback((item: NotificationItem) => {
    setLiveToast(item);
    if (toastTimerRef.current !== null) {
      window.clearTimeout(toastTimerRef.current);
    }
    toastTimerRef.current = window.setTimeout(() => {
      setLiveToast(null);
      toastTimerRef.current = null;
    }, 8000);
  }, []);

  const fetchNotificationsOnly = useCallback(async () => {
    if (notifInFlightRef.current) return;
    notifInFlightRef.current = true;
    const ctrl = new AbortController();
    const t = window.setTimeout(() => ctrl.abort(), 10_000);
    try {
      const nRes = await fetch(`${API_BASE}/notifications`, {
        credentials: 'include',
        signal: ctrl.signal,
      });
      if (!nRes.ok) return;
      const nJson = await nRes.json();
      const items: NotificationItem[] = Array.isArray(nJson?.data) ? nJson.data : [];
      setNotifications(items);
      const computedUnread = items.filter((item) => !item.is_read).length;
      const metaUnread = nJson?.meta?.unread_count;
      setUnreadCount(typeof metaUnread === 'number' ? metaUnread : computedUnread);
    } catch {
      // ignore transient network errors
    } finally {
      window.clearTimeout(t);
      notifInFlightRef.current = false;
    }
  }, []);

  const fetchSessionAndNotifications = useCallback(async () => {
    const ctrl = new AbortController();
    const t = window.setTimeout(() => ctrl.abort(), 10_000);
    try {
      const meRes = await fetch(`${API_BASE}/auth/me`, {
        credentials: 'include',
        signal: ctrl.signal,
      });
      if (!meRes.ok) {
        setNotifications([]);
        setUnreadCount(0);
        setNotifOpen(false);
        setUser(null);
        userRoleRef.current = '';
        return;
      }
      const meJson = await meRes.json();
      const sessionUser: SessionUser | null = meJson?.data || meJson || null;
      setUser(sessionUser);
      const resolvedRole = String(sessionUser?.role || '').toUpperCase();
      userRoleRef.current = resolvedRole;

      if (resolvedRole === 'CONTRACTOR') {
        localStorage.removeItem('buildbid_active_project');
        localStorage.removeItem('buildbid_active_project_id');
        setActiveProjectId(null);
      }

      await fetchNotificationsOnly();
    } catch {
      // ignore transient network errors
    } finally {
      window.clearTimeout(t);
    }
  }, [fetchNotificationsOnly]);

  const projectParam = params?.projectId ? String(params.projectId) : null;

  useEffect(() => {
    if (
      pathname?.startsWith('/login') ||
      pathname?.startsWith('/signup') ||
      pathname?.startsWith('/forgot-password')
    )
      return;
    if (lastFetchedPathRef.current !== pathname) {
      lastFetchedPathRef.current = pathname || '';
      void fetchSessionAndNotifications();
    }
    if (userRoleRef.current === 'CONTRACTOR') {
      setActiveProjectId(null);
      return;
    }
    if (projectParam) {
      setActiveProjectId(projectParam);
      localStorage.setItem('buildbid_active_project', projectParam);
    } else {
      const saved = localStorage.getItem('buildbid_active_project');
      setActiveProjectId(saved || null);
    }
  }, [pathname, projectParam, fetchSessionAndNotifications]);

  // Listen for profile updates (logo/name change) from /profile page.
  useEffect(() => {
    const onProfileUpdated = () => {
      void fetchSessionAndNotifications();
    };
    window.addEventListener('profile:updated', onProfileUpdated);
    return () => window.removeEventListener('profile:updated', onProfileUpdated);
  }, [fetchSessionAndNotifications]);

  // Live SSE stream + visibility-aware fallback polling when signed in.
  useEffect(() => {
    if (!user?.id) return;

    let es: EventSource | null = null;
    try {
      es = new EventSource(`${API_BASE}/notifications/stream`, { withCredentials: true });
      es.addEventListener('notification', (event: MessageEvent) => {
        try {
          const incoming = JSON.parse(event.data) as NotificationItem;
          setNotifications((prev) => {
            if (prev.some((n) => n.id === incoming.id)) return prev;
            const next = [incoming, ...prev].slice(0, 50);
            setUnreadCount(next.filter((n) => !n.is_read).length);
            return next;
          });
          showToast(incoming);
        } catch {
          // ignore malformed SSE payload
        }
      });
      es.onerror = () => {
        // Browser auto-reconnects; fallback poll covers transient drops.
      };
    } catch {
      // SSE unsupported or blocked; fallback poll below still runs
    }

    const pollTimer = window.setInterval(() => {
      if (document.visibilityState === 'visible') {
        void fetchNotificationsOnly();
      }
    }, 30_000);

    const onVisibility = () => {
      if (document.visibilityState === 'visible') {
        void fetchNotificationsOnly();
      }
    };
    const onRefresh = () => {
      void fetchNotificationsOnly();
    };

    document.addEventListener('visibilitychange', onVisibility);
    window.addEventListener('notifications:refresh', onRefresh);

    return () => {
      es?.close();
      window.clearInterval(pollTimer);
      document.removeEventListener('visibilitychange', onVisibility);
      window.removeEventListener('notifications:refresh', onRefresh);
    };
  }, [user?.id, fetchNotificationsOnly, showToast]);

  useEffect(() => {
    return () => {
      if (toastTimerRef.current !== null) {
        window.clearTimeout(toastTimerRef.current);
      }
    };
  }, []);

  if (
    pathname?.startsWith('/login') ||
    pathname?.startsWith('/signup') ||
    pathname?.startsWith('/forgot-password')
  ) {
    return null;
  }

  const handleLogout = async () => {
    try {
      await fetch(`${API_BASE}/auth/logout`, {
        method: 'POST',
        credentials: 'include',
      });
    } finally {
      localStorage.removeItem('buildbid_active_project');
      localStorage.removeItem('buildbid_active_project_id');
      setNotifications([]);
      setUnreadCount(0);
      setNotifOpen(false);
      setLiveToast(null);
      setUser(null);
      router.push('/login');
      router.refresh();
    }
  };

  // Optimistic instant mark-read: updates UI synchronously before the PATCH completes.
  const handleMarkRead = (id: number) => {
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
  };

  // Optimistic instant mark-all-read: clears all unread badges immediately.
  const handleMarkAllRead = () => {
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
  };

  const role = String(user?.role || '').toUpperCase() || null;
  const unreadChatCount = notifications.filter((n) => !n.is_read && n.type === 'CHAT_MESSAGE').length;
  const navLinks =
    role === 'LANDOWNER' && activeProjectId
      ? [
          { href: `/workspace/${activeProjectId}`, label: '1. Workspace & Upload' },
          { href: `/title-deed-analysis/${activeProjectId}`, label: '2. Tapu Analysis' },
          { href: `/comparison-matrix/${activeProjectId}`, label: '3. Comparison Matrix' },
        ]
      : [];

  return (
    <>
      <header className="border-b border-slate-800 bg-slate-900/90 backdrop-blur px-6 py-3 sticky top-0 z-40">
        <div className="max-w-7xl mx-auto flex flex-wrap items-center justify-between gap-4">
          <div className="flex items-center gap-6">
            <Link
              href={role === 'ADMIN' ? '/admin' : role === 'CONTRACTOR' ? '/contractor' : '/'}
              className="text-lg font-bold text-white tracking-tight"
            >
              Build<span className="text-amber-400">Bid</span>
            </Link>

            {role === 'ADMIN' && (
              <Link
                href="/admin"
                className="px-3 py-1.5 rounded-lg text-xs font-medium text-amber-300 bg-amber-500/10 border border-amber-500/20 hover:bg-amber-500/20"
              >
                Admin Console
              </Link>
            )}

            {role && (
              <Link
                href="/chat"
                className={`px-3 py-1.5 rounded-lg text-xs font-medium transition inline-flex items-center gap-1.5 ${
                  pathname?.startsWith('/chat')
                    ? 'bg-amber-500/15 text-amber-400 border border-amber-500/30'
                    : 'text-slate-300 hover:text-white hover:bg-slate-800'
                }`}
              >
                Chat
                {unreadChatCount > 0 && (
                  <span className="inline-flex items-center justify-center rounded-full bg-amber-500 px-1.5 text-[10px] font-bold text-slate-950">
                    {unreadChatCount}
                  </span>
                )}
              </Link>
            )}

            {role === 'LANDOWNER' && navLinks.length > 0 && (
              <nav className="hidden md:flex items-center gap-2">
                {navLinks.map((link) => {
                  const active = pathname === link.href;
                  return (
                    <Link
                      key={link.href}
                      href={link.href}
                      className={`px-3 py-1.5 rounded-lg text-xs font-medium transition ${
                        active
                          ? 'bg-amber-500/15 text-amber-400 border border-amber-500/30'
                          : 'text-slate-400 hover:text-white hover:bg-slate-800'
                      }`}
                    >
                      {link.label}
                    </Link>
                  );
                })}
              </nav>
            )}
          </div>

          <div className="relative flex items-center gap-3">
            {user && (
              <>
                <button
                  type="button"
                  onClick={() => setNotifOpen((prev) => !prev)}
                  className={`relative rounded-lg border px-2.5 py-1 text-xs transition ${
                    unreadCount > 0
                      ? 'border-red-500/60 bg-red-950/50 text-red-200 hover:bg-red-900/60'
                      : 'border-slate-700 bg-slate-800/80 text-slate-200 hover:bg-slate-700'
                  }`}
                >
                  Alerts
                  {unreadCount > 0 && (
                    <span className="ml-1.5 inline-flex items-center justify-center rounded-full bg-red-600 px-1.5 py-0.2 text-[10px] font-bold text-white">
                      {unreadCount}
                    </span>
                  )}
                </button>

                {notifOpen && (
                  <div className="absolute right-0 top-10 w-80 rounded-xl border border-slate-700 bg-slate-900 p-3 shadow-2xl z-50">
                    <div className="flex items-center justify-between pb-2 mb-2 border-b border-slate-800">
                      <span className="text-xs font-semibold text-white">Notifications</span>
                      {unreadCount > 0 && (
                        <button
                          type="button"
                          onClick={handleMarkAllRead}
                          className="text-[11px] text-amber-400 hover:underline"
                        >
                          Mark all read
                        </button>
                      )}
                    </div>
                    <div className="max-h-72 overflow-y-auto space-y-2">
                      {notifications.length === 0 ? (
                        <p className="text-xs text-slate-400 py-2">No notifications yet.</p>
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
                              {body && (
                                <div className="mt-0.5 text-[11px] text-slate-300">{body}</div>
                              )}
                              <div className="mt-1.5 flex items-center gap-3">
                                {!n.is_read && (
                                  <button
                                    type="button"
                                    onClick={() => handleMarkRead(n.id)}
                                    className="text-[11px] font-medium text-amber-400 hover:underline"
                                  >
                                    Mark read
                                  </button>
                                )}
                                {link && (
                                  <button
                                    type="button"
                                    onClick={() => {
                                      if (!n.is_read) handleMarkRead(n.id);
                                      setNotifOpen(false);
                                      router.push(link);
                                    }}
                                    className="text-[11px] text-blue-400 hover:underline"
                                  >
                                    Open tender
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

                <Link
                  href="/profile"
                  className="inline-flex items-center gap-2 rounded-lg px-2 py-1 hover:bg-slate-800 transition"
                  title="Company Profile & Logo"
                >
                  {user.company_logo_url ? (
                    // eslint-disable-next-line @next/next/no-img-element
                    <img
                      src={user.company_logo_url}
                      alt={user.company_name || user.full_name}
                      className="h-6 w-6 rounded-full object-cover border border-slate-700"
                    />
                  ) : (
                    <span className="h-6 w-6 rounded-full bg-slate-800 border border-slate-700 flex items-center justify-center text-[10px] font-bold text-amber-400">
                      {(user.company_name || user.full_name || 'U').slice(0, 1).toUpperCase()}
                    </span>
                  )}
                  <span className="text-xs text-slate-200 hidden sm:inline">
                    {user.full_name}
                  </span>
                </Link>
                <span
                  className={`px-2.5 py-1 rounded-md text-xs font-semibold ${
                    role === 'ADMIN'
                      ? 'bg-purple-500/15 text-purple-300 border border-purple-500/30'
                      : role === 'LANDOWNER'
                      ? 'bg-amber-500/15 text-amber-400 border border-amber-500/30'
                      : 'bg-blue-500/15 text-blue-400 border border-blue-500/30'
                  }`}
                >
                  {role}
                </span>
                <button
                  onClick={() => void handleLogout()}
                  className="text-xs text-slate-400 hover:text-white underline"
                >
                  Logout
                </button>
              </>
            )}
          </div>
        </div>
      </header>

      {liveToast && (
        <div className="fixed bottom-5 right-5 z-50 max-w-sm rounded-2xl border border-amber-500/40 bg-slate-900/95 p-4 shadow-2xl backdrop-blur">
          <div className="flex items-start justify-between gap-3">
            <div className="space-y-1">
              <div className="flex items-center gap-2">
                <span className="h-2 w-2 rounded-full bg-red-500 animate-pulse" />
                <p className="text-xs font-bold text-amber-300">{liveToast.title}</p>
              </div>
              {getNotificationBody(liveToast) && (
                <p className="text-xs text-slate-200">{getNotificationBody(liveToast)}</p>
              )}
              <div className="pt-1 flex items-center gap-3">
                {getNotificationLink(liveToast) && (
                  <button
                    type="button"
                    onClick={() => {
                      const targetLink = getNotificationLink(liveToast);
                      if (!liveToast.is_read) handleMarkRead(liveToast.id);
                      setLiveToast(null);
                      if (targetLink) router.push(targetLink);
                    }}
                    className="text-xs font-semibold text-amber-400 hover:underline"
                  >
                    View Tender &rarr;
                  </button>
                )}
                <button
                  type="button"
                  onClick={() => {
                    if (!liveToast.is_read) handleMarkRead(liveToast.id);
                    setLiveToast(null);
                  }}
                  className="text-xs text-slate-400 hover:text-white"
                >
                  Mark read
                </button>
              </div>
            </div>
            <button
              type="button"
              onClick={() => setLiveToast(null)}
              className="text-xs text-slate-400 hover:text-white"
              aria-label="Dismiss alert"
            >
              &times;
            </button>
          </div>
        </div>
      )}
    </>
  );
}
