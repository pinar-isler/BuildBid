"use client";

import React, { useEffect, useState } from "react";
import Link from "next/link";
import { useParams } from "next/navigation";
import { Download, Star } from "lucide-react";
import { apiRequest } from "@/lib/api";

interface VendorBidCell {
  quotation_id: number;
  vendor_name: string;
  quoted_unit_price: number;
  quantity: number;
  line_total: number;
  variance_percent: number;
  is_lowest: boolean;
  is_omitted: boolean;
}

interface ComparisonRow {
  master_boq_item_id: number;
  item_code: string;
  description: string;
  unit_of_measure: string;
  estimated_quantity: number;
  estimated_unit_price: number;
  baseline_line_total: number;
  vendor_bids: VendorBidCell[];
}

interface VendorSummary {
  quotation_id: number;
  vendor_name: string;
  total_evaluated_amount: number;
  variance_percent: number;
  omitted_item_count: number;
}

interface ComparisonMatrixResponse {
  project_id: number;
  project_title: string;
  currency: string;
  baseline_total: number;
  rows: ComparisonRow[];
  vendor_summaries: VendorSummary[];
}

function escapeCsvCell(value: string | number): string {
  const raw = String(value ?? "");
  const trimmed = raw.replace(/^ +/, "");
  const isPlainNumber = typeof value === "number" || /^-?\d+(?:\.\d+)?$/.test(raw.trim());
  const safe =
    !isPlainNumber &&
    trimmed.length > 0 &&
    ["=", "+", "-", "@", "\t", "\r"].includes(trimmed[0])
      ? `'${raw}`
      : raw;
  if (safe.includes(",") || safe.includes('"') || safe.includes("\n")) {
    return `"${safe.replace(/"/g, '""')}"`;
  }
  return safe;
}

export default function ComparisonMatrixPage() {
  const params = useParams<{ projectId: string }>();
  const projectId = params?.projectId || "";

  const [selectedDivision, setSelectedDivision] = useState("ALL");
  const [matrix, setMatrix] = useState<ComparisonMatrixResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let active = true;

    async function loadMatrix() {
      if (!projectId) return;
      try {
        setLoading(true);
        setError(null);
        const res = await apiRequest<ComparisonMatrixResponse>(
          `/api/v1/projects/${projectId}/comparison-matrix`
        );
        if (active) setMatrix(res);
      } catch (err) {
        if (active) {
          setMatrix(null);
          setError(err instanceof Error ? err.message : "Failed to load comparison matrix.");
        }
      } finally {
        if (active) setLoading(false);
      }
    }

    loadMatrix();
    return () => {
      active = false;
    };
  }, [projectId]);

  const allRows = matrix?.rows ?? [];
  const rows = allRows.filter((row) => {
    if (selectedDivision === "ALL") return true;
    const text = `${row.item_code} ${row.description}`.toLowerCase();
    if (selectedDivision === "CONCRETE") {
      return text.includes("concrete") || text.includes("formwork") || text.includes("cement");
    }
    if (selectedDivision === "STEEL") {
      return text.includes("steel") || text.includes("reinforcement");
    }
    return true;
  });

  const summaries = matrix?.vendor_summaries ?? [];
  const vendorNames =
    summaries.length > 0
      ? summaries.map((s) => s.vendor_name)
      : Array.from(new Set(allRows.flatMap((r) => r.vendor_bids.map((v) => v.vendor_name))));

  const currencySymbol = matrix?.currency === "USD" ? "$" : matrix?.currency === "EUR" ? "€" : "₺";

  const handleExportExcel = () => {
    if (!matrix || rows.length === 0) return;

    const lines: string[] = [];
    lines.push(
      [
        escapeCsvCell("Project"),
        escapeCsvCell(matrix.project_title || `Project #${projectId}`),
        escapeCsvCell("Currency"),
        escapeCsvCell(matrix.currency || "TRY"),
        escapeCsvCell("Baseline Total"),
        escapeCsvCell((matrix.baseline_total ?? 0).toFixed(2)),
      ].join(",")
    );
    lines.push("");

    if (summaries.length > 0) {
      lines.push("Vendor,Total Evaluated Amount,Variance vs Baseline (%),Omitted Items");
      for (const s of summaries) {
        lines.push(
          [
            escapeCsvCell(s.vendor_name),
            escapeCsvCell((s.total_evaluated_amount ?? 0).toFixed(2)),
            escapeCsvCell((s.variance_percent ?? 0).toFixed(2)),
            escapeCsvCell(s.omitted_item_count ?? 0),
          ].join(",")
        );
      }
      lines.push("");
    }

    const header = [
      "Item Code",
      "Description",
      "Unit",
      "Est. Qty",
      "Baseline Unit Price",
      "Baseline Total",
      ...vendorNames.flatMap((v) => [`${v} Unit Price`, `${v} Variance (%)`, `${v} Status`]),
    ];
    lines.push(header.map(escapeCsvCell).join(","));

    for (const row of rows) {
      const baseCols = [
        row.item_code,
        row.description,
        row.unit_of_measure,
        row.estimated_quantity,
        row.estimated_unit_price.toFixed(2),
        row.baseline_line_total.toFixed(2),
      ];

      const vendorCols = vendorNames.flatMap((vendor) => {
        const cell = row.vendor_bids.find((b) => b.vendor_name === vendor);
        if (!cell || cell.is_omitted) {
          return ["OMITTED", "", "Omitted"];
        }
        return [
          cell.quoted_unit_price.toFixed(2),
          cell.variance_percent.toFixed(2),
          cell.is_lowest ? "Lowest" : "Quoted",
        ];
      });

      lines.push([...baseCols, ...vendorCols].map(escapeCsvCell).join(","));
    }

    // UTF-8 BOM ensures Microsoft Excel renders Turkish characters and ₺ properly
    const csvContent = "\uFEFF" + lines.join("\r\n");
    const blob = new Blob([csvContent], { type: "text/csv;charset=utf-8;" });
    const url = URL.createObjectURL(blob);
    const link = document.createElement("a");
    const safeTitle = (matrix.project_title || `project-${projectId}`)
      .replace(/[^a-zA-Z0-9_-]+/g, "_")
      .replace(/^_|_$/g, "");
    link.href = url;
    link.download = `BuildBid_Comparison_Matrix_${safeTitle}.csv`;
    document.body.appendChild(link);
    link.click();
    document.body.removeChild(link);
    URL.revokeObjectURL(url);
  };

  const handleExportPdf = () => {
    if (!matrix || rows.length === 0) return;

    const printWindow = window.open("", "_blank", "width=1200,height=800");
    if (!printWindow) {
      window.print();
      return;
    }

    const summaryCardsHtml = summaries
      .map(
        (s) => `
        <div class="card">
          <div class="vendor">${s.vendor_name}</div>
          <div class="amount">${currencySymbol}${(s.total_evaluated_amount ?? 0).toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 })}</div>
          <div class="meta">${s.variance_percent > 0 ? `+${s.variance_percent.toFixed(2)}%` : `${s.variance_percent.toFixed(2)}%`} vs Baseline &bull; ${s.omitted_item_count} omitted</div>
        </div>`
      )
      .join("");

    const tableHeadersHtml = vendorNames.map((v) => `<th>${v}</th>`).join("");
    const tableRowsHtml = rows
      .map((row) => {
        const vendorCells = vendorNames
          .map((vendor) => {
            const cell = row.vendor_bids.find((v) => v.vendor_name === vendor);
            if (!cell || cell.is_omitted) {
              return `<td class="omitted">OMITTED</td>`;
            }
            const sign = cell.variance_percent > 0 ? `+${cell.variance_percent.toFixed(1)}%` : `${cell.variance_percent.toFixed(1)}%`;
            const lowestTag = cell.is_lowest ? ` <span class="lowest">★ Lowest</span>` : "";
            return `<td>${currencySymbol}${cell.quoted_unit_price.toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 })} <span class="var">(${sign})</span>${lowestTag}</td>`;
          })
          .join("");

        return `
          <tr>
            <td><strong>${row.item_code}</strong> ${row.description}</td>
            <td>${row.estimated_quantity} ${row.unit_of_measure}</td>
            <td>${currencySymbol}${row.estimated_unit_price.toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 })}</td>
            ${vendorCells}
          </tr>`;
      })
      .join("");

    printWindow.document.write(`
      <!DOCTYPE html>
      <html>
        <head>
          <meta charset="utf-8" />
          <title>BuildBid Comparison Matrix - ${matrix.project_title}</title>
          <style>
            @page { size: landscape; margin: 12mm; }
            body { font-family: Arial, Helvetica, sans-serif; color: #111827; margin: 0; padding: 16px; }
            h1 { font-size: 18px; margin: 0 0 4px; }
            .sub { font-size: 12px; color: #4b5563; margin-bottom: 14px; }
            .grid { display: flex; gap: 12px; margin-bottom: 16px; }
            .card { flex: 1; border: 1px solid #d1d5db; border-radius: 6px; padding: 10px 12px; background: #f9fafb; }
            .vendor { font-size: 11px; color: #4b5563; font-weight: bold; }
            .amount { font-size: 16px; font-weight: bold; margin: 4px 0; }
            .meta { font-size: 11px; color: #374151; }
            table { width: 100%; border-collapse: collapse; font-size: 11px; }
            th, td { border: 1px solid #d1d5db; padding: 6px 8px; text-align: left; }
            th { background: #f3f4f6; text-transform: uppercase; font-size: 10px; }
            .var { color: #6b7280; }
            .lowest { color: #059669; font-weight: bold; }
            .omitted { color: #dc2626; font-weight: bold; }
          </style>
        </head>
        <body>
          <h1>${matrix.project_title} — Deterministic Bid Comparison Matrix</h1>
          <div class="sub">Baseline Total: <strong>${currencySymbol}${(matrix.baseline_total ?? 0).toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 })}</strong> &bull; Filter: ${selectedDivision}</div>
          <div class="grid">${summaryCardsHtml}</div>
          <table>
            <thead>
              <tr>
                <th>BOQ Item</th>
                <th>Qty / Unit</th>
                <th>Baseline Unit</th>
                ${tableHeadersHtml}
              </tr>
            </thead>
            <tbody>${tableRowsHtml}</tbody>
          </table>
          <script>
            window.onload = function() { window.print(); };
          </script>
        </body>
      </html>
    `);
    printWindow.document.close();
  };

  return (
    <div className="space-y-6">
      <div className="flex flex-wrap justify-between items-center gap-4">
        <div>
          <h1 className="text-xl font-bold text-white">
            {matrix?.project_title || `Project #${projectId}`}
          </h1>
          <p className="text-xs text-slate-400">
            Baseline Total:{" "}
            <span className="font-mono font-semibold text-amber-400">
              {currencySymbol}
              {(matrix?.baseline_total ?? 0).toLocaleString(undefined, {
                minimumFractionDigits: 2,
                maximumFractionDigits: 2,
              })}
            </span>
          </p>
        </div>

        <Link
          href={`/workspace/${projectId}`}
          className="rounded-xl border border-slate-700 bg-slate-900 hover:bg-slate-800 px-4 py-2 text-xs font-semibold text-white transition"
        >
          &larr; Back to Workspace
        </Link>
      </div>

      {summaries.length > 0 && (
        <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
          {summaries.map((s) => (
            <div
              key={s.quotation_id}
              className="rounded-xl border border-slate-800 bg-slate-900 p-4 space-y-1.5"
            >
              <div className="text-xs font-semibold text-slate-400 truncate" title={s.vendor_name}>
                {s.vendor_name}
              </div>
              <div className="text-xl font-bold font-mono text-white">
                {currencySymbol}
                {(s.total_evaluated_amount ?? 0).toLocaleString(undefined, {
                  minimumFractionDigits: 2,
                  maximumFractionDigits: 2,
                })}
              </div>
              <div className="flex items-center justify-between text-xs">
                <span
                  className={
                    s.variance_percent <= 0
                      ? "text-emerald-400 font-semibold"
                      : "text-amber-400 font-semibold"
                  }
                >
                  {s.variance_percent > 0
                    ? `+${s.variance_percent.toFixed(2)}% vs Baseline`
                    : `${s.variance_percent.toFixed(2)}% vs Baseline`}
                </span>
                <span
                  className={
                    s.omitted_item_count > 0 ? "text-red-400 font-semibold" : "text-slate-400"
                  }
                >
                  {s.omitted_item_count} omitted
                </span>
              </div>
            </div>
          ))}
        </div>
      )}

      <div className="flex flex-col md:flex-row justify-between items-center gap-4">
        <div className="flex space-x-2">
          <button
            type="button"
            onClick={() => setSelectedDivision("ALL")}
            className={`px-4 py-2 rounded text-sm font-medium ${
              selectedDivision === "ALL" ? "bg-slate-900 text-white" : "bg-white border text-gray-600"
            }`}
          >
            All Divisions ({allRows.length})
          </button>
          <button
            type="button"
            onClick={() => setSelectedDivision("CONCRETE")}
            className={`px-4 py-2 rounded text-sm font-medium ${
              selectedDivision === "CONCRETE"
                ? "bg-slate-900 text-white"
                : "bg-white border text-gray-600"
            }`}
          >
            Concrete Works
          </button>
          <button
            type="button"
            onClick={() => setSelectedDivision("STEEL")}
            className={`px-4 py-2 rounded text-sm font-medium ${
              selectedDivision === "STEEL"
                ? "bg-slate-900 text-white"
                : "bg-white border text-gray-600"
            }`}
          >
            Steel Reinforcement
          </button>
        </div>

        <div className="flex space-x-2">
          <button
            type="button"
            onClick={handleExportExcel}
            disabled={rows.length === 0}
            className="bg-emerald-600 text-white px-4 py-2 rounded text-sm flex items-center hover:bg-emerald-700 transition disabled:opacity-50"
          >
            <Download size={14} className="mr-2" /> Export Excel
          </button>
          <button
            type="button"
            onClick={handleExportPdf}
            disabled={rows.length === 0}
            className="bg-red-600 text-white px-4 py-2 rounded text-sm flex items-center hover:bg-red-700 transition disabled:opacity-50"
          >
            <Download size={14} className="mr-2" /> Export PDF
          </button>
        </div>
      </div>

      <div className="bg-white border border-gray-200 rounded-lg shadow-sm overflow-x-auto">
        <div className="px-6 py-4 border-b border-gray-200 bg-gray-50 flex justify-between items-center">
          <h3 className="font-semibold text-sm text-gray-800">
            Deterministic Bid Comparison Matrix ({projectId})
          </h3>
          <span className="text-xs text-gray-500">Backend Deterministic Calculation</span>
        </div>

        {loading ? (
          <div className="p-8 text-center text-gray-500 text-sm">Loading comparison matrix...</div>
        ) : rows.length === 0 ? (
          <div className="p-8 text-center text-gray-500 text-sm">
            {error || "No comparison rows available yet for this project."}
          </div>
        ) : (
          <table className="w-full text-sm text-left text-gray-900">
            <thead className="bg-gray-100 text-gray-600 uppercase text-xs">
              <tr>
                <th className="px-6 py-3">BOQ Item</th>
                <th className="px-6 py-3">Qty / Unit</th>
                <th className="px-6 py-3">Baseline Unit</th>
                {vendorNames.map((vendor) => (
                  <th key={vendor} className="px-6 py-3">
                    {vendor}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody className="divide-y divide-gray-200 text-gray-900">
              {rows.map((row) => (
                <tr key={row.master_boq_item_id} className="hover:bg-gray-50 transition">
                  <td className="px-6 py-4 font-medium text-gray-900">
                    <span className="font-mono text-xs text-gray-500 mr-2">{row.item_code}</span>
                    {row.description}
                  </td>
                  <td className="px-6 py-4 font-mono text-xs text-gray-700">
                    {row.estimated_quantity} {row.unit_of_measure}
                  </td>
                  <td className="px-6 py-4 font-mono text-gray-900">
                    {currencySymbol}
                    {row.estimated_unit_price.toLocaleString(undefined, {
                      minimumFractionDigits: 2,
                      maximumFractionDigits: 2,
                    })}
                  </td>
                  {vendorNames.map((vendor) => {
                    const cell = row.vendor_bids.find((v) => v.vendor_name === vendor);
                    if (!cell || cell.is_omitted) {
                      return (
                        <td key={vendor} className="px-6 py-4 font-mono font-semibold text-red-600">
                          OMITTED
                        </td>
                      );
                    }
                    return (
                      <td key={vendor} className="px-6 py-4 font-mono text-gray-900">
                        <span className="font-semibold text-gray-900">
                          {currencySymbol}
                          {cell.quoted_unit_price.toLocaleString(undefined, {
                            minimumFractionDigits: 2,
                            maximumFractionDigits: 2,
                          })}
                        </span>
                        <span className="text-xs text-gray-500 ml-1">
                          ({cell.variance_percent > 0
                            ? `+${cell.variance_percent.toFixed(1)}%`
                            : `${cell.variance_percent.toFixed(1)}%`})
                        </span>
                        {cell.is_lowest && (
                          <span className="text-xs text-emerald-600 ml-2 font-bold inline-flex items-center">
                            <Star size={12} className="fill-emerald-600 mr-0.5" /> Lowest
                          </span>
                        )}
                      </td>
                    );
                  })}
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </div>
  );
}