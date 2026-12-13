'use client';

export type ToastVariant = 'success' | 'error' | 'info';

interface ToastProps {
  message: string | null;
  variant?: ToastVariant;
  onDismiss: () => void;
}

const VARIANT_STYLES: Record<ToastVariant, string> = {
  success: 'border-emerald-500/40 bg-emerald-950/90 text-emerald-200',
  error: 'border-red-500/40 bg-red-950/90 text-red-200',
  info: 'border-amber-500/40 bg-slate-900/95 text-amber-200',
};

export function Toast({ message, variant = 'info', onDismiss }: ToastProps) {
  if (!message) return null;

  return (
    <div
      role="status"
      className={`fixed bottom-5 right-5 z-50 max-w-sm rounded-2xl border px-4 py-3 text-xs shadow-2xl backdrop-blur flex items-start justify-between gap-3 ${VARIANT_STYLES[variant]}`}
    >
      <span>{message}</span>
      <button
        type="button"
        onClick={onDismiss}
        className="text-slate-300 hover:text-white font-bold"
        aria-label="Dismiss notification"
      >
        &times;
      </button>
    </div>
  );
}
