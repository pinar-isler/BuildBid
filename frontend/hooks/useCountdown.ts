'use client';

import { useEffect, useState } from 'react';

export interface CountdownState {
  remainingMs: number | null;
  isExpired: boolean;
  formatted: string;
}

export function computeCountdown(deadline?: string | null, nowMs = Date.now()): CountdownState {
  if (!deadline) {
    return { remainingMs: null, isExpired: false, formatted: 'No deadline' };
  }
  const targetMs = Date.parse(deadline);
  if (Number.isNaN(targetMs)) {
    return { remainingMs: null, isExpired: false, formatted: 'No deadline' };
  }
  const diff = targetMs - nowMs;
  if (diff <= 0) {
    return { remainingMs: 0, isExpired: true, formatted: 'Deadline passed' };
  }

  const totalSeconds = Math.floor(diff / 1000);
  const days = Math.floor(totalSeconds / 86400);
  const hours = Math.floor((totalSeconds % 86400) / 3600);
  const minutes = Math.floor((totalSeconds % 3600) / 60);
  const seconds = totalSeconds % 60;

  let formatted = '';
  if (days > 0) {
    formatted = `${days}d ${String(hours).padStart(2, '0')}h`;
  } else if (hours > 0) {
    formatted = `${hours}h ${String(minutes).padStart(2, '0')}m`;
  } else {
    formatted = `${String(minutes).padStart(2, '0')}m ${String(seconds).padStart(2, '0')}s`;
  }

  return {
    remainingMs: diff,
    isExpired: false,
    formatted,
  };
}

export function useCountdown(deadline?: string | null): CountdownState {
  const [nowMs, setNowMs] = useState<number>(() => Date.now());

  const state = computeCountdown(deadline, nowMs);

  useEffect(() => {
    if (!deadline || state.isExpired) return;
    const intervalMs =
      state.remainingMs !== null && state.remainingMs < 3600 * 1000 ? 1000 : 30_000;
    const id = window.setInterval(() => {
      setNowMs(Date.now());
    }, intervalMs);
    return () => window.clearInterval(id);
  }, [deadline, state.isExpired, state.remainingMs]);

  return state;
}
