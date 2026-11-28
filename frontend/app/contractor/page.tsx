'use client';

import { useState } from 'react';

interface InvitedTender {
  projectId: string;
  inviteCode: string;
  projectTitle: string;
  location: string;
  status: 'PENDING_BID' | 'SUBMITTED';
  uploadedFileName?: string;
}

export default function ContractorPortalPage() {
  const [inviteCode, setInviteCode] = useState('');
  const [error, setError] = useState('');
  const [tenders, setTenders] = useState<InvitedTender[]>([
    {
      projectId: 'PRJ-1704829104',
      inviteCode: 'BB-8492',
      projectTitle: 'Şile Residential Complex — Kentsel Dönüşüm',
      location: 'Şile, İstanbul',
      status: 'PENDING_BID',
    },
  ]);

  const handleJoinTender = (e: React.FormEvent) => {
    e.preventDefault();
    const cleaned = inviteCode.trim().toUpperCase();
    if (!cleaned) return;

    if (tenders.some((t) => t.inviteCode === cleaned)) {
      setError('You have already joined this tender.');
      return;
    }

    // TODO: Connect to Go Fiber endpoint (e.g., POST /api/v1/projects/join)
    setError('');
    setTenders((prev) => [
      ...prev,
      {
        projectId: `PRJ-${Date.now()}`,
        inviteCode: cleaned,
        projectTitle: `Invited Tender (${cleaned})`,
        location: 'İstanbul',
        status: 'PENDING_BID',
      },
    ]);
    setInviteCode('');
  };

  const handleBidUpload = (projectId: string, file?: File) => {
    if (!file) return;

    // TODO: Send FormData to Pınar's quotation upload endpoint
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
      {/* Header & Invite Code Join Box */}
      <div className="bg-slate-900 border border-slate-800 rounded-2xl p-6 flex flex-col md:flex-row md:items-center justify-between gap-4">
        <div>
          <h1 className="text-xl font-bold text-white">Contractor Bid Portal</h1>
          <p className="text-sm text-slate-400 mt-1">
            Join an invited tender using the landowner&apos;s code and upload your quotation PDF.
          </p>
        </div>

        <form onSubmit={handleJoinTender} className="flex items-center gap-2">
          <input
            type="text"
            value={inviteCode}
            onChange={(e) => setInviteCode(e.target.value)}
            placeholder="Enter code (e.g. BB-9102)"
            className="px-3.5 py-2 rounded-lg bg-slate-950 border border-slate-800 text-sm text-white uppercase focus:outline-none focus:border-blue-500"
          />
          <button
            type="submit"
            className="px-4 py-2 rounded-lg bg-blue-600 hover:bg-blue-500 text-white text-sm font-semibold transition"
          >
            Join Tender
          </button>
        </form>
      </div>

      {error && (
        <div className="p-3 rounded-lg bg-red-500/10 border border-red-500/30 text-red-400 text-sm">
          {error}
        </div>
      )}

      {/* Invited Tenders List */}
      <div className="grid gap-4">
        {tenders.map((tender) => (
          <div
            key={tender.projectId}
            className="bg-slate-900 border border-slate-800 rounded-xl p-6 flex flex-col md:flex-row md:items-center justify-between gap-4"
          >
            <div>
              <div className="flex items-center gap-2.5">
                <span className="px-2 py-0.5 text-xs font-mono rounded bg-slate-800 text-slate-300">
                  {tender.inviteCode}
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