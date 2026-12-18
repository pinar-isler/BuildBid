'use client';

import { useState } from 'react';
import { UploadDropzone } from '@/components/UploadDropzone';
import { ButtonSpinner, Card } from '@/components/ui';
import { ALLOWED_QUOTATION_EXTENSIONS } from '@/lib/messages';

interface QuotationUploadCardProps {
  uploadingQuote: boolean;
  onUploadQuotations: (files: File[], vendorName: string) => Promise<boolean>;
  onValidationError: (msg: string | null) => void;
}

export function QuotationUploadCard({
  uploadingQuote,
  onUploadQuotations,
  onValidationError,
}: QuotationUploadCardProps) {
  const [vendorName, setVendorName] = useState('');
  const [quoteFiles, setQuoteFiles] = useState<File[]>([]);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (quoteFiles.length === 0) return;
    const ok = await onUploadQuotations(quoteFiles, vendorName);
    if (ok) {
      setVendorName('');
      setQuoteFiles([]);
    }
  };

  return (
    <Card className="p-6">
      <form onSubmit={handleSubmit} className="space-y-4">
        <div>
          <h2 className="text-base font-bold text-white">2. Vendor Quotation Upload</h2>
          <p className="text-xs text-slate-400 mt-0.5">
            Upload one or multiple contractor quotations (.pdf, .png, .jpg, or .csv) for extraction &amp; auto-matching.
          </p>
        </div>
        <input
          type="text"
          value={vendorName}
          onChange={(e) => setVendorName(e.target.value)}
          placeholder="Vendor / Contractor Name (optional for AI PDF/image extraction)"
          className="w-full rounded-xl border border-slate-700 bg-slate-950 px-3.5 py-2 text-xs text-white placeholder-slate-500 focus:border-amber-500 focus:outline-none"
        />
        <UploadDropzone
          files={quoteFiles}
          onFilesChange={(files) => setQuoteFiles(files.slice(0, 20))}
          multiple
          allowedExtensions={ALLOWED_QUOTATION_EXTENSIONS}
          label="Quotation Files"
          helperText="Supports .pdf, .png, .jpg, .jpeg, .csv (up to 20 files, 25 MB each)"
          onValidationError={onValidationError}
        />
        {quoteFiles.length > 0 && (
          <div className="flex justify-end">
            <button
              type="button"
              onClick={() => setQuoteFiles([])}
              className="text-[11px] text-red-300 hover:underline"
            >
              Clear selected files
            </button>
          </div>
        )}
        <div className="flex justify-end">
          <button
            type="submit"
            disabled={quoteFiles.length === 0 || uploadingQuote}
            aria-busy={uploadingQuote || undefined}
            className="inline-flex items-center justify-center rounded-xl bg-blue-600 hover:bg-blue-500 disabled:opacity-50 px-4 py-2 text-xs font-semibold text-white transition"
          >
            {uploadingQuote ? (
              <ButtonSpinner />
            ) : quoteFiles.length > 1 ? (
              `Upload ${quoteFiles.length} Quotations`
            ) : (
              'Upload Quotation'
            )}
          </button>
        </div>
      </form>
    </Card>
  );
}
