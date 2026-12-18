import { NextRequest, NextResponse } from 'next/server';

const API_BASE = process.env.BACKEND_INTERNAL_URL
  ? `${process.env.BACKEND_INTERNAL_URL.replace(/\/$/, '')}/api/v1`
  : process.env.NEXT_PUBLIC_API_URL?.startsWith('http')
    ? process.env.NEXT_PUBLIC_API_URL
    : 'http://127.0.0.1:8080/api/v1';

export async function proxy(request: NextRequest) {
  const { pathname } = request.nextUrl;

  if (
    pathname.startsWith('/_next') ||
    pathname.startsWith('/api') ||
    pathname === '/favicon.ico'
  ) {
    return NextResponse.next();
  }

  const isAuthPage = pathname === '/login' || pathname === '/signup';
  const cookieHeader = request.headers.get('cookie') || '';

  if (!cookieHeader) {
    if (isAuthPage) {
      return NextResponse.next();
    }
    return NextResponse.redirect(new URL('/login', request.url));
  }

  try {
    const controller = new AbortController();
    const timer = setTimeout(() => controller.abort(), 5000);
    let meRes: Response;
    try {
      meRes = await fetch(`${API_BASE}/auth/me`, {
        method: 'GET',
        headers: {
          Cookie: cookieHeader,
        },
        cache: 'no-store',
        signal: controller.signal,
      });
    } finally {
      clearTimeout(timer);
    }

    if (!meRes.ok) {
      if (isAuthPage) {
        return NextResponse.next();
      }
      return NextResponse.redirect(new URL('/login', request.url));
    }

    const mePayload = await meRes.json();
    const role = String(mePayload?.data?.role || mePayload?.role || '').toUpperCase();

    if (isAuthPage) {
      const target =
        role === 'ADMIN' ? '/admin' : role === 'CONTRACTOR' ? '/contractor' : '/';
      return NextResponse.redirect(new URL(target, request.url));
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