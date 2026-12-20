'use client';

import Link from 'next/link';
import { useEffect, useState } from 'react';
import { ArrowLeft, CheckCircle2, KeyRound, ShieldCheck } from 'lucide-react';
import OtpCodeInput from '@/components/OtpCodeInput';
import { LanguageToggle } from '@/components/ui/LanguageToggle';
import { useI18n } from '@/lib/i18n';

const API_BASE = process.env.NEXT_PUBLIC_API_URL || 'http://localhost:8080/api/v1';

export default function ForgotPasswordPage() {
  const { t } = useI18n();
  const [step, setStep] = useState<'email' | 'reset' | 'done'>('email');
  const [email, setEmail] = useState('');
  const [maskedEmail, setMaskedEmail] = useState('');
  const [otpCode, setOtpCode] = useState('');
  const [newPassword, setNewPassword] = useState('');
  const [confirmPassword, setConfirmPassword] = useState('');
  const [showPassword, setShowPassword] = useState(false);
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

  const sendResetCode = async () => {
    const trimmedEmail = email.trim().toLowerCase();
    const res = await fetch(`${API_BASE}/auth/forgot-password/request-code`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ email: trimmedEmail }),
    });
    const payload = await res.json();
    if (!res.ok) {
      throw new Error(payload?.error?.message || 'Unable to send reset code.');
    }
    const data = payload?.data || {};
    setMaskedEmail(data.masked_email || trimmedEmail);
    setDeliveryMode(data.delivery === 'console_log' ? 'console_log' : 'email');
    setResendIn(typeof data.resend_after_seconds === 'number' ? data.resend_after_seconds : 60);
    if (data.delivery === 'console_log') {
      setInfo('SMTP is not configured in dev mode. Check the backend server console for your 6-digit reset code.');
    } else {
      setInfo(`If an account exists for ${data.masked_email || trimmedEmail}, a 6-digit reset code has been sent.`);
    }
  };

  const handleRequestSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);
    setInfo(null);

    const trimmedEmail = email.trim().toLowerCase();
    if (!trimmedEmail || !trimmedEmail.includes('@')) {
      setError('Please enter a valid email address.');
      return;
    }

    setSubmitting(true);
    try {
      await sendResetCode();
      setOtpCode('');
      setStep('reset');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Unable to reach the server. Please try again.');
    } finally {
      setSubmitting(false);
    }
  };

  const handleResetSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    setError(null);

    if (otpCode.length !== 6) {
      setError('Please enter all 6 digits of the reset code.');
      return;
    }
    if (
      newPassword.length < 10 ||
      !/[A-Z]/.test(newPassword) ||
      !/[a-z]/.test(newPassword) ||
      !/[0-9]/.test(newPassword)
    ) {
      setError('Password must be at least 10 characters and include uppercase, lowercase, and a digit.');
      return;
    }
    if (newPassword !== confirmPassword) {
      setError('Passwords do not match.');
      return;
    }

    setSubmitting(true);
    try {
      const res = await fetch(`${API_BASE}/auth/forgot-password/reset`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          email: email.trim().toLowerCase(),
          code: otpCode,
          new_password: newPassword,
        }),
      });
      const payload = await res.json();
      if (!res.ok) {
        setError(payload?.error?.message || 'Unable to reset password.');
        return;
      }
      setStep('done');
    } catch {
      setError('Unable to reach the server. Please try again.');
    } finally {
      setSubmitting(false);
    }
  };

  const handleResend = async () => {
    if (resendIn > 0 || submitting) return;
    setError(null);
    setInfo(null);
    setSubmitting(true);
    try {
      await sendResetCode();
      setOtpCode('');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Unable to resend code.');
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="min-h-screen bg-slate-950 text-slate-100 flex items-center justify-center p-4">
      <div className="w-full max-w-md bg-slate-900 border border-slate-800 rounded-2xl p-8 shadow-2xl">
        <div className="mb-4 flex justify-end">
          <LanguageToggle />
        </div>
        {/* Step indicator */}
        {step !== 'done' && (
          <div className="mb-6 flex items-center justify-center gap-2 text-[11px] font-semibold">
            <span
              className={`rounded-full px-3 py-1 border ${
                step === 'email'
                  ? 'bg-amber-500/15 text-amber-300 border-amber-500/40'
                  : 'bg-emerald-500/10 text-emerald-300 border-emerald-500/30'
              }`}
            >
              {t('auth.stepEmail')}
            </span>
            <span className="h-px w-6 bg-slate-700" />
            <span
              className={`rounded-full px-3 py-1 border ${
                step === 'reset'
                  ? 'bg-amber-500/15 text-amber-300 border-amber-500/40'
                  : 'bg-slate-950 text-slate-500 border-slate-800'
              }`}
            >
              {t('auth.stepResetPassword')}
            </span>
          </div>
        )}

        {step === 'email' && (
          <>
            <div className="mb-6 text-center">
              <div className="mx-auto mb-3 flex h-12 w-12 items-center justify-center rounded-2xl bg-amber-500/15 border border-amber-500/30 text-amber-400">
                <KeyRound size={22} />
              </div>
              <h1 className="text-2xl font-bold text-white">{t('auth.forgotTitle')}</h1>
              <p className="text-sm text-slate-400 mt-1">
                {t('auth.forgotSubtitle')}
              </p>
            </div>

            {error && (
              <div className="mb-4 rounded-xl border border-red-500/40 bg-red-500/10 px-4 py-3 text-sm text-red-300">
                {error}
              </div>
            )}

            <form onSubmit={handleRequestSubmit} className="space-y-4">
              <div>
                <label className="block text-xs font-medium text-slate-300 mb-1">
                  {t('auth.email')}
                </label>
                <input
                  type="email"
                  required
                  autoComplete="email"
                  value={email}
                  onChange={(e) => setEmail(e.target.value)}
                  placeholder="name@company.com"
                  className="w-full px-3.5 py-2.5 rounded-xl bg-slate-950 border border-slate-800 text-sm text-white focus:outline-none focus:border-amber-500"
                />
              </div>

              <button
                type="submit"
                disabled={submitting}
                className="w-full py-2.5 px-4 rounded-xl bg-amber-500 hover:bg-amber-400 text-slate-950 font-semibold text-sm transition disabled:opacity-50"
              >
                {submitting ? t('auth.sendingResetCode') : t('auth.sendResetCode')}
              </button>
            </form>

            <p className="mt-6 text-center text-xs text-slate-400">
              {t('auth.rememberedPassword')}{' '}
              <Link href="/login" className="font-semibold text-amber-400 hover:underline">
                {t('auth.backToSignIn')}
              </Link>
            </p>
          </>
        )}

        {step === 'reset' && (
          <>
            <div className="mb-5 text-center">
              <h1 className="text-2xl font-bold text-white">{t('auth.resetTitle')}</h1>
              <p className="text-sm text-slate-400 mt-1">
                {t('auth.verifySubtitle')}{' '}
                <span className="font-mono font-semibold text-slate-200">{maskedEmail}</span>
              </p>
              <p className="mt-2 inline-flex items-center gap-1 text-[11px] text-slate-500">
                <ShieldCheck size={12} className="text-emerald-400" />
                {t('auth.codeExpires')}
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

            <form onSubmit={handleResetSubmit} className="space-y-4">
              <div className="py-1">
                <OtpCodeInput
                  value={otpCode}
                  onChange={setOtpCode}
                  disabled={submitting}
                />
              </div>

              <div>
                <label className="block text-xs font-medium text-slate-300 mb-1">
                  {t('auth.newPassword')}
                </label>
                <div className="relative">
                  <input
                    type={showPassword ? 'text' : 'password'}
                    required
                    autoComplete="new-password"
                    value={newPassword}
                    onChange={(e) => setNewPassword(e.target.value)}
                    placeholder="Min 10 chars, upper, lower, digit"
                    className="w-full px-3.5 py-2.5 pr-16 rounded-xl bg-slate-950 border border-slate-800 text-sm text-white focus:outline-none focus:border-amber-500"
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

              <div>
                <label className="block text-xs font-medium text-slate-300 mb-1">
                  {t('auth.confirmNewPassword')}
                </label>
                <input
                  type={showPassword ? 'text' : 'password'}
                  required
                  autoComplete="new-password"
                  value={confirmPassword}
                  onChange={(e) => setConfirmPassword(e.target.value)}
                  placeholder="Re-enter your new password"
                  className="w-full px-3.5 py-2.5 rounded-xl bg-slate-950 border border-slate-800 text-sm text-white focus:outline-none focus:border-amber-500"
                />
              </div>

              <button
                type="submit"
                disabled={submitting || otpCode.length !== 6}
                className="w-full py-2.5 px-4 rounded-xl bg-amber-500 hover:bg-amber-400 text-slate-950 font-semibold text-sm transition disabled:opacity-50"
              >
                {submitting ? t('auth.resetting') : t('auth.resetButton')}
              </button>
            </form>

            <div className="mt-5 flex items-center justify-between text-xs text-slate-400">
              <button
                type="button"
                onClick={() => {
                  setStep('email');
                  setOtpCode('');
                  setError(null);
                  setInfo(null);
                }}
                className="inline-flex items-center gap-1 hover:text-white transition"
              >
                <ArrowLeft size={13} /> {t('auth.changeEmail')}
              </button>

              <button
                type="button"
                onClick={() => void handleResend()}
                disabled={resendIn > 0 || submitting}
                className="font-semibold text-amber-400 hover:underline disabled:text-slate-500 disabled:no-underline"
              >
                {resendIn > 0 ? t('auth.resendIn', { seconds: resendIn }) : t('auth.resendCode')}
              </button>
            </div>
          </>
        )}

        {step === 'done' && (
          <div className="text-center space-y-4 py-2">
            <div className="mx-auto flex h-14 w-14 items-center justify-center rounded-2xl bg-emerald-500/15 border border-emerald-500/30 text-emerald-400">
              <CheckCircle2 size={28} />
            </div>
            <h1 className="text-2xl font-bold text-white">{t('auth.passwordUpdatedTitle')}</h1>
            <p className="text-sm text-slate-400">
              {t('auth.passwordUpdatedBody')}
            </p>
            <Link
              href="/login"
              className="mt-2 inline-block w-full py-2.5 px-4 rounded-xl bg-amber-500 hover:bg-amber-400 text-slate-950 font-semibold text-sm transition"
            >
              {t('auth.goToSignIn')}
            </Link>
          </div>
        )}
      </div>
    </div>
  );
}
