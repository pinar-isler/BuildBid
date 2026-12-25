import { render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { QuotationListSection } from '@/components/workspace/QuotationListSection';
import { I18nProvider } from '@/lib/i18n';
import type { VendorQuotation } from '@/lib/types';

describe('QuotationListSection aggregated quotation stats (PERF #2)', () => {
  it('renders line count, matched badge, and pending review badge from aggregated counts without quotation_items', () => {
    const quotations: VendorQuotation[] = [
      {
        id: 10,
        quotation_id: 'QT-AGG-1',
        vendor_name: 'Matched Corp',
        total_quoted_amount: 500000,
        extraction_status: 'Completed',
        submitted_by_user_id: 1,
        contractor_id: null,
        submitted_by_role: 'LANDOWNER',
        submitted_by_username: 'owner',
        item_count: 12,
        reconciled_count: 12,
        matched_count: 12,
        pending_count: 0,
        discarded_count: 0,
        quotation_items: [],
      },
      {
        id: 11,
        quotation_id: 'QT-AGG-2',
        vendor_name: 'Pending Corp',
        total_quoted_amount: 420000,
        extraction_status: 'Completed',
        submitted_by_user_id: 2,
        contractor_id: 2,
        submitted_by_role: 'CONTRACTOR',
        submitted_by_username: 'contractor2',
        item_count: 8,
        reconciled_count: 8,
        matched_count: 5,
        pending_count: 3,
        discarded_count: 0,
        quotation_items: [],
      },
    ];

    render(
      <I18nProvider>
        <QuotationListSection
          title="Quotations"
          subtitle="Aggregated stats test"
          emptyText="No quotations"
          source="contractor"
          quotations={quotations}
          currency="TRY"
          reconcilingId={null}
          deletingQuoteId={null}
          onRunReconcile={vi.fn()}
          onDeleteQuotation={vi.fn().mockResolvedValue(undefined)}
        />
      </I18nProvider>
    );

    expect(screen.getByText('Matched Corp')).toBeInTheDocument();
    expect(screen.getByText('Pending Corp')).toBeInTheDocument();
    expect(screen.getByText(/12 line item/i)).toBeInTheDocument();
    expect(screen.getByText(/8 line item/i)).toBeInTheDocument();
    expect(screen.getByText(/Smart Matched/i)).toBeInTheDocument();
    expect(screen.getByText(/Pending Review/i)).toBeInTheDocument();
  });
});
