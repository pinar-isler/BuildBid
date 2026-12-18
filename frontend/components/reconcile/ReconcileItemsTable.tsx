'use client';

export interface ReconciliationItem {
  id: string;
  reconciliationRecordId: number | null;
  quoteItemCode: string;
  vendorDescription: string;
  matchedBoq: string;
  confidence: number;
  status: string;
  isHumanVerified: boolean;
}

interface ReconcileItemsTableProps {
  quotationId: string;
  items: ReconciliationItem[];
  loading: boolean;
  canMutateReconciliation: boolean;
  hasReconciledRecords: boolean;
  onStatusUpdate: (
    item: ReconciliationItem,
    nextStatus: 'HumanApproved' | 'DiscardedOrUncataloged'
  ) => void;
}

export function ReconcileItemsTable({
  quotationId,
  items,
  loading,
  canMutateReconciliation,
  hasReconciledRecords,
  onStatusUpdate,
}: ReconcileItemsTableProps) {
  return (
    <section className="rounded-2xl border border-slate-800 bg-slate-900 shadow-lg overflow-hidden">
      <div className="px-6 py-4 border-b border-slate-800 bg-slate-900/90 flex items-center justify-between">
        <h3 className="font-semibold text-sm text-white">Item Reconciliation Matches</h3>
        {!hasReconciledRecords && items.length > 0 && canMutateReconciliation && (
          <span className="text-xs text-amber-300">
            Click &ldquo;Run Fuzzy Match&rdquo; above to generate matches.
          </span>
        )}
      </div>

      {loading ? (
        <div className="p-8 text-center text-slate-400 text-sm">
          Loading reconciliation items...
        </div>
      ) : items.length === 0 ? (
        <div className="p-8 text-center text-slate-400 text-sm">
          No quotation items found for {quotationId}.
        </div>
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full text-sm text-left">
            <thead className="bg-slate-950/60 text-slate-400 uppercase text-xs border-b border-slate-800">
              <tr>
                <th className="px-6 py-3">Vendor Raw Description</th>
                <th className="px-6 py-3">Matched Master BOQ Item</th>
                <th className="px-6 py-3">Confidence</th>
                <th className="px-6 py-3">Status</th>
                <th className="px-6 py-3 text-right">Actions</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-800/70">
              {items.map((item) => (
                <tr key={item.id} className="hover:bg-slate-800/40 transition">
                  <td className="px-6 py-4 font-medium text-white">
                    <span className="font-mono text-xs text-slate-400 mr-2">
                      {item.quoteItemCode}
                    </span>
                    {item.vendorDescription}
                  </td>
                  <td className="px-6 py-4 text-slate-300">{item.matchedBoq}</td>
                  <td className="px-6 py-4 font-mono font-semibold">
                    <span
                      className={item.confidence < 68 ? 'text-amber-400' : 'text-emerald-400'}
                    >
                      {item.confidence.toFixed(1)}%
                    </span>
                  </td>
                  <td className="px-6 py-4">
                    {item.status === 'AutoMatched' ||
                    item.status === 'HumanApproved' ||
                    item.status === 'ManuallyOverridden' ? (
                      <span className="rounded-full bg-emerald-500/15 border border-emerald-500/30 text-emerald-300 text-xs px-2.5 py-1 font-semibold">
                        {item.status === 'ManuallyOverridden'
                          ? 'Overridden'
                          : item.isHumanVerified || item.status === 'HumanApproved'
                          ? 'Approved'
                          : 'Auto-Matched'}
                      </span>
                    ) : item.status === 'DiscardedOrUncataloged' ? (
                      <span className="rounded-full bg-slate-800 text-slate-300 text-xs px-2.5 py-1 font-semibold">
                        Discarded
                      </span>
                    ) : (
                      <span className="rounded-full bg-amber-500/15 border border-amber-500/30 text-amber-300 text-xs px-2.5 py-1 font-semibold">
                        Pending Review
                      </span>
                    )}
                  </td>
                  <td className="px-6 py-4 text-right space-x-2 whitespace-nowrap">
                    <button
                      type="button"
                      disabled={!item.reconciliationRecordId || !canMutateReconciliation}
                      onClick={() => onStatusUpdate(item, 'HumanApproved')}
                      className="rounded-lg bg-emerald-600 disabled:opacity-40 text-white px-3 py-1.5 text-xs font-semibold hover:bg-emerald-500 transition"
                    >
                      Approve
                    </button>
                    <button
                      type="button"
                      disabled={!item.reconciliationRecordId || !canMutateReconciliation}
                      onClick={() => onStatusUpdate(item, 'DiscardedOrUncataloged')}
                      className="rounded-lg border border-slate-700 bg-slate-800 disabled:opacity-40 text-slate-200 px-3 py-1.5 text-xs font-semibold hover:bg-slate-700 transition"
                    >
                      Discard
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </section>
  );
}
