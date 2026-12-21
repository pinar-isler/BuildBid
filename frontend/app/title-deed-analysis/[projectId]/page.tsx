'use client';

import Link from 'next/link';
import { useParams } from 'next/navigation';
import { useCallback, useEffect, useState } from 'react';
import { ButtonSpinner } from '@/components/ui';
import { apiRequest, getCachedApiData } from '@/lib/api';
import { useI18n } from '@/lib/i18n';

interface ShareholderEquity {
  id: number;
  shareholder_id: string;
  full_name: string;
  masked_national_id: string;
  share_fraction: string;
  computed_area_m2: number;
}

interface TitleDeedRecord {
  id: number;
  title_deed_id: string;
  province: string;
  district: string;
  neighborhood: string;
  block_no: string;
  parcel_no: string;
  sheet_no: string;
  total_area_m2: number;
  land_use_type: string;
  extraction_status?: string;
  ownership_status?: string;
  allocated_pct?: number;
  unallocated_area_m2?: number;
  is_human_verified?: boolean;
  validation_warnings?: string;
  revision_number?: number;
  shareholder_equities?: ShareholderEquity[];
}

export default function TitleDeedAnalysisPage() {
  const { t } = useI18n();
  const params = useParams();
  const projectId = String(params?.projectId || '');

  const [record, setRecord] = useState<TitleDeedRecord | null>(null);
  const [tapuFile, setTapuFile] = useState<File | null>(null);
  const [loading, setLoading] = useState(true);
  const [uploading, setUploading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [banner, setBanner] = useState<string | null>(null);

  const loadTitleDeed = useCallback(async () => {
    if (!projectId) return;
    const path = `/projects/${projectId}/title-deed`;
    const cached = getCachedApiData<TitleDeedRecord>(path);
    if (cached?.data) {
      setRecord(cached.data);
      setLoading(false);
    } else {
      setLoading(true);
    }
    try {
      const res = await apiRequest<TitleDeedRecord>(path, {
        onRevalidated: (fresh) => {
          if (fresh && typeof fresh === 'object') {
            setRecord(fresh as TitleDeedRecord);
          }
        },
      });
      setRecord(res);
    } catch {
      setRecord(null);
    } finally {
      setLoading(false);
    }
  }, [projectId]);

  useEffect(() => {
    const timer = setTimeout(() => {
      void loadTitleDeed();
    }, 0);
    return () => clearTimeout(timer);
  }, [loadTitleDeed]);

  const handleUploadTapu = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!tapuFile) return;

    setUploading(true);
    setError(null);
    setBanner(null);
    try {
      const formData = new FormData();
      formData.append('file', tapuFile);

      const saved = await apiRequest<TitleDeedRecord>(
        `/projects/${projectId}/title-deed/upload`,
        {
          method: 'POST',
          body: formData,
        }
      );
      setRecord(saved);
      setBanner(`Uploaded & analyzed Tapu document "${tapuFile.name}".`);
      setTapuFile(null);
      const input = document.getElementById('tapu-doc-file') as HTMLInputElement | null;
      if (input) input.value = '';
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to upload Tapu document');
    } finally {
      setUploading(false);
    }
  };

  return (
    <main className="max-w-6xl mx-auto px-6 py-8 space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4 border-b border-slate-800 pb-5">
        <div>
          <Link
            href={`/workspace/${projectId}`}
            className="text-xs text-amber-400 hover:underline"
          >
            ← {t('common.back')}
          </Link>
          <h1 className="text-2xl font-bold text-white mt-1">
            {t('tapu.title')}
          </h1>
        </div>

        <div className="rounded-xl border border-emerald-500/30 bg-emerald-950/40 px-4 py-2 text-xs text-emerald-300">
          {t('tapu.kvkkBadge')}
        </div>
      </div>

      {error && (
        <div className="rounded-xl border border-red-500/40 bg-red-950/50 px-4 py-3 text-sm text-red-200">
          {error}
        </div>
      )}

      {banner && (
        <div className="rounded-xl border border-emerald-500/40 bg-emerald-950/50 px-4 py-3 text-sm text-emerald-200">
          {banner}
        </div>
      )}

      {/* Upload Box */}
      <form
        onSubmit={handleUploadTapu}
        className="rounded-2xl border border-slate-800 bg-slate-900 p-6 flex flex-col sm:flex-row gap-3 items-center"
      >
        <div className="flex-1 w-full rounded-xl border border-dashed border-slate-700 bg-slate-950 px-3 py-2 flex items-center gap-3 min-w-0">
          <input
            id="tapu-doc-file"
            type="file"
            required
            accept=".pdf,.png,.jpg,.jpeg"
            onChange={(e) => setTapuFile(e.target.files?.[0] || null)}
            className="sr-only"
          />
          <label
            htmlFor="tapu-doc-file"
            className="shrink-0 cursor-pointer rounded-lg bg-amber-500 hover:bg-amber-400 px-3 py-1.5 text-xs font-bold text-slate-950 transition"
          >
            {t('dropzone.chooseFile')}
          </label>
          <span className="truncate text-sm text-slate-300">
            {tapuFile ? tapuFile.name : t('dropzone.noFileChosen')}
          </span>
        </div>
        <button
          type="submit"
          disabled={uploading || !tapuFile}
          aria-busy={uploading || undefined}
          className="inline-flex items-center justify-center w-full sm:w-auto rounded-xl bg-amber-500 hover:bg-amber-400 disabled:opacity-50 px-5 py-2.5 text-xs font-bold text-slate-950 transition"
        >
          {uploading ? <ButtonSpinner /> : t('tapu.uploadBtn')}
        </button>
      </form>

      {/* Summary Cards */}
      {record && (() => {
        const shares = record.shareholder_equities || [];
        let fallbackPct = 0;
        for (const sh of shares) {
          const parts = String(sh.share_fraction || '').split('/');
          if (parts.length === 2) {
            const n = Number(parts[0]);
            const d = Number(parts[1]);
            if (Number.isFinite(n) && Number.isFinite(d) && d > 0) {
              fallbackPct += (n / d) * 100;
            }
          }
        }
        const allocatedPct =
          typeof record.allocated_pct === 'number' && record.allocated_pct > 0
            ? record.allocated_pct
            : Math.round(fallbackPct * 100) / 100;
        const ownershipStatus =
          record.ownership_status && record.ownership_status !== 'UNKNOWN'
            ? record.ownership_status
            : shares.length === 0
              ? 'UNALLOCATED'
              : Math.abs(allocatedPct - 100) < 0.01
                ? 'COMPLETE'
                : 'INCOMPLETE';
        const unallocatedArea =
          typeof record.unallocated_area_m2 === 'number' && record.ownership_status
            ? record.unallocated_area_m2
            : Math.max(0, Math.round(Number(record.total_area_m2 || 0) * (1 - allocatedPct / 100) * 100) / 100);
        const isCleanComplete =
          ownershipStatus === 'COMPLETE' &&
          !record.validation_warnings &&
          record.extraction_status !== 'NeedsReview';

        return (
          <div
            className={`rounded-xl border px-4 py-3 text-xs space-y-1 ${
              isCleanComplete
                ? 'border-emerald-500/40 bg-emerald-950/40 text-emerald-200'
                : 'border-amber-500/40 bg-amber-950/40 text-amber-200'
            }`}
          >
            <div className="flex flex-wrap items-center gap-2 font-semibold">
              <span>Status: {record.extraction_status || 'Extracted'}</span>
              <span>•</span>
              <span>
                Ownership: {ownershipStatus} ({allocatedPct.toFixed(2)}% allocated)
              </span>
              {unallocatedArea > 0 && (
                <>
                  <span>•</span>
                  <span>Unallocated: {unallocatedArea.toLocaleString()} m²</span>
                </>
              )}
              <span>•</span>
              <span>{record.is_human_verified ? 'Human Verified' : 'AI Extracted (Pending Verification)'}</span>
              {record.revision_number ? <span>• Rev #{record.revision_number}</span> : null}
            </div>
            {record.validation_warnings && <p>{record.validation_warnings}</p>}
          </div>
        );
      })()}

      <div className="grid grid-cols-2 sm:grid-cols-6 gap-4">
        <div className="rounded-2xl border border-slate-800 bg-slate-900 p-4">
          <p className="text-[11px] uppercase text-slate-400">{t('tapu.cityDistrict')}</p>
          <p className="text-base font-bold text-white mt-1">
            {record ? `${record.province} / ${record.district}` : '-'}
          </p>
          {record?.neighborhood && (
            <p className="text-xs text-slate-400 mt-0.5">{record.neighborhood}</p>
          )}
        </div>
        <div className="rounded-2xl border border-slate-800 bg-slate-900 p-4">
          <p className="text-[11px] uppercase text-slate-400">{t('tapu.block')}</p>
          <p className="text-base font-bold text-white mt-1 font-mono">{record?.block_no || '-'}</p>
        </div>
        <div className="rounded-2xl border border-slate-800 bg-slate-900 p-4">
          <p className="text-[11px] uppercase text-slate-400">{t('tapu.parcel')}</p>
          <p className="text-base font-bold text-white mt-1 font-mono">{record?.parcel_no || '-'}</p>
        </div>
        <div className="rounded-2xl border border-slate-800 bg-slate-900 p-4">
          <p className="text-[11px] uppercase text-slate-400">Sheet / Land Use</p>
          <p className="text-base font-bold text-white mt-1 font-mono">{record?.sheet_no || '-'}</p>
          {record?.land_use_type && (
            <p className="text-xs text-slate-400 mt-0.5">{record.land_use_type}</p>
          )}
        </div>
        <div className="rounded-2xl border border-slate-800 bg-slate-900 p-4">
          <p className="text-[11px] uppercase text-slate-400">{t('tapu.totalArea')}</p>
          <p className="text-base font-bold text-emerald-400 mt-1">
            {record ? `${Number(record.total_area_m2).toLocaleString()} m²` : '-'}
          </p>
        </div>
        <div className="rounded-2xl border border-slate-800 bg-slate-900 p-4">
          <p className="text-[11px] uppercase text-slate-400">{t('tapu.projectRef')}</p>
          <p className="text-base font-bold text-blue-400 mt-1">{projectId}</p>
        </div>
      </div>

      {/* Shareholder Table */}
      <section className="rounded-2xl border border-slate-800 bg-slate-900 p-6 space-y-4">
        <h2 className="text-base font-bold text-white">
          {t('tapu.tableTitle')}
        </h2>

        {loading ? (
          <p className="text-xs text-slate-400">{t('tapu.loading')}</p>
        ) : !record || !record.shareholder_equities || record.shareholder_equities.length === 0 ? (
          <p className="py-6 text-center text-xs text-slate-500">
            {t('tapu.empty')}
          </p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="border-b border-slate-800 text-xs uppercase text-slate-400">
                <tr>
                  <th className="py-2.5 pr-4">{t('tapu.colShareholder')}</th>
                  <th className="py-2.5 pr-4">{t('tapu.colMaskedId')}</th>
                  <th className="py-2.5 pr-4">{t('tapu.colFraction')}</th>
                  <th className="py-2.5 text-right">{t('tapu.colArea')}</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-800/70 text-slate-200">
                {record.shareholder_equities.map((sh) => (
                  <tr key={sh.id}>
                    <td className="py-3 pr-4 font-medium text-white">{sh.full_name}</td>
                    <td className="py-3 pr-4 font-mono text-xs text-slate-400">
                      {sh.masked_national_id || (
                        <span className="italic text-slate-500">{t('tapu.notProvided')}</span>
                      )}
                    </td>
                    <td className="py-3 pr-4 font-mono text-xs text-blue-400">
                      {sh.share_fraction}
                    </td>
                    <td className="py-3 text-right font-semibold text-emerald-400">
                      {Number(sh.computed_area_m2 || 0).toLocaleString()} m²
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </main>
  );
}