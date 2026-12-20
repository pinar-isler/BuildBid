'use client';

import { Moon, Sun } from 'lucide-react';
import Link from 'next/link';
import { useParams, usePathname, useRouter } from 'next/navigation';
import { useCallback, useEffect, useState } from 'react';
import { CommandPalette } from '@/components/ui/CommandPalette';
import { LanguageToggle } from '@/components/ui/LanguageToggle';
import { useI18n } from '@/lib/i18n';
import {
  NotificationBell,
  getNotificationBody,
  getNotificationLink,
} from './NotificationBell';
import { useNotificationStream } from '@/hooks/useNotificationStream';
import { invalidateApiCache } from '@/lib/api';
import type { SessionUser } from '@/lib/types';

const API_BASE = process.env.NEXT_PUBLIC_API_URL || 'http://localhost:8080/api/v1';

export default function TopNav() {
  const pathname = usePathname();
  const params = useParams();
  const router = useRouter();
  const { t } = useI18n();

  const [user, setUser] = useState<SessionUser | null>(null);
  const [activeProjectId, setActiveProjectId] = useState<string | null>(null);
  const [notifOpen, setNotifOpen] = useState(false);
  const [reviewCount, setReviewCount] = useState<number>(0);
  const [theme, setTheme] = useState<'dark' | 'light'>('dark');

  useEffect(() => {
    const sync = () => {
      try {
        const saved = window.localStorage.getItem('buildbid_theme');
        const prefersLight =
          window.matchMedia && window.matchMedia('(prefers-color-scheme: light)').matches;
        const resolved: 'dark' | 'light' =
          saved === 'light' || (!saved && prefersLight) ? 'light' : 'dark';
        document.documentElement.classList.toggle('light', resolved === 'light');
        setTheme(resolved);
      } catch {
        // ignore storage errors
      }
    };
    const timer = window.setTimeout(sync, 0);
    return () => window.clearTimeout(timer);
  }, []);

  const toggleTheme = () => {
    const next = theme === 'dark' ? 'light' : 'dark';
    setTheme(next);
    document.documentElement.classList.toggle('light', next === 'light');
    try {
      window.localStorage.setItem('buildbid_theme', next);
    } catch {
      // ignore storage errors
    }
  };

  const {
    notifications,
    unreadCount,
    liveToast,
    fetchNotifications,
    resetNotifications,
    dismissLiveToast,
    markRead,
    markAllRead,
  } = useNotificationStream(user?.id);

  const fetchSessionAndNotifications = useCallback(async () => {
    try {
      const [meRes, sumRes] = await Promise.all([
        fetch(`${API_BASE}/auth/me`, { credentials: 'include' }),
        fetch(`${API_BASE}/review-queue/summary`, { credentials: 'include' }).catch(() => null),
        fetchNotifications(),
      ]);
      if (!meRes.ok) {
        resetNotifications();
        setNotifOpen(false);
        setUser(null);
        setReviewCount(0);
        return;
      }
      const meJson = await meRes.json();
      const sessionUser: SessionUser | null = meJson?.data || meJson || null;
      setUser(sessionUser);

      if (String(sessionUser?.role || '').toUpperCase() === 'CONTRACTOR') {
        localStorage.removeItem('buildbid_active_project');
        localStorage.removeItem('buildbid_active_project_id');
        setActiveProjectId(null);
        setReviewCount(0);
      } else if (sumRes && sumRes.ok) {
        try {
          const sumJson = await sumRes.json();
          const total = Number(sumJson?.data?.total ?? sumJson?.total ?? 0);
          setReviewCount(Number.isFinite(total) ? total : 0);
        } catch {
          // ignore parse error
        }
      }
    } catch {
      // ignore transient network errors
    }
  }, [fetchNotifications, resetNotifications]);

  useEffect(() => {
    if (
      pathname?.startsWith('/login') ||
      pathname?.startsWith('/signup') ||
      pathname?.startsWith('/forgot-password')
    ) {
      return;
    }
    const timer = setTimeout(() => {
      if (!user) {
        void fetchSessionAndNotifications();
      }
    }, 0);
    return () => clearTimeout(timer);
  }, [pathname, user, fetchSessionAndNotifications]);

  useEffect(() => {
    const projectParam = params?.projectId ? String(params.projectId) : null;
    const timer = setTimeout(() => {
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
  }, [params, user?.role]);

  useEffect(() => {
    const onQueueRefresh = () => {
      void fetchSessionAndNotifications();
    };
    window.addEventListener('review-queue:refresh', onQueueRefresh);
    window.addEventListener('notifications:refresh', onQueueRefresh);
    return () => {
      window.removeEventListener('review-queue:refresh', onQueueRefresh);
      window.removeEventListener('notifications:refresh', onQueueRefresh);
    };
  }, [fetchSessionAndNotifications]);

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
      invalidateApiCache();
      localStorage.removeItem('buildbid_active_project');
      localStorage.removeItem('buildbid_active_project_id');
      resetNotifications();
      setNotifOpen(false);
      setUser(null);
      router.push('/login');
      router.refresh();
    }
  };

  const role = String(user?.role || '').toUpperCase() || null;
  const isInsideTender =
    Boolean(pathname?.startsWith('/workspace/')) ||
    Boolean(pathname?.startsWith('/title-deed-analysis/')) ||
    Boolean(pathname?.startsWith('/comparison-matrix/')) ||
    Boolean(pathname?.startsWith('/reconcile/'));
  const navLinks =
    role === 'LANDOWNER' && activeProjectId && isInsideTender
      ? [
          { href: `/workspace/${activeProjectId}`, label: t('nav.workspaceStep') },
          { href: `/title-deed-analysis/${activeProjectId}`, label: t('nav.tapuStep') },
          { href: `/comparison-matrix/${activeProjectId}`, label: t('nav.matrixStep') },
        ]
      : [];

  return (
    <>
      <header className="border-b border-slate-800 bg-slate-900/90 backdrop-blur px-4 lg:px-6 py-2.5 sticky top-0 z-40">
        <div className="max-w-[1440px] mx-auto flex items-center justify-between gap-3 flex-nowrap">
          <div className="flex items-center gap-2 lg:gap-3 min-w-0">
            <Link
              href={role === 'ADMIN' ? '/admin' : role === 'CONTRACTOR' ? '/contractor' : '/'}
              className="text-lg font-bold text-white tracking-tight whitespace-nowrap shrink-0 mr-1"
            >
              Build<span className="text-amber-400">Bid</span>
            </Link>

            {role === 'ADMIN' && (
              <Link
                href="/admin"
                className="px-2.5 py-1.5 rounded-lg text-xs font-medium whitespace-nowrap shrink-0 text-amber-300 bg-amber-500/10 border border-amber-500/20 hover:bg-amber-500/20"
              >
                {t('nav.adminConsole')}
              </Link>
            )}

            {(role === 'LANDOWNER' || role === 'ADMIN') && (
              <Link
                href="/review"
                className={`px-2.5 py-1.5 rounded-lg text-xs font-medium whitespace-nowrap shrink-0 transition inline-flex items-center gap-1.5 ${
                  pathname?.startsWith('/review')
                    ? 'bg-amber-500/15 text-amber-400 border border-amber-500/30'
                    : 'text-slate-300 hover:text-white hover:bg-slate-800'
                }`}
              >
                <span>{t('nav.reviewQueue')}</span>
                {reviewCount > 0 && (
                  <span className="rounded-full bg-amber-500 px-1.5 py-0.5 text-[10px] font-bold text-slate-950">
                    {reviewCount}
                  </span>
                )}
              </Link>
            )}

            {(role === 'LANDOWNER' || role === 'CONTRACTOR') && (
              <Link
                href="/chat"
                className={`px-2.5 py-1.5 rounded-lg text-xs font-medium whitespace-nowrap shrink-0 transition ${
                  pathname?.startsWith('/chat')
                    ? 'bg-amber-500/15 text-amber-400 border border-amber-500/30'
                    : 'text-slate-300 hover:text-white hover:bg-slate-800'
                }`}
              >
                {t('nav.chat')}
              </Link>
            )}

            {role === 'LANDOWNER' && navLinks.length > 0 && (
              <nav className="hidden lg:flex items-center gap-1.5 min-w-0">
                {navLinks.map((link) => {
                  const active = pathname === link.href;
                  return (
                    <Link
                      key={link.href}
                      href={link.href}
                      className={`px-2.5 py-1.5 rounded-lg text-xs font-medium whitespace-nowrap shrink-0 transition ${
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

          <div className="relative flex items-center gap-2 shrink-0">
            <LanguageToggle />
            <button
              type="button"
              onClick={toggleTheme}
              aria-label={theme === 'dark' ? t('nav.switchLight') : t('nav.switchDark')}
              title={theme === 'dark' ? t('nav.switchLight') : t('nav.switchDark')}
              suppressHydrationWarning
              className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 hover:bg-slate-800 px-2 py-1.5 text-xs font-medium whitespace-nowrap shrink-0 text-slate-200 transition"
            >
              {theme === 'dark' ? (
                <>
                  <Sun size={14} className="text-amber-400" />
                  <span className="hidden xl:inline">{t('common.light')}</span>
                </>
              ) : (
                <>
                  <Moon size={14} className="text-blue-400" />
                  <span className="hidden xl:inline">{t('common.dark')}</span>
                </>
              )}
            </button>
            <CommandPalette role={user?.role} />
            {user && (
              <>
                <NotificationBell
                  notifications={notifications}
                  unreadCount={unreadCount}
                  open={notifOpen}
                  onToggle={() => setNotifOpen((prev) => !prev)}
                  onClose={() => setNotifOpen(false)}
                  onMarkRead={markRead}
                  onMarkAllRead={markAllRead}
                  onNavigate={(link) => {
                    setNotifOpen(false);
                    router.push(link);
                  }}
                />

                <Link
                  href="/profile"
                  className="inline-flex items-center gap-2 rounded-lg px-2 py-1 hover:bg-slate-800 transition"
                  title={t('nav.profileTitle')}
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
                  <span className="text-xs text-slate-200 hidden xl:inline max-w-[140px] truncate whitespace-nowrap">
                    {user.full_name}
                  </span>
                </Link>
                <span
                  className={`px-2 py-1 rounded-md text-xs font-semibold whitespace-nowrap shrink-0 ${
                    role === 'ADMIN'
                      ? 'bg-purple-500/15 text-purple-300 border border-purple-500/30'
                      : role === 'LANDOWNER'
                      ? 'bg-amber-500/15 text-amber-400 border border-amber-500/30'
                      : 'bg-blue-500/15 text-blue-400 border border-blue-500/30'
                  }`}
                >
                  {role === 'ADMIN'
                    ? t('role.ADMIN')
                    : role === 'LANDOWNER'
                    ? t('role.LANDOWNER')
                    : role === 'CONTRACTOR'
                    ? t('role.CONTRACTOR')
                    : role}
                </span>
                <button
                  onClick={() => void handleLogout()}
                  className="text-xs text-slate-400 hover:text-white underline whitespace-nowrap shrink-0"
                >
                  {t('nav.logout')}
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
                      if (!liveToast.is_read) markRead(liveToast.id);
                      dismissLiveToast();
                      if (targetLink) router.push(targetLink);
                    }}
                    className="text-xs font-semibold text-amber-400 hover:underline"
                  >
                    {t('nav.viewTender')}
                  </button>
                )}
                <button
                  type="button"
                  onClick={() => {
                    if (!liveToast.is_read) markRead(liveToast.id);
                    dismissLiveToast();
                  }}
                  className="text-xs text-slate-400 hover:text-white"
                >
                  {t('common.markRead')}
                </button>
              </div>
            </div>
            <button
              type="button"
              onClick={dismissLiveToast}
              className="text-xs text-slate-400 hover:text-white"
              aria-label={t('nav.dismissAlert')}
            >
              &times;
            </button>
          </div>
        </div>
      )}
    </>
  );
}
