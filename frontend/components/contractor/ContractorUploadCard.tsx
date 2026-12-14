'use client';

import { useState } from 'react';
import { UploadDropzone } from '@/components/UploadDropzone';
import { ButtonSpinner, Card, StatusPill } from '@/components/ui';
import { DeadlineBadge } from '@/components/ui/DeadlineBadge';
import { useCountdown } from '@/hooks/useCountdown';
import { ALLOWED_QUOTATION_EXTENSIONS, TENDER_MESSAGES } from '@/lib/messages';
import type { TenderSummary } from '@/lib/types';

interface ContractorUploadCardProps {
  selectedTender: TenderSummary;
  vendorName: string;
  onVendorNameChange: (val: string) => void;
  submitting: boolean;
  onSubmit: (files: File[]) => Promise<boolean>;
  onValidationError: (msg: string | null) => void;
}

export function ContractorUploadCard({
  selectedTender,
  vendorName,
  onVendorNameChange,
  submitting,
  onSubmit,
  onValidationError,
}: ContractorUploadCardProps) {
  const [quoteFiles, setQuoteFiles] = useState<File[]>([]);
  const { isExpired } = useCountdown(selectedTender.submission_deadline);
  const normStatus = String(selectedTender.status || '').trim().toUpperCase();
  const isOpenStatus =
    normStatus === 'OPEN' || normStatus === 'READY' || normStatus === 'NEEDS_VERIFICATION';
  const submissionsDisabled = !isOpenStatus || isExpired;

  const handleFormSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (submissionsDisabled || quoteFiles.length === 0) return;
    const ok = await onSubmit(quoteFiles);
    if (ok) setQuoteFiles([]);
  };

  return (
    <Card className="p-6">
      <form onSubmit={handleFormSubmit} className="space-y-5">
        <div className="border-b border-slate-800 pb-4 space-y-1.5">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <h2 className="text-lg font-bold text-white">
              Upload Quotation — {selectedTender.title}
            </h2>
            <div className="flex items-center gap-2">
              <StatusPill status={selectedTender.status} />
              <DeadlineBadge
                deadline={selectedTender.submission_deadline}
                status={selectedTender.status}
              />
            </div>
          </div>
          <p className="text-xs text-slate-400">
            Code: {selectedTender.project_id} • Currency: {selectedTender.currency}
          </p>
        </div>

        {submissionsDisabled && (
          <div className="rounded-xl border border-red-500/40 bg-red-950/50 px-4 py-3 text-xs text-red-200">
            {TENDER_MESSAGES.submissionClosedOrExpired}
          </div>
        )}

        <div>
          <label className="block text-xs font-medium text-slate-400 mb-1">
            Contractor / Company Name
          </label>
          <input
            type="text"
            required
            value={vendorName}
            onChange={(e) => onVendorNameChange(e.target.value)}
            placeholder="e.g. Kaya Construction Ltd."
            className="w-full rounded-xl border border-slate-700 bg-slate-950 px-4 py-2.5 text-sm text-white placeholder-slate-500 focus:border-blue-500 focus:outline-none"
          />
        </div>

        <UploadDropzone
          files={quoteFiles}
          onFilesChange={(files) => setQuoteFiles(files.slice(0, 20))}
          multiple
          disabled={submissionsDisabled}
          allowedExtensions={ALLOWED_QUOTATION_EXTENSIONS}
          label="Quotation Documents (.pdf, .png, .jpg, .jpeg, or .csv — select one or multiple)"
          helperText="Up to 20 files, 25 MB each"
          onValidationError={onValidationError}
        />

        {quoteFiles.length > 0 && (
          <div className="flex justify-end">
            <button
              type="button"
              onClick={() => setQuoteFiles([])}
              className="text-xs text-red-300 hover:underline"
            >
              Clear all
            </button>
          </div>
        )}

        <div className="flex justify-end">
          <button
            type="submit"
            disabled={submissionsDisabled || submitting || quoteFiles.length === 0}
            aria-busy={submitting || undefined}
            className="inline-flex items-center justify-center rounded-xl bg-emerald-600 hover:bg-emerald-500 disabled:opacity-50 px-6 py-2.5 text-sm font-semibold text-white transition"
          >
            {submitting ? (
              <ButtonSpinner />
            ) : quoteFiles.length > 1 ? (
              `Upload ${quoteFiles.length} Quotations`
            ) : (
              'Upload Quotation Document'
            )}
          </button>
        </div>
      </form>
    </Card>
  );
}
