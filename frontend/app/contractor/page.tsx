'use client';

import { useState } from 'react';
import { apiRequest } from '../../lib/api';

interface InvitedTender {
  id: number;
  projectNumber: string;
  projectTitle: string;
  clientName: string;
  currency: string;
  status: 'PENDING_BID' | 'SUBMITTED';
  uploadedFileName?: string;
}

export default function ContractorPortalPage() {
  const [projectNumberInput, setProjectNumberInput] = useState('');
  const [error, setError] = useState('');
  const [searching, setSearching] = useState(false);
  const [tenders, setTenders] = useState<InvitedTender[]>([]);

  const handleJoinTender = async (e: React.FormEvent) => {
    e.preventDefault();
    const cleanedCode = projectNumberInput.trim().toUpperCase();
    if (!cleanedCode) return;

    if (tenders.some((t) => t.projectNumber === cleanedCode)) {
      setError('You have already linked this Project Number.');
      return;
    }

    setSearching(true);
    setError('');

    try {
      const allProjects = await apiRequest<Record<string, unknown>[]>('/api/v1/projects');
      const match = Array.isArray(allProjects)
        ? allProjects.find(
            (p) =>
              String(p.project_id ?? p.ProjectID ?? '').toUpperCase() === cleanedCode
          )
        : undefined;

      if (!match) {
        setError(`No tender found with Project Number "${cleanedCode}". Check the code with the landowner.`);
        return;
      }

      setTenders((prev) => [
        {
          id: Number(match.id ?? match.ID ?? 0),
          projectNumber: String(match.project_id ?? match.ProjectID ?? cleanedCode),
          projectTitle: String(match.title ?? match.Title ?? 'Construction Tender'),
          clientName: String(match.client_name ?? match.ClientName ?? 'Landowner'),
          currency: String(match.currency ?? match.Currency ?? 'TRY'),
          status: 'PENDING_BID',
        },
        ...prev,
      ]);
      setProjectNumberInput('');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Could not verify Project Number');
    } finally {
      setSearching(false);
    }
  };

  const handleBidUpload = (projectNumber: string, file?: File) => {
    if (!file) return;

    setTenders((prev) =>
      prev.map((t) =>
        t.projectNumber === projectNumber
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
            Enter the landowner&apos;s unique Project Number to join the tender and upload your quote.
          </p>
        </div>

        <form onSubmit={handleJoinTender} className="flex items-center gap-2">
          <input
            type="text"
            value={projectNumberInput}
            onChange={(e) => setProjectNumberInput(e.target.value.toUpperCase())}
            placeholder="Project # (e.g. BB-2026-4819)"
            className="px-3.5 py-2 rounded-lg bg-slate-950 border border-slate-800 text-sm text-white font-mono uppercase focus:outline-none focus:border-blue-500"
          />
          <button
            type="submit"
            disabled={searching}
            className="px-4 py-2 rounded-lg bg-blue-600 hover:bg-blue-500 text-white text-sm font-semibold transition disabled:opacity-50"
          >
            {searching ? 'Checking...' : 'Join Tender'}
          </button>
        </form>
      </div>

      {error && (
        <div className="p-3 rounded-lg bg-red-500/10 border border-red-500/30 text-red-400 text-sm">
          {error}
        </div>
      )}

      {tenders.length === 0 ? (
        <div className="bg-slate-900/50 border border-dashed border-slate-800 rounded-2xl p-12 text-center text-sm text-slate-400">
          No linked tenders yet. Enter a unique Project Number above to participate.
        </div>
      ) : (
        <div className="grid gap-4">
          {tenders.map((tender) => (
            <div
              key={tender.projectNumber}
              className="bg-slate-900 border border-slate-800 rounded-xl p-6 flex flex-col md:flex-row md:items-center justify-between gap-4"
            >
              <div>
                <div className="flex items-center gap-2.5">
                  <span className="px-2.5 py-0.5 text-xs font-mono rounded bg-slate-800 text-blue-400 border border-slate-700">
                    Project #: {tender.projectNumber}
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
                <p className="text-xs text-slate-400 mt-0.5">
                  Client: {tender.clientName} • Currency: {tender.currency}
                </p>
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
                    onChange={(e) => handleBidUpload(tender.projectNumber, e.target.files?.[0])}
                  />
                </label>
              </div>
            </div>
          ))}
        </div>
      )}
    </div>
  );
}