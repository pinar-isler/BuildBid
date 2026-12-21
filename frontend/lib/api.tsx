const API_BASE = process.env.NEXT_PUBLIC_API_URL || 'http://localhost:8080/api/v1';
const DIRECT_API_BASE = (process.env.NEXT_PUBLIC_DIRECT_API_URL || '').replace(/\/$/, '');

const GET_STALE_TIME_MS = 15_000;
const getResponseCache = new Map<string, { data: unknown; expiresAt: number }>();
const inFlightGets = new Map<string, Promise<unknown>>();

export function invalidateApiCache(prefix?: string) {
  if (!prefix) {
    getResponseCache.clear();
    inFlightGets.clear();
    return;
  }
  for (const key of getResponseCache.keys()) {
    if (key.includes(prefix)) {
      getResponseCache.delete(key);
    }
  }
}

function extractErrorMessage(raw: string, status: number): string {
  const fallback = `Request failed (${status})`;
  if (!raw) return fallback;

  try {
    const parsed = JSON.parse(raw) as Record<string, unknown>;
    if (typeof parsed.message === 'string' && parsed.message.trim()) {
      return parsed.message;
    }
    if (parsed.error && typeof parsed.error === 'object') {
      const errObj = parsed.error as Record<string, unknown>;
      if (typeof errObj.message === 'string' && errObj.message.trim()) {
        return errObj.message;
      }
      if (typeof errObj.code === 'string' && errObj.code.trim()) {
        return errObj.code;
      }
    } else if (typeof parsed.error === 'string' && parsed.error.trim()) {
      return parsed.error;
    }
    return fallback;
  } catch {
    return raw.trim() || fallback;
  }
}

export type ApiError = Error & { status?: number };

export async function apiRequest<T>(path: string, options?: RequestInit): Promise<T> {
  const method = (options?.method || 'GET').toUpperCase();
  const isGet = method === 'GET' && !options?.signal && typeof window !== 'undefined';
  const url = `${API_BASE}${path.startsWith('/') ? '' : '/'}${path}`;

  if (isGet) {
    const cached = getResponseCache.get(url);
    if (cached && cached.expiresAt > Date.now()) {
      return cached.data as T;
    }
    const existing = inFlightGets.get(url);
    if (existing) {
      return existing as Promise<T>;
    }
  } else if (method !== 'GET') {
    // Invalidate cached GET reads after any mutation
    invalidateApiCache();
  }

  const exec = async (): Promise<T> => {
    const isFormData = options?.body instanceof FormData;
    let targetUrl = url;
    const extraHeaders: Record<string, string> = {};

    // Bypass Vercel's 4.5 MB proxy limit only for large multipart uploads (> 4 MB)
    // by sending directly to the backend with a short-lived bearer token obtained via the same-origin cookie.
    let formDataBytes = 0;
    if (isFormData && options?.body instanceof FormData) {
      for (const value of options.body.values()) {
        if (value instanceof Blob) {
          formDataBytes += value.size;
        }
      }
    }
    const shouldDirectUpload =
      isFormData &&
      DIRECT_API_BASE &&
      typeof window !== 'undefined' &&
      formDataBytes > 4 * 1024 * 1024;

    if (shouldDirectUpload) {
      try {
        const tokenRes = await fetch(`${API_BASE}/auth/upload-token`, {
          method: 'GET',
          cache: 'no-store',
          credentials: 'include',
        });
        if (tokenRes.ok) {
          const tokenJson = (await tokenRes.json()) as { data?: { token?: string } };
          const token = tokenJson?.data?.token;
          if (token) {
            targetUrl = `${DIRECT_API_BASE}${path.startsWith('/') ? '' : '/'}${path}`;
            extraHeaders.Authorization = `Bearer ${token}`;
          }
        }
      } catch {
        // Fall back to standard proxy path if token endpoint is unavailable.
      }
    }

    const res = await fetch(targetUrl, {
      ...options,
      cache: options?.cache ?? 'no-store',
      credentials: options?.credentials ?? (extraHeaders.Authorization ? 'omit' : 'include'),
      headers: {
        ...(isFormData ? {} : { 'Content-Type': 'application/json' }),
        ...extraHeaders,
        ...options?.headers,
      },
    });

    if (!res.ok) {
      const raw = await res.text();
      const err = new Error(extractErrorMessage(raw, res.status)) as ApiError;
      err.status = res.status;
      throw err;
    }

    if (res.status === 204) {
      return {} as T;
    }

    const json = await res.json();
    const unwrapped =
      json && typeof json === 'object' && 'data' in json
        ? (json as { data: T }).data
        : (json as T);

    if (isGet) {
      if (getResponseCache.size > 200) getResponseCache.clear();
      getResponseCache.set(url, {
        data: unwrapped,
        expiresAt: Date.now() + GET_STALE_TIME_MS,
      });
    }

    return unwrapped;
  };

  if (isGet) {
    const promise = exec().finally(() => {
      inFlightGets.delete(url);
    });
    inFlightGets.set(url, promise);
    return promise;
  }

  return exec();
}

export interface PaginatedResponse<T> {
  data: T[];
  meta: {
    total: number;
    page: number;
    page_size: number;
    total_pages?: number;
  };
}

export async function apiRequestList<T>(path: string, options?: RequestInit): Promise<PaginatedResponse<T>> {
  const url = `${API_BASE}${path.startsWith('/') ? '' : '/'}${path}`;
  const res = await fetch(url, {
    ...options,
    cache: options?.cache ?? 'no-store',
    credentials: options?.credentials ?? 'include',
    headers: {
      'Content-Type': 'application/json',
      ...options?.headers,
    },
  });
  if (!res.ok) {
    const raw = await res.text();
    const err = new Error(extractErrorMessage(raw, res.status)) as ApiError;
    err.status = res.status;
    throw err;
  }
  const json = (await res.json()) as {
    data?: T[];
    meta?: { total?: number; page?: number; page_size?: number; total_pages?: number };
  };
  const data = Array.isArray(json?.data) ? json.data : [];
  const total = Number(json?.meta?.total ?? data.length);
  const page = Number(json?.meta?.page ?? 1);
  const pageSize = Number(json?.meta?.page_size ?? (data.length || 50));
  const totalPages = Number(json?.meta?.total_pages ?? Math.max(1, Math.ceil(total / Math.max(1, pageSize))));
  return {
    data,
    meta: { total, page, page_size: pageSize, total_pages: totalPages },
  };
}
