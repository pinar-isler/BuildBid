'use client';

import { useState } from 'react';
import { getLocalProjects } from '../../lib/projectStore';

interface InvitedTender {
  projectId: string;
  projectTitle: string;
  location: string;
  status: 'PENDING_BID' | 'SUBMITTED';
  uploadedFileName?: string;
}

export default function ContractorPortalPage() {
  const [projectIdInput, setProjectIdInput] = useState('');
  const [error, setError] = useState('');
  const [tenders, setTenders] = useState<InvitedTender[]>([
    {
      projectId: 'PRJ-1704829104',
      projectTitle: 'Şile Residential Complex — Kentsel Dönüşüm',
      location: 'Şile, İstanbul',
      status: 'PENDING_BID',
    },
  ]);

  const handleJoinTender = async (e: React.FormEvent) => {
    e.preventDefault();
    const cleanedId = projectIdInput.trim();
    if (!cleanedId) return;

    if (tenders.some((t) => t.projectId === cleanedId)) {
      setError('You have already joined this project.');
      return;
    }

    // 1. Check Go Fiber backend first, fallback to shared local project store
    let matchedTitle = '';
    let matchedLocation = 'İstanbul';

    try {
      const apiBase = process.env.NEXT_PUBLIC_API_URL || 'http://localhost:8080/api/v1';
      const res = await fetch(`${apiBase}/projects/${cleanedId}`);
      if (res.ok) {
        const proj = await res.json();
        matchedTitle = proj.title;
        matchedLocation = proj.location || 'İstanbul';
      }
    } catch {
      // Check shared local store created by Landowner view
    }

    if (!matchedTitle) {
      const localMatch = getLocalProjects().find((p) => p.id === cleanedId);
      if (!localMatch) {
        setError(`No tender found with Project ID "${cleanedId}". Verify the ID with the landowner.`);
        return;
      }
      matchedTitle = localMatch.title;
      matchedLocation = localMatch.location;
    }

    setError('');
    setTenders((prev) => [
      ...prev,
      {
        projectId: cleanedId,
        projectTitle: matchedTitle,
        location: matchedLocation,
        status: 'PENDING_BID',
      },
    ]);
    setProjectIdInput('');
  };

  const handleBidUpload = (projectId: string, file?: File) => {
    if (!file) return;

    setTenders((prev) =>
      prev.map((t) =>
        t.projectId === projectId
          ? { ...t, status: 'SUBMITTED', uploadedFileName: file.name }
          : t
      )
    );
  };

  return (
    <div className="space-y-8 text-slate-100">
      <div className="bg-slate-900 border border-slate-800 rounded-2xl p-6 flex flex-col md:flex-row md:items-center justify-between gap-4">
        <div>
          <h1 className="text-xl font-bold text-white">Contractor Bid Portal</h1>
          <p className="text-sm text-slate-400 mt-1">
            Enter the landowner&apos;s Project ID to link your account and submit your quotation.
          </p>
        </div>

        <form onSubmit={handleJoinTender} className="flex items-center gap-2">
          <input
            type="text"
            value={projectIdInput}
            onChange={(e) => setProjectIdInput(e.target.value)}
            placeholder="Project ID (e.g. PRJ-1704829104)"
            className="px-3.5 py-2 rounded-lg bg-slate-950 border border-slate-800 text-sm text-white font-mono focus:outline-none focus:border-blue-500"
          />
          <button
            type="submit"
            className="px-4 py-2 rounded-lg bg-blue-600 hover:bg-blue-500 text-white text-sm font-semibold transition"
          >
            Link Project
          </button>
        </form>
      </div>

      {error && (
        <div className="p-3 rounded-lg bg-red-500/10 border border-red-500/30 text-red-400 text-sm">
          {error}
        </div>
      )}

      <div className="grid gap-4">
        {tenders.map((tender) => (
          <div
            key={tender.projectId}
            className="bg-slate-900 border border-slate-800 rounded-xl p-6 flex flex-col md:flex-row md:items-center justify-between gap-4"
          >
            <div>
              <div className="flex items-center gap-2.5">
                <span className="px-2.5 py-0.5 text-xs font-mono rounded bg-slate-800 text-blue-400 border border-slate-700">
                  Project ID: {tender.projectId}
                </span>
                <span
                  className={`px-2.5 py-0.5 text-xs font-medium rounded-full ${
                    tender.status === 'SUBMITTED'
                      ? 'bg-emerald-500/15 text-emerald-400 border border-emerald-500/30'
                      : 'bg-amber-500/15 text-amber-400 border border-amber-500/30'
                  }`}
                >
                  {tender.status === 'SUBMITTED' ? 'Quotation Submitted' : 'Awaiting Quotation'}
                </span>
              </div>
              <h2 className="text-lg font-semibold text-white mt-2">{tender.projectTitle}</h2>
              <p className="text-xs text-slate-400 mt-0.5">{tender.location}</p>
              {tender.uploadedFileName && (
                <p className="text-xs text-emerald-400 mt-2">
                  Uploaded file: {tender.uploadedFileName}
                </p>
              )}
            </div>

            <div>
              <label className="cursor-pointer inline-flex items-center gap-2 px-4 py-2.5 rounded-lg bg-slate-800 hover:bg-slate-700 border border-slate-700 text-sm font-medium text-white transition">
                <span>{tender.status === 'SUBMITTED' ? 'Replace Quote PDF' : 'Upload Quote PDF'}</span>
                <input
                  type="file"
                  accept=".pdf,.xlsx,.xls"
                  className="hidden"
                  onChange={(e) => handleBidUpload(tender.projectId, e.target.files?.[0])}
                />
              </label>
            </div>
          </div>
        ))}
      </div>
    </div>
  );
}