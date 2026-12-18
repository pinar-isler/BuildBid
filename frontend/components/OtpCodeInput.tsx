'use client';

import { useEffect, useRef } from 'react';

interface OtpCodeInputProps {
  value: string;
  onChange: (next: string) => void;
  onComplete?: (code: string) => void;
  disabled?: boolean;
  length?: number;
}

export default function OtpCodeInput({
  value,
  onChange,
  onComplete,
  disabled = false,
  length = 6,
}: OtpCodeInputProps) {
  const refs = useRef<(HTMLInputElement | null)[]>([]);
  const digits = Array.from({ length }, (_, idx) => value[idx] ?? '');

  useEffect(() => {
    if (!disabled) {
      refs.current[0]?.focus();
    }
  }, [disabled]);

  const commit = (nextRaw: string) => {
    const cleaned = nextRaw.replace(/\D/g, '').slice(0, length);
    onChange(cleaned);
    if (cleaned.length === length && onComplete) {
      onComplete(cleaned);
    }
  };

  const handleChange = (idx: number, raw: string) => {
    const onlyDigits = raw.replace(/\D/g, '');
    if (!onlyDigits) {
      const arr = [...digits];
      arr[idx] = '';
      commit(arr.join(''));
      return;
    }

    // Handle multi-digit paste or autofill into a single box.
    if (onlyDigits.length > 1) {
      commit(onlyDigits);
      const focusIdx = Math.min(onlyDigits.length, length - 1);
      refs.current[focusIdx]?.focus();
      return;
    }

    const arr = [...digits];
    arr[idx] = onlyDigits[0];
    commit(arr.join(''));
    if (idx < length - 1) {
      refs.current[idx + 1]?.focus();
    }
  };

  const handleKeyDown = (idx: number, e: React.KeyboardEvent<HTMLInputElement>) => {
    if (e.key === 'Backspace') {
      if (!digits[idx] && idx > 0) {
        e.preventDefault();
        const arr = [...digits];
        arr[idx - 1] = '';
        commit(arr.join(''));
        refs.current[idx - 1]?.focus();
      }
    } else if (e.key === 'ArrowLeft' && idx > 0) {
      e.preventDefault();
      refs.current[idx - 1]?.focus();
    } else if (e.key === 'ArrowRight' && idx < length - 1) {
      e.preventDefault();
      refs.current[idx + 1]?.focus();
    }
  };

  const handlePaste = (e: React.ClipboardEvent<HTMLInputElement>) => {
    const pasted = e.clipboardData.getData('text').replace(/\D/g, '').slice(0, length);
    if (!pasted) return;
    e.preventDefault();
    commit(pasted);
    const focusIdx = Math.min(pasted.length, length - 1);
    refs.current[focusIdx]?.focus();
  };

  return (
    <div className="flex items-center justify-center gap-2.5" role="group" aria-label="Verification code">
      {digits.map((digit, idx) => (
        <input
          key={idx}
          ref={(el) => {
            refs.current[idx] = el;
          }}
          type="text"
          inputMode="numeric"
          autoComplete={idx === 0 ? 'one-time-code' : 'off'}
          maxLength={length}
          disabled={disabled}
          value={digit}
          onChange={(e) => handleChange(idx, e.target.value)}
          onKeyDown={(e) => handleKeyDown(idx, e)}
          onPaste={handlePaste}
          onFocus={(e) => e.currentTarget.select()}
          aria-label={`Digit ${idx + 1}`}
          className="h-14 w-12 rounded-xl border border-slate-700 bg-slate-950 text-center font-mono text-2xl font-bold text-amber-300 shadow-inner transition focus:border-amber-400 focus:outline-none focus:ring-2 focus:ring-amber-400/25 disabled:opacity-50"
        />
      ))}
    </div>
  );
}
