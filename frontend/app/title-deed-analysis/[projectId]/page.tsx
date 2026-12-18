'use client';

import Link from 'next/link';
import { useParams } from 'next/navigation';
import { useCallback, useEffect, useState } from 'react';
import { ButtonSpinner } from '@/components/ui';
import { apiRequest } from '@/lib/api';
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
    setLoading(true);
    try {
      const res = await apiRequest<TitleDeedRecord>(
        `/projects/${projectId}/title-deed`
      );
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
          KVKK Law No. 6698 Active • National IDs Masked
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
        <input
          id="tapu-doc-file"
          type="file"
          required
          accept=".pdf,.png,.jpg,.jpeg"
          onChange={(e) => setTapuFile(e.target.files?.[0] || null)}
          className="flex-1 w-full rounded-xl border border-dashed border-slate-700 bg-slate-950 px-4 py-2.5 text-sm text-slate-300 file:mr-4 file:rounded-lg file:border-0 file:bg-amber-500 file:px-3 file:py-1.5 file:text-xs file:font-bold file:text-slate-950 hover:file:bg-amber-400"
        />
        <button
          type="submit"
          disabled={uploading || !tapuFile}
          aria-busy={uploading || undefined}
          className="inline-flex items-center justify-center w-full sm:w-auto rounded-xl bg-amber-500 hover:bg-amber-400 disabled:opacity-50 px-5 py-2.5 text-xs font-bold text-slate-950 transition"
        >
          {uploading ? <ButtonSpinner /> : 'Upload Tapu Document'}
        </button>
      </form>

      {/* Summary Cards */}
      <div className="grid grid-cols-2 sm:grid-cols-5 gap-4">
        <div className="rounded-2xl border border-slate-800 bg-slate-900 p-4">
          <p className="text-[11px] uppercase text-slate-400">City / District</p>
          <p className="text-base font-bold text-white mt-1">
            {record ? `${record.province} / ${record.district}` : '-'}
          </p>
        </div>
        <div className="rounded-2xl border border-slate-800 bg-slate-900 p-4">
          <p className="text-[11px] uppercase text-slate-400">Block (Ada)</p>
          <p className="text-base font-bold text-white mt-1">{record?.block_no || '-'}</p>
        </div>
        <div className="rounded-2xl border border-slate-800 bg-slate-900 p-4">
          <p className="text-[11px] uppercase text-slate-400">Parcel (Parsel)</p>
          <p className="text-base font-bold text-white mt-1">{record?.parcel_no || '-'}</p>
        </div>
        <div className="rounded-2xl border border-slate-800 bg-slate-900 p-4">
          <p className="text-[11px] uppercase text-slate-400">Total Surface Area</p>
          <p className="text-base font-bold text-emerald-400 mt-1">
            {record ? `${Number(record.total_area_m2).toLocaleString()} m²` : '-'}
          </p>
        </div>
        <div className="rounded-2xl border border-slate-800 bg-slate-900 p-4">
          <p className="text-[11px] uppercase text-slate-400">Project Reference</p>
          <p className="text-base font-bold text-blue-400 mt-1">{projectId}</p>
        </div>
      </div>

      {/* Shareholder Table */}
      <section className="rounded-2xl border border-slate-800 bg-slate-900 p-6 space-y-4">
        <h2 className="text-base font-bold text-white">
          Land Registry Shareholder Equity Distribution
        </h2>

        {loading ? (
          <p className="text-xs text-slate-400">Loading registry...</p>
        ) : !record || !record.shareholder_equities || record.shareholder_equities.length === 0 ? (
          <p className="py-6 text-center text-xs text-slate-500">
            No Tapu uploaded for this project yet. Upload 04_Synthetic_Title_Deed_Tapu.pdf above.
          </p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-sm">
              <thead className="border-b border-slate-800 text-xs uppercase text-slate-400">
                <tr>
                  <th className="py-2.5 pr-4">Shareholder</th>
                  <th className="py-2.5 pr-4">KVKK Masked ID</th>
                  <th className="py-2.5 pr-4">Share Fraction</th>
                  <th className="py-2.5 text-right">Computed Area (m²)</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-800/70 text-slate-200">
                {record.shareholder_equities.map((sh) => (
                  <tr key={sh.id}>
                    <td className="py-3 pr-4 font-medium text-white">{sh.full_name}</td>
                    <td className="py-3 pr-4 font-mono text-xs text-slate-400">
                      {sh.masked_national_id || (
                        <span className="italic text-slate-500">Not provided</span>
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