const API_BASE = process.env.NEXT_PUBLIC_API_URL || 'http://localhost:8080/api/v1';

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
export type ApiRequestOptions = RequestInit & { timeoutMs?: number };

export async function apiRequest<T>(path: string, options?: ApiRequestOptions): Promise<T> {
  const { timeoutMs, signal: externalSignal, ...fetchOptions } = options ?? {};
  const isFormData = fetchOptions.body instanceof FormData;
  const normalizedPath = path.startsWith('/api/v1') ? path.slice('/api/v1'.length) : path;
  const url = `${API_BASE}${normalizedPath.startsWith('/') ? '' : '/'}${normalizedPath}`;

  const effectiveTimeout = timeoutMs ?? (isFormData ? 90_000 : 30_000);
  const controller = new AbortController();
  let timedOut = false;
  const timer = globalThis.setTimeout(() => {
    timedOut = true;
    controller.abort();
  }, effectiveTimeout);

  const onExternalAbort = () => controller.abort();
  if (externalSignal) {
    if (externalSignal.aborted) {
      controller.abort();
    } else {
      externalSignal.addEventListener('abort', onExternalAbort, { once: true });
    }
  }

  let res: Response;
  try {
    res = await fetch(url, {
      ...fetchOptions,
      signal: controller.signal,
      credentials: fetchOptions.credentials ?? 'include',
      headers: {
        ...(isFormData ? {} : { 'Content-Type': 'application/json' }),
        ...fetchOptions.headers,
      },
    });
  } catch (err) {
    if (timedOut) {
      const timeoutErr = new Error(
        `Request timed out after ${Math.round(effectiveTimeout / 1000)}s. Please try again.`
      ) as ApiError;
      timeoutErr.status = 408;
      throw timeoutErr;
    }
    throw err;
  } finally {
    globalThis.clearTimeout(timer);
    if (externalSignal) {
      externalSignal.removeEventListener('abort', onExternalAbort);
    }
  }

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
  if (json && typeof json === 'object' && 'data' in json) {
    return (json as { data: T }).data;
  }
  return json as T;
}