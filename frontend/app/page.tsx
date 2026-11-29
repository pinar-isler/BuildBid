'use client';

import { useState, useEffect } from 'react';
import { useRouter } from 'next/navigation';
import Link from 'next/link';
import {
  SharedProject,
  getLocalProjects,
  saveLocalProjects,
} from '../lib/projectStore';

export default function LandownerHomePage() {
  const router = useRouter();
  const [projects, setProjects] = useState<SharedProject[]>([]);
  const [copiedId, setCopiedId] = useState<string | null>(null);

  const [isModalOpen, setIsModalOpen] = useState(false);
  const [title, setTitle] = useState('');
  const [location, setLocation] = useState('');
  const [description, setDescription] = useState('');
  const [creating, setCreating] = useState(false);

  useEffect(() => {
    const local = getLocalProjects();
    setProjects(local);

    const fetchProjects = async () => {
      try {
        const apiBase = process.env.NEXT_PUBLIC_API_URL || 'http://localhost:8080/api/v1';
        const res = await fetch(`${apiBase}/projects`);
        if (res.ok) {
          const data = await res.json();
          if (Array.isArray(data) && data.length > 0) {
            setProjects(data);
            saveLocalProjects(data);
          }
        }
      } catch {
        // Fallback to local projects if backend is offline
      }
    };
    fetchProjects();
  }, []);

  const handleCopyId = (id: string) => {
    navigator.clipboard.writeText(id);
    setCopiedId(id);
    setTimeout(() => setCopiedId(null), 2000);
  };

  const handleCreateNewBid = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!title.trim()) return;
    setCreating(true);

    let newProjectId = `PRJ-${Date.now()}`;

    try {
      const apiBase = process.env.NEXT_PUBLIC_API_URL || 'http://localhost:8080/api/v1';
      const res = await fetch(`${apiBase}/projects`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          id: newProjectId,
          title: title.trim(),
          location: location.trim() || 'İstanbul',
          description: description.trim(),
        }),
      });

      if (res.ok) {
        const created = await res.json();
        if (created?.id) newProjectId = String(created.id);
      }
    } catch {
      // Keep generated PRJ-... ID
    } finally {
      const newProject: SharedProject = {
        id: newProjectId,
        title: title.trim(),
        location: location.trim() || 'İstanbul',
        description: description.trim(),
        status: 'DRAFT',
        bidCount: 0,
        createdAt: new Date().toISOString().split('T')[0],
      };

      const updated = [newProject, ...projects];
      setProjects(updated);
      saveLocalProjects(updated);

      setCreating(false);
      setIsModalOpen(false);
      setTitle('');
      setLocation('');
      setDescription('');

      router.push(`/workspace/${newProjectId}`);
    }
  };

  return (
    <div className="space-y-8 text-slate-100">
      <div className="bg-slate-900 border border-slate-800 rounded-2xl p-6 flex flex-col sm:flex-row sm:items-center justify-between gap-4">
        <div>
          <h1 className="text-2xl font-bold text-white">Landowner Tender Dashboard</h1>
          <p className="text-sm text-slate-400 mt-1">
            Create a tender, share the Project ID with contractors, and compare incoming bids.
          </p>
        </div>

        <button
          onClick={() => setIsModalOpen(true)}
          className="inline-flex items-center justify-center gap-2 px-5 py-2.5 rounded-xl bg-amber-500 hover:bg-amber-400 text-slate-950 font-semibold text-sm transition shadow-lg shadow-amber-500/10"
        >
          <span className="text-lg leading-none">+</span>
          <span>Make New Bid</span>
        </button>
      </div>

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
                  onClick={() => handleCopyId(project.id)}
                  title="Click to copy Project ID for contractors"
                  className="px-2.5 py-1 text-xs font-mono rounded bg-slate-800 hover:bg-slate-700 text-amber-400 border border-slate-700 transition"
                >
                  {copiedId === project.id ? `Copied: ${project.id}` : `Project ID: ${project.id}`}
                </button>

                <span
                  className={`px-2.5 py-0.5 text-xs font-medium rounded-full ${
                    project.status === 'READY'
                      ? 'bg-emerald-500/15 text-emerald-400 border border-emerald-500/30'
                      : project.status === 'NEEDS_VERIFICATION'
                      ? 'bg-blue-500/15 text-blue-400 border border-blue-500/30'
                      : 'bg-amber-500/15 text-amber-400 border border-amber-500/30'
                  }`}
                >
                  {project.status.replace('_', ' ')}
                </span>
              </div>

              <h2 className="text-lg font-semibold text-white mt-3">{project.title}</h2>
              <p className="text-xs text-slate-400 mt-1">
                {project.location} • {project.bidCount} Contractor Quote(s) • Created {project.createdAt}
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
                  Tender / Project Title *
                </label>
                <input
                  type="text"
                  required
                  value={title}
                  onChange={(e) => setTitle(e.target.value)}
                  placeholder="e.g., Kadıköy Apartment Reconstruction Tender"
                  className="w-full px-3.5 py-2.5 rounded-lg bg-slate-950 border border-slate-800 text-sm text-white focus:outline-none focus:border-amber-500"
                />
              </div>

              <div>
                <label className="block text-xs font-medium text-slate-300 mb-1">
                  District / City
                </label>
                <input
                  type="text"
                  value={location}
                  onChange={(e) => setLocation(e.target.value)}
                  placeholder="e.g., Şile, İstanbul"
                  className="w-full px-3.5 py-2.5 rounded-lg bg-slate-950 border border-slate-800 text-sm text-white focus:outline-none focus:border-amber-500"
                />
              </div>

              <div>
                <label className="block text-xs font-medium text-slate-300 mb-1">
                  Scope Notes (Optional)
                </label>
                <textarea
                  rows={3}
                  value={description}
                  onChange={(e) => setDescription(e.target.value)}
                  placeholder="Turnkey construction contract (kat karşılığı / anahtar teslim)..."
                  className="w-full px-3.5 py-2.5 rounded-lg bg-slate-950 border border-slate-800 text-sm text-white focus:outline-none focus:border-amber-500"
                />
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
                  {creating ? 'Creating Tender...' : 'Create & Open Workspace →'}
                </button>
              </div>
            </form>
          </div>
        </div>
      )}
    </div>
  );
}