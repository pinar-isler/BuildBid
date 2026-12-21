'use client';

import Link from 'next/link';
import { useState } from 'react';
import { UploadDropzone } from '@/components/UploadDropzone';
import { ButtonSpinner, Card, StatusPill } from '@/components/ui';
import { DeadlineBadge } from '@/components/ui/DeadlineBadge';
import { useCountdown } from '@/hooks/useCountdown';
import { apiRequest } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { ALLOWED_QUOTATION_EXTENSIONS } from '@/lib/messages';
import type { TenderSummary } from '@/lib/types';

interface PrecheckResult {
  filename: string;
  filenames?: string[];
  extraction_source: string;
  inventory_size: number;
  total_items: number;
  matched_count: number;
  insufficient_count?: number;
  out_of_stock_count?: number;
  missing_count: number;
  needs_review_count?: number;
  can_submit: boolean;
  requires_inventory: boolean;
  items: {
    raw_description: string;
    unit: string;
    quantity?: number;
    in_inventory: boolean;
    status?: string;
    match_type: string;
    match_confidence?: number;
    matched_item_name?: string;
    normalized_unit?: string;
    required_quantity?: number;
    combined_required_quantity?: number;
    available_quantity?: number;
    shortage_quantity?: number;
    review_reason?: string;
  }[];
}

interface ContractorCompanyOption {
  id: number;
  name: string;
  is_default: boolean;
}

interface ContractorUploadCardProps {
  selectedTender: TenderSummary;
  vendorName: string;
  companies?: ContractorCompanyOption[];
  inventoryCount?: number;
  inventoryVersion?: number;
  onVendorNameChange: (val: string) => void;
  submitting: boolean;
  onSubmit: (files: File[]) => Promise<boolean>;
  onValidationError: (msg: string | null) => void;
}

export function ContractorUploadCard({
  selectedTender,
  vendorName,
  companies = [],
  inventoryCount = 0,
  inventoryVersion = 0,
  onVendorNameChange,
  submitting,
  onSubmit,
  onValidationError,
}: ContractorUploadCardProps) {
  const { t } = useI18n();
  const [quoteFiles, setQuoteFiles] = useState<File[]>([]);
  const [prechecking, setPrechecking] = useState(false);
  const [precheckState, setPrecheckState] = useState<{
    scopeKey: string;
    result: PrecheckResult;
  } | null>(null);
  const { isExpired } = useCountdown(selectedTender.submission_deadline);
  const normStatus = String(selectedTender.status || '').trim().toUpperCase();
  const isOpenStatus =
    normStatus === 'OPEN' || normStatus === 'READY' || normStatus === 'NEEDS_VERIFICATION';
  const submissionsDisabled = !isOpenStatus || isExpired;
  // Automatically invalidate outdated pre-check whenever inventory, tender, or files change (INV-05).
  const currentScopeKey = `${selectedTender.id}:${inventoryVersion}:${quoteFiles
    .map((f) => `${f.name}:${f.size}:${f.lastModified}`)
    .join('|')}`;
  const precheckResult =
    precheckState && precheckState.scopeKey === currentScopeKey ? precheckState.result : null;
  const blockedByPrecheck =
    inventoryCount > 0 && precheckResult !== null && !precheckResult.can_submit;

  const handlePrecheck = async () => {
    if (quoteFiles.length === 0) return;
    setPrechecking(true);
    setPrecheckState(null);
    onValidationError(null);
    try {
      const fd = new FormData();
      for (const f of quoteFiles) {
        fd.append('files', f);
      }
      const res = await apiRequest<PrecheckResult>('/contractor/inventory/precheck', {
        method: 'POST',
        body: fd,
      });
      setPrecheckState({ scopeKey: currentScopeKey, result: res });
    } catch (err) {
      onValidationError(err instanceof Error ? err.message : 'Inventory pre-check failed.');
    } finally {
      setPrechecking(false);
    }
  };

  const handleFormSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (submissionsDisabled || blockedByPrecheck || quoteFiles.length === 0) return;
    const ok = await onSubmit(quoteFiles);
    if (ok) {
      setQuoteFiles([]);
      setPrecheckState(null);
    }
  };

  return (
    <Card className="p-6">
      <form onSubmit={handleFormSubmit} className="space-y-5">
        <div className="border-b border-slate-800 pb-4 space-y-1.5">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h2 className="text-lg font-bold text-white">
              {t('upload.title')} — {selectedTender.title}
            </h2>
            <div className="flex items-center gap-2">
              <StatusPill status={selectedTender.status} />
              <DeadlineBadge
                deadline={selectedTender.submission_deadline}
                status={selectedTender.status}
              />
            </div>
          </div>
          <div className="flex flex-wrap items-center justify-between gap-2">
            <p className="text-xs text-slate-400">
              Code: {selectedTender.project_id} • Currency: {selectedTender.currency}
            </p>
            <a
              href={`${process.env.NEXT_PUBLIC_API_URL || 'http://localhost:8080/api/v1'}/projects/${selectedTender.id}/bid-template.csv`}
              target="_blank"
              rel="noopener noreferrer"
              className="text-xs font-medium text-amber-400 hover:text-amber-300 underline"
            >
              {t('upload.templateCsv')}
            </a>
          </div>
        </div>

        {submissionsDisabled && (
          <div className="rounded-xl border border-red-500/40 bg-red-950/50 px-4 py-3 text-xs text-red-200">
            {t('lifecycle.submissionClosed')}
          </div>
        )}

        <div>
          <div className="flex items-center justify-between mb-1">
            <label htmlFor="contractor-company-select" className="block text-xs font-medium text-slate-400">
              {t('contractor.companyLabel')}
            </label>
            <Link
              href="/profile"
              className="text-[11px] text-amber-400 hover:text-amber-300 transition"
            >
              {t('upload.manageCompanies')}
            </Link>
          </div>
          <select
            id="contractor-company-select"
            required
            value={vendorName}
            disabled={submissionsDisabled || companies.length === 0}
            onChange={(e) => onVendorNameChange(e.target.value)}
            className="w-full rounded-xl border border-slate-700 bg-slate-950 disabled:opacity-60 px-4 py-2.5 text-sm text-white focus:border-blue-500 focus:outline-none"
          >
            {companies.length === 0 ? (
              <option value="">{t('upload.noCompany')}</option>
            ) : (
              companies.map((c) => (
                <option key={`${c.id}-${c.name}`} value={c.name}>
                  {c.name}
                  {c.is_default ? ` (${t('profile.defaultBadge')})` : ''}
                </option>
              ))
            )}
          </select>
        </div>

        <UploadDropzone
          files={quoteFiles}
          onFilesChange={(files) => {
            setQuoteFiles(files.slice(0, 20));
            setPrecheckState(null);
          }}
          multiple
          disabled={submissionsDisabled}
          allowedExtensions={ALLOWED_QUOTATION_EXTENSIONS}
          label={t('upload.docsLabel')}
          helperText={t('dropzone.maxHelper')}
          onValidationError={onValidationError}
        />

        {quoteFiles.length > 0 && (
          <div className="rounded-xl border border-slate-800 bg-slate-950/70 p-4 space-y-3">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div>
                <p className="text-xs font-semibold text-white">
                  {t('upload.precheckCount', { count: inventoryCount })}
                </p>
                <p className="text-[11px] text-slate-400">
                  {t('upload.precheckHint')}
                </p>
              </div>
              <div className="flex items-center gap-2">
                <button
                  type="button"
                  onClick={() => void handlePrecheck()}
                  disabled={prechecking || submissionsDisabled}
                  className="inline-flex items-center justify-center rounded-lg bg-blue-600 hover:bg-blue-500 disabled:opacity-50 px-3.5 py-1.5 text-xs font-semibold text-white transition"
                >
                  {prechecking ? <ButtonSpinner /> : t('contractor.checkInventory')}
                </button>
                <button
                  type="button"
                  onClick={() => {
                    setQuoteFiles([]);
                    setPrecheckState(null);
                  }}
                  className="text-xs text-red-300 hover:underline px-2"
                >
                  {t('upload.clearAll')}
                </button>
              </div>
            </div>

            {precheckResult && (
              <div className="space-y-2">
                <div
                  className={`rounded-lg border px-3 py-2 text-xs ${
                    precheckResult.can_submit
                      ? 'border-emerald-500/40 bg-emerald-950/40 text-emerald-200'
                      : 'border-amber-500/40 bg-amber-950/40 text-amber-200'
                  }`}
                >
                  {precheckResult.can_submit
                    ? t('upload.precheckOk', { total: precheckResult.total_items })
                    : `Validation issues across ${precheckResult.total_items} item(s): ${precheckResult.matched_count} matched, ${precheckResult.insufficient_count ?? 0} insufficient stock, ${precheckResult.out_of_stock_count ?? 0} out of stock, ${precheckResult.missing_count} missing, ${precheckResult.needs_review_count ?? 0} needs review.`}
                </div>
                {precheckResult.items.length > 0 && (
                  <div className="max-h-48 overflow-y-auto divide-y divide-slate-800 text-[11px]">
                    {precheckResult.items.map((item, idx) => {
                      const status = item.status || (item.in_inventory ? 'MATCHED' : 'MISSING');
                      const unitLabel = item.normalized_unit || item.unit || '';
                      return (
                        <div key={idx} className="py-1.5 flex items-center justify-between gap-2">
                          <span className="text-slate-200 truncate">{item.raw_description}</span>
                          {status === 'MATCHED' ? (
                            <span className="shrink-0 rounded bg-emerald-500/15 border border-emerald-500/30 px-2 py-0.5 text-emerald-300">
                              {t('contractor.inStock')} ({item.available_quantity ?? 0} {unitLabel} avail)
                            </span>
                          ) : status === 'INSUFFICIENT_STOCK' ? (
                            <span className="shrink-0 rounded bg-red-500/15 border border-red-500/35 px-2 py-0.5 text-red-300">
                              Insufficient stock (need {item.combined_required_quantity ?? item.required_quantity ?? 0}, avail {item.available_quantity ?? 0}, short {item.shortage_quantity ?? 0} {unitLabel})
                            </span>
                          ) : status === 'OUT_OF_STOCK' ? (
                            <span className="shrink-0 rounded bg-red-500/20 border border-red-500/40 px-2 py-0.5 text-red-300">
                              Out of stock (0 avail, need {item.combined_required_quantity ?? item.required_quantity ?? 0} {unitLabel})
                            </span>
                          ) : status === 'NEEDS_REVIEW' ? (
                            <span className="shrink-0 rounded bg-amber-500/15 border border-amber-500/35 px-2 py-0.5 text-amber-300">
                              Needs review{item.review_reason ? ` (${item.review_reason})` : ''}
                            </span>
                          ) : (
                            <span className="shrink-0 rounded bg-amber-500/15 border border-amber-500/30 px-2 py-0.5 text-amber-300">
                              {t('contractor.missing')}
                            </span>
                          )}
                        </div>
                      );
                    })}
                  </div>
                )}
              </div>
            )}
          </div>
        )}

        <div className="flex justify-end">
          <button
            type="submit"
            disabled={submissionsDisabled || blockedByPrecheck || submitting || quoteFiles.length === 0}
            aria-busy={submitting || undefined}
            className="inline-flex items-center justify-center rounded-xl bg-emerald-600 hover:bg-emerald-500 disabled:opacity-50 px-6 py-2.5 text-sm font-semibold text-white transition"
          >
            {submitting ? (
              <ButtonSpinner />
            ) : quoteFiles.length > 1 ? (
              t('quote.uploadMany', { count: quoteFiles.length })
            ) : (
              t('upload.submitOne')
            )}
          </button>
        </div>
      </form>
    </Card>
  );
}
