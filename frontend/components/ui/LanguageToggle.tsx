'use client';

import { Globe } from 'lucide-react';
import { useI18n } from '@/lib/i18n';

interface LanguageToggleProps {
  className?: string;
}

export function LanguageToggle({ className = '' }: LanguageToggleProps) {
  const { lang, setLang } = useI18n();

  return (
    <div
      role="group"
      aria-label="Language selector"
      className={`inline-flex items-center gap-0.5 rounded-lg border border-slate-700 bg-slate-900 p-0.5 text-[11px] font-semibold ${className}`}
    >
      <Globe size={12} className="mx-1 text-slate-400 shrink-0" aria-hidden="true" />
      <button
        type="button"
        onClick={() => setLang('tr')}
        aria-pressed={lang === 'tr'}
        className={`rounded-md px-2 py-1 transition ${
          lang === 'tr'
            ? 'bg-amber-500 text-slate-950'
            : 'text-slate-300 hover:text-white'
        }`}
      >
        TR
      </button>
      <button
        type="button"
        onClick={() => setLang('en')}
        aria-pressed={lang === 'en'}
        className={`rounded-md px-2 py-1 transition ${
          lang === 'en'
            ? 'bg-amber-500 text-slate-950'
            : 'text-slate-300 hover:text-white'
        }`}
      >
        EN
      </button>
    </div>
  );
}
