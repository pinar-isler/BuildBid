'use client';

import { useCallback, useEffect, useState } from 'react';
import { useI18n } from '@/lib/i18n';

const API_BASE = process.env.NEXT_PUBLIC_API_URL || 'http://localhost:8080/api/v1';

interface AdminUser {
  id: number;
  full_name: string;
  email: string;
  role: 'ADMIN' | 'LANDOWNER' | 'CONTRACTOR';
  company_name?: string;
  is_active: boolean;
  last_login_at?: string;
}

interface AdminTender {
  id: number;
  project_id: string;
  title: string;
  client_name: string;
  currency: string;
  status: string;
}

interface SystemStats {
  total_users: number;
  active_users: number;
  total_tenders: number;
  total_quotations: number;
  total_reconciliations: number;
}

export default function AdminPage() {
  const { t: tr } = useI18n();
  const [tab, setTab] = useState<'users' | 'tenders' | 'system'>('users');
  const [users, setUsers] = useState<AdminUser[]>([]);
  const [tenders, setTenders] = useState<AdminTender[]>([]);
  const [stats, setStats] = useState<SystemStats | null>(null);
  const [searchQuery, setSearchQuery] = useState('');
  const [roleFilter, setRoleFilter] = useState('ALL');
  const [message, setMessage] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  const loadData = useCallback(async () => {
    setError(null);
    try {
      const params = new URLSearchParams();
      if (searchQuery.trim()) params.set('q', searchQuery.trim());
      if (roleFilter !== 'ALL') params.set('role', roleFilter);

      const [uRes, tRes, sRes] = await Promise.all([
        fetch(`${API_BASE}/admin/users?${params.toString()}`, { credentials: 'include' }),
        fetch(`${API_BASE}/admin/tenders`, { credentials: 'include' }),
        fetch(`${API_BASE}/admin/stats`, { credentials: 'include' }),
      ]);
      const [uJson, tJson, sJson] = await Promise.all([uRes.json(), tRes.json(), sRes.json()]);
      if (!uRes.ok || !tRes.ok || !sRes.ok) {
        setError(uJson?.error?.message || tJson?.error?.message || 'Unable to load admin data.');
        return;
      }
      setUsers(uJson.data || []);
      setTenders(tJson.data || []);
      setStats(sJson.data || null);
    } catch {
      setError('Failed to connect to admin endpoints.');
    }
  }, [searchQuery, roleFilter]);

  useEffect(() => {
    const timer = setTimeout(() => {
      void loadData();
    }, 250);
    return () => clearTimeout(timer);
  }, [loadData]);

  const handleRoleChange = async (userId: number, newRole: string) => {
    setBusy(true);
    setMessage(null);
    setError(null);
    try {
      const res = await fetch(`${API_BASE}/admin/users/${userId}/role`, {
        method: 'PATCH',
        headers: { 'Content-Type': 'application/json' },
        credentials: 'include',
        body: JSON.stringify({ role: newRole }),
      });
      const json = await res.json();
      if (!res.ok) {
        setError(json?.error?.message || 'Failed to update role.');
      } else {
        setMessage(tr('admin.roleUpdated'));
        await loadData();
      }
    } finally {
      setBusy(false);
    }
  };

  const handleStatusToggle = async (userId: number, isActive: boolean) => {
    setBusy(true);
    setMessage(null);
    setError(null);
    try {
      const res = await fetch(`${API_BASE}/admin/users/${userId}/status`, {
        method: 'PATCH',
        headers: { 'Content-Type': 'application/json' },
        credentials: 'include',
        body: JSON.stringify({ is_active: !isActive }),
      });
      const json = await res.json();
      if (!res.ok) {
        setError(json?.error?.message || 'Failed to update account status.');
      } else {
        setMessage(tr('admin.statusUpdated'));
        await loadData();
      }
    } finally {
      setBusy(false);
    }
  };

  const handleDeleteUser = async (userId: number) => {
    setBusy(true);
    setMessage(null);
    setError(null);
    try {
      const res = await fetch(`${API_BASE}/admin/users/${userId}`, {
        method: 'DELETE',
        credentials: 'include',
      });
      const json = await res.json();
      if (!res.ok) {
        setError(json?.error?.message || 'Failed to delete user.');
      } else {
        setMessage(tr('admin.userRemoved'));
        await loadData();
      }
    } finally {
      setBusy(false);
    }
  };

  const handleDeleteTender = async (tenderId: number) => {
    setBusy(true);
    setMessage(null);
    setError(null);
    try {
      const res = await fetch(`${API_BASE}/admin/tenders/${tenderId}`, {
        method: 'DELETE',
        credentials: 'include',
      });
      const json = await res.json();
      if (!res.ok) {
        setError(json?.error?.message || 'Failed to delete tender.');
      } else {
        setMessage(tr('admin.tenderDeleted'));
        await loadData();
      }
    } finally {
      setBusy(false);
    }
  };

  return (
    <main className="max-w-7xl mx-auto px-6 py-8 text-slate-100">
      <div className="mb-6 flex flex-wrap items-center justify-between gap-4">
        <div>
          <h1 className="text-2xl font-bold text-white">{tr('admin.title')}</h1>
          <p className="text-sm text-slate-400">{tr('admin.users')} · {tr('admin.tenders')} · {tr('admin.stats')}</p>
        </div>
        <div className="flex gap-2">
          {(['users', 'tenders', 'system'] as const).map((t) => (
            <button
              key={t}
              onClick={() => setTab(t)}
              className={`px-4 py-2 rounded-lg text-xs font-semibold uppercase tracking-wider ${
                tab === t ? 'bg-amber-500 text-slate-950' : 'bg-slate-800 text-slate-300 hover:bg-slate-700'
              }`}
            >
              {t === 'users' ? tr('admin.users') : t === 'tenders' ? tr('admin.tenders') : tr('admin.stats')}
            </button>
          ))}
        </div>
      </div>

      {message && (
        <div className="mb-4 rounded-lg border border-emerald-500/40 bg-emerald-500/10 px-4 py-2.5 text-sm text-emerald-300">
          {message}
        </div>
      )}
      {error && (
        <div className="mb-4 rounded-lg border border-red-500/40 bg-red-500/10 px-4 py-2.5 text-sm text-red-300">
          {error}
        </div>
      )}

      {tab === 'users' && (
        <section className="space-y-4">
          <div className="flex flex-wrap gap-3">
            <input
              type="text"
              value={searchQuery}
              onChange={(e) => setSearchQuery(e.target.value)}
              placeholder={tr('admin.searchUsers')}
              className="rounded-lg border border-slate-700 bg-slate-900 px-3.5 py-2 text-sm text-white"
            />
            <select
              value={roleFilter}
              onChange={(e) => setRoleFilter(e.target.value)}
              className="rounded-lg border border-slate-700 bg-slate-900 px-3.5 py-2 text-sm text-white"
            >
              <option value="ALL">{tr('common.all')}</option>
              <option value="ADMIN">{tr('role.ADMIN')}</option>
              <option value="LANDOWNER">{tr('role.LANDOWNER')}</option>
              <option value="CONTRACTOR">{tr('chat.roleContractor')}</option>
            </select>
          </div>

          <div className="overflow-x-auto rounded-xl border border-slate-800 bg-slate-900">
            <table className="w-full text-left text-sm">
              <thead className="border-b border-slate-800 text-xs uppercase text-slate-400">
                <tr>
                  <th className="px-4 py-3">{tr('admin.colUser')}</th>
                  <th className="px-4 py-3">{tr('admin.colEmail')}</th>
                  <th className="px-4 py-3">{tr('admin.colRole')}</th>
                  <th className="px-4 py-3">{tr('admin.colStatus')}</th>
                  <th className="px-4 py-3 text-right">{tr('admin.colActions')}</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-slate-800">
                {users.map((u) => (
                  <tr key={u.id}>
                    <td className="px-4 py-3 font-medium text-white">{u.full_name}</td>
                    <td className="px-4 py-3 text-slate-300">{u.email}</td>
                    <td className="px-4 py-3">
                      <select
                        disabled={busy}
                        value={u.role}
                        onChange={(e) => void handleRoleChange(u.id, e.target.value)}
                        className="rounded border border-slate-700 bg-slate-950 px-2 py-1 text-xs text-white"
                      >
                        <option value="ADMIN">{tr('role.ADMIN')}</option>
                        <option value="LANDOWNER">{tr('role.LANDOWNER')}</option>
                        <option value="CONTRACTOR">{tr('chat.roleContractor')}</option>
                      </select>
                    </td>
                    <td className="px-4 py-3">
                      <span
                        className={`rounded px-2 py-0.5 text-xs font-semibold ${
                          u.is_active ? 'bg-emerald-500/15 text-emerald-300' : 'bg-rose-500/15 text-rose-300'
                        }`}
                      >
                        {u.is_active ? tr('admin.active') : tr('admin.inactive')}
                      </span>
                    </td>
                    <td className="px-4 py-3 text-right space-x-2">
                      <button
                        disabled={busy}
                        onClick={() => void handleStatusToggle(u.id, u.is_active)}
                        className="rounded border border-slate-700 px-2.5 py-1 text-xs hover:bg-slate-800 disabled:opacity-50"
                      >
                        {u.is_active ? tr('admin.deactivate') : tr('admin.activate')}
                      </button>
                      <button
                        disabled={busy}
                        onClick={() => void handleDeleteUser(u.id)}
                        className="rounded border border-rose-500/40 px-2.5 py-1 text-xs text-rose-300 hover:bg-rose-500/10 disabled:opacity-50"
                      >
                        {tr('common.delete')}
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </section>
      )}

      {tab === 'tenders' && (
        <section className="overflow-x-auto rounded-xl border border-slate-800 bg-slate-900">
          <table className="w-full text-left text-sm">
            <thead className="border-b border-slate-800 text-xs uppercase text-slate-400">
              <tr>
                <th className="px-4 py-3">{tr('admin.colCode')}</th>
                <th className="px-4 py-3">{tr('admin.colTitle')}</th>
                <th className="px-4 py-3">{tr('admin.colClient')}</th>
                <th className="px-4 py-3">{tr('admin.colStatus')}</th>
                <th className="px-4 py-3 text-right">{tr('admin.colActions')}</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-800">
              {tenders.map((t) => (
                <tr key={t.id}>
                  <td className="px-4 py-3 font-mono text-amber-400">{t.project_id}</td>
                  <td className="px-4 py-3 text-white">{t.title}</td>
                  <td className="px-4 py-3 text-slate-300">{t.client_name}</td>
                  <td className="px-4 py-3 text-slate-300">{t.status}</td>
                  <td className="px-4 py-3 text-right">
                    <button
                      disabled={busy}
                      onClick={() => void handleDeleteTender(t.id)}
                      className="rounded border border-rose-500/40 px-2.5 py-1 text-xs text-rose-300 hover:bg-rose-500/10 disabled:opacity-50"
                    >
                      {tr('admin.deleteTender')}
                    </button>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </section>
      )}

      {tab === 'system' && stats && (
        <section className="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-5 gap-4">
          <div className="rounded-xl border border-slate-800 bg-slate-900 p-4">
            <div className="text-xs text-slate-400">{tr('admin.statTotalUsers')}</div>
            <div className="mt-1 text-2xl font-bold text-white">{stats.total_users}</div>
          </div>
          <div className="rounded-xl border border-slate-800 bg-slate-900 p-4">
            <div className="text-xs text-slate-400">{tr('admin.statActiveUsers')}</div>
            <div className="mt-1 text-2xl font-bold text-emerald-400">{stats.active_users}</div>
          </div>
          <div className="rounded-xl border border-slate-800 bg-slate-900 p-4">
            <div className="text-xs text-slate-400">{tr('admin.statTenders')}</div>
            <div className="mt-1 text-2xl font-bold text-amber-400">{stats.total_tenders}</div>
          </div>
          <div className="rounded-xl border border-slate-800 bg-slate-900 p-4">
            <div className="text-xs text-slate-400">{tr('admin.statQuotations')}</div>
            <div className="mt-1 text-2xl font-bold text-blue-400">{stats.total_quotations}</div>
          </div>
          <div className="rounded-xl border border-slate-800 bg-slate-900 p-4">
            <div className="text-xs text-slate-400">{tr('admin.statReconciliations')}</div>
            <div className="mt-1 text-2xl font-bold text-white">{stats.total_reconciliations}</div>
          </div>
        </section>
      )}
    </main>
  );
}