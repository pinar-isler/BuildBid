import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { ContractorInventoryPanel } from '@/components/contractor/ContractorInventoryPanel';
import { I18nProvider } from '@/lib/i18n';

describe('ContractorInventoryPanel (INV-08 & INV-09)', () => {
  it('renders real total count across pages, triggers server search and pagination callbacks', () => {
    const onSearchChange = vi.fn();
    const onPageChange = vi.fn();
    const onChanged = vi.fn().mockResolvedValue(undefined);
    const onNotify = vi.fn();

    render(
      <I18nProvider>
        <ContractorInventoryPanel
          inventory={[
            {
              id: 1,
              item_code: 'MAT-001',
              item_name: 'C30 Concrete',
              description: 'Ready mix',
              category: 'Concrete',
              unit: 'm3',
              stock_quantity: 250,
              unit_price: 120000,
              currency: 'TRY',
              is_available: true,
            },
          ]}
          totalCount={155}
          page={1}
          totalPages={4}
          searchQuery=""
          onSearchChange={onSearchChange}
          onPageChange={onPageChange}
          loading={false}
          onRefresh={onChanged}
          onNotify={onNotify}
        />
      </I18nProvider>
    );

    expect(screen.getByText(/My Material Inventory \/ Warehouse \(155\)/)).toBeInTheDocument();
    expect(screen.getByText(/Page 1 of 4 \(155 total items\)/)).toBeInTheDocument();

    const searchInput = screen.getByPlaceholderText(/search all warehouse items/i);
    fireEvent.change(searchInput, { target: { value: 'C30' } });
    expect(onSearchChange).toHaveBeenCalledWith('C30');

    const nextBtn = screen.getByRole('button', { name: /next/i });
    fireEvent.click(nextBtn);
    expect(onPageChange).toHaveBeenCalledWith(2);
  });
});
