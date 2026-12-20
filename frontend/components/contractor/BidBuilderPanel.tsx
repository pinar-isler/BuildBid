'use client';

import { useEffect, useMemo, useState } from 'react';
import { ButtonSpinner, Card } from '@/components/ui';
import { apiRequest } from '@/lib/api';
import { formatMoneyFromMinor } from '@/lib/format';
import { useI18n } from '@/lib/i18n';
import type { TenderSummary } from '@/lib/types';

interface DraftLine {
  item_code: string;
  description: string;
  unit: string;
  quantity: number;
  quoted_unit_price: number; // integer minor units
}

interface BidBuilderPanelProps {
  tender: TenderSummary;
  vendorName: string;
  onSubmitted: (receiptSha256: string) => void;
  onNotify: (msg: string, variant?: 'success' | 'error' | 'info') => void;
}

export function BidBuilderPanel({
  tender,
  vendorName,
  onSubmitted,
  onNotify,
}: BidBuilderPanelProps) {
  const { t } = useI18n();
  const [items, setItems] = useState<DraftLine[]>([]);
  const [taxIncluded, setTaxIncluded] = useState(false);
  const [validityDays, setValidityDays] = useState(30);
  const [deliveryDays, setDeliveryDays] = useState(14);
  const [notes, setNotes] = useState('');
  const [step, setStep] = useState<'edit' | 'preview'>('edit');
  const [saving, setSaving] = useState(false);
  const [submitting, setSubmitting] = useState(false);
  const [lastSaved, setLastSaved] = useState<string | null>(null);

  useEffect(() => {
    let active = true;
    (async () => {
      try {
        const draft = await apiRequest<{
          tax_included?: boolean;
          validity_days?: number;
          delivery_days?: number;
          notes?: string;
          items_json?: string;
        } | null>(`/projects/${tender.id}/bid-draft`);
        if (!active || !draft) return;
        setTaxIncluded(Boolean(draft.tax_included));
        setValidityDays(draft.validity_days || 30);
        setDeliveryDays(draft.delivery_days || 0);
        setNotes(draft.notes || '');
        if (draft.items_json) {
          const parsed = JSON.parse(draft.items_json);
          if (Array.isArray(parsed)) setItems(parsed);
        }
      } catch {
        // no draft yet
      }
    })();
    return () => {
      active = false;
    };
  }, [tender.id]);

  const saveDraft = async (silent = true) => {
    setSaving(true);
    try {
      await apiRequest(`/projects/${tender.id}/bid-draft`, {
        method: 'PUT',
        body: JSON.stringify({
          vendor_name: vendorName,
          currency: tender.currency || 'TRY',
          tax_included: taxIncluded,
          validity_days: validityDays,
          delivery_days: deliveryDays,
          notes,
          items,
        }),
      });
      setLastSaved(new Date().toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }));
      if (!silent) onNotify(t('builder.draftSaved'), 'success');
    } catch (err) {
      if (!silent) onNotify(err instanceof Error ? err.message : t('builder.draftSaveError'), 'error');
    } finally {
      setSaving(false);
    }
  };

  // Auto-save private draft every 20 seconds when there are items.
  useEffect(() => {
    if (items.length === 0) return;
    const id = window.setInterval(() => {
      void saveDraft(true);
    }, 20_000);
    return () => window.clearInterval(id);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [items, taxIncluded, validityDays, deliveryDays, notes, vendorName, tender.id]);

  const totalMinor = useMemo(
    () =>
      items.reduce(
        (acc, it) => acc + Math.round((Number(it.quantity) || 0) * (Number(it.quoted_unit_price) || 0)),
        0
      ),
    [items]
  );

  const checklist = [
    { ok: items.length > 0, label: t('builder.checkOneLine') },
    { ok: items.length > 0 && items.every((it) => it.unit.trim() && it.quantity > 0 && it.quoted_unit_price > 0), label: t('builder.checkAllFields') },
    { ok: validityDays > 0, label: t('builder.checkValidity') },
    { ok: vendorName.trim().length > 0, label: t('builder.checkCompany') },
  ];
  const allReady = checklist.every((c) => c.ok);

  const handleAddLine = () => {
    setItems((prev) => [
      ...prev,
      { item_code: '', description: '', unit: '', quantity: 1, quoted_unit_price: 0 },
    ]);
  };

  const handleSubmit = async () => {
    setSubmitting(true);
    try {
      await saveDraft(true);
      const res = await apiRequest<{ receipt_sha256: string }>(
        `/projects/${tender.id}/bid-draft/submit`,
        { method: 'POST' }
      );
      onNotify(t('builder.submitted'), 'success');
      onSubmitted(res.receipt_sha256 || '');
    } catch (err) {
      onNotify(err instanceof Error ? err.message : t('builder.submitError'), 'error');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <Card className="p-5 space-y-4">
      <div className="flex flex-wrap items-center justify-between gap-2 border-b border-slate-800 pb-3">
        <div>
          <h3 className="text-sm font-bold text-white">{t('builder.title')}</h3>
          <p className="text-[11px] text-slate-400">
            {t('builder.subtitle')}
            {lastSaved ? ` ${t('builder.lastSaved', { time: lastSaved })}` : ''}
          </p>
        </div>
        <div className="flex items-center gap-2">
          <button
            type="button"
            onClick={() => void saveDraft(false)}
            disabled={saving}
            className="rounded-lg border border-slate-700 bg-slate-800 hover:bg-slate-700 px-3 py-1.5 text-xs font-medium text-slate-200 transition"
          >
            {saving ? t('common.saving') : t('builder.saveDraft')}
          </button>
          <button
            type="button"
            onClick={() => setStep(step === 'edit' ? 'preview' : 'edit')}
            className="rounded-lg bg-blue-600 hover:bg-blue-500 px-3 py-1.5 text-xs font-semibold text-white transition"
          >
            {step === 'edit' ? t('builder.previewChecklist') : t('builder.backToEdit')}
          </button>
        </div>
      </div>

      {step === 'edit' ? (
        <div className="space-y-3">
          <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5 text-xs">
            <label className="flex items-center gap-2 rounded-xl border border-slate-800 bg-slate-950 px-3 py-2 text-slate-200">
              <input
                type="checkbox"
                checked={taxIncluded}
                onChange={(e) => setTaxIncluded(e.target.checked)}
              />
              {t('builder.vatIncludedCheck')}
            </label>
            <input
              type="number"
              min={1}
              value={validityDays}
              onChange={(e) => setValidityDays(Number(e.target.value) || 30)}
              placeholder={t('builder.validityPlaceholder')}
              className="rounded-xl border border-slate-700 bg-slate-950 px-3 py-2 text-white focus:border-blue-500 focus:outline-none"
            />
            <input
              type="number"
              min={0}
              value={deliveryDays}
              onChange={(e) => setDeliveryDays(Number(e.target.value) || 0)}
              placeholder={t('builder.deliveryPlaceholder')}
              className="rounded-xl border border-slate-700 bg-slate-950 px-3 py-2 text-white focus:border-blue-500 focus:outline-none"
            />
          </div>

          <div className="space-y-2">
            {items.map((it, idx) => (
              <div key={idx} className="grid grid-cols-1 sm:grid-cols-6 gap-2 text-xs">
                <input
                  value={it.item_code}
                  onChange={(e) =>
                    setItems((prev) =>
                      prev.map((row, i) => (i === idx ? { ...row, item_code: e.target.value } : row))
                    )
                  }
                  placeholder={t('builder.boqCodePlaceholder')}
                  className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                />
                <input
                  value={it.description}
                  onChange={(e) =>
                    setItems((prev) =>
                      prev.map((row, i) => (i === idx ? { ...row, description: e.target.value } : row))
                    )
                  }
                  placeholder={t('builder.descPlaceholder')}
                  className="sm:col-span-2 rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                />
                <input
                  value={it.unit}
                  onChange={(e) =>
                    setItems((prev) =>
                      prev.map((row, i) => (i === idx ? { ...row, unit: e.target.value } : row))
                    )
                  }
                  placeholder={t('builder.unitPlaceholder')}
                  className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                />
                <input
                  type="number"
                  min="0"
                  step="any"
                  value={it.quantity}
                  onChange={(e) =>
                    setItems((prev) =>
                      prev.map((row, i) => (i === idx ? { ...row, quantity: Number(e.target.value) || 0 } : row))
                    )
                  }
                  placeholder={t('builder.qtyPlaceholder')}
                  className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                />
                <input
                  type="number"
                  min="0"
                  step="0.01"
                  value={it.quoted_unit_price / 100}
                  onChange={(e) =>
                    setItems((prev) =>
                      prev.map((row, i) =>
                        i === idx
                          ? { ...row, quoted_unit_price: Math.round((Number(e.target.value) || 0) * 100) }
                          : row
                      )
                    )
                  }
                  placeholder={t('builder.unitPricePlaceholder')}
                  className="rounded-lg border border-slate-700 bg-slate-950 px-2.5 py-1.5 text-white"
                />
              </div>
            ))}
          </div>

          <button
            type="button"
            onClick={handleAddLine}
            className="rounded-lg border border-dashed border-slate-700 px-3 py-1.5 text-xs text-slate-300 hover:border-amber-500 hover:text-amber-300 transition"
          >
            {t('builder.addLine')}
          </button>
        </div>
      ) : (
        <div className="space-y-3 text-xs">
          <div className="rounded-xl border border-slate-800 bg-slate-950/70 p-4 space-y-2">
            <div className="flex justify-between text-slate-300">
              <span>{t('builder.linesPriced')}</span>
              <span className="font-semibold text-white">{items.length}</span>
            </div>
            <div className="flex justify-between text-slate-300">
              <span>{t('builder.vatBasis')}</span>
              <span className="font-semibold text-white">
                {taxIncluded ? t('builder.vatIncluded') : t('builder.vatExcluded')}
              </span>
            </div>
            <div className="flex justify-between text-slate-300">
              <span>{t('builder.totalQuoted')}</span>
              <span className="font-mono font-bold text-amber-300">
                {formatMoneyFromMinor(totalMinor, tender.currency)}
              </span>
            </div>
          </div>

          <ul className="space-y-1">
            {checklist.map((c, i) => (
              <li key={i} className={c.ok ? 'text-emerald-400' : 'text-amber-400'}>
                {c.ok ? '✓' : '○'} {c.label}
              </li>
            ))}
          </ul>

          <div className="flex justify-end">
            <button
              type="button"
              disabled={!allReady || submitting}
              onClick={() => void handleSubmit()}
              className="inline-flex items-center justify-center rounded-xl bg-emerald-600 hover:bg-emerald-500 disabled:opacity-50 px-5 py-2 text-xs font-semibold text-white transition"
            >
              {submitting ? <ButtonSpinner /> : t('builder.submitBid')}
            </button>
          </div>
        </div>
      )}
    </Card>
  );
}
