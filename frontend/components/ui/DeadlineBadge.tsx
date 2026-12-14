'use client';

import { useCountdown } from '@/hooks/useCountdown';

interface DeadlineBadgeProps {
  deadline?: string | null;
  status?: string;
  className?: string;
}

export function DeadlineBadge({ deadline, status, className = '' }: DeadlineBadgeProps) {
  const { formatted, isExpired } = useCountdown(deadline);
  const normStatus = String(status || '').trim().toUpperCase();

  if (normStatus === 'AWARDED') {
    return (
      <span
        className={`inline-flex items-center rounded-md border border-blue-500/30 bg-blue-500/10 px-2 py-0.5 text-[11px] font-medium text-blue-300 ${className}`}
      >
        Awarded
      </span>
    );
  }

  if (!deadline) {
    return null;
  }

  const tone = isExpired || normStatus === 'CLOSED'
    ? 'border-red-500/30 bg-red-500/10 text-red-300'
    : 'border-amber-500/30 bg-amber-500/10 text-amber-300';

  return (
    <span
      title={`Deadline: ${new Date(deadline).toLocaleString()}`}
      className={`inline-flex items-center whitespace-nowrap rounded-md border px-2 py-0.5 text-[11px] font-mono font-medium ${tone} ${className}`}
    >
      {isExpired ? 'Deadline passed' : `Closes in ${formatted}`}
    </span>
  );
}
