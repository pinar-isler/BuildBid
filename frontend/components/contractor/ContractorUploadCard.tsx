'use client';

import Link from 'next/link';
import { useState } from 'react';
import { UploadDropzone } from '@/components/UploadDropzone';
import { ButtonSpinner, Card, StatusPill } from '@/components/ui';
import { DeadlineBadge } from '@/components/ui/DeadlineBadge';
import { useCountdown } from '@/hooks/useCountdown';
import { apiRequest } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { ALLOWED_QUOTATION_EXTENSIONS, TENDER_MESSAGES } from '@/lib/messages';
import type { TenderSummary } from '@/lib/types';

interface PrecheckResult {
  filename: string;
  extraction_source: string;
  inventory_size: number;
  total_items: number;
  matched_count: number;
  missing_count: number;
  can_submit: boolean;
  requires_inventory: boolean;
  items: {
    raw_description: string;
    unit: string;
    in_inventory: boolean;
    match_type: string;
    matched_item_name?: string;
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
  onVendorNameChange,
  submitting,
  onSubmit,
  onValidationError,
}: ContractorUploadCardProps) {
  const { t } = useI18n();
  const [quoteFiles, setQuoteFiles] = useState<File[]>([]);
  const [prechecking, setPrechecking] = useState(false);
  const [precheckResult, setPrecheckResult] = useState<PrecheckResult | null>(null);
  const { isExpired } = useCountdown(selectedTender.submission_deadline);
  const normStatus = String(selectedTender.status || '').trim().toUpperCase();
  const isOpenStatus =
    normStatus === 'OPEN' || normStatus === 'READY' || normStatus === 'NEEDS_VERIFICATION';
  const submissionsDisabled = !isOpenStatus || isExpired;
  const blockedByPrecheck =
    inventoryCount > 0 && precheckResult !== null && !precheckResult.can_submit;

  const handlePrecheck = async () => {
    if (quoteFiles.length === 0) return;
    setPrechecking(true);
    setPrecheckResult(null);
    onValidationError(null);
    try {
      const fd = new FormData();
      fd.append('file', quoteFiles[0]);
      const res = await apiRequest<PrecheckResult>('/contractor/inventory/precheck', {
        method: 'POST',
        body: fd,
      });
      setPrecheckResult(res);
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
      setPrecheckResult(null);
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
            {TENDER_MESSAGES.submissionClosedOrExpired}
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
            setPrecheckResult(null);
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
                    setPrecheckResult(null);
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
                    : t('upload.precheckPartial', {
                        matched: precheckResult.matched_count,
                        total: precheckResult.total_items,
                        missing: precheckResult.missing_count,
                      })}
                </div>
                {precheckResult.items.length > 0 && (
                  <div className="max-h-40 overflow-y-auto divide-y divide-slate-800 text-[11px]">
                    {precheckResult.items.map((item, idx) => (
                      <div key={idx} className="py-1.5 flex items-center justify-between gap-2">
                        <span className="text-slate-200 truncate">{item.raw_description}</span>
                        {item.in_inventory ? (
                          <span className="shrink-0 rounded bg-emerald-500/15 border border-emerald-500/30 px-2 py-0.5 text-emerald-300">
                            {t('contractor.inStock')}{item.matched_item_name ? ` (${item.matched_item_name})` : ''}
                          </span>
                        ) : (
                          <span className="shrink-0 rounded bg-amber-500/15 border border-amber-500/30 px-2 py-0.5 text-amber-300">
                            {t('contractor.missing')}
                          </span>
                        )}
                      </div>
                    ))}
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
