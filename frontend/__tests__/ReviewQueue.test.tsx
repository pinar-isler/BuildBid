import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { ReviewQueueTable } from '@/components/review/ReviewQueueTable';
import type { ReviewQueueItem } from '@/lib/types';

const sampleItems: ReviewQueueItem[] = [
  {
    id: 'rec:101',
    reconciliation_id: 101,
    quotation_item_id: 11,
    kind: 'PENDING_MATCH',
    reason: 'LOW_CONFIDENCE',
    project: { id: 1, title: 'Bridge Project', code: 'TND-1' },
    quotation: { id: 2, vendor_name: 'Alpha Co', currency: 'TRY' },
    vendor_line: {
      description: 'C30 Concrete Pour',
      unit: 'm3',
      quantity: 10,
      unit_price_minor: 12000,
    },
    suggested_boq: {
      id: 5,
      code: 'C-01',
      description: 'Structural Concrete C30',
      unit: 'm3',
      estimated_unit_price_minor: 10000,
    },
    confidence: 0.62,
    price_diff_percent: 20,
    created_at: '2026-06-01T10:00:00Z',
  },
  {
    id: 'rec:102',
    reconciliation_id: 102,
    quotation_item_id: 12,
    kind: 'PENDING_MATCH',
    reason: 'AMBIGUOUS',
    project: { id: 1, title: 'Bridge Project', code: 'TND-1' },
    quotation: { id: 2, vendor_name: 'Alpha Co', currency: 'TRY' },
    vendor_line: {
      description: 'Rebar Steel',
      unit: 'ton',
      quantity: 5,
      unit_price_minor: 50000,
    },
    suggested_boq: {
      id: 6,
      code: 'S-01',
      description: 'Steel Reinforcement',
      unit: 'ton',
      estimated_unit_price_minor: 50000,
    },
    confidence: 0.81,
    price_diff_percent: 0,
    created_at: '2026-06-01T10:05:00Z',
  },
];

describe('ReviewQueueTable', () => {
  it('renders side-by-side vendor lines, suggested BOQ items, and triggers bulk approve confirmation', async () => {
    const onBulkApprove = vi.fn().mockResolvedValue(undefined);
    const onAction = vi.fn().mockResolvedValue(undefined);

    render(
      <ReviewQueueTable
        items={sampleItems}
        total={2}
        page={1}
        pageSize={25}
        filters={{ projectId: '', vendor: '', reason: '', sort: 'oldest' }}
        projects={[{ id: 1, code: 'TND-1', title: 'Bridge Project' }]}
        boqByProject={{}}
        loading={false}
        busy={false}
        onFiltersChange={vi.fn()}
        onPageChange={vi.fn()}
        onLoadProjectBoq={vi.fn()}
        onAction={onAction}
        onBulkApprove={onBulkApprove}
      />
    );

    expect(screen.getByText('C30 Concrete Pour')).toBeInTheDocument();
    expect(screen.getByText(/Structural Concrete C30/)).toBeInTheDocument();
    expect(screen.getByText('+20.0% vs BOQ')).toBeInTheDocument();

    // Select both items and open bulk-approve ConfirmDialog
    fireEvent.click(screen.getByRole('button', { name: 'Select All' }));
    const bulkBtn = screen.getByRole('button', { name: 'Bulk Approve (2)' });
    expect(bulkBtn).not.toBeDisabled();
    fireEvent.click(bulkBtn);

    expect(screen.getByText('Approve 2 selected match suggestion(s)?')).toBeInTheDocument();

    fireEvent.click(screen.getByRole('button', { name: 'Approve 2' }));
    expect(onBulkApprove).toHaveBeenCalledWith([101, 102]);
  });
});
