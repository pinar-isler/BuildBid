'use client';

import type { ButtonHTMLAttributes } from 'react';
import { ButtonSpinner } from './Spinner';

type ButtonVariant = 'primary' | 'secondary' | 'danger' | 'ghost';
type ButtonSize = 'sm' | 'md';

interface ButtonProps extends ButtonHTMLAttributes<HTMLButtonElement> {
  variant?: ButtonVariant;
  size?: ButtonSize;
  loading?: boolean;
}

const VARIANT_CLASSES: Record<ButtonVariant, string> = {
  primary: 'bg-amber-500 hover:bg-amber-400 text-slate-950 font-semibold',
  secondary: 'bg-slate-800 hover:bg-slate-700 text-slate-200 border border-slate-700 font-medium',
  danger: 'bg-red-600 hover:bg-red-500 text-white font-semibold',
  ghost: 'bg-transparent hover:bg-slate-800 text-slate-300 font-medium',
};

const SIZE_CLASSES: Record<ButtonSize, string> = {
  sm: 'px-3 py-1.5 text-xs rounded-lg',
  md: 'px-4 py-2 text-sm rounded-xl',
};

export function Button({
  variant = 'primary',
  size = 'md',
  loading = false,
  disabled,
  children,
  className = '',
  type = 'button',
  ...props
}: ButtonProps) {
  return (
    <button
      type={type}
      disabled={disabled || loading}
      aria-busy={loading || undefined}
      className={`inline-flex items-center justify-center gap-2 transition disabled:opacity-50 disabled:cursor-not-allowed ${VARIANT_CLASSES[variant]} ${SIZE_CLASSES[size]} ${className}`}
      {...props}
    >
      {loading ? <ButtonSpinner /> : children}
    </button>
  );
}
