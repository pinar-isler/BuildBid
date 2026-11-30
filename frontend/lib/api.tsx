const API_BASE = process.env.NEXT_PUBLIC_API_URL || 'http://localhost:8080';

export async function apiRequest<T>(path: string, options?: RequestInit): Promise<T> {
  const isFormData = options?.body instanceof FormData;

  const res = await fetch(`${API_BASE}${path}`, {
    ...options,
    headers: {
      ...(isFormData ? {} : { 'Content-Type': 'application/json' }),
      ...options?.headers,
    },
  });

  if (!res.ok) {
    const raw = await res.text();
    let message = `Request failed (${res.status})`;
    try {
      const errData = JSON.parse(raw);
      message = errData.error || errData.message || message;
    } catch {
      if (raw) message = raw;
    }
    throw new Error(message);
  }

  return res.status === 204 ? ({} as T) : res.json();
}