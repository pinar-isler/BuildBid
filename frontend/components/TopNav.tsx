'use client';

import Link from 'next/link';
import { useParams, usePathname, useRouter } from 'next/navigation';
import { useEffect, useState } from 'react';

export default function TopNav() {
  const pathname = usePathname();
  const params = useParams();
  const router = useRouter();
  const [role, setRole] = useState<string | null>(null);
  const [activeProjectId, setActiveProjectId] = useState<string | null>(null);

  useEffect(() => {
    const match = document.cookie
      .split('; ')
      .find((row) => row.startsWith('buildbid_role='));
    if (match) setRole(match.split('=')[1]);

    if (params?.projectId) {
      const id = String(params.projectId);
      setActiveProjectId(id);
      localStorage.setItem('buildbid_active_project', id);
    } else {
      const saved = localStorage.getItem('buildbid_active_project');
      setActiveProjectId(saved || null);
    }
  }, [pathname, params]);

  if (pathname?.startsWith('/login')) {
    return null;
  }

  const handleLogout = () => {
    document.cookie = 'buildbid_role=; path=/; max-age=0';
    document.cookie = 'buildbid_user=; path=/; max-age=0';
    localStorage.removeItem('buildbid_active_project');
    router.push('/login');
    router.refresh();
  };

  const navLinks = activeProjectId
    ? [
        { href: `/workspace/${activeProjectId}`, label: '1. Workspace & Upload' },
        { href: `/title-deed-analysis/${activeProjectId}`, label: '2. Tapu Analysis' },
        { href: `/comparison-matrix/${activeProjectId}`, label: '3. Comparison Matrix' },
      ]
    : [];

  return (
    <header className="border-b border-slate-800 bg-slate-900/90 backdrop-blur px-6 py-3 sticky top-0 z-40">
      <div className="max-w-7xl mx-auto flex flex-wrap items-center justify-between gap-4">
        <div className="flex items-center gap-6">
          <Link href="/" className="text-lg font-bold text-white tracking-tight">
            Build<span className="text-amber-400">Bid</span>
          </Link>

          {role === 'LANDOWNER' && navLinks.length > 0 && (
            <nav className="hidden md:flex items-center gap-2">
              {navLinks.map((link) => {
                const active = pathname === link.href;
                return (
                  <Link
                    key={link.href}
                    href={link.href}
                    className={`px-3 py-1.5 rounded-lg text-xs font-medium transition ${
                      active
                        ? 'bg-amber-500/15 text-amber-400 border border-amber-500/30'
                        : 'text-slate-400 hover:text-white hover:bg-slate-800'
                    }`}
                  >
                    {link.label}
                  </Link>
                );
              })}
            </nav>
          )}
        </div>

        <div className="flex items-center gap-3">
          

          {role && (
            <>
              <span
                className={`px-2.5 py-1 rounded-md text-xs font-semibold ${
                  role === 'LANDOWNER'
                    ? 'bg-amber-500/15 text-amber-400 border border-amber-500/30'
                    : 'bg-blue-500/15 text-blue-400 border border-blue-500/30'
                }`}
              >
                {role === 'LANDOWNER' ? 'Landowner View' : 'Contractor View'}
              </span>
              <button
                onClick={handleLogout}
                className="text-xs text-slate-400 hover:text-white underline"
              >
                Switch Role
              </button>
            </>
          )}
        </div>
      </div>
    </header>
  );
}