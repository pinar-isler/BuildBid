'use client';

import { useEffect, useMemo, useState } from 'react';
import { useRouter } from 'next/navigation';
import { useI18n, type TranslationKey } from '@/lib/i18n';

interface CommandItem {
  labelKey: TranslationKey;
  href: string;
  roles?: string[];
}

const COMMANDS: CommandItem[] = [
  { labelKey: 'palette.tenders', href: '/', roles: ['LANDOWNER', 'ADMIN'] },
  { labelKey: 'palette.review', href: '/review', roles: ['LANDOWNER', 'ADMIN'] },
  { labelKey: 'palette.contractor', href: '/contractor', roles: ['CONTRACTOR', 'ADMIN'] },
  { labelKey: 'palette.chat', href: '/chat', roles: ['LANDOWNER', 'CONTRACTOR'] },
  { labelKey: 'palette.profile', href: '/profile' },
  { labelKey: 'palette.admin', href: '/admin', roles: ['ADMIN'] },
];

export function CommandPalette({ role }: { role?: string }) {
  const router = useRouter();
  const { t } = useI18n();
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        setOpen((prev) => !prev);
      } else if (e.key === 'Escape') {
        setOpen(false);
      }
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, []);

  const items = useMemo(() => {
    const upperRole = String(role || '').toUpperCase();
    const q = query.trim().toLowerCase();
    return COMMANDS.map((c) => ({ ...c, label: t(c.labelKey) })).filter((c) => {
      if (c.roles && upperRole && !c.roles.includes(upperRole)) return false;
      if (!q) return true;
      return c.label.toLowerCase().includes(q) || c.href.toLowerCase().includes(q);
    });
  }, [query, role, t]);

  if (!open) return null;

  return (
    <div
      role="dialog"
      aria-modal="true"
      aria-label={t('palette.trigger')}
      onClick={() => setOpen(false)}
      className="fixed inset-0 z-50 flex items-start justify-center bg-black/60 pt-24 px-4"
    >
      <div
        onClick={(e) => e.stopPropagation()}
        className="w-full max-w-md rounded-2xl border border-slate-700 bg-slate-900 shadow-2xl overflow-hidden"
      >
        <input
          autoFocus
          type="text"
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          placeholder={t('palette.placeholder')}
          aria-label={t('palette.placeholder')}
          className="w-full border-b border-slate-800 bg-slate-950 px-4 py-3 text-sm text-white placeholder-slate-500 focus:outline-none"
        />
        <ul className="max-h-64 overflow-y-auto divide-y divide-slate-800/70">
          {items.length === 0 ? (
            <li className="px-4 py-4 text-xs text-slate-400">{t('palette.empty')}</li>
          ) : (
            items.map((item) => (
              <li key={item.href}>
                <button
                  type="button"
                  onClick={() => {
                    setOpen(false);
                    setQuery('');
                    router.push(item.href);
                  }}
                  className="w-full px-4 py-2.5 text-left text-sm text-slate-200 hover:bg-slate-800 hover:text-amber-300 transition flex items-center justify-between"
                >
                  <span>{item.label}</span>
                  <span className="font-mono text-[10px] text-slate-500">{item.href}</span>
                </button>
              </li>
            ))
          )}
        </ul>
      </div>
    </div>
  );
}
