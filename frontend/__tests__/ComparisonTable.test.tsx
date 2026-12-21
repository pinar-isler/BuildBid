import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { ComparisonTable, VendorSummaryCards } from '@/components/comparison/ComparisonTable';
import { I18nProvider } from '@/lib/i18n';
import type { ComparisonRow, VendorSummary } from '@/lib/comparisonExport';

const summaries: VendorSummary[] = [
  {
    quotation_id: 1,
    vendor_name: 'Alpha Concrete',
    total_evaluated_amount: 91667,
    submitted_total_excl_vat: 91667,
    normalized_scope_total: 91667,
    variance_percent: -8.33,
    omitted_item_count: 0,
    pending_item_count: 0,
    matched_item_count: 1,
    coverage_pct: 100,
    quantity_coverage_pct: 100,
    tax_mode: 'included',
    tax_comparable: true,
    currency: 'TRY',
    currency_mismatch: false,
    is_comparable_rankable: true,
  },
  {
    quotation_id: 2,
    vendor_name: 'Beta Partial USD',
    total_evaluated_amount: 40000,
    submitted_total_excl_vat: 40000,
    normalized_scope_total: 400000,
    variance_percent: -60,
    omitted_item_count: 0,
    partially_quoted_count: 1,
    incompatible_unit_count: 1,
    coverage_pct: 100,
    quantity_coverage_pct: 10,
    tax_mode: 'included',
    tax_comparable: false,
    currency: 'USD',
    currency_mismatch: true,
    is_comparable_rankable: false,
    financial_warning: 'subtotal mismatch: calculated 40000.00 vs printed 45000.00',
  },
];

const rows: ComparisonRow[] = [
  {
    master_boq_item_id: 10,
    item_code: 'BOQ-001',
    description: 'C30 Ready Mix Concrete',
    unit_of_measure: 'm3',
    estimated_quantity: 1000,
    estimated_unit_price: 1000,
    baseline_line_total: 1000000,
    vendor_bids: [
      {
        quotation_id: 1,
        vendor_name: 'Alpha Concrete',
        quoted_unit_price: 1100,
        normalized_unit_price_excl_vat: 916.67,
        quantity: 1000,
        quantity_coverage_pct: 100,
        missing_quantity: 0,
        line_total: 916670,
        variance_percent: -8.33,
        is_lowest: true,
        is_omitted: false,
        is_tax_included: true,
        tax_rate_pct: 20,
        tax_comparable: true,
        status: 'matched',
      },
      {
        quotation_id: 2,
        vendor_name: 'Beta Partial USD',
        quoted_unit_price: 400,
        normalized_unit_price_excl_vat: 400,
        quantity: 100,
        quantity_coverage_pct: 10,
        missing_quantity: 900,
        is_partially_quoted: true,
        unit_incompatible: true,
        line_total: 40000,
        variance_percent: -60,
        is_lowest: false,
        is_omitted: false,
        is_tax_included: true,
        tax_comparable: false,
        status: 'matched',
      },
    ],
  },
];

describe('ComparisonTable & VendorSummaryCards (FIN-01..FIN-05)', () => {
  it('displays VAT-normalized price, partial quantity coverage, currency mismatch, unit warning, and financial discrepancy', () => {
    const onAward = vi.fn();
    render(
      <I18nProvider>
        <VendorSummaryCards
          summaries={summaries}
          currencySymbol="₺"
          canAward
          onAwardVendor={onAward}
        />
        <ComparisonTable
          projectId="1"
          rows={rows}
          vendorNames={['Alpha Concrete', 'Beta Partial USD']}
          currencySymbol="₺"
          loading={false}
          error={null}
        />
      </I18nProvider>
    );

    expect(screen.getByText(/916\.67/)).toBeInTheDocument();
    expect(screen.getByText(/Qty: 10%/)).toBeInTheDocument();
    expect(screen.getByText(/VAT Incl\. \(Rate Unknown\)/)).toBeInTheDocument();
    expect(screen.getByText(/Not directly comparable/)).toBeInTheDocument();
    expect(screen.getByText(/subtotal mismatch/i)).toBeInTheDocument();
    expect(screen.getByText(/Unit incompatible/)).toBeInTheDocument();
    expect(screen.getByText(/Qty 10% \(missing 900\.0\)/)).toBeInTheDocument();

    const awardButtons = screen.getAllByRole('button', { name: /award/i });
    fireEvent.click(awardButtons[0]);
    expect(onAward).toHaveBeenCalledWith(1, 'Alpha Concrete');
  });
});
