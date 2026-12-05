"use client";

import React, { useEffect, useState } from "react";
import { useParams } from "next/navigation";
import { AlertTriangle } from "lucide-react";
import { apiRequest } from "@/lib/api";

interface ReconciliationItem {
  id: string;
  vendorDescription: string;
  matchedBoq: string;
  confidence: number;
  status: "PENDING_REVIEW" | "HUMAN_APPROVED" | "OVERRIDDEN";
}

export default function ReconcilePage() {
  const params = useParams<{ quotationId: string }>();
  const quotationId = params?.quotationId || "QT-PENDING";

  const [items, setItems] = useState<ReconciliationItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let active = true;

    async function loadReconciliations() {
      try {
        setLoading(true);
        setError(null);
        const res = await apiRequest<{ items?: ReconciliationItem[] }>(
          `/api/v1/quotations/${quotationId}/reconciliations`
        );
        if (active) setItems(Array.isArray(res.items) ? res.items : []);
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
  }, [quotationId]);

  async function handleStatusUpdate(id: string, nextStatus: "HUMAN_APPROVED" | "OVERRIDDEN") {
    try {
      setError(null);
      await apiRequest(`/api/v1/reconciliations/${id}`, {
        method: "PUT",
        body: JSON.stringify({ matchStatus: nextStatus }),
      });

      setItems((prev) =>
        prev.map((item) => (item.id === id ? { ...item, status: nextStatus } : item))
      );
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to update reconciliation status.");
    }
  }

  return (
    <div className="space-y-6">
      <div className="bg-amber-50 border border-amber-200 p-4 rounded-lg flex items-center justify-between">
        <div className="flex items-center space-x-3">
          <AlertTriangle className="text-amber-600" size={24} />
          <div>
            <h4 className="text-sm font-semibold text-amber-900">
              Human-in-the-Loop Queue ({quotationId})
            </h4>
            <p className="text-xs text-amber-700">
              Review and confirm or override matched line items against the baseline BOQ.
            </p>
          </div>
        </div>
        <span className="text-xs bg-amber-200 text-amber-900 font-bold px-3 py-1 rounded-full">
          {items.length} Items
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
          <div className="p-8 text-center text-gray-500 text-sm">Loading reconciliation queue...</div>
        ) : items.length === 0 ? (
          <div className="p-8 text-center text-gray-500 text-sm">
            No items pending reconciliation for {quotationId}.
          </div>
        ) : (
          <table className="w-full text-sm text-left">
            <thead className="bg-gray-100 text-gray-600 uppercase text-xs">
              <tr>
                <th className="px-6 py-3">Vendor Raw Description</th>
                <th className="px-6 py-3">Matched Master BOQ Item</th>
                <th className="px-6 py-3">Confidence Score</th>
                <th className="px-6 py-3">Status</th>
                <th className="px-6 py-3 text-right">Actions</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-gray-200">
              {items.map((item) => (
                <tr key={item.id} className="hover:bg-gray-50 transition">
                  <td className="px-6 py-4 font-medium text-gray-900">{item.vendorDescription}</td>
                  <td className="px-6 py-4 text-gray-700">{item.matchedBoq}</td>
                  <td className="px-6 py-4 font-mono font-semibold">
                    <span className={item.confidence < 0.85 ? "text-amber-600" : "text-emerald-600"}>
                      {(item.confidence * 100).toFixed(2)}%
                    </span>
                  </td>
                  <td className="px-6 py-4">
                    {item.status === "HUMAN_APPROVED" ? (
                      <span className="bg-green-100 text-green-800 text-xs px-2.5 py-1 rounded-full font-semibold">
                        Approved
                      </span>
                    ) : item.status === "OVERRIDDEN" ? (
                      <span className="bg-blue-100 text-blue-800 text-xs px-2.5 py-1 rounded-full font-semibold">
                        Overridden
                      </span>
                    ) : (
                      <span className="bg-amber-100 text-amber-800 text-xs px-2.5 py-1 rounded-full font-semibold">
                        Pending Review
                      </span>
                    )}
                  </td>
                  <td className="px-6 py-4 text-right space-x-2">
                    {item.status !== "HUMAN_APPROVED" && (
                      <button
                        type="button"
                        onClick={() => handleStatusUpdate(item.id, "HUMAN_APPROVED")}
                        className="bg-emerald-600 text-white px-3 py-1.5 rounded text-xs hover:bg-emerald-700 transition"
                      >
                        Approve Match
                      </button>
                    )}
                    <button
                      type="button"
                      onClick={() => handleStatusUpdate(item.id, "OVERRIDDEN")}
                      className="bg-gray-200 text-gray-700 px-3 py-1.5 rounded text-xs hover:bg-gray-300 transition"
                    >
                      Override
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