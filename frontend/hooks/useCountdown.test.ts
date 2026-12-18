import { renderHook } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { computeCountdown, useCountdown } from './useCountdown';

describe('useCountdown', () => {
  it('returns No deadline when deadline is null or empty', () => {
    expect(computeCountdown(null)).toEqual({
      remainingMs: null,
      isExpired: false,
      formatted: 'No deadline',
    });
    const { result } = renderHook(() => useCountdown(undefined));
    expect(result.current.formatted).toBe('No deadline');
    expect(result.current.isExpired).toBe(false);
  });

  it('returns Deadline passed when deadline is in the past', () => {
    const now = new Date('2026-06-01T12:00:00Z').getTime();
    const past = '2026-06-01T11:59:00Z';
    expect(computeCountdown(past, now)).toEqual({
      remainingMs: 0,
      isExpired: true,
      formatted: 'Deadline passed',
    });
  });

  it('formats days/hours, hours/minutes, and minutes/seconds accurately', () => {
    const now = new Date('2026-06-01T12:00:00Z').getTime();
    expect(computeCountdown('2026-06-03T15:00:00Z', now).formatted).toBe('2d 03h');
    expect(computeCountdown('2026-06-01T15:25:00Z', now).formatted).toBe('3h 25m');
    expect(computeCountdown('2026-06-01T12:08:45Z', now).formatted).toBe('08m 45s');
  });

  it('updates live with fake timers', () => {
    vi.useFakeTimers();
    vi.setSystemTime(new Date('2026-06-01T12:00:00Z'));
    const { result } = renderHook(() => useCountdown('2026-06-01T12:01:00Z'));
    expect(result.current.isExpired).toBe(false);
    expect(result.current.formatted).toBe('01m 00s');
    vi.useRealTimers();
  });
});
