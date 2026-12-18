'use client';

import { useCallback, useEffect, useState } from 'react';
import { Building2, Check, ImagePlus, Star, Trash2, User } from 'lucide-react';
import { apiRequest } from '@/lib/api';

interface UserCompany {
  id: number;
  name: string;
  logo_url?: string;
  is_default: boolean;
}

interface ProfileUser {
  id: number;
  full_name: string;
  email: string;
  role: string;
  company_name?: string;
  company_logo_url?: string;
  companies?: UserCompany[];
}

export default function ProfilePage() {
  const [profile, setProfile] = useState<ProfileUser | null>(null);
  const [fullName, setFullName] = useState('');
  const [newCompany, setNewCompany] = useState('');
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [uploadingLogo, setUploadingLogo] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [statusMsg, setStatusMsg] = useState<string | null>(null);

  const loadProfile = useCallback(async () => {
    try {
      const data = await apiRequest<ProfileUser>('/api/v1/auth/me');
      setProfile(data);
      setFullName(data.full_name || '');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Unable to load profile.');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    const timer = window.setTimeout(() => {
      void loadProfile();
    }, 0);
    return () => window.clearTimeout(timer);
  }, [loadProfile]);

  const notifyNav = () => {
    window.dispatchEvent(new Event('profile:updated'));
  };

  const handleSaveName = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!fullName.trim()) return;
    setSaving(true);
    setError(null);
    setStatusMsg(null);
    try {
      const updated = await apiRequest<ProfileUser>('/api/v1/auth/profile', {
        method: 'PATCH',
        body: JSON.stringify({ full_name: fullName.trim() }),
      });
      setProfile(updated);
      setStatusMsg('Profile updated.');
      notifyNav();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to update profile.');
    } finally {
      setSaving(false);
    }
  };

  const handleLogoUpload = async (e: React.ChangeEvent<HTMLInputElement>) => {
    const file = e.target.files?.[0];
    e.target.value = '';
    if (!file) return;
    if (file.size > 2 * 1024 * 1024) {
      setError('Logo image must be smaller than 2 MB.');
      return;
    }
    setUploadingLogo(true);
    setError(null);
    setStatusMsg(null);
    try {
      const fd = new FormData();
      fd.append('logo', file);
      const updated = await apiRequest<ProfileUser>('/api/v1/auth/profile/logo', {
        method: 'POST',
        body: fd,
      });
      setProfile(updated);
      setStatusMsg('Company logo uploaded.');
      notifyNav();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to upload logo.');
    } finally {
      setUploadingLogo(false);
    }
  };

  const handleRemoveLogo = async () => {
    setUploadingLogo(true);
    setError(null);
    setStatusMsg(null);
    try {
      const updated = await apiRequest<ProfileUser>('/api/v1/auth/profile/logo', {
        method: 'DELETE',
      });
      setProfile(updated);
      setStatusMsg('Company logo removed.');
      notifyNav();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to remove logo.');
    } finally {
      setUploadingLogo(false);
    }
  };

  const handleAddCompany = async (e: React.FormEvent) => {
    e.preventDefault();
    const name = newCompany.trim();
    if (name.length < 2) {
      setError('Company name must be at least 2 characters.');
      return;
    }
    setSaving(true);
    setError(null);
    setStatusMsg(null);
    try {
      const updated = await apiRequest<ProfileUser>('/api/v1/auth/companies', {
        method: 'POST',
        body: JSON.stringify({ name }),
      });
      setProfile(updated);
      setNewCompany('');
      setStatusMsg('Company added to your account.');
      notifyNav();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to add company.');
    } finally {
      setSaving(false);
    }
  };

  const handleSetDefault = async (id: number) => {
    setError(null);
    setStatusMsg(null);
    try {
      const updated = await apiRequest<ProfileUser>(`/api/v1/auth/companies/${id}/default`, {
        method: 'PATCH',
      });
      setProfile(updated);
      setStatusMsg('Default company updated.');
      notifyNav();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to update default company.');
    }
  };

  const handleDeleteCompany = async (id: number) => {
    setError(null);
    setStatusMsg(null);
    try {
      const updated = await apiRequest<ProfileUser>(`/api/v1/auth/companies/${id}`, {
        method: 'DELETE',
      });
      setProfile(updated);
      setStatusMsg('Company removed.');
      notifyNav();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to remove company.');
    }
  };

  if (loading) {
    return (
      <main className="max-w-3xl mx-auto px-6 py-12">
        <p className="text-sm text-slate-400">Loading profile...</p>
      </main>
    );
  }

  const companies = profile?.companies ?? [];

  return (
    <main className="max-w-3xl mx-auto px-6 py-8 space-y-6">
      <div>
        <h1 className="text-2xl font-bold text-white">Company Profile & Logo</h1>
        <p className="text-sm text-slate-400 mt-1">
          Manage your account name, company logo, and registered company names used automatically in bids.
        </p>
      </div>

      {error && (
        <div className="rounded-xl border border-red-500/40 bg-red-950/50 px-4 py-3 text-xs text-red-200">
          {error}
        </div>
      )}
      {statusMsg && (
        <div className="rounded-xl border border-emerald-500/40 bg-emerald-950/40 px-4 py-3 text-xs text-emerald-200 flex items-center gap-2">
          <Check size={14} /> {statusMsg}
        </div>
      )}

      {/* Company Logo */}
      <section className="rounded-2xl border border-slate-800 bg-slate-900 p-6 space-y-4">
        <div className="flex items-center gap-2">
          <ImagePlus size={18} className="text-amber-400" />
          <h2 className="text-base font-semibold text-white">Company Logo</h2>
        </div>

        <div className="flex flex-wrap items-center gap-5">
          {profile?.company_logo_url ? (
            // eslint-disable-next-line @next/next/no-img-element
            <img
              src={profile.company_logo_url}
              alt={profile.company_name || profile.full_name}
              className="h-20 w-20 rounded-2xl object-cover border border-slate-700 bg-slate-950"
            />
          ) : (
            <div className="h-20 w-20 rounded-2xl border border-dashed border-slate-700 bg-slate-950 flex items-center justify-center text-2xl font-bold text-amber-400">
              {(profile?.company_name || profile?.full_name || 'B').slice(0, 1).toUpperCase()}
            </div>
          )}

          <div className="space-y-2">
            <div className="flex flex-wrap items-center gap-2">
              <label className="cursor-pointer rounded-xl bg-amber-500 hover:bg-amber-400 px-4 py-2 text-xs font-semibold text-slate-950 transition">
                {uploadingLogo ? 'Uploading...' : 'Upload Logo'}
                <input
                  type="file"
                  accept="image/png,image/jpeg,image/webp,image/gif"
                  onChange={(e) => void handleLogoUpload(e)}
                  disabled={uploadingLogo}
                  className="hidden"
                />
              </label>
              {profile?.company_logo_url && (
                <button
                  type="button"
                  onClick={() => void handleRemoveLogo()}
                  disabled={uploadingLogo}
                  className="rounded-xl border border-slate-700 bg-slate-800 hover:bg-slate-700 px-3 py-2 text-xs text-slate-200 transition"
                >
                  Remove
                </button>
              )}
            </div>
            <p className="text-[11px] text-slate-500">
              PNG, JPEG, WebP, or GIF up to 2 MB. Shown on your profile, chat, and submitted bids.
            </p>
          </div>
        </div>
      </section>

      {/* Account info */}
      <section className="rounded-2xl border border-slate-800 bg-slate-900 p-6 space-y-4">
        <div className="flex items-center gap-2">
          <User size={18} className="text-amber-400" />
          <h2 className="text-base font-semibold text-white">Account Details</h2>
        </div>

        <form onSubmit={handleSaveName} className="space-y-3">
          <div>
            <label className="block text-xs text-slate-400 mb-1">Full Name (used as fallback if no company is set)</label>
            <input
              type="text"
              value={fullName}
              onChange={(e) => setFullName(e.target.value)}
              className="w-full rounded-xl border border-slate-700 bg-slate-950 px-3.5 py-2.5 text-sm text-white focus:border-amber-500 focus:outline-none"
            />
          </div>
          <div className="text-xs text-slate-400">
            Email: <span className="text-slate-200">{profile?.email}</span> &bull; Role:{' '}
            <span className="font-semibold text-amber-400">{profile?.role}</span>
          </div>
          <button
            type="submit"
            disabled={saving || !fullName.trim()}
            className="rounded-xl bg-amber-500 hover:bg-amber-400 disabled:opacity-50 px-4 py-2 text-xs font-semibold text-slate-950 transition"
          >
            {saving ? 'Saving...' : 'Save Name'}
          </button>
        </form>
      </section>

      {/* Registered Companies */}
      <section className="rounded-2xl border border-slate-800 bg-slate-900 p-6 space-y-4">
        <div className="flex items-center gap-2">
          <Building2 size={18} className="text-amber-400" />
          <h2 className="text-base font-semibold text-white">Registered Companies</h2>
        </div>
        <p className="text-xs text-slate-400">
          When submitting a bid: if you have 1 company it is filled automatically; if you have multiple you can select which one to use; if none your account name is used.
        </p>

        {companies.length === 0 ? (
          <div className="rounded-xl border border-dashed border-slate-700 bg-slate-950/60 p-4 text-xs text-slate-400">
            No company registered yet. Bids will automatically use <strong className="text-slate-200">{profile?.full_name}</strong>.
          </div>
        ) : (
          <ul className="space-y-2">
            {companies.map((c) => (
              <li
                key={c.id || c.name}
                className="flex items-center justify-between gap-3 rounded-xl border border-slate-800 bg-slate-950 px-4 py-3"
              >
                <div className="flex items-center gap-2 min-w-0">
                  <span className="text-sm font-medium text-white truncate">{c.name}</span>
                  {c.is_default && (
                    <span className="rounded-full bg-amber-500/15 border border-amber-500/30 px-2 py-0.5 text-[10px] font-semibold text-amber-300">
                      Default
                    </span>
                  )}
                </div>
                {c.id > 0 && (
                  <div className="flex items-center gap-2 shrink-0">
                    {!c.is_default && (
                      <button
                        type="button"
                        onClick={() => void handleSetDefault(c.id)}
                        className="inline-flex items-center gap-1 rounded-lg border border-slate-700 bg-slate-800 hover:bg-slate-700 px-2.5 py-1 text-[11px] text-slate-200"
                      >
                        <Star size={11} /> Set Default
                      </button>
                    )}
                    <button
                      type="button"
                      onClick={() => void handleDeleteCompany(c.id)}
                      className="rounded-lg border border-red-900/50 bg-red-950/40 hover:bg-red-900/50 p-1.5 text-red-300"
                      title="Remove company"
                    >
                      <Trash2 size={13} />
                    </button>
                  </div>
                )}
              </li>
            ))}
          </ul>
        )}

        <form onSubmit={handleAddCompany} className="flex flex-col sm:flex-row gap-2 pt-1">
          <input
            type="text"
            value={newCompany}
            onChange={(e) => setNewCompany(e.target.value)}
            placeholder="Add a company name (e.g., Demir İnşaat A.Ş.)"
            className="flex-1 rounded-xl border border-slate-700 bg-slate-950 px-3.5 py-2 text-xs text-white placeholder-slate-500 focus:border-amber-500 focus:outline-none"
          />
          <button
            type="submit"
            disabled={saving || newCompany.trim().length < 2}
            className="rounded-xl bg-amber-500 hover:bg-amber-400 disabled:opacity-50 px-4 py-2 text-xs font-semibold text-slate-950 transition"
          >
            + Add Company
          </button>
        </form>
      </section>
    </main>
  );
}
