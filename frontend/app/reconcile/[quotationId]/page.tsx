'use client';

import React, { useEffect, useState } from 'react';
import Link from 'next/link';
import { useParams, useRouter } from 'next/navigation';
import { AlertTriangle, CheckCircle2, Trash2 } from 'lucide-react';
import {
  type ReconciliationItem,
  ReconcileItemsTable,
} from '@/components/reconcile/ReconcileItemsTable';
import { ButtonSpinner, ConfirmDialog, Toast, type ToastVariant } from '@/components/ui';
import { apiRequest } from '@/lib/api';
import { useI18n } from '@/lib/i18n';

export default function ReconcilePage() {
  const { t } = useI18n();
  const params = useParams<{ quotationId: string }>();
  const router = useRouter();
  const quotationId = params?.quotationId || '';

  const [vendorName, setVendorName] = useState('');
  const [quotationCode, setQuotationCode] = useState('');
  const [projectId, setProjectId] = useState<number | null>(null);
  const [items, setItems] = useState<ReconciliationItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [toast, setToast] = useState<{ message: string; variant: ToastVariant } | null>(null);
  const [userRole, setUserRole] = useState<string | null>(null);
  const [rerunning, setRerunning] = useState(false);
  const [bulkLoading, setBulkLoading] = useState<'approve_all' | 'discard_all' | null>(null);
  const [confirmRemove, setConfirmRemove] = useState(false);
  const [removing, setRemoving] = useState(false);
  const [reloadTick, setReloadTick] = useState(0);

  useEffect(() => {
    let active = true;
    async function loadReconciliations() {
      if (!quotationId) return;
      try {
        setLoading(true);
        const [qRes, meRes] = await Promise.all([
          apiRequest<Record<string, unknown>>(`/quotations/${quotationId}`),
          userRole
            ? Promise.resolve({ role: userRole })
            : apiRequest<{ role?: string }>('/auth/me').catch(() => null),
        ]);
        const projId = Number(qRes.procurement_project_id ?? qRes.ProcurementProjectID ?? 0);
        const qCode = String(qRes.quotation_id ?? qRes.QuotationID ?? quotationId);
        const vName = String(qRes.vendor_name ?? qRes.VendorName ?? 'Vendor');

        const boqMap = new Map<number, string>();
        const currentRole = String(meRes?.role ?? userRole ?? '').toUpperCase() || null;
        if (active && currentRole && currentRole !== userRole) {
          setUserRole(currentRole);
        }
        if (projId > 0 && currentRole !== 'CONTRACTOR') {
          try {
            const projRes = await apiRequest<Record<string, unknown>>(`/projects/${projId}`);
            const boqList = (projRes.master_boq_items ?? projRes.MasterBOQItems) as
              | Record<string, unknown>[]
              | undefined;
            if (Array.isArray(boqList)) {
              for (const b of boqList) {
                const bId = Number(b.id ?? b.ID ?? 0);
                const bCode = String(b.item_code ?? b.ItemCode ?? '');
                const bDesc = String(b.description ?? b.Description ?? '');
                if (bId > 0) boqMap.set(bId, bCode ? `[${bCode}] ${bDesc}` : bDesc);
              }
            }
          } catch {
            // Fallback to ID label if project lookup fails
          }
        }

        const qItems = (qRes.quotation_items ?? qRes.QuotationItems) as
          | Record<string, unknown>[]
          | undefined;

        const mapped: ReconciliationItem[] = Array.isArray(qItems)
          ? qItems.map((qi, idx) => {
              const rec = (qi.reconciliation_record ?? qi.ReconciliationRecord) as
                | Record<string, unknown>
                | undefined;
              const recId = rec ? Number(rec.id ?? rec.ID ?? 0) : null;
              const masterBoqId = rec ? Number(rec.master_boq_item_id ?? rec.MasterBOQItemID ?? 0) : 0;
              const rawConf = rec ? Number(rec.confidence_score ?? rec.ConfidenceScore ?? 0) : 0;
              const normalizedConf = rawConf <= 1 ? rawConf * 100 : rawConf;
              const rawStatus = rec
                ? String(rec.match_status ?? rec.MatchStatus ?? 'PendingReview')
                : 'PendingReview';
              const verified = rec
                ? Boolean(rec.is_human_verified ?? rec.IsHumanVerified ?? false)
                : false;

              return {
                id: String(recId ?? qi.id ?? qi.ID ?? idx + 1),
                reconciliationRecordId: recId && recId > 0 ? recId : null,
                quoteItemCode: String(qi.quote_item_id ?? qi.QuoteItemID ?? `QI-${idx + 1}`),
                vendorDescription: String(qi.raw_description ?? qi.RawDescription ?? ''),
                matchedBoq:
                  masterBoqId > 0
                    ? boqMap.get(masterBoqId) ?? `Master BOQ #${masterBoqId}`
                    : 'Unmatched / Discarded',
                confidence: normalizedConf,
                status: rawStatus,
                isHumanVerified: verified,
              };
            })
          : [];

        if (active) {
          setProjectId(projId > 0 ? projId : null);
          setQuotationCode(qCode);
          setVendorName(vName);
          setItems(mapped);
        }
      } catch (err) {
        if (active) {
          setItems([]);
          setToast({
            message: err instanceof Error ? err.message : 'Could not load reconciliation items.',
            variant: 'error',
          });
        }
      } finally {
        if (active) setLoading(false);
      }
    }

    loadReconciliations();
    return () => {
      active = false;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [quotationId, reloadTick]);

  async function handleRerunFuzzyMatch() {
    if (!quotationId) return;
    setRerunning(true);
    try {
      await apiRequest(`/quotations/${quotationId}/reconcile`, { method: 'POST' });
      setToast({ message: 'Smart matching completed.', variant: 'success' });
      setReloadTick((t) => t + 1);
    } catch (err) {
      setToast({
        message: err instanceof Error ? err.message : 'Failed to run smart match.',
        variant: 'error',
      });
    } finally {
      setRerunning(false);
    }
  }

  async function handleBulkAction(action: 'approve_all' | 'discard_all') {
    if (!quotationId) return;
    setBulkLoading(action);
    try {
      await apiRequest(`/quotations/${quotationId}/reconciliations/bulk`, {
        method: 'POST',
        body: JSON.stringify({ action }),
      });
      const nextStatus = action === 'approve_all' ? 'HumanApproved' : 'DiscardedOrUncataloged';
      setItems((prev) =>
        prev.map((row) =>
          row.reconciliationRecordId ? { ...row, status: nextStatus, isHumanVerified: true } : row
        )
      );
      setToast({
        message: action === 'approve_all' ? 'All matched items approved.' : 'All matched items discarded.',
        variant: 'success',
      });
    } catch (err) {
      setToast({
        message: err instanceof Error ? err.message : 'Failed to update all items.',
        variant: 'error',
      });
    } finally {
      setBulkLoading(null);
    }
  }

  async function handleRemoveQuotation() {
    if (!quotationId) return;
    setRemoving(true);
    try {
      await apiRequest(`/quotations/${quotationId}`, { method: 'DELETE' });
      router.push(projectId ? `/workspace/${projectId}` : '/');
    } catch (err) {
      setToast({
        message: err instanceof Error ? err.message : 'Failed to remove quotation.',
        variant: 'error',
      });
      setRemoving(false);
      setConfirmRemove(false);
    }
  }

  async function handleStatusUpdate(
    item: ReconciliationItem,
    nextStatus: 'HumanApproved' | 'DiscardedOrUncataloged'
  ) {
    if (!item.reconciliationRecordId) return;
    const action = nextStatus === 'HumanApproved' ? 'approve' : 'discard';
    try {
      await apiRequest(`/reconciliations/${item.reconciliationRecordId}`, {
        method: 'PATCH',
        body: JSON.stringify({ action }),
      });
      setItems((prev) =>
        prev.map((row) =>
          row.id === item.id ? { ...row, status: nextStatus, isHumanVerified: true } : row
        )
      );
    } catch (err) {
      setToast({
        message: err instanceof Error ? err.message : 'Failed to update reconciliation status.',
        variant: 'error',
      });
    }
  }

  const canMutateReconciliation = userRole === 'LANDOWNER' || userRole === 'ADMIN';
  const pendingCount = items.filter(
    (i) =>
      i.status !== 'AutoMatched' &&
      i.status !== 'HumanApproved' &&
      i.status !== 'ManuallyOverridden' &&
      i.status !== 'DiscardedOrUncataloged'
  ).length;
  const hasReconciledRecords = items.some((i) => i.reconciliationRecordId !== null);

  return (
    <main className="max-w-7xl mx-auto px-6 py-8 space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-4 border-b border-slate-800 pb-6">
        <div className="space-y-1">
          <p className="text-xs font-mono text-amber-400">{quotationCode}</p>
          <h1 className="text-2xl font-bold text-white">
            BOQ Reconciliation — {vendorName || `Quotation #${quotationId}`}
          </h1>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {canMutateReconciliation && (
            <>
              <button
                type="button"
                onClick={handleRerunFuzzyMatch}
                disabled={rerunning || bulkLoading !== null}
                aria-busy={rerunning || undefined}
                className="inline-flex items-center justify-center rounded-xl bg-amber-500 hover:bg-amber-400 disabled:opacity-50 px-4 py-2 text-xs font-semibold text-slate-950 transition"
              >
                {rerunning ? <ButtonSpinner /> : 'Run Smart Match'}
              </button>
              <button
                type="button"
                onClick={() => handleBulkAction('approve_all')}
                disabled={!hasReconciledRecords || bulkLoading !== null}
                aria-busy={bulkLoading === 'approve_all' || undefined}
                className="inline-flex items-center justify-center rounded-xl bg-emerald-600 hover:bg-emerald-500 disabled:opacity-40 px-4 py-2 text-xs font-semibold text-white transition"
              >
                {bulkLoading === 'approve_all' ? <ButtonSpinner /> : t('reconcile.approveAll')}
              </button>
              <button
                type="button"
                onClick={() => handleBulkAction('discard_all')}
                disabled={!hasReconciledRecords || bulkLoading !== null}
                className="rounded-xl border border-slate-700 bg-slate-800 hover:bg-slate-700 disabled:opacity-40 px-4 py-2 text-xs font-semibold text-slate-200 transition"
              >
                {bulkLoading === 'discard_all' ? t('common.loading') : t('reconcile.discardAll')}
              </button>
              <button
                type="button"
                onClick={() => setConfirmRemove(true)}
                className="inline-flex items-center gap-1.5 rounded-xl border border-red-500/40 bg-red-950/40 hover:bg-red-900/50 px-3.5 py-2 text-xs font-semibold text-red-200 transition"
              >
                <Trash2 size={14} />
                Remove Quotation
              </button>
            </>
          )}
          {projectId && (
            <Link
              href={`/workspace/${projectId}`}
              className="rounded-xl border border-slate-700 bg-slate-900 hover:bg-slate-800 px-4 py-2 text-xs font-semibold text-slate-200 transition"
            >
              &larr; {t('common.back')}
            </Link>
          )}
        </div>
      </div>

      <div
        className={`rounded-2xl border p-4 flex flex-wrap items-center justify-between gap-4 ${
          pendingCount > 0
            ? 'border-amber-500/30 bg-amber-950/30'
            : 'border-emerald-500/30 bg-emerald-950/30'
        }`}
      >
        <div className="flex items-center gap-3">
          {pendingCount > 0 ? (
            <AlertTriangle className="text-amber-400 shrink-0" size={22} />
          ) : (
            <CheckCircle2 className="text-emerald-400 shrink-0" size={22} />
          )}
          <div>
            <h4 className="text-sm font-semibold text-white">
              Reconciliation Summary ({quotationCode || quotationId})
            </h4>
            <p className="text-xs text-slate-300">
              {pendingCount > 0
                ? `${pendingCount} item(s) flagged for review. Approve, discard, or use Approve All / Discard All.`
                : 'All extracted quotation lines have been reconciled against the Master BOQ.'}
            </p>
          </div>
        </div>
        <span
          className={`text-xs font-bold px-3 py-1 rounded-full ${
            pendingCount > 0
              ? 'bg-amber-500/20 text-amber-300 border border-amber-500/30'
              : 'bg-emerald-500/20 text-emerald-300 border border-emerald-500/30'
          }`}
        >
          {items.length} Total &bull; {pendingCount} Pending
        </span>
      </div>

      <ReconcileItemsTable
        quotationId={quotationId}
        items={items}
        loading={loading}
        canMutateReconciliation={canMutateReconciliation}
        hasReconciledRecords={hasReconciledRecords}
        onStatusUpdate={handleStatusUpdate}
      />

      <ConfirmDialog
        open={confirmRemove}
        title="Remove Quotation"
        description={`Delete quotation "${vendorName || quotationCode}" and all its reconciliation records?`}
        confirmLabel="Remove"
        busy={removing}
        onConfirm={handleRemoveQuotation}
        onCancel={() => setConfirmRemove(false)}
      />

      <Toast
        message={toast?.message ?? null}
        variant={toast?.variant ?? 'info'}
        onDismiss={() => setToast(null)}
      />
    </main>
  );
}
