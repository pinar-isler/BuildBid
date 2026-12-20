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
  const [editingId, setEditingId] = useState<number | null>(null);
  const [editCode, setEditCode] = useState('');
  const [editName, setEditName] = useState('');
  const [editUnit, setEditUnit] = useState('');
  const [editStock, setEditStock] = useState('');
  const [editPrice, setEditPrice] = useState('');
  const [editSavingId, setEditSavingId] = useState<number | null>(null);
  const [adjustingId, setAdjustingId] = useState<number | null>(null);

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

  const startEdit = (item: InventoryItem) => {
    setEditingId(item.id);
    setEditCode(item.item_code || '');
    setEditName(item.item_name || '');
    setEditUnit(item.unit || '');
    setEditStock(String(item.stock_quantity ?? 0));
    setEditPrice(String((item.unit_price ?? 0) / 100));
  };

  const cancelEdit = () => {
    setEditingId(null);
  };

  const handleSaveEdit = async (item: InventoryItem) => {
    if (!editName.trim()) {
      onNotify('Material name is required.', 'error');
      return;
    }
    if (!editUnit.trim()) {
      onNotify('Unit of measure is required.', 'error');
      return;
    }
    const parsedStock = Number(editStock);
    const parsedPrice = Number(editPrice);
    if (!Number.isFinite(parsedStock) || parsedStock < 0) {
      onNotify('Stock quantity must be a non-negative number.', 'error');
      return;
    }
    if (!Number.isFinite(parsedPrice) || parsedPrice < 0) {
      onNotify('Unit price must be a non-negative number.', 'error');
      return;
    }
    setEditSavingId(item.id);
    try {
      await apiRequest<InventoryItem>(`/contractor/inventory/${item.id}`, {
        method: 'PUT',
        body: JSON.stringify({
          item_code: editCode.trim(),
          item_name: editName.trim(),
          description: item.description || '',
          category: item.category || '',
          unit: editUnit.trim(),
          stock_quantity: parsedStock,
          unit_price: parsedPrice,
          currency: item.currency || 'TRY',
          is_available: item.is_available,
        }),
      });
      setEditingId(null);
      onNotify('Material updated.', 'success');
      await onRefresh();
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Failed to update material.', 'error');
    } finally {
      setEditSavingId(null);
    }
  };

  const handleAdjustStock = async (item: InventoryItem, delta: number) => {
    const nextQty = Math.max(0, Number(((item.stock_quantity ?? 0) + delta).toFixed(4)));
    setAdjustingId(item.id);
    try {
      await apiRequest<InventoryItem>(`/contractor/inventory/${item.id}`, {
        method: 'PUT',
        body: JSON.stringify({
          item_code: item.item_code || '',
          item_name: item.item_name,
          description: item.description || '',
          category: item.category || '',
          unit: item.unit,
          stock_quantity: nextQty,
          unit_price_minor: item.unit_price ?? 0,
          currency: item.currency || 'TRY',
          is_available: item.is_available,
        }),
      });
      await onRefresh();
    } catch (err) {
      onNotify(err instanceof Error ? err.message : 'Failed to update stock.', 'error');
    } finally {
      setAdjustingId(null);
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

      <form onSubmit={handleAddItem} className="grid grid-cols-1 sm:grid-cols-12 gap-2.5">
        <input
          type="text"
          value={invCode}
          onChange={(e) => setInvCode(e.target.value)}
          placeholder={t('contractor.codePlaceholder')}
          className="sm:col-span-2 rounded-xl border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white placeholder-slate-500 focus:border-blue-500 focus:outline-none"
        />
        <input
          type="text"
          required
          value={invName}
          onChange={(e) => setInvName(e.target.value)}
          placeholder={t('contractor.materialName')}
          className="sm:col-span-3 rounded-xl border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white placeholder-slate-500 focus:border-blue-500 focus:outline-none"
        />
        <input
          type="text"
          required
          value={invUnit}
          onChange={(e) => setInvUnit(e.target.value)}
          placeholder={t('contractor.unitPlaceholder')}
          className="sm:col-span-1 rounded-xl border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white placeholder-slate-500 focus:border-blue-500 focus:outline-none"
        />
        <input
          type="number"
          step="any"
          min="0"
          value={invStock}
          onChange={(e) => setInvStock(e.target.value)}
          placeholder={t('contractor.stockQty')}
          className="sm:col-span-2 rounded-xl border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white placeholder-slate-500 focus:border-blue-500 focus:outline-none"
        />
        <input
          type="number"
          step="any"
          min="0"
          value={invPrice}
          onChange={(e) => setInvPrice(e.target.value)}
          placeholder={`${t('common.price')} (${t('common.optional')})`}
          className="sm:col-span-2 rounded-xl border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white placeholder-slate-500 focus:border-blue-500 focus:outline-none"
        />
        <button
          type="submit"
          disabled={saving}
          aria-busy={saving || undefined}
          className="sm:col-span-2 inline-flex items-center justify-center rounded-xl bg-blue-600 hover:bg-blue-500 disabled:opacity-50 px-4 py-2 text-xs font-semibold text-white transition"
        >
          {saving ? <ButtonSpinner /> : t('contractor.addMaterial')}
        </button>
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
              {inventory.map((it) => {
                const isEditing = editingId === it.id;
                const isSavingRow = editSavingId === it.id;
                const isAdjusting = adjustingId === it.id;
                return (
                  <tr key={it.id}>
                    {isEditing ? (
                      <>
                        <td className="py-2 pr-2">
                          <input
                            type="text"
                            value={editCode}
                            onChange={(e) => setEditCode(e.target.value)}
                            className="w-24 rounded-lg border border-slate-700 bg-slate-950 px-2 py-1 text-xs font-mono text-amber-300 focus:border-blue-500 focus:outline-none"
                          />
                        </td>
                        <td className="py-2 pr-2">
                          <input
                            type="text"
                            required
                            value={editName}
                            onChange={(e) => setEditName(e.target.value)}
                            className="w-full min-w-[180px] rounded-lg border border-slate-700 bg-slate-950 px-2 py-1 text-xs text-white focus:border-blue-500 focus:outline-none"
                          />
                        </td>
                        <td className="py-2 pr-2">
                          <input
                            type="text"
                            required
                            value={editUnit}
                            onChange={(e) => setEditUnit(e.target.value)}
                            className="w-16 rounded-lg border border-slate-700 bg-slate-950 px-2 py-1 text-xs text-white focus:border-blue-500 focus:outline-none"
                          />
                        </td>
                        <td className="py-2 pr-2">
                          <input
                            type="number"
                            step="any"
                            min="0"
                            value={editStock}
                            onChange={(e) => setEditStock(e.target.value)}
                            className="w-20 rounded-lg border border-slate-700 bg-slate-950 px-2 py-1 text-xs text-white focus:border-blue-500 focus:outline-none"
                          />
                        </td>
                        <td className="py-2 pr-2">
                          <input
                            type="number"
                            step="any"
                            min="0"
                            value={editPrice}
                            onChange={(e) => setEditPrice(e.target.value)}
                            className="w-28 rounded-lg border border-slate-700 bg-slate-950 px-2 py-1 text-xs font-mono text-white focus:border-blue-500 focus:outline-none"
                          />
                        </td>
                        <td className="py-2 text-right whitespace-nowrap space-x-2">
                          <button
                            type="button"
                            disabled={isSavingRow}
                            onClick={() => void handleSaveEdit(it)}
                            className="text-emerald-400 hover:text-emerald-300 text-[11px] font-semibold hover:underline disabled:opacity-50"
                          >
                            {isSavingRow ? <ButtonSpinner /> : 'Save'}
                          </button>
                          <button
                            type="button"
                            disabled={isSavingRow}
                            onClick={cancelEdit}
                            className="text-slate-400 hover:text-slate-200 text-[11px] hover:underline disabled:opacity-50"
                          >
                            {t('common.cancel')}
                          </button>
                        </td>
                      </>
                    ) : (
                      <>
                        <td className="py-2 pr-3 font-mono text-amber-300">{it.item_code || '—'}</td>
                        <td className="py-2 pr-3 text-slate-100 font-medium">{it.item_name}</td>
                        <td className="py-2 pr-3 text-slate-400">{it.unit || '—'}</td>
                        <td className="py-2 pr-3 text-slate-300 whitespace-nowrap">
                          <div className="inline-flex items-center gap-1.5">
                            <button
                              type="button"
                              disabled={isAdjusting || (it.stock_quantity ?? 0) <= 0}
                              onClick={() => void handleAdjustStock(it, -1)}
                              aria-label="Decrease stock"
                              className="h-5 w-5 rounded border border-slate-700 bg-slate-800 hover:bg-slate-700 text-slate-200 text-[11px] leading-none disabled:opacity-40"
                            >
                              −
                            </button>
                            <span className="min-w-[2rem] text-center font-mono">
                              {it.stock_quantity ?? 0}
                            </span>
                            <button
                              type="button"
                              disabled={isAdjusting}
                              onClick={() => void handleAdjustStock(it, 1)}
                              aria-label="Increase stock"
                              className="h-5 w-5 rounded border border-slate-700 bg-slate-800 hover:bg-slate-700 text-slate-200 text-[11px] leading-none disabled:opacity-40"
                            >
                              +
                            </button>
                          </div>
                        </td>
                        <td className="py-2 pr-3 text-slate-300 font-mono">
                          {formatMoneyFromMinor(it.unit_price, it.currency || 'TRY')}
                        </td>
                        <td className="py-2 text-right whitespace-nowrap space-x-3">
                          <button
                            type="button"
                            onClick={() => startEdit(it)}
                            className="text-amber-400 hover:text-amber-300 text-[11px] font-medium hover:underline"
                          >
                            Edit
                          </button>
                          <button
                            type="button"
                            disabled={deletingId === it.id}
                            onClick={() => void handleDeleteItem(it.id)}
                            className="text-red-300 hover:text-red-200 text-[11px] hover:underline disabled:opacity-50"
                          >
                            {deletingId === it.id ? t('common.loading') : t('common.remove')}
                          </button>
                        </td>
                      </>
                    )}
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
    </Card>
  );
}
