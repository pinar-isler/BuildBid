"use client";

import React, { useEffect, useRef, useState } from "react";
import { useParams } from "next/navigation";
import { UploadCloud, FileText, CheckCircle2, Clock } from "lucide-react";
import { apiRequest } from "@/lib/api";

interface DocumentRow {
  id: string;
  name: string;
  type: "BOQ" | "QUOTATION" | "TAPU";
  status: string;
  hash?: string;
  amount?: string;
}

export default function WorkspacePage() {
  const params = useParams<{ projectId: string }>();
  const projectId = params?.projectId || "PRJ-DRAFT";

  const [documents, setDocuments] = useState<DocumentRow[]>([]);
  const [statusMessage, setStatusMessage] = useState<string | null>(null);
  const [errorMessage, setErrorMessage] = useState<string | null>(null);
  const [uploading, setUploading] = useState(false);

  const referenceInputRef = useRef<HTMLInputElement | null>(null);
  const quoteInputRef = useRef<HTMLInputElement | null>(null);

  useEffect(() => {
    let active = true;

    async function loadWorkspace() {
      try {
        setErrorMessage(null);
        // Adjust path if your backend uses /api/projects/:projectId instead of /api/v1/...
        const data = await apiRequest<{ documents?: DocumentRow[] }>(
          `/api/v1/projects/${projectId}`
        );
        if (active && Array.isArray(data.documents)) {
          setDocuments(data.documents);
        }
      } catch {
        // Leave queue empty if project has no documents yet or endpoint is still being connected
        if (active) setDocuments([]);
      }
    }

    loadWorkspace();
    return () => {
      active = false;
    };
  }, [projectId]);

  async function handleFileUpload(file: File, category: "REFERENCE" | "QUOTATION") {
    try {
      setUploading(true);
      setErrorMessage(null);
      setStatusMessage(null);

      const formData = new FormData();
      formData.append("file", file);
      formData.append("category", category);

      const endpoint =
        category === "QUOTATION"
          ? `/api/v1/projects/${projectId}/quotations`
          : `/api/v1/projects/${projectId}/boq`;

      const res = await apiRequest<{ data?: DocumentRow; message?: string }>(endpoint, {
        method: "POST",
        body: formData,
      });

      setStatusMessage(res.message || `Uploaded ${file.name} successfully.`);

      if (res.data) {
        setDocuments((prev) => [res.data!, ...prev]);
      } else {
        setDocuments((prev) => [
          {
            id: `${Date.now()}`,
            name: file.name,
            type: category === "QUOTATION" ? "QUOTATION" : "BOQ",
            status: "UPLOADED",
          },
          ...prev,
        ]);
      }
    } catch (err) {
      setErrorMessage(err instanceof Error ? err.message : "File upload failed.");
    } finally {
      setUploading(false);
    }
  }

  return (
    <div className="space-y-6">
      {/* Hidden File Inputs */}
      <input
        ref={referenceInputRef}
        type="file"
        accept=".xlsx,.csv,.pdf,.png,.jpg,.jpeg"
        className="hidden"
        onChange={(e) => {
          const file = e.target.files?.[0];
          if (file) handleFileUpload(file, "REFERENCE");
          e.target.value = "";
        }}
      />
      <input
        ref={quoteInputRef}
        type="file"
        accept=".pdf,.xlsx,.csv,.png,.jpg,.jpeg"
        className="hidden"
        onChange={(e) => {
          const file = e.target.files?.[0];
          if (file) handleFileUpload(file, "QUOTATION");
          e.target.value = "";
        }}
      />

      {statusMessage && (
        <div className="bg-emerald-50 border border-emerald-200 text-emerald-800 px-4 py-3 rounded-lg text-sm">
          {statusMessage}
        </div>
      )}
      {errorMessage && (
        <div className="bg-red-50 border border-red-200 text-red-700 px-4 py-3 rounded-lg text-sm">
          {errorMessage}
        </div>
      )}

      {/* KPI Header Grid */}
      <div className="grid grid-cols-1 md:grid-cols-4 gap-4">
        <div className="bg-white p-4 border border-gray-200 rounded-lg shadow-sm">
          <p className="text-xs text-gray-500 uppercase font-semibold">Project Identifier</p>
          <p className="text-lg font-bold text-slate-800 mt-1">{projectId}</p>
        </div>
        <div className="bg-white p-4 border border-gray-200 rounded-lg shadow-sm">
          <p className="text-xs text-gray-500 uppercase font-semibold">Baseline Estimate</p>
          <p className="text-lg font-bold text-slate-800 mt-1">₺ 0.00</p>
        </div>
        <div className="bg-white p-4 border border-gray-200 rounded-lg shadow-sm">
          <p className="text-xs text-gray-500 uppercase font-semibold">Tender Status</p>
          <p className="text-sm font-semibold mt-1 flex items-center text-blue-600">
            <span className="w-2 h-2 rounded-full bg-blue-500 mr-2"></span>
            {uploading ? "Uploading..." : "Active Workspace"}
          </p>
        </div>
        <div className="bg-white p-4 border border-green-200 bg-green-50 rounded-lg shadow-sm">
          <p className="text-xs text-green-700 uppercase font-semibold">SHA-256 Cache Engine</p>
          <p className="text-sm font-bold mt-1 text-green-800">Ready</p>
        </div>
      </div>

      {/* Upload Dropzones */}
      <div className="grid grid-cols-1 md:grid-cols-2 gap-6">
        <div
          onClick={() => referenceInputRef.current?.click()}
          className="border-2 border-dashed border-gray-300 rounded-lg p-8 flex flex-col items-center justify-center bg-white hover:border-blue-500 transition cursor-pointer group"
        >
          <FileText className="text-gray-400 group-hover:text-blue-500 mb-3 transition" size={36} />
          <h3 className="font-semibold text-gray-700">Master BOQ or Title Deed Scan</h3>
          <p className="text-xs text-gray-500 mt-1">Upload project baseline Excel/CSV or Tapu PDF/Image</p>
          <button
            type="button"
            disabled={uploading}
            className="mt-4 bg-slate-800 text-white px-4 py-2 rounded text-sm hover:bg-slate-900 transition disabled:opacity-50"
          >
            Browse Files
          </button>
        </div>

        <div
          onClick={() => quoteInputRef.current?.click()}
          className="border-2 border-dashed border-blue-300 rounded-lg p-8 flex flex-col items-center justify-center bg-blue-50/50 hover:border-blue-500 transition cursor-pointer group"
        >
          <UploadCloud className="text-blue-500 mb-3 group-hover:scale-105 transition" size={36} />
          <h3 className="font-semibold text-blue-900">Subcontractor Proposal Packages</h3>
          <p className="text-xs text-blue-600 mt-1">Upload multi-vendor quote files for parsing</p>
          <button
            type="button"
            disabled={uploading}
            className="mt-4 bg-blue-600 text-white px-4 py-2 rounded text-sm hover:bg-blue-700 transition disabled:opacity-50"
          >
            Upload Quotations
          </button>
        </div>
      </div>

      {/* Ingested Document Queue Table */}
      <div className="bg-white border border-gray-200 rounded-lg shadow-sm overflow-hidden">
        <div className="px-6 py-4 border-b border-gray-200 bg-gray-50 flex justify-between items-center">
          <h3 className="font-semibold text-sm text-gray-800">Ingested Documents & Processing Queue</h3>
          <span className="text-xs bg-gray-200 px-2.5 py-1 rounded-full font-medium">
            {documents.length} Files Tracked
          </span>
        </div>

        {documents.length === 0 ? (
          <div className="p-8 text-center text-gray-500 text-sm">
            No documents ingested yet for {projectId}.
          </div>
        ) : (
          <table className="w-full text-sm text-left">
            <thead className="bg-gray-100 text-gray-600 uppercase text-xs">
              <tr>
                <th className="px-6 py-3">Document Name</th>
                <th className="px-6 py-3">Category</th>
                <th className="px-6 py-3">SHA-256 Hash</th>
                <th className="px-6 py-3">Status</th>
                <th className="px-6 py-3 text-right">Extracted Total</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-gray-200">
              {documents.map((doc) => (
                <tr key={doc.id} className="hover:bg-gray-50 transition">
                  <td className="px-6 py-4 font-medium text-gray-900 flex items-center">
                    <FileText size={16} className="text-blue-600 mr-2" />
                    {doc.name}
                  </td>
                  <td className="px-6 py-4">
                    <span className="bg-gray-100 text-gray-700 px-2 py-1 rounded text-xs">{doc.type}</span>
                  </td>
                  <td className="px-6 py-4 font-mono text-xs text-gray-500">{doc.hash || "—"}</td>
                  <td className="px-6 py-4">
                    {doc.status === "CACHED" || doc.status === "PARSED" ? (
                      <span className="flex items-center text-green-700 text-xs font-semibold">
                        <CheckCircle2 size={14} className="mr-1" /> {doc.status}
                      </span>
                    ) : (
                      <span className="flex items-center text-blue-700 text-xs font-semibold">
                        <Clock size={14} className="mr-1" /> {doc.status}
                      </span>
                    )}
                  </td>
                  <td className="px-6 py-4 text-right font-medium text-gray-900">{doc.amount || "—"}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </div>
  );
}