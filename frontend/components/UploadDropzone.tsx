'use client';

import { useId, useState } from 'react';
import { useI18n } from '@/lib/i18n';
import {
  ALLOWED_QUOTATION_EXTENSIONS,
  MAX_UPLOAD_BYTES,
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
  const inputId = useId();
  const effectiveLabel = label ?? t('dropzone.defaultLabel');
  const [error, setError] = useState<string | null>(null);

  const validateFile = (file: File): string | null => {
    if (!file || file.size <= 0) {
      return t('dropzone.errEmpty', { name: file?.name || 'file' });
    }
    if (file.size > maxBytes) {
      return t('dropzone.errMaxSize', {
        name: file.name,
        mb: Math.round(maxBytes / (1024 * 1024)),
      });
    }
    const lower = file.name.toLowerCase();
    const hasAllowedExt = allowedExtensions.some((ext) => lower.endsWith(ext));
    if (!hasAllowedExt) {
      return t('dropzone.errFormat', {
        name: file.name,
        exts: allowedExtensions.join(', '),
      });
    }
    return null;
  };

  const handleFileList = (list: FileList | null) => {
    if (disabled) return;
    const incoming = Array.from(list || []);
    if (incoming.length === 0) return;

    const valid: File[] = [];
    for (const file of incoming) {
      const msg = validateFile(file);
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

  const selectionSummary =
    files.length === 0
      ? t('dropzone.noFileChosen')
      : files.length === 1
        ? files[0].name
        : t('dropzone.filesSelected', { count: files.length });

  return (
    <div className="space-y-2">
      <label htmlFor={inputId} className="block text-xs font-medium text-slate-300">
        {effectiveLabel}
      </label>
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
          id={inputId}
          type="file"
          multiple={multiple}
          disabled={disabled}
          accept={accept ?? allowedExtensions.join(',')}
          onChange={(e) => handleFileList(e.target.files)}
          aria-label={effectiveLabel}
          className="sr-only"
        />
        <div className="flex flex-wrap items-center justify-center gap-3">
          <label
            htmlFor={inputId}
            className={`inline-flex items-center rounded-lg bg-amber-500/15 px-3 py-1.5 text-xs font-semibold text-amber-300 transition ${
              disabled
                ? 'cursor-not-allowed opacity-60'
                : 'cursor-pointer hover:bg-amber-500/25'
            }`}
          >
            {multiple ? t('dropzone.chooseFiles') : t('dropzone.chooseFile')}
          </label>
          <span className="max-w-full truncate text-xs text-slate-300">
            {selectionSummary}
          </span>
        </div>
        <p className="mt-2 text-[11px] text-slate-500">
          {helperText ? `${helperText} • ${t('dropzone.dragHint')}` : t('dropzone.dragHint')}
        </p>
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
