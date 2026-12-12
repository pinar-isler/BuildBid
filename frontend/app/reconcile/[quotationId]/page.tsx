"use client";

import React, { useEffect, useState } from "react";
import Link from "next/link";
import { useParams } from "next/navigation";
import { AlertTriangle, CheckCircle2 } from "lucide-react";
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
  const quotationId = params?.quotationId || "";

  const [vendorName, setVendorName] = useState<string>("");
  const [quotationCode, setQuotationCode] = useState<string>("");
  const [projectId, setProjectId] = useState<number | null>(null);
  const [items, setItems] = useState<ReconciliationItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [userRole, setUserRole] = useState<string | null>(null);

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
  }, [quotationId]);

  async function handleStatusUpdate(
    item: ReconciliationItem,
    nextStatus: "AutoMatched" | "DiscardedOrUncataloged"
  ) {
    if (!item.reconciliationRecordId) return;
    const action = nextStatus === "AutoMatched" ? "approve" : "discard";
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
  const pendingCount = items.filter((i) => i.status === "PendingReview").length;

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div>
          <h1 className="text-xl font-bold text-white">
            BOQ Reconciliation - {vendorName || `Quotation #${quotationId}`}</h1>
          <p className="text-xs text-slate-400 font-mono">{quotationCode}</p>
        </div>
        {projectId && (
          <Link
            href={`/workspace/${projectId}`}
            className="rounded-xl border border-slate-700 bg-slate-900 hover:bg-slate-800 px-4 py-2 text-xs font-semibold text-white transition"
          >
            &larr; Back to Workspace
          </Link>
        )}
      </div>

      <div className="bg-amber-50 border border-amber-200 p-4 rounded-lg flex items-center justify-between">
        <div className="flex items-center space-x-3">
          {pendingCount > 0 ? (
            <AlertTriangle className="text-amber-600" size={24} />
          ) : (
            <CheckCircle2 className="text-emerald-600" size={24} />
          )}
          <div>
            <h4 className="text-sm font-semibold text-amber-900">
              Reconciliation Summary ({quotationCode || quotationId})
            </h4>
            <p className="text-xs text-amber-700">
              {pendingCount > 0
                ? `${pendingCount} item(s) flagged for review. Confirm or discard matched line items below.`
                : "All extracted quotation lines have been reconciled against the Master BOQ."}
            </p>
          </div>
        </div>
        <span className="text-xs bg-amber-200 text-amber-900 font-bold px-3 py-1 rounded-full">
          {items.length} Total &bull; {pendingCount} Pending
        </span>
      </div>

      {error && (
        <div className="bg-red-50 border border-red-200 text-red-700 px-4 py-3 rounded-lg text-sm">
          {error}
        </div>
      )}

      <div className="bg-white border border-gray-200 rounded-lg shadow-sm overflow-hidden">
        <div className="px-6 py-4 border-b border-gray-200 bg-gray-50">
          <h3 className="font-semibold text-sm text-gray-800">Item Reconciliation Matches</h3>
        </div>

        {loading ? (
          <div className="p-8 text-center text-gray-500 text-sm">Loading reconciliation items...</div>
        ) : items.length === 0 ? (
          <div className="p-8 text-center text-gray-500 text-sm">
            No quotation items found for {quotationId}.
          </div>
        ) : (
          <table className="w-full text-sm text-left">
            <thead className="bg-gray-100 text-gray-600 uppercase text-xs">
              <tr>
                <th className="px-6 py-3">Vendor Raw Description</th>
                <th className="px-6 py-3">Matched Master BOQ Item</th>
                <th className="px-6 py-3">Confidence</th>
                <th className="px-6 py-3">Status</th>
                <th className="px-6 py-3 text-right">Actions</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-gray-200">
              {items.map((item) => (
                <tr key={item.id} className="hover:bg-gray-50 transition">
                  <td className="px-6 py-4 font-medium text-gray-900">
                    <span className="font-mono text-xs text-gray-400 mr-2">
                      {item.quoteItemCode}
                    </span>
                    {item.vendorDescription}
                  </td>
                  <td className="px-6 py-4 text-gray-700">{item.matchedBoq}</td>
                  <td className="px-6 py-4 font-mono font-semibold">
                    <span className={item.confidence < 68 ? "text-amber-600" : "text-emerald-600"}>
                      {item.confidence.toFixed(1)}%
                    </span>
                  </td>
                  <td className="px-6 py-4">
                    {item.status === "AutoMatched" ? (
                      <span className="bg-green-100 text-green-800 text-xs px-2.5 py-1 rounded-full font-semibold">
                        {item.isHumanVerified ? "Approved" : "Auto-Matched"}
                      </span>
                    ) : item.status === "DiscardedOrUncataloged" ? (
                      <span className="bg-gray-200 text-gray-800 text-xs px-2.5 py-1 rounded-full font-semibold">
                        Discarded
                      </span>
                    ) : (
                      <span className="bg-amber-100 text-amber-800 text-xs px-2.5 py-1 rounded-full font-semibold">
                        Pending Review
                      </span>
                    )}
                  </td>
                  <td className="px-6 py-4 text-right space-x-2">
                    <button
                      type="button"
                      disabled={!item.reconciliationRecordId || !canMutateReconciliation}
                      onClick={() => handleStatusUpdate(item, "AutoMatched")}
                      className="bg-emerald-600 disabled:opacity-40 text-white px-3 py-1.5 rounded text-xs hover:bg-emerald-700 transition"
                    >
                      Approve
                    </button>
                    <button
                      type="button"
                      disabled={!item.reconciliationRecordId || !canMutateReconciliation}
                      onClick={() => handleStatusUpdate(item, "DiscardedOrUncataloged")}
                      className="bg-gray-200 disabled:opacity-40 text-gray-700 px-3 py-1.5 rounded text-xs hover:bg-gray-300 transition"
                    >
                      Discard
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </div>
  );
}