'use client';

import { useState } from 'react';
import { ButtonSpinner, Card } from '@/components/ui';
import { apiRequest } from '@/lib/api';
import { formatMoneyFromMinor } from '@/lib/format';
import { useI18n } from '@/lib/i18n';

export interface InventoryItem {
  id: number;
  item_code: string;
  item_name: string;
  description: string;
  category: string;
  unit: string;
  stock_quantity: number;
  unit_price: number;
  currency: string;
  is_available: boolean;
}

interface ContractorInventoryPanelProps {
  inventory: InventoryItem[];
  loading: boolean;
  onRefresh: () => Promise<void>;
  onNotify: (msg: string, variant?: 'success' | 'error' | 'info') => void;
}

export function ContractorInventoryPanel({
  inventory,
  loading,
  onRefresh,
  onNotify,
}: ContractorInventoryPanelProps) {
  const { t } = useI18n();
  const [invCode, setInvCode] = useState('');
  const [invName, setInvName] = useState('');
  const [invUnit, setInvUnit] = useState('');
  const [invStock, setInvStock] = useState('');
  const [invPrice, setInvPrice] = useState('');
  const [saving, setSaving] = useState(false);
  const [importing, setImporting] = useState(false);
  const [deletingId, setDeletingId] = useState<number | null>(null);

  const handleAddItem = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!invName.trim()) {
      onNotify('Material name is required.', 'error');
      return;
    }
    if (!invUnit.trim()) {
      onNotify('Unit of measure is required.', 'error');
      return;
    }
    setSaving(true);
    try {
      await apiRequest<InventoryItem>('/contractor/inventory', {
        method: 'POST',
        body: JSON.stringify({
          item_code: invCode.trim(),
          item_name: invName.trim(),
          unit: invUnit.trim(),
          stock_quantity: Number(invStock) || 0,
          unit_price: Number(invPrice) || 0,
          currency: 'TRY',
          is_available: true,
        }),
      });
      setInvCode('');
      setInvName('');
      setInvUnit('');
      setInvStock('');
      setInvPrice('');
      onNotify('Material saved to your warehouse table.', 'success');
      await onRefresh();
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Failed to save material.', 'error');
    } finally {
      setSaving(false);
    }
  };

  const handleDeleteItem = async (id: number) => {
    setDeletingId(id);
    try {
      await apiRequest(`/contractor/inventory/${id}`, { method: 'DELETE' });
      onNotify('Material removed from warehouse table.', 'info');
      await onRefresh();
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Failed to delete material.', 'error');
    } finally {
      setDeletingId(null);
    }
  };

  const handleUploadCSV = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    setImporting(true);
    try {
      const fd = new FormData();
      fd.append('file', file);
      const res = await apiRequest<{ imported: number }>('/contractor/inventory/upload-csv', {
        method: 'POST',
        body: fd,
      });
      onNotify(`Imported ${res.imported} material row(s) from ${file.name}.`, 'success');
      await onRefresh();
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Failed to import CSV.', 'error');
    } finally {
      setImporting(false);
    }
  };

  return (
    <Card className="p-6 space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-slate-800 pb-4">
        <div>
          <h2 className="text-lg font-bold text-white">
            {t('contractor.inventory')} ({inventory.length})
          </h2>
          <p className="text-xs text-slate-400 mt-0.5">
            {t('contractor.inventorySubtitle')}
          </p>
        </div>
        <label className="inline-flex items-center gap-2 rounded-xl border border-slate-700 bg-slate-800 hover:bg-slate-700 px-3.5 py-2 text-xs font-semibold text-white cursor-pointer transition">
          {importing ? <ButtonSpinner /> : t('common.importCsv')}
          <input
            type="file"
            accept=".csv"
            disabled={importing}
            onChange={(e) => void handleUploadCSV(e)}
            className="hidden"
          />
        </label>
      </div>

      <form onSubmit={handleAddItem} className="grid grid-cols-1 sm:grid-cols-6 gap-2.5">
        <input
          type="text"
          value={invCode}
          onChange={(e) => setInvCode(e.target.value)}
          placeholder={t('contractor.codePlaceholder')}
          className="rounded-xl border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white placeholder-slate-500 focus:border-blue-500 focus:outline-none"
        />
        <input
          type="text"
          required
          value={invName}
          onChange={(e) => setInvName(e.target.value)}
          placeholder={t('contractor.materialName')}
          className="sm:col-span-2 rounded-xl border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white placeholder-slate-500 focus:border-blue-500 focus:outline-none"
        />
        <input
          type="text"
          required
          value={invUnit}
          onChange={(e) => setInvUnit(e.target.value)}
          placeholder={t('contractor.unitPlaceholder')}
          className="rounded-xl border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white placeholder-slate-500 focus:border-blue-500 focus:outline-none"
        />
        <input
          type="number"
          step="any"
          min="0"
          value={invStock}
          onChange={(e) => setInvStock(e.target.value)}
          placeholder={t('contractor.stockQty')}
          className="rounded-xl border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white placeholder-slate-500 focus:border-blue-500 focus:outline-none"
        />
        <button
          type="submit"
          disabled={saving}
          aria-busy={saving || undefined}
          className="inline-flex items-center justify-center rounded-xl bg-blue-600 hover:bg-blue-500 disabled:opacity-50 px-4 py-2 text-xs font-semibold text-white transition"
        >
          {saving ? <ButtonSpinner /> : t('contractor.addMaterial')}
        </button>
        <input
          type="number"
          step="any"
          min="0"
          value={invPrice}
          onChange={(e) => setInvPrice(e.target.value)}
          placeholder={`${t('common.price')} (${t('common.optional')})`}
          className="sm:col-span-2 rounded-xl border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white placeholder-slate-500 focus:border-blue-500 focus:outline-none"
        />
      </form>

      {loading ? (
        <p className="text-xs text-slate-400 py-3">{t('common.loading')}</p>
      ) : inventory.length === 0 ? (
        <p className="text-xs text-slate-500 py-3">
          {t('contractor.inventorySubtitle')}
        </p>
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full text-left text-xs">
            <thead>
              <tr className="border-b border-slate-800 text-slate-400">
                <th className="py-2 pr-3 font-medium">{t('common.code')}</th>
                <th className="py-2 pr-3 font-medium">{t('common.description')}</th>
                <th className="py-2 pr-3 font-medium">{t('common.unit')}</th>
                <th className="py-2 pr-3 font-medium">{t('contractor.stockQty')}</th>
                <th className="py-2 pr-3 font-medium">{t('common.price')}</th>
                <th className="py-2 pr-3 font-medium text-right">{t('common.actions')}</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-800/70">
              {inventory.map((it) => (
                <tr key={it.id}>
                  <td className="py-2 pr-3 font-mono text-amber-300">{it.item_code || '—'}</td>
                  <td className="py-2 pr-3 text-slate-100 font-medium">{it.item_name}</td>
                  <td className="py-2 pr-3 text-slate-400">{it.unit || '—'}</td>
                  <td className="py-2 pr-3 text-slate-300">{it.stock_quantity}</td>
                  <td className="py-2 pr-3 text-slate-300 font-mono">
                    {formatMoneyFromMinor(it.unit_price, it.currency || 'TRY')}
                  </td>
                  <td className="py-2 text-right">
                    <button
                      type="button"
                      disabled={deletingId === it.id}
                      onClick={() => void handleDeleteItem(it.id)}
                      className="text-red-300 hover:text-red-200 text-[11px] hover:underline disabled:opacity-50"
                    >
                      {deletingId === it.id ? t('common.loading') : t('common.remove')}
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Card>
  );
}
