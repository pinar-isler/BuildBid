'use client';

import React, { useEffect, useState } from 'react';
import Link from 'next/link';
import { useParams } from 'next/navigation';
import { Download } from 'lucide-react';
import { ConfirmDialog, Toast, type ToastVariant } from '@/components/ui';
import {
  ComparisonTable,
  VendorSummaryCards,
} from '@/components/comparison/ComparisonTable';
import { apiRequest } from '@/lib/api';
import { useI18n } from '@/lib/i18n';
import { formatAccessError, TENDER_MESSAGES } from '@/lib/messages';
import {
  type ComparisonMatrixResponse,
  exportComparisonCsv,
  exportComparisonPdf,
} from '@/lib/comparisonExport';
import { getCurrencySymbol } from '@/lib/format';

export default function ComparisonMatrixPage() {
  const { t } = useI18n();
  const params = useParams<{ projectId: string }>();
  const projectId = params?.projectId || '';

  const [selectedDivision, setSelectedDivision] = useState('ALL');
  const [matrix, setMatrix] = useState<ComparisonMatrixResponse | null>(null);
  const [projectStatus, setProjectStatus] = useState<string>('');
  const [awardedQuotationId, setAwardedQuotationId] = useState<number | null>(null);
  const [awardTarget, setAwardTarget] = useState<{ quotationId: number; vendorName: string } | null>(null);
  const [awarding, setAwarding] = useState(false);
  const [toast, setToast] = useState<{ message: string; variant: ToastVariant } | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let active = true;
    async function loadMatrix() {
      if (!projectId) return;
      try {
        setLoading(true);
        setError(null);
        const res = await apiRequest<
          ComparisonMatrixResponse & {
            project_status?: string;
            awarded_quotation_id?: number | null;
          }
        >(`/projects/${projectId}/comparison-matrix`);
        if (active) {
          setMatrix(res);
          setProjectStatus(String(res?.project_status || '').toUpperCase());
          setAwardedQuotationId(res?.awarded_quotation_id ?? null);
        }
      } catch (err) {
        if (active) {
          setMatrix(null);
          setError(err instanceof Error ? err.message : 'Unable to load comparison matrix.');
        }
      } finally {
        if (active) setLoading(false);
      }
    }
    loadMatrix();
    return () => {
      active = false;
    };
  }, [projectId]);

  const handleConfirmAward = async () => {
    if (!awardTarget) return;
    setAwarding(true);
    try {
      await apiRequest(`/projects/${projectId}/award`, {
        method: 'POST',
        body: JSON.stringify({ quotation_id: awardTarget.quotationId }),
      });
      setProjectStatus('AWARDED');
      setAwardedQuotationId(awardTarget.quotationId);
      setAwardTarget(null);
      setToast({ message: `Tender awarded to ${awardTarget.vendorName}.`, variant: 'success' });
    } catch (err) {
      setToast({
        message: formatAccessError(err, 'Failed to award tender.'),
        variant: 'error',
      });
      setAwardTarget(null);
    } finally {
      setAwarding(false);
    }
  };

  const allRows = matrix?.rows || [];
  const rows = allRows.filter((row) => {
    if (selectedDivision === 'ALL') return true;
    const text = `${row.item_code} ${row.description}`.toUpperCase();
    if (selectedDivision === 'CONCRETE') return text.includes('CONCRETE') || text.includes('C30');
    if (selectedDivision === 'STEEL') return text.includes('STEEL') || text.includes('REBAR');
    return true;
  });

  const summaries = matrix?.vendor_summaries || [];
  const vendorNames =
    summaries.length > 0
      ? summaries.map((s) => s.vendor_name)
      : Array.from(new Set(allRows.flatMap((r) => r.vendor_bids.map((v) => v.vendor_name))));
  const currencySymbol = getCurrencySymbol(matrix?.currency || 'TRY');

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap justify-between items-center gap-4">
        <div>
          <h1 className="text-xl font-bold text-white">
            {matrix?.project_title || `Project #${projectId}`}
          </h1>
          <p className="text-xs text-slate-400">
            Baseline Total:{' '}
            <span className="font-mono font-semibold text-amber-400">
              {currencySymbol}
              {(matrix?.baseline_total ?? 0).toLocaleString(undefined, {
                minimumFractionDigits: 2,
                maximumFractionDigits: 2,
              })}
            </span>
          </p>
        </div>

        <Link
          href={`/workspace/${projectId}`}
          className="rounded-xl border border-slate-700 bg-slate-900 hover:bg-slate-800 px-4 py-2 text-xs font-semibold text-white transition"
        >
          &larr; Back to Workspace
        </Link>
      </div>

      <VendorSummaryCards
        summaries={summaries}
        currencySymbol={currencySymbol}
        canAward={projectStatus === 'CLOSED'}
        awardedQuotationId={awardedQuotationId}
        onAwardVendor={(quotationId, vendorName) => setAwardTarget({ quotationId, vendorName })}
      />

      <div className="flex flex-col md:flex-row justify-between items-center gap-4">
        <div className="flex space-x-2">
          <button
            type="button"
            onClick={() => setSelectedDivision('ALL')}
            className={`px-4 py-2 rounded text-sm font-medium ${
              selectedDivision === 'ALL' ? 'bg-slate-900 text-white' : 'bg-white border text-gray-600'
            }`}
          >
            All Divisions ({allRows.length})
          </button>
          <button
            type="button"
            onClick={() => setSelectedDivision('CONCRETE')}
            className={`px-4 py-2 rounded text-sm font-medium ${
              selectedDivision === 'CONCRETE'
                ? 'bg-slate-900 text-white'
                : 'bg-white border text-gray-600'
            }`}
          >
            Concrete Works
          </button>
          <button
            type="button"
            onClick={() => setSelectedDivision('STEEL')}
            className={`px-4 py-2 rounded text-sm font-medium ${
              selectedDivision === 'STEEL'
                ? 'bg-slate-900 text-white'
                : 'bg-white border text-gray-600'
            }`}
          >
            Steel Reinforcement
          </button>
        </div>

        <div className="flex space-x-2">
          <button
            type="button"
            onClick={() =>
              matrix && exportComparisonCsv(matrix, rows, summaries, vendorNames, projectId)
            }
            disabled={rows.length === 0}
            className="bg-emerald-600 text-white px-4 py-2 rounded text-sm flex items-center hover:bg-emerald-700 transition disabled:opacity-50"
          >
            <Download size={14} className="mr-2" /> Export Excel
          </button>
          <button
            type="button"
            onClick={() =>
              matrix &&
              exportComparisonPdf(
                matrix,
                rows,
                summaries,
                vendorNames,
                currencySymbol,
                selectedDivision
              )
            }
            disabled={rows.length === 0}
            className="bg-red-600 text-white px-4 py-2 rounded text-sm flex items-center hover:bg-red-700 transition disabled:opacity-50"
          >
            <Download size={14} className="mr-2" /> {t('comparison.exportPdf')}
          </button>
        </div>
      </div>

      {matrix?.has_mixed_tax && (
        <div className="rounded-xl border border-amber-500/40 bg-amber-950/40 px-4 py-2.5 text-xs text-amber-200">
          Tax basis mismatch detected: some vendor lines are VAT-inclusive while others are VAT-exclusive. Compare coverage and VAT badges carefully before awarding.
        </div>
      )}

      <ComparisonTable
        projectId={projectId}
        rows={rows}
        vendorNames={vendorNames}
        currencySymbol={currencySymbol}
        loading={loading}
        error={error}
      />

      <ConfirmDialog
        open={awardTarget !== null}
        title={TENDER_MESSAGES.awardTitle}
        description={
          awardTarget
            ? `Award this tender to ${awardTarget.vendorName}? This action is final.`
            : TENDER_MESSAGES.awardConfirm
        }
        confirmLabel="Award Tender"
        busy={awarding}
        onConfirm={handleConfirmAward}
        onCancel={() => !awarding && setAwardTarget(null)}
      />

      <Toast
        message={toast?.message ?? null}
        variant={toast?.variant ?? 'info'}
        onDismiss={() => setToast(null)}
      />
    </div>
  );
}
