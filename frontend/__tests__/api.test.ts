import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  apiCacheStats,
  apiRequest,
  apiRequestList,
  getCachedApiData,
  invalidateApiCache,
  resetApiCacheStats,
  setApiCacheUserScope,
} from '@/lib/api';

describe('apiRequest', () => {
  beforeEach(() => {
    invalidateApiCache();
    setApiCacheUserScope(null);
    resetApiCacheStats();
  });

  afterEach(() => {
    vi.restoreAllMocks();
    invalidateApiCache();
    setApiCacheUserScope(null);
  });

  it('calls API_BASE + path directly without stripping /api/v1 and unwraps data', async () => {
    const fetchMock = vi.fn().mockResolvedValue({
      ok: true,
      status: 200,
      json: async () => ({ data: { id: 42, title: 'Tender A' }, message: 'ok' }),
    });
    vi.stubGlobal('fetch', fetchMock);

    const result = await apiRequest<{ id: number; title: string }>('/projects/42');

    expect(result).toEqual({ id: 42, title: 'Tender A' });
    expect(fetchMock).toHaveBeenCalledTimes(1);
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect(url).toMatch(/\/projects\/42$/);
    expect(init.credentials).toBe('include');
    expect((init.headers as Record<string, string>)['Content-Type']).toBe('application/json');
  });

  it('does not set JSON Content-Type for FormData and throws ApiError with status on failure', async () => {
    const fetchMock = vi.fn().mockResolvedValue({
      ok: false,
      status: 422,
      text: async () => JSON.stringify({ error: { code: 'VALIDATION_FAILED', message: 'Invalid CSV row' } }),
    });
    vi.stubGlobal('fetch', fetchMock);

    const fd = new FormData();
    fd.append('file', new Blob(['a,b']), 'test.csv');

    await expect(apiRequest('/projects/1/boq-items/upload', { method: 'POST', body: fd })).rejects.toMatchObject({
      message: 'Invalid CSV row',
      status: 422,
    });

    const [, init] = fetchMock.mock.calls[0] as [string, RequestInit];
    expect((init.headers as Record<string, string>)['Content-Type']).toBeUndefined();
  });

  it('clears cached GET responses immediately on invalidateApiCache()', async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({ data: [{ quotation_id: 1 }], message: 'ok' }),
      })
      .mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({ data: [{ quotation_id: 2 }], message: 'ok' }),
      });
    vi.stubGlobal('fetch', fetchMock);

    const first = await apiRequest<{ quotation_id: number }[]>('/my-bids');
    expect(first).toEqual([{ quotation_id: 1 }]);

    invalidateApiCache();

    const second = await apiRequest<{ quotation_id: number }[]>('/my-bids');
    expect(second).toEqual([{ quotation_id: 2 }]);
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });

  it('PERF #4: marking project notifications as read does NOT invalidate project, inventory, or matrix caches', async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({ data: [{ id: 1, title: 'T1' }] }),
      })
      .mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({ data: { id: 1, title: 'T1', master_boq_items: [] } }),
      })
      .mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({ data: { rows: [] } }),
      })
      .mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({ data: { marked_read: 2 } }),
      });
    vi.stubGlobal('fetch', fetchMock);

    await apiRequest('/projects');
    await apiRequest('/projects/1');
    await apiRequest('/projects/1/comparison-matrix');

    // Mutation: mark project notifications read
    await apiRequest('/projects/1/notifications/read', { method: 'POST' });

    // All three unrelated caches MUST still hit without extra network calls
    await apiRequest('/projects');
    await apiRequest('/projects/1');
    await apiRequest('/projects/1/comparison-matrix');

    expect(fetchMock).toHaveBeenCalledTimes(4);
    expect(apiCacheStats.hits).toBeGreaterThanOrEqual(3);
  });

  it('PERF #6: prevents in-flight GET from committing stale data if a mutation occurs mid-flight', async () => {
    let resolveSlowGet: (v: unknown) => void = () => undefined;
    const slowGetPromise = new Promise((res) => {
      resolveSlowGet = res;
    });

    const fetchMock = vi
      .fn()
      .mockImplementationOnce(() => slowGetPromise)
      .mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({ data: { ok: true } }),
      })
      .mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({ data: { id: 7, status: 'CLOSED' } }),
      });
    vi.stubGlobal('fetch', fetchMock);

    const inFlight = apiRequest<{ id: number; status: string }>('/projects/7');
    // Mutation finishes while initial GET is still in flight
    await apiRequest('/projects/7/close', { method: 'POST' });

    // Now resolve the stale GET with old OPEN status
    resolveSlowGet?.({
      ok: true,
      status: 200,
      json: async () => ({ data: { id: 7, status: 'OPEN' } }),
    });
    await inFlight;

    // Cache must NOT have committed the stale OPEN snapshot
    expect(getCachedApiData('/projects/7')).toBeNull();
    expect(apiCacheStats.droppedStaleWrites).toBeGreaterThanOrEqual(1);

    // Subsequent GET fetches fresh CLOSED data
    const fresh = await apiRequest<{ id: number; status: string }>('/projects/7');
    expect(fresh.status).toBe('CLOSED');
    expect(fetchMock).toHaveBeenCalledTimes(3);
  });

  it('PERF #6: isolates cached private data by authenticated user scope', async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({ data: [{ id: 101, name: 'User1 Secret Item' }] }),
      })
      .mockResolvedValueOnce({
        ok: true,
        status: 200,
        json: async () => ({ data: [{ id: 202, name: 'User2 Item' }] }),
      });
    vi.stubGlobal('fetch', fetchMock);

    setApiCacheUserScope(1);
    const u1 = await apiRequest<{ id: number; name: string }[]>('/projects');
    expect(u1[0].name).toBe('User1 Secret Item');

    // Switch authenticated user -> cache must clear immediately
    setApiCacheUserScope(2);
    expect(getCachedApiData('/projects')).toBeNull();

    const u2 = await apiRequest<{ id: number; name: string }[]>('/projects');
    expect(u2[0].name).toBe('User2 Item');
    expect(fetchMock).toHaveBeenCalledTimes(2);
  });

  it('PERF #5: caches and deduplicates paginated apiRequestList calls', async () => {
    const fetchMock = vi.fn().mockResolvedValue({
      ok: true,
      status: 200,
      json: async () => ({
        data: [{ id: 1, name: 'Cement' }],
        meta: { page: 1, page_size: 50, total: 1, total_pages: 1 },
      }),
    });
    vi.stubGlobal('fetch', fetchMock);

    const [a, b] = await Promise.all([
      apiRequestList<{ id: number; name: string }>('/contractor/inventory?page=1&page_size=50'),
      apiRequestList<{ id: number; name: string }>('/contractor/inventory?page=1&page_size=50'),
    ]);
    const c = await apiRequestList<{ id: number; name: string }>('/contractor/inventory?page=1&page_size=50');

    expect(a.data[0].name).toBe('Cement');
    expect(b.meta.total).toBe(1);
    expect(c.data[0].name).toBe('Cement');
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });
});
