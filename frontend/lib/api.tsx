const API_BASE = process.env.NEXT_PUBLIC_API_URL || 'http://localhost:8080/api/v1';
const DIRECT_API_BASE = (process.env.NEXT_PUBLIC_DIRECT_API_URL || '').replace(/\/$/, '');

interface CacheEntry {
  data: unknown;
  fetchedAt: number;
  staleAt: number;
  expiresAt: number;
  userScope: string;
}

const DEFAULT_STALE_MS = 15_000;
const DEFAULT_GC_MS = 180_000;

const responseCache = new Map<string, CacheEntry>();
const inFlightGets = new Map<string, Promise<unknown>>();
const prefixEpochs = new Map<string, number>();

let activeUserScope = 'anon';
let globalEpoch = 0;

export const apiCacheStats = {
  hits: 0,
  staleHits: 0,
  misses: 0,
  deduped: 0,
  invalidations: 0,
  droppedStaleWrites: 0,
};

export function resetApiCacheStats() {
  apiCacheStats.hits = 0;
  apiCacheStats.staleHits = 0;
  apiCacheStats.misses = 0;
  apiCacheStats.deduped = 0;
  apiCacheStats.invalidations = 0;
  apiCacheStats.droppedStaleWrites = 0;
}

function normalizePath(path: string): string {
  return path.startsWith('/') ? path : `/${path}`;
}

function getFreshnessForPath(path: string): { staleMs: number; gcMs: number } {
  const p = normalizePath(path);
  if (p.startsWith('/auth/me')) return { staleMs: 25_000, gcMs: 120_000 };
  if (p.includes('/comparison-matrix')) return { staleMs: 60_000, gcMs: 300_000 };
  if (p.includes('/title-deed')) return { staleMs: 60_000, gcMs: 300_000 };
  if (p.startsWith('/contractor/inventory')) return { staleMs: 30_000, gcMs: 300_000 };
  if (p.startsWith('/review-queue/summary')) return { staleMs: 15_000, gcMs: 120_000 };
  if (p.startsWith('/review-queue')) return { staleMs: 15_000, gcMs: 120_000 };
  if (p.startsWith('/projects/unread-summary')) return { staleMs: 10_000, gcMs: 90_000 };
  if (p.startsWith('/projects/feed')) return { staleMs: 15_000, gcMs: 180_000 };
  if (p.startsWith('/projects')) return { staleMs: 25_000, gcMs: 300_000 };
  if (p.startsWith('/quotations')) return { staleMs: 20_000, gcMs: 180_000 };
  if (p.startsWith('/notifications')) return { staleMs: 10_000, gcMs: 60_000 };
  if (p.startsWith('/chat/threads')) return { staleMs: 10_000, gcMs: 120_000 };
  return { staleMs: DEFAULT_STALE_MS, gcMs: DEFAULT_GC_MS };
}

function makeCacheKey(kind: 'obj' | 'list', path: string, scope = activeUserScope): string {
  return `${scope}::${kind}::${normalizePath(path)}`;
}

function getEffectiveEpochForPath(path: string): number {
  const p = normalizePath(path);
  let maxEp = globalEpoch;
  for (const [prefix, ep] of prefixEpochs.entries()) {
    if (p.includes(prefix) && ep > maxEp) {
      maxEp = ep;
    }
  }
  return maxEp;
}

/**
 * Sets the active authenticated user scope for the client cache (PERF #6).
 * Switching accounts or logging out immediately clears previous account entries and invalidates in-flight writes.
 */
export function setApiCacheUserScope(userId: number | string | null | undefined) {
  const next = userId != null && String(userId).trim() !== '' ? `u:${userId}` : 'anon';
  if (next === activeUserScope) return;
  activeUserScope = next;
  globalEpoch += 1;
  responseCache.clear();
  inFlightGets.clear();
}

export function getApiCacheUserScope(): string {
  return activeUserScope;
}

/**
 * Invalidates cached GET responses.
 * When `prefix` is omitted, clears the entire cache and bumps the global epoch so in-flight GETs cannot commit stale data.
 * When `prefix` (or an array of prefixes) is provided, only matching resource keys are invalidated (PERF #4, #6).
 */
export function invalidateApiCache(prefix?: string | string[]) {
  apiCacheStats.invalidations += 1;
  if (!prefix || (Array.isArray(prefix) && prefix.length === 0)) {
    globalEpoch += 1;
    responseCache.clear();
    inFlightGets.clear();
    return;
  }

  const prefixes = Array.isArray(prefix) ? prefix : [prefix];
  const nextEpoch = Math.max(globalEpoch, ...Array.from(prefixEpochs.values()), 0) + 1;

  for (const rawPref of prefixes) {
    if (!rawPref) continue;
    prefixEpochs.set(rawPref, nextEpoch);
    for (const key of responseCache.keys()) {
      if (key.includes(rawPref)) {
        responseCache.delete(key);
      }
    }
    for (const key of inFlightGets.keys()) {
      if (key.includes(rawPref)) {
        inFlightGets.delete(key);
      }
    }
  }
}

/**
 * Infers resource-specific cache prefixes to invalidate for a given mutation path (PERF #4).
 * Marking notifications as read never clears project, inventory, or comparison caches.
 */
export function inferInvalidationPrefixes(path: string): string[] {
  const p = normalizePath(path).split('?')[0];

  // Notification mutations: ONLY invalidate notifications & unread badges
  if (p.includes('/notifications')) {
    return ['/notifications', '/projects/unread-summary'];
  }

  // Auth mutations: invalidate session (or full cache on login/logout)
  if (p.startsWith('/auth/login') || p.startsWith('/auth/logout')) {
    return [];
  }
  if (p.startsWith('/auth/')) {
    return ['/auth/me'];
  }

  // Contractor inventory mutations
  if (p.startsWith('/contractor/inventory')) {
    return ['/contractor/inventory'];
  }

  // Chat mutations
  const projChatMatch = p.match(/^\/projects\/(\d+)\/chat/);
  if (projChatMatch) {
    const pid = projChatMatch[1];
    return ['/chat/threads', `/projects/${pid}/chat`, '/notifications', '/projects/unread-summary'];
  }
  if (p.startsWith('/chat/')) {
    return ['/chat/'];
  }

  // Tapu / title deed mutations
  const tapuMatch = p.match(/^\/projects\/(\d+)\/title-deed/);
  if (tapuMatch) {
    return [`/projects/${tapuMatch[1]}/title-deed`];
  }

  // Project-scoped BOQ / quotation / smart-match / lifecycle mutations
  const projMatch = p.match(/^\/projects\/(\d+)(\/|$)/);
  if (projMatch) {
    const pid = projMatch[1];
    if (p.includes('/boq-items') || p.includes('/quotations') || p.includes('/smart-match')) {
      return [
        `/projects/${pid}`,
        `/projects/${pid}/comparison-matrix`,
        `/projects/${pid}/activity`,
        `/projects/${pid}/events`,
        '/review-queue',
        '/contractor/my-bids',
      ];
    }
    if (p.includes('/join') || p.includes('/watch')) {
      return ['/projects', '/projects/feed', '/contractor/watchlist'];
    }
    if (p.includes('/draft')) {
      return [`/projects/${pid}/draft`, '/contractor/my-bids'];
    }
    // Lifecycle (publish/close/reopen/award/deadline/delete)
    return ['/projects', `/projects/${pid}`, '/projects/feed', '/review-queue', '/contractor/my-bids'];
  }

  if (p === '/projects') {
    return ['/projects', '/projects/feed'];
  }

  // Quotation / reconciliation / review-queue mutations
  if (p.startsWith('/quotations/') || p.startsWith('/reconciliations/') || p.startsWith('/review-queue')) {
    return ['/quotations/', '/projects/', '/review-queue', '/contractor/my-bids'];
  }

  if (p.startsWith('/admin/')) {
    return ['/admin/'];
  }

  const firstSeg = p.split('/').filter(Boolean)[0];
  return firstSeg ? [`/${firstSeg}`] : [];
}

/**
 * Synchronously reads a cached GET value (fresh or stale-within-gcTime) for instant shell rendering (PERF #3, #5).
 */
export function getCachedApiData<T>(path: string): { data: T; isStale: boolean } | null {
  if (typeof window === 'undefined') return null;
  const key = makeCacheKey('obj', path);
  const entry = responseCache.get(key);
  if (!entry || entry.userScope !== activeUserScope) return null;
  const now = Date.now();
  if (entry.expiresAt <= now) {
    responseCache.delete(key);
    return null;
  }
  return { data: entry.data as T, isStale: entry.staleAt <= now };
}

export function getCachedApiList<T>(path: string): { data: PaginatedResponse<T>; isStale: boolean } | null {
  if (typeof window === 'undefined') return null;
  const key = makeCacheKey('list', path);
  const entry = responseCache.get(key);
  if (!entry || entry.userScope !== activeUserScope) return null;
  const now = Date.now();
  if (entry.expiresAt <= now) {
    responseCache.delete(key);
    return null;
  }
  return { data: entry.data as PaginatedResponse<T>, isStale: entry.staleAt <= now };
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

let handlingUnauthorized = false;

function handleUnauthorizedResponse(path: string) {
  setApiCacheUserScope(null);
  if (typeof window === 'undefined' || handlingUnauthorized) return;
  const p = window.location.pathname || '';
  if (p.startsWith('/login') || p.startsWith('/signup') || p.startsWith('/forgot-password')) {
    return;
  }
  if (path.startsWith('/auth/')) return;
  handlingUnauthorized = true;
  // Clear any stale cookie before navigating to /login?expired=1 so proxy.ts never bounces back.
  void fetch(`${API_BASE}/auth/logout`, { method: 'POST', credentials: 'include' })
    .catch(() => {})
    .finally(() => {
      window.location.replace('/login?expired=1');
    });
}

export type ApiError = Error & { status?: number };

export interface ApiRequestOptions extends RequestInit {
  /** Bypass fresh cache hit and force a network fetch (still writes back if epoch matches). */
  forceRefresh?: boolean;
  /** Optional SWR callback invoked when stale cached data is returned immediately and fresh data arrives later. */
  onRevalidated?: (freshData: unknown) => void;
  /** Override which cache prefixes a mutation invalidates. Pass `false` to skip invalidation. */
  invalidatePrefixes?: string[] | false;
}

export async function apiRequest<T>(path: string, options?: ApiRequestOptions): Promise<T> {
  const method = (options?.method || 'GET').toUpperCase();
  const normPath = normalizePath(path);
  const isGet = method === 'GET' && !options?.signal && typeof window !== 'undefined';
  const url = `${API_BASE}${normPath}`;
  const cacheKey = makeCacheKey('obj', normPath);

  const execGet = async (): Promise<T> => {
    const startScope = activeUserScope;
    const startEpoch = getEffectiveEpochForPath(normPath);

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
      if (res.status === 401) {
        handleUnauthorizedResponse(normPath);
      }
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

    // PERF #6: Commit to cache ONLY if neither user scope nor resource epoch changed while in flight.
    if (activeUserScope === startScope && getEffectiveEpochForPath(normPath) === startEpoch) {
      const now = Date.now();
      const { staleMs, gcMs } = getFreshnessForPath(normPath);
      if (responseCache.size > 300) {
        // Evict oldest entries rather than clearing all hot entries
        const oldestKey = responseCache.keys().next().value;
        if (oldestKey) responseCache.delete(oldestKey);
      }
      responseCache.set(cacheKey, {
        data: unwrapped,
        fetchedAt: now,
        staleAt: now + staleMs,
        expiresAt: now + gcMs,
        userScope: startScope,
      });
    } else {
      apiCacheStats.droppedStaleWrites += 1;
    }

    return unwrapped;
  };

  if (isGet) {
    const now = Date.now();
    const cached = !options?.forceRefresh ? responseCache.get(cacheKey) : undefined;
    if (cached && cached.userScope === activeUserScope && cached.expiresAt > now) {
      if (cached.staleAt > now) {
        apiCacheStats.hits += 1;
        return cached.data as T;
      }
      // Stale-while-revalidate (PERF #5): return cached value immediately if caller opted into SWR callback
      // and refresh in background (deduplicated).
      if (options?.onRevalidated) {
        apiCacheStats.staleHits += 1;
        const bgExisting = inFlightGets.get(cacheKey);
        const bgPromise =
          bgExisting ??
          execGet().finally(() => {
            inFlightGets.delete(cacheKey);
          });
        if (!bgExisting) {
          inFlightGets.set(cacheKey, bgPromise);
        }
        const cb = options.onRevalidated;
        void bgPromise.then((fresh) => cb(fresh)).catch(() => {});
        return cached.data as T;
      }
    }

    const existing = inFlightGets.get(cacheKey);
    if (existing) {
      apiCacheStats.deduped += 1;
      return existing as Promise<T>;
    }

    apiCacheStats.misses += 1;
    const promise = execGet().finally(() => {
      inFlightGets.delete(cacheKey);
    });
    inFlightGets.set(cacheKey, promise);
    return promise;
  }

  // Mutation path: invalidate only affected resource prefixes BEFORE sending (bumping epoch so in-flight GETs can't overwrite).
  if (method !== 'GET' && options?.invalidatePrefixes !== false) {
    const prefixes = options?.invalidatePrefixes ?? inferInvalidationPrefixes(normPath);
    if (prefixes.length === 0) {
      invalidateApiCache();
    } else {
      invalidateApiCache(prefixes);
    }
  }

  const isFormData = options?.body instanceof FormData;
  let targetUrl = url;
  const extraHeaders: Record<string, string> = {};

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
          targetUrl = `${DIRECT_API_BASE}${normPath}`;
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
    if (res.status === 401) {
      handleUnauthorizedResponse(normPath);
    }
    const raw = await res.text();
    const err = new Error(extractErrorMessage(raw, res.status)) as ApiError;
    err.status = res.status;
    throw err;
  }

  // Re-invalidate after mutation completes so any GET started during mutation cannot remain cached.
  if (method !== 'GET' && options?.invalidatePrefixes !== false) {
    const prefixes = options?.invalidatePrefixes ?? inferInvalidationPrefixes(normPath);
    if (prefixes.length === 0) {
      invalidateApiCache();
    } else {
      invalidateApiCache(prefixes);
    }
  }

  if (res.status === 204) {
    return {} as T;
  }

  const json = await res.json();
  return json && typeof json === 'object' && 'data' in json
    ? (json as { data: T }).data
    : (json as T);
}

/**
 * Fire-and-forget deduplicated prefetch for hover/focus/idle warming (PERF #11).
 */
export function prefetchApi(path: string) {
  if (typeof window === 'undefined') return;
  const cached = getCachedApiData(path);
  if (cached && !cached.isStale) return;
  void apiRequest(path).catch(() => {});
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

/**
 * Paginated list fetcher integrated with the same user-scoped, epoch-guarded SWR cache & deduplication (PERF #5, #6).
 */
export async function apiRequestList<T>(
  path: string,
  options?: ApiRequestOptions
): Promise<PaginatedResponse<T>> {
  const normPath = normalizePath(path);
  const url = `${API_BASE}${normPath}`;
  const isCacheable = !options?.signal && typeof window !== 'undefined';
  const cacheKey = makeCacheKey('list', normPath);

  const execList = async (): Promise<PaginatedResponse<T>> => {
    const startScope = activeUserScope;
    const startEpoch = getEffectiveEpochForPath(normPath);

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
      if (res.status === 401) {
        handleUnauthorizedResponse(normPath);
      }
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
    const totalPages = Number(
      json?.meta?.total_pages ?? Math.max(1, Math.ceil(total / Math.max(1, pageSize)))
    );
    const result: PaginatedResponse<T> = {
      data,
      meta: { total, page, page_size: pageSize, total_pages: totalPages },
    };

    if (
      isCacheable &&
      activeUserScope === startScope &&
      getEffectiveEpochForPath(normPath) === startEpoch
    ) {
      const now = Date.now();
      const { staleMs, gcMs } = getFreshnessForPath(normPath);
      responseCache.set(cacheKey, {
        data: result,
        fetchedAt: now,
        staleAt: now + staleMs,
        expiresAt: now + gcMs,
        userScope: startScope,
      });
    } else if (isCacheable) {
      apiCacheStats.droppedStaleWrites += 1;
    }

    return result;
  };

  if (isCacheable) {
    const now = Date.now();
    const cached = !options?.forceRefresh ? responseCache.get(cacheKey) : undefined;
    if (cached && cached.userScope === activeUserScope && cached.expiresAt > now) {
      if (cached.staleAt > now) {
        apiCacheStats.hits += 1;
        return cached.data as PaginatedResponse<T>;
      }
      if (options?.onRevalidated) {
        apiCacheStats.staleHits += 1;
        const bgExisting = inFlightGets.get(cacheKey);
        const bgPromise =
          bgExisting ??
          execList().finally(() => {
            inFlightGets.delete(cacheKey);
          });
        if (!bgExisting) {
          inFlightGets.set(cacheKey, bgPromise);
        }
        const cb = options.onRevalidated;
        void bgPromise.then((fresh) => cb(fresh)).catch(() => {});
        return cached.data as PaginatedResponse<T>;
      }
    }

    const existing = inFlightGets.get(cacheKey);
    if (existing) {
      apiCacheStats.deduped += 1;
      return existing as Promise<PaginatedResponse<T>>;
    }

    apiCacheStats.misses += 1;
    const promise = execList().finally(() => {
      inFlightGets.delete(cacheKey);
    });
    inFlightGets.set(cacheKey, promise);
    return promise;
  }

  return execList();
}
