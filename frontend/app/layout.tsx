import type { Metadata } from 'next';
import Script from 'next/script';
import './globals.css';
import { Suspense } from "react";
import TopNav from "@/components/TopNav";
import { I18nProvider } from "@/lib/i18n";
import { SessionProvider } from "@/lib/sessionContext";

export const metadata: Metadata = {
  title: 'BuildBid Dashboard',
  description: 'Automated decision-support and tender analysis platform',
};

const THEME_INIT_SCRIPT = `
(function() {
  try {
    var saved = localStorage.getItem('buildbid_theme');
    var prefersLight = window.matchMedia && window.matchMedia('(prefers-color-scheme: light)').matches;
    if (saved === 'light' || (!saved && prefersLight)) {
      document.documentElement.classList.add('light');
    } else {
      document.documentElement.classList.remove('light');
    }
  } catch (e) {}
})();
`;

export default function RootLayout({
  children,
}: {
  children: React.ReactNode;
}) {
  return (
    <html lang="en" suppressHydrationWarning>
      <body className="min-h-screen bg-slate-950 text-slate-100 antialiased transition-colors duration-150">
        <Script id="buildbid-theme-init" strategy="beforeInteractive">
          {THEME_INIT_SCRIPT}
        </Script>
        <I18nProvider>
          <SessionProvider>
            <Suspense fallback={<div className="h-16 border-b border-slate-800" />}>
              <TopNav />
            </Suspense>
            <main className="p-6 max-w-7xl mx-auto">
              <Suspense fallback={<div className="text-slate-400">Loading workspace...</div>}>
                {children}
              </Suspense>
            </main>
          </SessionProvider>
        </I18nProvider>
      </body>
    </html>
  );
}