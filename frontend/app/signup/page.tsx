'use client';

import Link from 'next/link';
import { useRouter } from 'next/navigation';
import { useCallback, useEffect, useState } from 'react';
import { ArrowLeft, MailCheck, ShieldCheck } from 'lucide-react';
import OtpCodeInput from '@/components/OtpCodeInput';

const API_BASE = process.env.NEXT_PUBLIC_API_URL || 'http://localhost:8080/api/v1';

export default function SignupPage() {
  const router = useRouter();
  const [step, setStep] = useState<'details' | 'otp'>('details');
  const [fullName, setFullName] = useState('');
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [showPassword, setShowPassword] = useState(false);
  const [role, setRole] = useState<'LANDOWNER' | 'CONTRACTOR'>('LANDOWNER');
  const [companyName, setCompanyName] = useState('');

  const [otpCode, setOtpCode] = useState('');
  const [maskedEmail, setMaskedEmail] = useState('');
  const [deliveryMode, setDeliveryMode] = useState<'email' | 'console_log' | null>(null);
  const [resendIn, setResendIn] = useState(0);

  const [error, setError] = useState<string | null>(null);
  const [info, setInfo] = useState<string | null>(null);
  const [submitting, setSubmitting] = useState(false);

  useEffect(() => {
    if (resendIn <= 0) return;
    const t = window.setTimeout(() => setResendIn((prev) => Math.max(0, prev - 1)), 1000);
    return () => window.clearTimeout(t);
  }, [resendIn]);

  const parseJsonSafe = async (res: Response) => {
    const text = await res.text();
    try {
      return text ? JSON.parse(text) : {};
    } catch {
      throw new Error(
        `Unable to reach the backend API (HTTP ${res.status}). Make sure the Go backend server is running on port 8080.`
      );
    }
  };

  const requestCode = async () => {
    const trimmedEmail = email.trim().toLowerCase();
    const res = await fetch(`${API_BASE}/auth/signup/request-code`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      credentials: 'include',
      body: JSON.stringify({
        full_name: fullName.trim(),
        email: trimmedEmail,
        password,
        role,
        company_name: companyName.trim(),
      }),
    });
    const payload = await parseJsonSafe(res);
    if (!res.ok) {
      throw new Error(payload?.error?.message || 'Unable to send verification code.');
    }
    const data = payload?.data || {};
    setMaskedEmail(data.masked_email || trimmedEmail);
    setDeliveryMode(data.delivery === 'console_log' ? 'console_log' : 'email');
    setResendIn(typeof data.resend_after_seconds === 'number' ? data.resend_after_seconds : 60);
    if (data.dev_code) {
      setInfo(`Dev mode code: ${data.dev_code}`);
    } else if (data.delivery === 'console_log') {
      setInfo('SMTP is not configured in dev mode. Check the backend server console for your 6-digit code.');
    } else {
      setInfo(`We sent a 6-digit verification code to ${data.masked_email || trimmedEmail}.`);
    }
  };

  const handleRequestCode = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    setInfo(null);

    if (fullName.trim().length < 2) {
      setError('Please enter your full name (at least 2 characters).');
      return;
    }
    if (!email.includes('@')) {
      setError('Please enter a valid email address.');
      return;
    }
    if (password.length < 10 || !/[A-Z]/.test(password) || !/[a-z]/.test(password) || !/[0-9]/.test(password)) {
      setError('Password must be at least 10 characters and include uppercase, lowercase, and a digit.');
      return;
    }

    setSubmitting(true);
    try {
      await requestCode();
      setOtpCode('');
      setStep('otp');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Unable to connect to the server. Please try again.');
    } finally {
      setSubmitting(false);
    }
  };

  const submitOtp = useCallback(
    async (codeToVerify: string) => {
      if (codeToVerify.length !== 6 || submitting) return;
      setError(null);
      setSubmitting(true);
      try {
        const res = await fetch(`${API_BASE}/auth/signup/verify`, {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          credentials: 'include',
          body: JSON.stringify({
            full_name: fullName.trim(),
            email: email.trim().toLowerCase(),
            password,
            role,
            company_name: companyName.trim(),
            code: codeToVerify,
          }),
        });
        const payload = await parseJsonSafe(res);
        if (!res.ok) {
          setError(payload?.error?.message || 'Invalid verification code.');
          return;
        }

        const createdRole = payload?.data?.role || role;
        router.push(createdRole === 'CONTRACTOR' ? '/contractor' : '/');
        router.refresh();
      } catch {
        setError('Unable to connect to the server. Please try again.');
      } finally {
        setSubmitting(false);
      }
    },
    [companyName, email, fullName, password, role, router, submitting]
  );

  const handleVerifySubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (otpCode.length !== 6) {
      setError('Please enter all 6 digits of the verification code.');
      return;
    }
    await submitOtp(otpCode);
  };

  const handleResend = async () => {
    if (resendIn > 0 || submitting) return;
    setError(null);
    setInfo(null);
    setSubmitting(true);
    try {
      await requestCode();
      setOtpCode('');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Unable to resend code.');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <main className="min-h-screen bg-slate-950 text-slate-100 flex items-center justify-center px-4 py-12">
      <div className="w-full max-w-md rounded-2xl border border-slate-800 bg-slate-900 p-8 shadow-2xl">
        {/* Step indicator */}
        <div className="mb-6 flex items-center justify-center gap-2 text-[11px] font-semibold">
          <span
            className={`rounded-full px-3 py-1 border ${
              step === 'details'
                ? 'bg-amber-500/15 text-amber-300 border-amber-500/40'
                : 'bg-emerald-500/10 text-emerald-300 border-emerald-500/30'
            }`}
          >
            1. Details
          </span>
          <span className="h-px w-6 bg-slate-700" />
          <span
            className={`rounded-full px-3 py-1 border ${
              step === 'otp'
                ? 'bg-amber-500/15 text-amber-300 border-amber-500/40'
                : 'bg-slate-950 text-slate-500 border-slate-800'
            }`}
          >
            2. Verify Email
          </span>
        </div>

        {step === 'details' ? (
          <>
            <div className="mb-6">
              <Link href="/login" className="text-xs font-medium text-amber-400 hover:underline">
                Back to Sign In
              </Link>
              <h1 className="mt-2 text-2xl font-bold text-white">Create BuildBid Account</h1>
              <p className="mt-1 text-sm text-slate-400">
                We&apos;ll verify your email address with a 6-digit code before activating your account.
              </p>
            </div>

            {error && (
              <div className="mb-4 rounded-xl border border-red-500/40 bg-red-500/10 px-4 py-3 text-sm text-red-300">
                {error}
              </div>
            )}

            <form onSubmit={handleRequestCode} className="space-y-4">
              <div>
                <label className="block text-xs font-semibold uppercase tracking-wider text-slate-400 mb-1">
                  Full Name
                </label>
                <input
                  type="text"
                  required
                  value={fullName}
                  onChange={(e) => setFullName(e.target.value)}
                  placeholder="Malek Almuzayn"
                  className="w-full rounded-xl border border-slate-700 bg-slate-950 px-3.5 py-2.5 text-sm text-white focus:border-amber-400 focus:outline-none"
                />
              </div>

              <div>
                <label className="block text-xs font-semibold uppercase tracking-wider text-slate-400 mb-1">
                  Email Address
                </label>
                <input
                  type="email"
                  required
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                  placeholder="name@company.com"
                  className="w-full rounded-xl border border-slate-700 bg-slate-950 px-3.5 py-2.5 text-sm text-white focus:border-amber-400 focus:outline-none"
                />
              </div>

              <div>
                <label className="block text-xs font-semibold uppercase tracking-wider text-slate-400 mb-1">
                  Account Role
                </label>
                <select
                  value={role}
                  onChange={(e) => setRole(e.target.value === 'CONTRACTOR' ? 'CONTRACTOR' : 'LANDOWNER')}
                  className="w-full rounded-xl border border-slate-700 bg-slate-950 px-3.5 py-2.5 text-sm text-white focus:border-amber-400 focus:outline-none"
                >
                  <option value="LANDOWNER">Landowner (Create & Manage Tenders)</option>
                  <option value="CONTRACTOR">Contractor (Lookup Tenders & Submit Bids)</option>
                </select>
              </div>

              <div>
                <label className="block text-xs font-semibold uppercase tracking-wider text-slate-400 mb-1">
                  Company Name (Optional)
                </label>
                <input
                  type="text"
                  value={companyName}
                  onChange={(e) => setCompanyName(e.target.value)}
                  placeholder="Anadolu Construction Co."
                  className="w-full rounded-xl border border-slate-700 bg-slate-950 px-3.5 py-2.5 text-sm text-white focus:border-amber-400 focus:outline-none"
                />
              </div>

              <div>
                <label className="block text-xs font-semibold uppercase tracking-wider text-slate-400 mb-1">
                  Password
                </label>
                <div className="relative">
                  <input
                    type={showPassword ? 'text' : 'password'}
                    required
                    value={password}
                    onChange={(e) => setPassword(e.target.value)}
                    placeholder="Min 10 chars, uppercase, lowercase, digit"
                    className="w-full rounded-xl border border-slate-700 bg-slate-950 px-3.5 py-2.5 pr-16 text-sm text-white focus:border-amber-400 focus:outline-none"
                  />
                  <button
                    type="button"
                    onClick={() => setShowPassword((prev) => !prev)}
                    className="absolute right-3 top-1/2 -translate-y-1/2 text-xs text-slate-400 hover:text-white"
                  >
                    {showPassword ? 'Hide' : 'Show'}
                  </button>
                </div>
              </div>

              <button
                type="submit"
                disabled={submitting}
                className="w-full rounded-xl bg-amber-500 px-4 py-2.5 text-sm font-semibold text-slate-950 transition hover:bg-amber-400 disabled:opacity-50"
              >
                {submitting ? 'Sending Verification Code...' : 'Send Verification Code'}
              </button>
            </form>

            <p className="mt-6 text-center text-xs text-slate-400">
              Already have an account?{' '}
              <Link href="/login" className="font-semibold text-amber-400 hover:underline">
                Sign in
              </Link>
            </p>
          </>
        ) : (
          <>
            <div className="mb-6 text-center">
              <div className="mx-auto mb-3 flex h-12 w-12 items-center justify-center rounded-2xl bg-amber-500/15 border border-amber-500/30 text-amber-400">
                <MailCheck size={24} />
              </div>
              <h1 className="text-2xl font-bold text-white">Verify your email</h1>
              <p className="text-sm text-slate-400 mt-1">
                Enter the 6-digit code sent to{' '}
                <span className="font-mono font-semibold text-slate-200">{maskedEmail}</span>
              </p>
              <p className="mt-2 inline-flex items-center gap-1 text-[11px] text-slate-500">
                <ShieldCheck size={12} className="text-emerald-400" />
                Code expires in 10 minutes
              </p>
            </div>

            {error && (
              <div className="mb-4 rounded-xl border border-red-500/40 bg-red-500/10 px-4 py-3 text-xs text-red-300 text-center">
                {error}
              </div>
            )}
            {info && (
              <div
                className={`mb-4 rounded-xl border px-4 py-2.5 text-xs text-center ${
                  deliveryMode === 'console_log'
                    ? 'border-amber-500/30 bg-amber-500/10 text-amber-200'
                    : 'border-emerald-500/30 bg-emerald-500/10 text-emerald-200'
                }`}
              >
                {info}
              </div>
            )}

            <form onSubmit={handleVerifySubmit} className="space-y-6">
              <OtpCodeInput
                value={otpCode}
                onChange={setOtpCode}
                onComplete={(code) => void submitOtp(code)}
                disabled={submitting}
              />

              <button
                type="submit"
                disabled={submitting || otpCode.length !== 6}
                className="w-full rounded-xl bg-amber-500 px-4 py-2.5 text-sm font-semibold text-slate-950 transition hover:bg-amber-400 disabled:opacity-50"
              >
                {submitting ? 'Verifying...' : 'Verify & Create Account'}
              </button>
            </form>

            <div className="mt-5 flex items-center justify-between text-xs text-slate-400">
              <button
                type="button"
                onClick={() => {
                  setStep('details');
                  setOtpCode('');
                  setError(null);
                  setInfo(null);
                }}
                className="inline-flex items-center gap-1 hover:text-white transition"
              >
                <ArrowLeft size={13} /> Edit details
              </button>

              <button
                type="button"
                onClick={() => void handleResend()}
                disabled={resendIn > 0 || submitting}
                className="font-semibold text-amber-400 hover:underline disabled:text-slate-500 disabled:no-underline"
              >
                {resendIn > 0 ? `Resend in ${resendIn}s` : 'Resend code'}
              </button>
            </div>
          </>
        )}
      </div>
    </main>
  );
}
