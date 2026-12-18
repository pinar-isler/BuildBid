'use client';

import { useState } from 'react';
import Link from 'next/link';
import { useI18n } from '@/lib/i18n';

interface ChecklistStep {
  id: string;
  label: string;
  href: string;
  done: boolean;
}

export function OnboardingChecklist({
  storageKey,
  steps,
}: {
  storageKey: string;
  steps: ChecklistStep[];
}) {
  const { t } = useI18n();
  const [dismissed, setDismissed] = useState<boolean>(() => {
    if (typeof window === 'undefined') return false;
    try {
      return window.localStorage.getItem(storageKey) === 'dismissed';
    } catch {
      return false;
    }
  });

  if (dismissed || steps.every((s) => s.done)) return null;

  const handleDismiss = () => {
    setDismissed(true);
    try {
      window.localStorage.setItem(storageKey, 'dismissed');
    } catch {
      // ignore storage errors
    }
  };

  return (
    <section
      aria-label="Getting started checklist"
      className="rounded-2xl border border-amber-500/30 bg-amber-950/20 p-4 space-y-2.5"
    >
      <div className="flex items-center justify-between gap-2">
        <h2 className="text-xs font-bold uppercase tracking-wider text-amber-300">
          {t('onboarding.title')}
        </h2>
        <button
          type="button"
          onClick={handleDismiss}
          className="text-[11px] text-slate-400 hover:text-white underline"
        >
          {t('onboarding.dismiss')}
        </button>
      </div>
      <ul className="flex flex-wrap gap-2">
        {steps.map((s) => (
          <li key={s.id}>
            <Link
              href={s.href}
              className={`inline-flex items-center gap-1.5 rounded-lg border px-2.5 py-1 text-xs transition ${
                s.done
                  ? 'border-emerald-500/30 bg-emerald-950/30 text-emerald-300 line-through'
                  : 'border-slate-700 bg-slate-900 text-slate-200 hover:border-amber-500/60'
              }`}
            >
              <span aria-hidden="true">{s.done ? '✓' : '○'}</span>
              {s.label}
            </Link>
          </li>
        ))}
      </ul>
    </section>
  );
}
