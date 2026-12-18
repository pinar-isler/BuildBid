export function ButtonSpinner({ className = 'h-4 w-4' }: { className?: string }) {
  return (
    <span
      role="status"
      aria-label="Loading"
      className={`inline-block animate-spin rounded-full border-2 border-current border-t-transparent ${className}`}
    />
  );
}

export function Spinner({ label = 'Loading...' }: { label?: string }) {
  return (
    <div className="inline-flex items-center gap-2 text-xs text-slate-400" role="status">
      <span className="h-3.5 w-3.5 animate-spin rounded-full border-2 border-slate-600 border-t-amber-400" />
      <span>{label}</span>
    </div>
  );
}
