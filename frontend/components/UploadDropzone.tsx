'use client';

import { useState } from 'react';
import { useI18n } from '@/lib/i18n';
import {
  ALLOWED_QUOTATION_EXTENSIONS,
  MAX_UPLOAD_BYTES,
  validateUploadFile,
} from '@/lib/messages';

interface UploadDropzoneProps {
  files: File[];
  onFilesChange: (files: File[]) => void;
  multiple?: boolean;
  allowedExtensions?: readonly string[];
  maxBytes?: number;
  label?: string;
  helperText?: string;
  accept?: string;
  disabled?: boolean;
  onValidationError?: (message: string | null) => void;
}

export function UploadDropzone({
  files,
  onFilesChange,
  multiple = true,
  allowedExtensions = ALLOWED_QUOTATION_EXTENSIONS,
  maxBytes = MAX_UPLOAD_BYTES,
  label,
  helperText,
  accept,
  disabled = false,
  onValidationError,
}: UploadDropzoneProps) {
  const { t } = useI18n();
  const effectiveLabel = label ?? t('dropzone.defaultLabel');
  const [error, setError] = useState<string | null>(null);

  const handleFileList = (list: FileList | null) => {
    if (disabled) return;
    const incoming = Array.from(list || []);
    if (incoming.length === 0) return;

    const valid: File[] = [];
    for (const file of incoming) {
      const msg = validateUploadFile(file, allowedExtensions, maxBytes);
      if (msg) {
        setError(msg);
        onValidationError?.(msg);
        return;
      }
      valid.push(file);
    }

    setError(null);
    onValidationError?.(null);
    onFilesChange(multiple ? valid : valid.slice(0, 1));
  };

  return (
    <div className="space-y-2">
      <label className="block text-xs font-medium text-slate-300">{effectiveLabel}</label>
      <div
        onDragOver={(e) => e.preventDefault()}
        onDrop={(e) => {
          e.preventDefault();
          handleFileList(e.dataTransfer.files);
        }}
        className={`rounded-xl border border-dashed p-4 text-center transition ${
          disabled
            ? 'border-slate-800 bg-slate-950/40 opacity-50 cursor-not-allowed'
            : 'border-slate-700 bg-slate-950/70 hover:border-amber-500/50'
        }`}
      >
        <input
          type="file"
          multiple={multiple}
          disabled={disabled}
          accept={accept ?? allowedExtensions.join(',')}
          onChange={(e) => handleFileList(e.target.files)}
          aria-label={effectiveLabel}
          className="block w-full text-xs text-slate-300 file:mr-3 file:rounded-lg file:border-0 file:bg-amber-500/15 file:px-3 file:py-1.5 file:text-xs file:font-semibold file:text-amber-300 hover:file:bg-amber-500/25"
        />
        {helperText && <p className="mt-2 text-[11px] text-slate-500">{helperText}</p>}
      </div>

      {error && (
        <p role="alert" className="text-xs text-red-400">
          {error}
        </p>
      )}

      {files.length > 0 && (
        <ul className="space-y-1 text-xs text-slate-300">
          {files.map((f, idx) => (
            <li key={`${f.name}-${idx}`} className="flex items-center justify-between">
              <span className="truncate">{f.name.replace(/\.csv$/i, '')}</span>
              <span className="text-slate-500">{(f.size / 1024).toFixed(1)} KB</span>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
