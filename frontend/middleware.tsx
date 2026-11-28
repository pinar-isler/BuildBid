import { NextResponse } from 'next/server';
import type { NextRequest } from 'next/server';

const LANDOWNER_ROUTES = [
  '/workspace',
  '/title-deed-analysis',
  '/reconcile',
  '/comparison-matrix',
];

export function middleware(request: NextRequest) {
  const role = request.cookies.get('buildbid_role')?.value;
  const { pathname } = request.nextUrl;

  // Allow login page and Next.js internal assets
  if (pathname.startsWith('/login') || pathname.startsWith('/_next') || pathname === '/favicon.ico') {
    return NextResponse.next();
  }

  // 1. No verified role cookie -> send to /login
  if (!role) {
    return NextResponse.redirect(new URL('/login', request.url));
  }

  // 2. Contractor trying to access Landowner routes -> redirect to /contractor
  const isLandownerRoute =
    pathname === '/' || LANDOWNER_ROUTES.some((route) => pathname.startsWith(route));

  if (role === 'CONTRACTOR' && isLandownerRoute) {
    return NextResponse.redirect(new URL('/contractor', request.url));
  }

  // 3. Landowner trying to access Contractor portal -> redirect to /
  if (role === 'LANDOWNER' && pathname.startsWith('/contractor')) {
    return NextResponse.redirect(new URL('/', request.url));
  }

  return NextResponse.next();
}

export const config = {
  matcher: ['/((?!api|_next/static|_next/image|favicon.ico).*)'],
};