'use client';

import { useState, useEffect } from 'react';
import { useRouter } from 'next/navigation';
import Link from 'next/link';
import { apiRequest } from '../lib/api';

interface ProjectRecord {
  id: number;
  project_id: string; // Unique shareable Project Number (e.g., BB-2026-4819)
  title: string;
  client_name: string;
  currency: string;
  status: string;
}

function normalizeProject(raw: Record<string, unknown>): ProjectRecord {
  return {
    id: Number(raw.id ?? raw.ID ?? 0),
    project_id: String(raw.project_id ?? raw.ProjectID ?? ''),
    title: String(raw.title ?? raw.Title ?? raw.project_id ?? raw.ProjectID ?? 'Untitled Tender'),
    client_name: String(raw.client_name ?? raw.ClientName ?? 'Landowner'),
    currency: String(raw.currency ?? raw.Currency ?? 'TRY'),
    status: String(raw.status ?? raw.Status ?? 'Draft'),
  };
}

function generateUniqueProjectNumber(existing: ProjectRecord[]): string {
  const existingCodes = new Set(existing.map((p) => p.project_id.toUpperCase()));
  const year = new Date().getFullYear();
  let candidate = '';

  do {
    const randomPart = Math.floor(1000 + Math.random() * 9000);
    candidate = `BB-${year}-${randomPart}`;
  } while (existingCodes.has(candidate));

  return candidate;
}

export default function LandownerHomePage() {
  const router = useRouter();
  const [projects, setProjects] = useState<ProjectRecord[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [copiedCode, setCopiedCode] = useState<string | null>(null);

  const [isModalOpen, setIsModalOpen] = useState(false);
  const [projectCode, setProjectCode] = useState('');
  const [title, setTitle] = useState('');
  const [clientName, setClientName] = useState('');
  const [currency, setCurrency] = useState('TRY');
  const [creating, setCreating] = useState(false);

  useEffect(() => {
    const loadProjects = async () => {
      try {
        const data = await apiRequest<Record<string, unknown>[]>('/api/v1/projects');
        setProjects(Array.isArray(data) ? data.map(normalizeProject) : []);
        setError(null);
      } catch (err) {
        setError(err instanceof Error ? err.message : 'Could not reach backend');
      } finally {
        setLoading(false);
      }
    };
    loadProjects();
  }, []);

  const openCreateModal = () => {
    setProjectCode(generateUniqueProjectNumber(projects));
    setIsModalOpen(true);
  };

  const handleCopyCode = (code: string) => {
    navigator.clipboard.writeText(code);
    setCopiedCode(code);
    setTimeout(() => setCopiedCode(null), 2000);
  };

  const handleCreateNewBid = async (e: React.FormEvent) => {
    e.preventDefault();
    const finalCode = projectCode.trim().toUpperCase();
    if (!finalCode || !title.trim() || !clientName.trim()) return;

    if (projects.some((p) => p.project_id.toUpperCase() === finalCode)) {
      setError(`Project number "${finalCode}" already exists. Generate a new one.`);
      return;
    }

    setCreating(true);
    setError(null);

    try {
      const createdRaw = await apiRequest<Record<string, unknown>>('/api/v1/projects', {
        method: 'POST',
        body: JSON.stringify({
          project_id: finalCode,
          title: title.trim(),
          client_name: clientName.trim(),
          currency,
        }),
      });

      const created = normalizeProject(createdRaw);
      setProjects((prev) => [created, ...prev]);
      localStorage.setItem('buildbid_active_project', String(created.id));

      setIsModalOpen(false);
      setProjectCode('');
      setTitle('');
      setClientName('');
      router.push(`/workspace/${created.id}`);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to create project');
    } finally {
      setCreating(false);
    }
  };

  return (
    <div className="space-y-8">
      <div className="bg-slate-900 border border-slate-800 rounded-2xl p-6 flex flex-col sm:flex-row sm:items-center justify-between gap-4">
        <div>
          <h1 className="text-2xl font-bold text-white">Landowner Tender Dashboard</h1>
          <p className="text-sm text-slate-400 mt-1">
            Each tender receives a unique Project Number to share with invited contractors.
          </p>
        </div>

        <button
          onClick={openCreateModal}
          className="inline-flex items-center justify-center gap-2 px-5 py-2.5 rounded-xl bg-amber-500 hover:bg-amber-400 text-slate-950 font-semibold text-sm transition"
        >
          <span className="text-lg leading-none">+</span>
          <span>Make New Bid</span>
        </button>
      </div>

      {error && (
        <div className="p-4 rounded-xl bg-red-500/10 border border-red-500/30 text-red-400 text-sm">
          Backend connection notice: {error}
        </div>
      )}

      {loading ? (
        <div className="text-sm text-slate-400">Loading projects from Go Fiber API...</div>
      ) : projects.length === 0 ? (
        <div className="bg-slate-900/50 border border-dashed border-slate-800 rounded-2xl p-12 text-center">
          <p className="text-slate-400 text-sm">No tenders created yet.</p>
          <button
            onClick={openCreateModal}
            className="mt-4 px-4 py-2 rounded-lg bg-amber-500 text-slate-950 text-xs font-semibold"
          >
            + Create Your First Bid Tender
          </button>
        </div>
      ) : (
        <div className="grid gap-4 md:grid-cols-2">
          {projects.map((project) => (
            <div
              key={project.id}
              className="bg-slate-900 border border-slate-800 hover:border-slate-700 rounded-xl p-6 flex flex-col justify-between gap-4 transition"
            >
              <div>
                <div className="flex items-center justify-between gap-2">
                  <button
                    type="button"
                    onClick={() => handleCopyCode(project.project_id)}
                    title="Click to copy Project Number for contractors"
                    className="px-2.5 py-1 text-xs font-mono rounded bg-slate-800 hover:bg-slate-700 text-amber-400 border border-slate-700 transition"
                  >
                    {copiedCode === project.project_id
                      ? `Copied: ${project.project_id}`
                      : `Project #: ${project.project_id}`}
                  </button>

                  <span className="px-2.5 py-0.5 text-xs font-medium rounded-full bg-slate-800 text-slate-300 border border-slate-700">
                    {project.status} • {project.currency}
                  </span>
                </div>

                <h2 className="text-lg font-semibold text-white mt-3">{project.title}</h2>
                <p className="text-xs text-slate-400 mt-1">
                  Client: {project.client_name} • Internal ID: #{project.id}
                </p>
              </div>

              <div className="flex items-center gap-2 pt-3 border-t border-slate-800/80">
                <Link
                  href={`/workspace/${project.id}`}
                  className="flex-1 text-center py-2 px-3 rounded-lg bg-slate-800 hover:bg-slate-700 text-xs font-semibold text-white transition"
                >
                  Open Workspace
                </Link>
                <Link
                  href={`/comparison-matrix/${project.id}`}
                  className="flex-1 text-center py-2 px-3 rounded-lg bg-amber-500/15 hover:bg-amber-500/25 border border-amber-500/30 text-xs font-semibold text-amber-400 transition"
                >
                  Comparison Matrix
                </Link>
              </div>
            </div>
          ))}
        </div>
      )}

      {isModalOpen && (
        <div className="fixed inset-0 z-50 bg-slate-950/80 backdrop-blur-sm flex items-center justify-center p-4">
          <div className="w-full max-w-lg bg-slate-900 border border-slate-800 rounded-2xl p-6 shadow-2xl">
            <div className="flex items-center justify-between mb-4">
              <h2 className="text-lg font-bold text-white">Create New Bid Tender</h2>
              <button
                onClick={() => setIsModalOpen(false)}
                className="text-slate-400 hover:text-white text-sm"
              >
                ✕
              </button>
            </div>

            <form onSubmit={handleCreateNewBid} className="space-y-4">
              <div>
                <label className="block text-xs font-medium text-slate-300 mb-1">
                  Unique Project Number (Share with Contractors) *
                </label>
                <div className="flex gap-2">
                  <input
                    type="text"
                    required
                    value={projectCode}
                    onChange={(e) => setProjectCode(e.target.value.toUpperCase())}
                    className="flex-1 px-3.5 py-2.5 rounded-lg bg-slate-950 border border-slate-800 text-sm font-mono text-amber-400 focus:outline-none focus:border-amber-500"
                  />
                  <button
                    type="button"
                    onClick={() => setProjectCode(generateUniqueProjectNumber(projects))}
                    className="px-3 py-2 rounded-lg bg-slate-800 hover:bg-slate-700 text-xs font-medium text-slate-200 border border-slate-700"
                  >
                    Regenerate
                  </button>
                </div>
              </div>

              <div>
                <label className="block text-xs font-medium text-slate-300 mb-1">
                  Project Title *
                </label>
                <input
                  type="text"
                  required
                  value={title}
                  onChange={(e) => setTitle(e.target.value)}
                  placeholder="e.g., Şile Residential Complex Reconstruction"
                  className="w-full px-3.5 py-2.5 rounded-lg bg-slate-950 border border-slate-800 text-sm text-white focus:outline-none focus:border-amber-500"
                />
              </div>

              <div>
                <label className="block text-xs font-medium text-slate-300 mb-1">
                  Landowner / Client Name *
                </label>
                <input
                  type="text"
                  required
                  value={clientName}
                  onChange={(e) => setClientName(e.target.value)}
                  placeholder="e.g., Malek Mozayen"
                  className="w-full px-3.5 py-2.5 rounded-lg bg-slate-950 border border-slate-800 text-sm text-white focus:outline-none focus:border-amber-500"
                />
              </div>

              <div>
                <label className="block text-xs font-medium text-slate-300 mb-1">
                  Base Currency
                </label>
                <select
                  value={currency}
                  onChange={(e) => setCurrency(e.target.value)}
                  className="w-full px-3.5 py-2.5 rounded-lg bg-slate-950 border border-slate-800 text-sm text-white focus:outline-none focus:border-amber-500"
                >
                  <option value="TRY">TRY (₺)</option>
                  <option value="USD">USD ($)</option>
                  <option value="EUR">EUR (€)</option>
                </select>
              </div>

              <div className="flex items-center justify-end gap-3 pt-2">
                <button
                  type="button"
                  onClick={() => setIsModalOpen(false)}
                  className="px-4 py-2 rounded-lg bg-slate-800 hover:bg-slate-700 text-xs font-medium text-slate-300"
                >
                  Cancel
                </button>
                <button
                  type="submit"
                  disabled={creating}
                  className="px-5 py-2 rounded-lg bg-amber-500 hover:bg-amber-400 text-slate-950 text-xs font-semibold transition disabled:opacity-50"
                >
                  {creating ? 'Creating...' : 'Create & Open Workspace →'}
                </button>
              </div>
            </form>
          </div>
        </div>
      )}
    </div>
  );
}