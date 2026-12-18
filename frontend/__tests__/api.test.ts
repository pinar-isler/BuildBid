import { afterEach, describe, expect, it, vi } from 'vitest';
import { apiRequest, invalidateApiCache } from '@/lib/api';

describe('apiRequest', () => {
  afterEach(() => {
    vi.restoreAllMocks();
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
});
