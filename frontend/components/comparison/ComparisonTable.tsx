'use client';

import { Star } from 'lucide-react';
import { useI18n } from '@/lib/i18n';
import type { ComparisonRow, VendorSummary } from '@/lib/comparisonExport';

export function VendorSummaryCards({
  summaries,
  currencySymbol,
  canAward = false,
  awardedQuotationId = null,
  onAwardVendor,
}: {
  summaries: VendorSummary[];
  currencySymbol: string;
  canAward?: boolean;
  awardedQuotationId?: number | null;
  onAwardVendor?: (quotationId: number, vendorName: string) => void;
}) {
  const { t } = useI18n();
  if (summaries.length === 0) return null;

  return (
    <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
      {summaries.map((s) => {
        const isAwarded = awardedQuotationId != null && awardedQuotationId === s.quotation_id;
        return (
          <div
            key={s.quotation_id}
            className="rounded-xl border border-slate-800 bg-slate-900 p-4 space-y-1.5"
          >
            <div className="flex items-center justify-between gap-2">
              <div className="text-xs font-semibold text-slate-400 truncate" title={s.vendor_name}>
                {s.vendor_name}
              </div>
              {isAwarded && (
                <span className="rounded bg-blue-500/20 border border-blue-500/40 px-2 py-0.5 text-[10px] font-semibold text-blue-300">
                  {t('matrix.awarded')}
                </span>
              )}
            </div>
            <div className="text-xl font-bold font-mono text-white">
              {currencySymbol}
              {(s.total_evaluated_amount ?? 0).toLocaleString(undefined, {
                minimumFractionDigits: 2,
                maximumFractionDigits: 2,
              })}
            </div>
            <div className="flex flex-wrap items-center gap-1.5 text-[10px]">
              {typeof s.coverage_pct === 'number' && (
                <span className="rounded border border-slate-700 bg-slate-800 px-1.5 py-0.5 text-slate-200 font-semibold">
                  {t('matrix.coverage', { pct: s.coverage_pct.toFixed(0) })}
                </span>
              )}
              {typeof s.quantity_coverage_pct === 'number' && (
                <span
                  className={`rounded border px-1.5 py-0.5 font-semibold ${
                    s.quantity_coverage_pct < 99.5
                      ? 'border-amber-500/40 bg-amber-950/50 text-amber-300'
                      : 'border-slate-700 bg-slate-800 text-slate-300'
                  }`}
                >
                  Qty: {s.quantity_coverage_pct.toFixed(0)}%
                </span>
              )}
              {s.tax_mode && s.tax_mode !== 'none' && (
                <span
                  className={`rounded border px-1.5 py-0.5 font-semibold ${
                    s.tax_mode === 'mixed' || s.tax_comparable === false
                      ? 'border-amber-500/40 bg-amber-950/50 text-amber-300'
                      : 'border-slate-700 bg-slate-800 text-slate-300'
                  }`}
                >
                  {s.tax_mode === 'included'
                    ? s.tax_comparable === false
                      ? 'VAT Incl. (Rate Unknown)'
                      : t('matrix.vatIncl')
                    : s.tax_mode === 'excluded'
                      ? t('matrix.vatExcl')
                      : t('matrix.mixedVat')}
                </span>
              )}
              {(s.currency_mismatch || s.currency_unknown) && (
                <span className="rounded border border-red-500/40 bg-red-950/50 px-1.5 py-0.5 text-red-300 font-semibold">
                  {s.currency_unknown
                    ? 'Currency Unknown'
                    : t('matrix.currencyMismatch', { currency: s.currency || '' })}
                </span>
              )}
              {(s.incompatible_unit_count ?? 0) > 0 && (
                <span className="rounded border border-red-500/40 bg-red-950/50 px-1.5 py-0.5 text-red-300 font-semibold">
                  {s.incompatible_unit_count} unit mismatch
                </span>
              )}
              {s.is_comparable_rankable === false && (
                <span className="rounded border border-amber-500/40 bg-amber-950/50 px-1.5 py-0.5 text-amber-200 font-semibold">
                  Not directly comparable
                </span>
              )}
            </div>
            {typeof s.normalized_scope_total === 'number' &&
              s.normalized_scope_total > 0 &&
              Math.abs(s.normalized_scope_total - (s.total_evaluated_amount ?? 0)) > 0.5 && (
                <div className="text-[11px] text-slate-400">
                  Full-BOQ Scope Est.:{' '}
                  <span className="font-mono text-slate-200">
                    {currencySymbol}
                    {s.normalized_scope_total.toLocaleString(undefined, {
                      minimumFractionDigits: 2,
                      maximumFractionDigits: 2,
                    })}
                  </span>
                </div>
              )}
            {s.financial_warning && (
              <div className="rounded border border-amber-500/40 bg-amber-950/40 px-2 py-1 text-[11px] text-amber-200">
                {s.financial_warning}
              </div>
            )}
            <div className="flex items-center justify-between text-xs gap-2">
              <span
                className={
                  s.variance_percent <= 0
                    ? 'text-emerald-400 font-semibold'
                    : 'text-amber-400 font-semibold'
                }
              >
                {s.variance_percent > 0
                  ? `+${s.variance_percent.toFixed(2)}% ${t('matrix.vsBaseline')}`
                  : `${s.variance_percent.toFixed(2)}% ${t('matrix.vsBaseline')}`}
              </span>
              <span className="text-right">
                {(s.pending_item_count ?? 0) > 0 && (
                  <span className="text-amber-400 font-semibold mr-2">
                    {t('matrix.pending', { count: s.pending_item_count ?? 0 })}
                  </span>
                )}
                <span
                  className={
                    s.omitted_item_count > 0 ? 'text-red-400 font-semibold' : 'text-slate-400'
                  }
                >
                  {t('matrix.omitted', { count: s.omitted_item_count })}
                </span>
              </span>
            </div>
            {canAward && onAwardVendor && (
              <div className="pt-2">
                <button
                  type="button"
                  onClick={() => onAwardVendor(s.quotation_id, s.vendor_name)}
                  className="w-full rounded-lg bg-amber-500 hover:bg-amber-400 px-3 py-1.5 text-xs font-semibold text-slate-950 transition"
                >
                  {t('matrix.awardTo', { vendor: s.vendor_name })}
                </button>
              </div>
            )}
          </div>
        );
      })}
    </div>
  );
}

export function ComparisonTable({
  projectId,
  rows,
  vendorNames,
  currencySymbol,
  loading,
  error,
}: {
  projectId: string;
  rows: ComparisonRow[];
  vendorNames: string[];
  currencySymbol: string;
  loading: boolean;
  error: string | null;
}) {
  const { t } = useI18n();
  return (
    <div className="bg-white border border-gray-200 rounded-lg shadow-sm overflow-x-auto">
      <div className="px-6 py-4 border-b border-gray-200 bg-gray-50 flex justify-between items-center">
        <h3 className="font-semibold text-sm text-gray-800">
          {t('matrix.title')} ({projectId})
        </h3>
        <span className="text-xs text-gray-500">{t('matrix.badge')}</span>
      </div>

      {loading ? (
        <div className="p-8 text-center text-gray-500 text-sm">{t('matrix.loading')}</div>
      ) : rows.length === 0 ? (
        <div className="p-8 text-center text-gray-500 text-sm">
          {error || t('matrix.empty')}
        </div>
      ) : (
        <table className="w-full text-sm text-left text-gray-900">
          <thead className="bg-gray-100 text-gray-600 uppercase text-xs">
            <tr>
              <th className="px-6 py-3">{t('matrix.colBoq')}</th>
              <th className="px-6 py-3">{t('matrix.colQtyUnit')}</th>
              <th className="px-6 py-3">{t('matrix.colBaseline')}</th>
              {vendorNames.map((vendor, vIdx) => (
                <th key={`${vendor}-${vIdx}`} className="px-6 py-3">
                  {vendor}
                </th>
              ))}
            </tr>
          </thead>
          <tbody className="divide-y divide-gray-200 text-gray-900">
            {rows.map((row) => (
              <tr key={row.master_boq_item_id} className="hover:bg-gray-50 transition">
                <td className="px-6 py-4 font-medium text-gray-900">
                  <span className="font-mono text-xs text-gray-500 mr-2">{row.item_code}</span>
                  {row.description}
                </td>
                <td className="px-6 py-4 font-mono text-xs text-gray-700">
                  {row.estimated_quantity} {row.unit_of_measure}
                </td>
                <td className="px-6 py-4 font-mono text-gray-900">
                  {currencySymbol}
                  {row.estimated_unit_price.toLocaleString(undefined, {
                    minimumFractionDigits: 2,
                    maximumFractionDigits: 2,
                  })}
                </td>
                {vendorNames.map((vendor, vIdx) => {
                  const colKey = `${vendor}-${vIdx}`;
                  const cell = row.vendor_bids.find((v) => v.vendor_name === vendor);
                  if (cell?.is_pending || cell?.status === 'pending') {
                    return (
                      <td key={colKey} className="px-6 py-4 font-mono font-semibold text-amber-600">
                        {t('matrix.cellPending')}
                      </td>
                    );
                  }
                  if (!cell || cell.is_omitted) {
                    return (
                      <td key={colKey} className="px-6 py-4 font-mono font-semibold text-red-600">
                        {t('matrix.cellOmitted')}
                      </td>
                    );
                  }
                  const displayPrice =
                    typeof cell.normalized_unit_price_excl_vat === 'number' &&
                    cell.normalized_unit_price_excl_vat > 0 &&
                    cell.tax_comparable !== false
                      ? cell.normalized_unit_price_excl_vat
                      : cell.quoted_unit_price;
                  return (
                    <td key={colKey} className="px-6 py-4 font-mono text-gray-900">
                      <div>
                        <span className="font-semibold text-gray-900">
                          {currencySymbol}
                          {displayPrice.toLocaleString(undefined, {
                            minimumFractionDigits: 2,
                            maximumFractionDigits: 2,
                          })}
                        </span>
                        <span className="text-xs text-gray-500 ml-1">
                          (
                          {cell.variance_percent > 0
                            ? `+${cell.variance_percent.toFixed(1)}%`
                            : `${cell.variance_percent.toFixed(1)}%`}
                          )
                        </span>
                        {cell.is_lowest && (
                          <span className="text-xs text-emerald-600 ml-2 font-bold inline-flex items-center">
                            <Star size={12} className="fill-emerald-600 mr-0.5" /> {t('matrix.cellLowest')}
                          </span>
                        )}
                      </div>
                      <div className="flex flex-wrap gap-1 mt-1 text-[10px]">
                        {cell.is_tax_included && cell.tax_comparable !== false && (
                          <span className="rounded bg-slate-100 px-1.5 py-0.5 text-slate-600">
                            Excl. VAT (quoted {currencySymbol}
                            {cell.quoted_unit_price.toFixed(2)})
                          </span>
                        )}
                        {cell.tax_comparable === false && (
                          <span className="rounded bg-amber-100 px-1.5 py-0.5 text-amber-800 font-semibold">
                            VAT rate unknown
                          </span>
                        )}
                        {cell.is_partially_quoted && (
                          <span className="rounded bg-amber-100 px-1.5 py-0.5 text-amber-800 font-semibold">
                            Qty {cell.quantity_coverage_pct?.toFixed(0)}% (missing {cell.missing_quantity?.toFixed(1)})
                          </span>
                        )}
                        {cell.unit_incompatible && (
                          <span className="rounded bg-red-100 px-1.5 py-0.5 text-red-700 font-semibold">
                            Unit incompatible
                          </span>
                        )}
                        {cell.has_duplicate_lines && (
                          <span className="rounded bg-amber-100 px-1.5 py-0.5 text-amber-800">
                            Duplicate lines
                          </span>
                        )}
                      </div>
                    </td>
                  );
                })}
              </tr>
            ))}
          </tbody>
        </table>
      )}
    </div>
  );
}
