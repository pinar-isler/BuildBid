'use client';

import { useSyncExternalStore } from 'react';
import { Moon, Sun } from 'lucide-react';
import { useI18n } from '@/lib/i18n';

const THEME_STORAGE_KEY = 'buildbid_theme';
const THEME_EVENT = 'buildbid:themechange';

function subscribeTheme(onStoreChange: () => void): () => void {
  if (typeof window === 'undefined') return () => {};
  const handler = () => onStoreChange();
  window.addEventListener('storage', handler);
  window.addEventListener(THEME_EVENT, handler);
  return () => {
    window.removeEventListener('storage', handler);
    window.removeEventListener(THEME_EVENT, handler);
  };
}

function getThemeSnapshot(): 'dark' | 'light' {
  if (typeof document === 'undefined') return 'dark';
  return document.documentElement.classList.contains('light') ? 'light' : 'dark';
}

function getServerThemeSnapshot(): 'dark' | 'light' {
  return 'dark';
}

interface ThemeToggleProps {
  className?: string;
}

export function ThemeToggle({ className = '' }: ThemeToggleProps) {
  const { t } = useI18n();
  const theme = useSyncExternalStore(subscribeTheme, getThemeSnapshot, getServerThemeSnapshot);

  const toggleTheme = () => {
    const next = theme === 'dark' ? 'light' : 'dark';
    document.documentElement.classList.toggle('light', next === 'light');
    try {
      window.localStorage.setItem(THEME_STORAGE_KEY, next);
    } catch {
      // ignore storage errors
    }
    window.dispatchEvent(new Event(THEME_EVENT));
  };

  return (
    <button
      type="button"
      onClick={toggleTheme}
      aria-label={theme === 'dark' ? t('nav.switchLight') : t('nav.switchDark')}
      title={theme === 'dark' ? t('nav.switchLight') : t('nav.switchDark')}
      suppressHydrationWarning
      className={`inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-900 hover:bg-slate-800 px-2.5 py-1.5 text-[11px] font-semibold whitespace-nowrap shrink-0 text-slate-200 transition ${className}`}
    >
      {theme === 'dark' ? (
        <>
          <Sun size={13} className="text-amber-400" aria-hidden="true" />
          <span>{t('common.light')}</span>
        </>
      ) : (
        <>
          <Moon size={13} className="text-blue-400" aria-hidden="true" />
          <span>{t('common.dark')}</span>
        </>
      )}
    </button>
  );
}
