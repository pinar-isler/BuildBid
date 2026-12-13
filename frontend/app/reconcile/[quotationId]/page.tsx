"use client";

import React, { useEffect, useState } from "react";
import Link from "next/link";
import { useParams, useRouter } from "next/navigation";
import { AlertTriangle, CheckCircle2, Trash2 } from "lucide-react";
import { apiRequest } from "@/lib/api";

interface ReconciliationItem {
  id: string;
  reconciliationRecordId: number | null;
  quoteItemCode: string;
  vendorDescription: string;
  matchedBoq: string;
  confidence: number;
  status: string;
  isHumanVerified: boolean;
}

export default function ReconcilePage() {
  const params = useParams<{ quotationId: string }>();
  const router = useRouter();
  const quotationId = params?.quotationId || "";

  const [vendorName, setVendorName] = useState<string>("");
  const [quotationCode, setQuotationCode] = useState<string>("");
  const [projectId, setProjectId] = useState<number | null>(null);
  const [items, setItems] = useState<ReconciliationItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [infoMsg, setInfoMsg] = useState<string | null>(null);
  const [userRole, setUserRole] = useState<string | null>(null);
  const [rerunning, setRerunning] = useState(false);
  const [bulkLoading, setBulkLoading] = useState<"approve_all" | "discard_all" | null>(null);
  const [confirmRemove, setConfirmRemove] = useState(false);
  const [removing, setRemoving] = useState(false);
  const [reloadTick, setReloadTick] = useState(0);

  useEffect(() => {
    let active = true;

    async function loadReconciliations() {
      if (!quotationId) return;
      try {
        setLoading(true);
        setError(null);

        const qRes = await apiRequest<Record<string, unknown>>(
          `/api/v1/quotations/${quotationId}`
        );

        const projId = Number(qRes.procurement_project_id ?? qRes.ProcurementProjectID ?? 0);
        const qCode = String(qRes.quotation_id ?? qRes.QuotationID ?? quotationId);
        const vName = String(qRes.vendor_name ?? qRes.VendorName ?? "Vendor");

        const boqMap = new Map<number, string>();
        let currentRole = userRole;
        if (!currentRole) {
          try {
            const me = await apiRequest<{ role?: string }>("/api/v1/auth/me");
            currentRole = String(me?.role ?? "").toUpperCase() || null;
            if (active && currentRole) setUserRole(currentRole);
          } catch {}
        }
        if (projId > 0 && currentRole !== "CONTRACTOR") {
          try {
            const projRes = await apiRequest<Record<string, unknown>>(
              `/api/v1/projects/${projId}`
            );
            const boqList = (projRes.master_boq_items ?? projRes.MasterBOQItems) as
              | Record<string, unknown>[]
              | undefined;
            if (Array.isArray(boqList)) {
              for (const b of boqList) {
                const bId = Number(b.id ?? b.ID ?? 0);
                const bCode = String(b.item_code ?? b.ItemCode ?? "");
                const bDesc = String(b.description ?? b.Description ?? "");
                if (bId > 0) {
                  boqMap.set(bId, bCode ? `[${bCode}] ${bDesc}` : bDesc);
                }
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
              const masterBoqId = rec
                ? Number(rec.master_boq_item_id ?? rec.MasterBOQItemID ?? 0)
                : 0;
              const rawConf = rec
                ? Number(rec.confidence_score ?? rec.ConfidenceScore ?? 0)
                : 0;
              const normalizedConf = rawConf <= 1 ? rawConf * 100 : rawConf;
              const rawStatus = rec
                ? String(rec.match_status ?? rec.MatchStatus ?? "PendingReview")
                : "PendingReview";
              const verified = rec
                ? Boolean(rec.is_human_verified ?? rec.IsHumanVerified ?? false)
                : false;

              return {
                id: String(recId ?? qi.id ?? qi.ID ?? idx + 1),
                reconciliationRecordId: recId && recId > 0 ? recId : null,
                quoteItemCode: String(qi.quote_item_id ?? qi.QuoteItemID ?? `QI-${idx + 1}`),
                vendorDescription: String(qi.raw_description ?? qi.RawDescription ?? ""),
                matchedBoq:
                  masterBoqId > 0
                    ? boqMap.get(masterBoqId) ?? `Master BOQ #${masterBoqId}`
                    : "Unmatched / Discarded",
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
          setError(err instanceof Error ? err.message : "Could not load reconciliation items.");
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
    setError(null);
    setInfoMsg(null);
    try {
      await apiRequest(`/api/v1/quotations/${quotationId}/reconcile`, {
        method: "POST",
      });
      setInfoMsg("Fuzzy matching completed.");
      setReloadTick((t) => t + 1);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to run fuzzy match.");
    } finally {
      setRerunning(false);
    }
  }

  async function handleBulkAction(action: "approve_all" | "discard_all") {
    if (!quotationId) return;
    setBulkLoading(action);
    setError(null);
    setInfoMsg(null);
    try {
      await apiRequest(`/api/v1/quotations/${quotationId}/reconciliations/bulk`, {
        method: "POST",
        body: JSON.stringify({ action }),
      });
      const nextStatus = action === "approve_all" ? "HumanApproved" : "DiscardedOrUncataloged";
      setItems((prev) =>
        prev.map((row) =>
          row.reconciliationRecordId
            ? { ...row, status: nextStatus, isHumanVerified: true }
            : row
        )
      );
      setInfoMsg(
        action === "approve_all"
          ? "All matched items approved."
          : "All matched items discarded."
      );
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to update all items.");
    } finally {
      setBulkLoading(null);
    }
  }

  async function handleRemoveQuotation() {
    if (!quotationId) return;
    setRemoving(true);
    setError(null);
    try {
      await apiRequest(`/api/v1/quotations/${quotationId}`, {
        method: "DELETE",
      });
      router.push(projectId ? `/workspace/${projectId}` : "/");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to remove quotation.");
      setRemoving(false);
      setConfirmRemove(false);
    }
  }

  async function handleStatusUpdate(
    item: ReconciliationItem,
    nextStatus: "HumanApproved" | "DiscardedOrUncataloged"
  ) {
    if (!item.reconciliationRecordId) return;
    const action = nextStatus === "HumanApproved" ? "approve" : "discard";
    try {
      setError(null);
      await apiRequest(`/api/v1/reconciliations/${item.reconciliationRecordId}`, {
        method: "PATCH",
        body: JSON.stringify({ action }),
      });

      setItems((prev) =>
        prev.map((row) =>
          row.id === item.id
            ? { ...row, status: nextStatus, isHumanVerified: true }
            : row
        )
      );
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to update reconciliation status.");
    }
  }

  useEffect(() => {
    let active = true;
    async function loadRole() {
      try {
        const me = await apiRequest<{ role?: string; data?: { role?: string } }>("/api/v1/auth/me");
        const r = String(me?.role ?? me?.data?.role ?? "").toUpperCase();
        if (active && r) setUserRole(r);
      } catch {
        // Ignore; backend enforces 401/403 on mutations
      }
    }
    loadRole();
    return () => {
      active = false;
    };
  }, []);

  const canMutateReconciliation = userRole === "LANDOWNER" || userRole === "ADMIN";
  const pendingCount = items.filter(
    (i) =>
      i.status !== "AutoMatched" &&
      i.status !== "HumanApproved" &&
      i.status !== "ManuallyOverridden" &&
      i.status !== "DiscardedOrUncataloged"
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
                className="rounded-xl bg-amber-500 hover:bg-amber-400 disabled:opacity-50 px-4 py-2 text-xs font-semibold text-slate-950 transition"
              >
                {rerunning ? "Running Fuzzy Match..." : "Run Fuzzy Match"}
              </button>
              <button
                type="button"
                onClick={() => handleBulkAction("approve_all")}
                disabled={!hasReconciledRecords || bulkLoading !== null}
                className="rounded-xl bg-emerald-600 hover:bg-emerald-500 disabled:opacity-40 px-4 py-2 text-xs font-semibold text-white transition"
              >
                {bulkLoading === "approve_all" ? "Approving All..." : "Approve All"}
              </button>
              <button
                type="button"
                onClick={() => handleBulkAction("discard_all")}
                disabled={!hasReconciledRecords || bulkLoading !== null}
                className="rounded-xl border border-slate-700 bg-slate-800 hover:bg-slate-700 disabled:opacity-40 px-4 py-2 text-xs font-semibold text-slate-200 transition"
              >
                {bulkLoading === "discard_all" ? "Discarding All..." : "Discard All"}
              </button>
              {!confirmRemove ? (
                <button
                  type="button"
                  onClick={() => setConfirmRemove(true)}
                  className="inline-flex items-center gap-1.5 rounded-xl border border-red-500/40 bg-red-950/40 hover:bg-red-900/50 px-3.5 py-2 text-xs font-semibold text-red-200 transition"
                >
                  <Trash2 size={14} />
                  Remove Quotation
                </button>
              ) : (
                <div className="inline-flex items-center gap-2 rounded-xl border border-red-500/50 bg-red-950/70 px-3 py-1.5">
                  <span className="text-xs text-red-200">Delete quotation?</span>
                  <button
                    type="button"
                    onClick={handleRemoveQuotation}
                    disabled={removing}
                    className="rounded-lg bg-red-600 hover:bg-red-500 disabled:opacity-50 px-2.5 py-1 text-[11px] font-semibold text-white"
                  >
                    {removing ? "Deleting..." : "Confirm"}
                  </button>
                  <button
                    type="button"
                    onClick={() => setConfirmRemove(false)}
                    disabled={removing}
                    className="rounded-lg bg-slate-800 hover:bg-slate-700 px-2.5 py-1 text-[11px] text-slate-200"
                  >
                    Cancel
                  </button>
                </div>
              )}
            </>
          )}
          {projectId && (
            <Link
              href={`/workspace/${projectId}`}
              className="rounded-xl border border-slate-700 bg-slate-900 hover:bg-slate-800 px-4 py-2 text-xs font-semibold text-slate-200 transition"
            >
              &larr; Back to Workspace
            </Link>
          )}
        </div>
      </div>

      <div
        className={`rounded-2xl border p-4 flex flex-wrap items-center justify-between gap-4 ${
          pendingCount > 0
            ? "border-amber-500/30 bg-amber-950/30"
            : "border-emerald-500/30 bg-emerald-950/30"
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
                : "All extracted quotation lines have been reconciled against the Master BOQ."}
            </p>
          </div>
        </div>
        <span
          className={`text-xs font-bold px-3 py-1 rounded-full ${
            pendingCount > 0
              ? "bg-amber-500/20 text-amber-300 border border-amber-500/30"
              : "bg-emerald-500/20 text-emerald-300 border border-emerald-500/30"
          }`}
        >
          {items.length} Total &bull; {pendingCount} Pending
        </span>
      </div>

      {error && (
        <div className="rounded-xl border border-red-500/40 bg-red-950/50 px-4 py-3 text-sm text-red-200">
          {error}
        </div>
      )}

      {infoMsg && (
        <div className="rounded-xl border border-emerald-500/40 bg-emerald-950/50 px-4 py-3 text-sm text-emerald-200">
          {infoMsg}
        </div>
      )}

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
                        className={item.confidence < 68 ? "text-amber-400" : "text-emerald-400"}
                      >
                        {item.confidence.toFixed(1)}%
                      </span>
                    </td>
                    <td className="px-6 py-4">
                      {item.status === "AutoMatched" ||
                      item.status === "HumanApproved" ||
                      item.status === "ManuallyOverridden" ? (
                        <span className="rounded-full bg-emerald-500/15 border border-emerald-500/30 text-emerald-300 text-xs px-2.5 py-1 font-semibold">
                          {item.status === "ManuallyOverridden"
                            ? "Overridden"
                            : item.isHumanVerified || item.status === "HumanApproved"
                            ? "Approved"
                            : "Auto-Matched"}
                        </span>
                      ) : item.status === "DiscardedOrUncataloged" ? (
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
                        onClick={() => handleStatusUpdate(item, "HumanApproved")}
                        className="rounded-lg bg-emerald-600 disabled:opacity-40 text-white px-3 py-1.5 text-xs font-semibold hover:bg-emerald-500 transition"
                      >
                        Approve
                      </button>
                      <button
                        type="button"
                        disabled={!item.reconciliationRecordId || !canMutateReconciliation}
                        onClick={() => handleStatusUpdate(item, "DiscardedOrUncataloged")}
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
    </main>
  );
}
