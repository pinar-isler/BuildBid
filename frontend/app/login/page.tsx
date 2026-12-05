'use client';

import { useState } from 'react';
import { useRouter } from 'next/navigation';

type UserRole = 'LANDOWNER' | 'CONTRACTOR';

export default function LoginPage() {
  const router = useRouter();
  const [selectedRole, setSelectedRole] = useState<UserRole>('LANDOWNER');
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [loading, setLoading] = useState(false);

  const handleLogin = async (e: React.FormEvent) => {
    e.preventDefault();
    setLoading(true);

    try {
      // TODO: Swap with real Go Fiber endpoint once Pınar exposes /api/v1/auth/login
      // const res = await fetch(`${process.env.NEXT_PUBLIC_API_URL}/auth/login`, { ... });

      const mockUser = {
        name: selectedRole === 'LANDOWNER' ? 'Malek Mozayen' : 'Yıldız İnşaat A.Ş.',
        email: email || (selectedRole === 'LANDOWNER' ? 'landowner@buildbid.tr' : 'teklif@yildizinsaat.tr'),
        role: selectedRole,
      };

      // Set cookies so Next.js Edge Middleware can enforce role-based routing
      document.cookie = `buildbid_role=${selectedRole}; path=/; max-age=86400; SameSite=Lax`;
      document.cookie = `buildbid_user=${encodeURIComponent(JSON.stringify(mockUser))}; path=/; max-age=86400; SameSite=Lax`;

      if (selectedRole === 'LANDOWNER') {
        router.push('/');
      } else {
        router.push('/contractor');
      }
      router.refresh();
    } finally {
      setLoading(false);
    }
  };

  return (
    <div className="min-h-screen bg-slate-950 text-slate-100 flex items-center justify-center p-4">
      <div className="w-full max-w-md bg-slate-900 border border-slate-800 rounded-2xl p-8 shadow-xl">
        <div className="mb-6 text-center">
          <span className="inline-block px-3 py-1 text-xs font-semibold tracking-wider uppercase rounded-full bg-amber-500/10 text-amber-400 border border-amber-500/20 mb-3">
            BuildBid Procurement Portal
          </span>
          <h1 className="text-2xl font-bold text-white">Select Role & Sign In</h1>
          <p className="text-sm text-slate-400 mt-1">
            Verify your workspace role to continue
          </p>
        </div>

        {/* Role Selector Cards */}
        <div className="grid grid-cols-2 gap-3 mb-6">
          <button
            type="button"
            onClick={() => setSelectedRole('LANDOWNER')}
            className={`p-4 rounded-xl border text-left transition ${
              selectedRole === 'LANDOWNER'
                ? 'border-amber-500 bg-amber-500/10 text-white'
                : 'border-slate-800 bg-slate-950/50 text-slate-400 hover:border-slate-700'
            }`}
          >
            <div className="font-semibold text-sm">Landowner</div>
            <div className="text-xs text-slate-400 mt-1">
              Arsa Sahibi • Tapu & Bid Comparison
            </div>
          </button>

          <button
            type="button"
            onClick={() => setSelectedRole('CONTRACTOR')}
            className={`p-4 rounded-xl border text-left transition ${
              selectedRole === 'CONTRACTOR'
                ? 'border-blue-500 bg-blue-500/10 text-white'
                : 'border-slate-800 bg-slate-950/50 text-slate-400 hover:border-slate-700'
            }`}
          >
            <div className="font-semibold text-sm">Contractor</div>
            <div className="text-xs text-slate-400 mt-1">
              Müteahhit • Submit Tender Quote
            </div>
          </button>
        </div>

        <form onSubmit={handleLogin} className="space-y-4">
          <div>
            <label className="block text-xs font-medium text-slate-300 mb-1">
              Email Address
            </label>
            <input
              type="email"
              value={email}
              onChange={(e) => setEmail(e.target.value)}
              placeholder={
                selectedRole === 'LANDOWNER'
                  ? 'landowner@buildbid.tr'
                  : 'teklif@contractor.tr'
              }
              className="w-full px-3.5 py-2.5 rounded-lg bg-slate-950 border border-slate-800 text-sm text-white focus:outline-none focus:border-amber-500"
            />
          </div>

          <div>
            <label className="block text-xs font-medium text-slate-300 mb-1">
              Password
            </label>
            <input
              type="password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              placeholder="••••••••"
              className="w-full px-3.5 py-2.5 rounded-lg bg-slate-950 border border-slate-800 text-sm text-white focus:outline-none focus:border-amber-500"
            />
          </div>

          <button
            type="submit"
            disabled={loading}
            className="w-full py-2.5 px-4 rounded-lg bg-amber-500 hover:bg-amber-400 text-slate-950 font-semibold text-sm transition disabled:opacity-50"
          >
            {loading
              ? 'Verifying Role...'
              : `Continue as ${selectedRole === 'LANDOWNER' ? 'Landowner' : 'Contractor'}`}
          </button>
        </form>
      </div>
    </div>
  );
}