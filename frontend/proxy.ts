import { NextRequest, NextResponse } from 'next/server';

const API_BASE = process.env.BACKEND_INTERNAL_URL
  ? `${process.env.BACKEND_INTERNAL_URL.replace(/\/$/, '')}/api/v1`
  : process.env.NEXT_PUBLIC_API_URL?.startsWith('http')
    ? process.env.NEXT_PUBLIC_API_URL
    : 'http://127.0.0.1:8080/api/v1';

const CACHE_ENABLED = !['false', '0'].includes(
  String(process.env.CACHE_ENABLED ?? '').trim().toLowerCase()
);
const RAW_PROXY_TTL = Number(process.env.PROXY_SESSION_CACHE_TTL_SECONDS || 25);
const SESSION_CACHE_TTL_MS =
  Math.min(30, Math.max(1, Number.isFinite(RAW_PROXY_TTL) && RAW_PROXY_TTL > 0 ? RAW_PROXY_TTL : 25)) *
  1000;
const sessionCache = new Map<string, { role: string; expiresAt: number }>();

function extractAuthCookieToken(cookieHeader: string): string | null {
  const match = cookieHeader.match(/(?:^|;\s*)buildbid_token=([^;]+)/);
  return match ? decodeURIComponent(match[1]) : null;
}

async function sha256Hex(input: string): Promise<string> {
  const data = new TextEncoder().encode(input);
  const digest = await crypto.subtle.digest('SHA-256', data);
  return Array.from(new Uint8Array(digest))
    .map((b) => b.toString(16).padStart(2, '0'))
    .join('');
}

function base64UrlToUint8Array(b64url: string): Uint8Array {
  const pad = '='.repeat((4 - (b64url.length % 4)) % 4);
  const b64 = (b64url + pad).replace(/-/g, '+').replace(/_/g, '/');
  const raw = atob(b64);
  const out = new Uint8Array(raw.length);
  for (let i = 0; i < raw.length; i++) out[i] = raw.charCodeAt(i);
  return out;
}

async function tryVerifyJwtLocally(token: string, secret: string): Promise<{ role: string } | null> {
  try {
    const parts = token.split('.');
    if (parts.length !== 3) return null;
    const key = await crypto.subtle.importKey(
      'raw',
      new TextEncoder().encode(secret),
      { name: 'HMAC', hash: 'SHA-256' },
      false,
      ['verify']
    );
    const sigBytes = base64UrlToUint8Array(parts[2]);
    const valid = await crypto.subtle.verify(
      'HMAC',
      key,
      sigBytes.buffer as ArrayBuffer,
      new TextEncoder().encode(`${parts[0]}.${parts[1]}`)
    );
    if (!valid) return null;
    const payload = JSON.parse(new TextDecoder().decode(base64UrlToUint8Array(parts[1]))) as {
      role?: string;
      exp?: number;
    };
    const nowSec = Math.floor(Date.now() / 1000);
    // Fall back to /auth/me if token expires within 60s so deactivation/refresh checks stay fresh
    if (!payload.exp || payload.exp - nowSec < 60) return null;
    return { role: String(payload.role || '').toUpperCase() };
  } catch {
    return null;
  }
}

export async function proxy(request: NextRequest) {
  const { pathname } = request.nextUrl;

  if (
    pathname.startsWith('/_next') ||
    pathname.startsWith('/api') ||
    pathname === '/favicon.ico' ||
    /\.(?:png|jpg|jpeg|svg|gif|webp|ico|css|js|woff2?)$/i.test(pathname)
  ) {
    return NextResponse.next();
  }

  // Skip heavy auth backend round-trip on Next.js router prefetches
  if (
    request.headers.get('next-router-prefetch') === '1' ||
    request.headers.get('purpose') === 'prefetch'
  ) {
    return NextResponse.next();
  }

  const isAuthPage =
    pathname === '/login' ||
    pathname === '/signup' ||
    pathname === '/forgot-password';

  // If redirected here after a 401/expired session, clear any stale auth cookie and allow /login to render without bouncing.
  if (isAuthPage && request.nextUrl.searchParams.get('expired') === '1') {
    const res = NextResponse.next();
    res.cookies.delete('buildbid_token');
    return res;
  }

  const cookieHeader = request.headers.get('cookie') || '';

  if (!cookieHeader) {
    if (isAuthPage) {
      return NextResponse.next();
    }
    return NextResponse.redirect(new URL('/login', request.url));
  }

  try {
    let role = '';
    const token = extractAuthCookieToken(cookieHeader);
    const jwtSecret = process.env.JWT_SECRET;

    if (token && jwtSecret) {
      const local = await tryVerifyJwtLocally(token, jwtSecret);
      if (local?.role) {
        role = local.role;
      }
    }

    if (!role) {
      const cacheKey = await sha256Hex(token || cookieHeader);
      const cached = CACHE_ENABLED ? sessionCache.get(cacheKey) : undefined;
      if (cached && cached.expiresAt > Date.now()) {
        role = cached.role;
      } else {
        const meRes = await fetch(`${API_BASE}/auth/me`, {
          method: 'GET',
          headers: { Cookie: cookieHeader },
          cache: 'no-store',
        });

        if (!meRes.ok) {
          sessionCache.delete(cacheKey);
          if (isAuthPage) return NextResponse.next();
          return NextResponse.redirect(new URL('/login', request.url));
        }

        const mePayload = await meRes.json();
        role = String(mePayload?.data?.role || mePayload?.role || '').toUpperCase();
        if (CACHE_ENABLED) {
          if (sessionCache.size > 1000) sessionCache.clear();
          sessionCache.set(cacheKey, {
            role,
            expiresAt: Date.now() + SESSION_CACHE_TTL_MS,
          });
        }
      }
    }

    if (isAuthPage) {
      const target =
        role === 'ADMIN' ? '/admin' : role === 'CONTRACTOR' ? '/contractor' : '/';
      return NextResponse.redirect(new URL(target, request.url));
    }

    if (role === 'ADMIN' && pathname.startsWith('/chat')) {
      return NextResponse.redirect(new URL('/admin', request.url));
    }

    if (pathname.startsWith('/admin') && role !== 'ADMIN') {
      const fallback = role === 'CONTRACTOR' ? '/contractor' : '/';
      return NextResponse.redirect(new URL(fallback, request.url));
    }

    const isLandownerOnlyRoute =
      pathname === '/' ||
      pathname.startsWith('/workspace') ||
      pathname.startsWith('/title-deed-analysis') ||
      pathname.startsWith('/comparison-matrix') ||
      pathname.startsWith('/reconcile');

    if (role === 'CONTRACTOR' && isLandownerOnlyRoute) {
      return NextResponse.redirect(new URL('/contractor', request.url));
    }

    if (role === 'LANDOWNER' && pathname.startsWith('/contractor')) {
      return NextResponse.redirect(new URL('/', request.url));
    }

    return NextResponse.next();
  } catch {
    if (isAuthPage) {
      return NextResponse.next();
    }
    return NextResponse.redirect(new URL('/login', request.url));
  }
}

export const config = {
  matcher: ['/((?!_next/static|_next/image|favicon.ico).*)'],
};
