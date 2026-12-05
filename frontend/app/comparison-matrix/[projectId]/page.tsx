"use client";

import React, { useEffect, useState } from "react";
import { useParams } from "next/navigation";
import { Download, Star } from "lucide-react";
import { apiRequest } from "@/lib/api";

interface VendorCell {
  vendorName: string;
  vendorUnitPrice: number | null;
  variancePercentage?: number | null;
  isLowestRate?: boolean;
  isOmitted?: boolean;
}

interface MatrixRow {
  boqItemCode: string;
  description: string;
  division?: string;
  baselineUnitPrice: number;
  vendors: VendorCell[];
}

interface MatrixResponse {
  projectId: string;
  vendorNames?: string[];
  rows?: MatrixRow[];
}

export default function ComparisonMatrixPage() {
  const params = useParams<{ projectId: string }>();
  const projectId = params?.projectId || "PRJ-DRAFT";

  const [selectedDivision, setSelectedDivision] = useState("ALL");
  const [matrix, setMatrix] = useState<MatrixResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let active = true;

    async function loadMatrix() {
      try {
        setLoading(true);
        setError(null);
        const query =
          selectedDivision === "ALL" ? "" : `?division=${encodeURIComponent(selectedDivision)}`;
        const res = await apiRequest<MatrixResponse>(
          `/api/v1/projects/${projectId}/matrix${query}`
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
  }, [projectId, selectedDivision]);

  const rows = matrix?.rows ?? [];
  const vendorNames =
    matrix?.vendorNames ??
    Array.from(new Set(rows.flatMap((r) => r.vendors.map((v) => v.vendorName))));

  return (
    <div className="space-y-6">
      <div className="flex flex-col md:flex-row justify-between items-center gap-4">
        <div className="flex space-x-2">
          <button
            type="button"
            onClick={() => setSelectedDivision("ALL")}
            className={`px-4 py-2 rounded text-sm font-medium ${
              selectedDivision === "ALL" ? "bg-slate-900 text-white" : "bg-white border text-gray-600"
            }`}
          >
            All Divisions
          </button>
          <button
            type="button"
            onClick={() => setSelectedDivision("CONCRETE")}
            className={`px-4 py-2 rounded text-sm font-medium ${
              selectedDivision === "CONCRETE" ? "bg-slate-900 text-white" : "bg-white border text-gray-600"
            }`}
          >
            Concrete Works
          </button>
          <button
            type="button"
            onClick={() => setSelectedDivision("STEEL")}
            className={`px-4 py-2 rounded text-sm font-medium ${
              selectedDivision === "STEEL" ? "bg-slate-900 text-white" : "bg-white border text-gray-600"
            }`}
          >
            Steel Reinforcement
          </button>
        </div>

        <div className="flex space-x-2">
          <button
            type="button"
            disabled={rows.length === 0}
            className="bg-emerald-600 text-white px-4 py-2 rounded text-sm flex items-center hover:bg-emerald-700 transition disabled:opacity-50"
          >
            <Download size={14} className="mr-2" /> Export Excel
          </button>
          <button
            type="button"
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
          <table className="w-full text-sm text-left">
            <thead className="bg-gray-100 text-gray-600 uppercase text-xs">
              <tr>
                <th className="px-6 py-3">BOQ Item</th>
                <th className="px-6 py-3">Baseline Est.</th>
                {vendorNames.map((vendor) => (
                  <th key={vendor} className="px-6 py-3">
                    {vendor}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody className="divide-y divide-gray-200">
              {rows.map((row) => (
                <tr key={row.boqItemCode} className="hover:bg-gray-50 transition">
                  <td className="px-6 py-4 font-medium text-gray-900">
                    {row.boqItemCode}: {row.description}
                  </td>
                  <td className="px-6 py-4 font-mono">₺{row.baselineUnitPrice.toFixed(2)}</td>
                  {vendorNames.map((vendor) => {
                    const cell = row.vendors.find((v) => v.vendorName === vendor);
                    if (!cell || cell.isOmitted || cell.vendorUnitPrice === null) {
                      return (
                        <td key={vendor} className="px-6 py-4 font-mono font-semibold text-red-600">
                          OMITTED
                        </td>
                      );
                    }
                    return (
                      <td key={vendor} className="px-6 py-4 font-mono">
                        <span>₺{cell.vendorUnitPrice.toFixed(2)}</span>
                        {typeof cell.variancePercentage === "number" && (
                          <span className="text-xs text-gray-500 ml-1">
                            ({cell.variancePercentage > 0 ? `+${cell.variancePercentage.toFixed(1)}%` : `${cell.variancePercentage.toFixed(1)}%`})
                          </span>
                        )}
                        {cell.isLowestRate && (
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