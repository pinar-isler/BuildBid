'use client';

import Link from 'next/link';
import { useParams, usePathname, useRouter } from 'next/navigation';
import { useCallback, useEffect, useState } from 'react';

const API_BASE = process.env.NEXT_PUBLIC_API_URL || 'http://localhost:8080/api/v1';

interface SessionUser {
  id: number;
  full_name: string;
  email: string;
  role: string;
}

interface NotificationItem {
  id: number;
  title: string;
  message: string;
  is_read: boolean;
  link_path?: string;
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

  const fetchSessionAndNotifications = useCallback(async () => {
    try {
      const meRes = await fetch(`${API_BASE}/auth/me`, { credentials: 'include' });
      if (!meRes.ok) {
        setNotifications([]);
        setUnreadCount(0);
        setNotifOpen(false);
        setUser(null);
        return;
      }
      const meJson = await meRes.json();
      const sessionUser: SessionUser | null = meJson?.data || meJson || null;
      setUser(sessionUser);

      if (String(sessionUser?.role || '').toUpperCase() === 'CONTRACTOR') {
        localStorage.removeItem('buildbid_active_project');
        localStorage.removeItem('buildbid_active_project_id');
        setActiveProjectId(null);
      }

      const nRes = await fetch(`${API_BASE}/notifications`, { credentials: 'include' });
      if (nRes.ok) {
        const nJson = await nRes.json();
        setNotifications(nJson?.data || []);
        setUnreadCount(Number(nJson?.meta?.unread_count || 0));
      }
    } catch {
      // ignore transient network errors
    }
  }, []);

  useEffect(() => {
    const projectParam = params?.projectId ? String(params.projectId) : null;
    const timer = setTimeout(() => {
      void fetchSessionAndNotifications();
      const currentRole = String(user?.role || '').toUpperCase();
      if (currentRole === 'CONTRACTOR') {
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
    }, 0);
    return () => clearTimeout(timer);
  }, [pathname, params, fetchSessionAndNotifications, user?.role]);

  if (pathname?.startsWith('/login') || pathname?.startsWith('/signup')) {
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
      setUser(null);
      router.push('/login');
      router.refresh();
    }
  };

  const handleMarkRead = async (id: number) => {
    await fetch(`${API_BASE}/notifications/${id}/read`, {
      method: 'PATCH',
      credentials: 'include',
    });
    void fetchSessionAndNotifications();
  };

  const handleMarkAllRead = async () => {
    await fetch(`${API_BASE}/notifications/read-all`, {
      method: 'PATCH',
      credentials: 'include',
    });
    void fetchSessionAndNotifications();
  };

  const role = String(user?.role || '').toUpperCase() || null;
  const navLinks =
    role === 'LANDOWNER' && activeProjectId
      ? [
          { href: `/workspace/${activeProjectId}`, label: '1. Workspace & Upload' },
          { href: `/title-deed-analysis/${activeProjectId}`, label: '2. Tapu Analysis' },
          { href: `/comparison-matrix/${activeProjectId}`, label: '3. Comparison Matrix' },
        ]
      : [];

  return (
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
                className="relative rounded-lg border border-slate-700 bg-slate-800/80 px-2.5 py-1 text-xs text-slate-200 hover:bg-slate-700"
              >
                Alerts{unreadCount > 0 ? ` (${unreadCount})` : ''}
              </button>

              {notifOpen && (
                <div className="absolute right-0 top-10 w-80 rounded-xl border border-slate-700 bg-slate-900 p-3 shadow-2xl z-50">
                  <div className="flex items-center justify-between pb-2 mb-2 border-b border-slate-800">
                    <span className="text-xs font-semibold text-white">Notifications</span>
                    {unreadCount > 0 && (
                      <button
                        type="button"
                        onClick={() => void handleMarkAllRead()}
                        className="text-[11px] text-amber-400 hover:underline"
                      >
                        Mark all read
                      </button>
                    )}
                  </div>
                  <div className="max-h-60 overflow-y-auto space-y-2">
                    {notifications.length === 0 ? (
                      <p className="text-xs text-slate-400 py-2">No notifications yet.</p>
                    ) : (
                      notifications.map((n) => (
                        <div
                          key={n.id}
                          className={`rounded-lg p-2 text-xs ${
                            n.is_read ? 'bg-slate-950/50 text-slate-400' : 'bg-slate-800/70 text-slate-100'
                          }`}
                        >
                          <div className="font-semibold">{n.title}</div>
                          <div className="mt-0.5 text-[11px] text-slate-300">{n.message}</div>
                          {!n.is_read && (
                            <button
                              type="button"
                              onClick={() => void handleMarkRead(n.id)}
                              className="mt-1 text-[11px] text-amber-400 hover:underline"
                            >
                              Mark read
                            </button>
                          )}
                        </div>
                      ))
                    )}
                  </div>
                </div>
              )}

              <span className="text-xs text-slate-300 hidden sm:inline">{user.full_name}</span>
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
  );
}