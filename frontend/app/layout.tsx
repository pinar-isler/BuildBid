import type { Metadata } from 'next';
import './globals.css';
import { Suspense } from "react";
import TopNav from "@/components/TopNav";

export const metadata: Metadata = {
  title: 'BuildBid Dashboard',
  description: 'Automated decision-support and tender analysis platform',
};

export default function RootLayout({
  children,
}: {
  children: React.ReactNode;
}) {
  return (
    <html lang="en">
      <body className="min-h-screen bg-slate-950 text-slate-100 antialiased">
        <Suspense fallback={<div className="h-16 border-b border-slate-800" />}>
          <TopNav />
        </Suspense>
        <main className="p-6 max-w-7xl mx-auto">
          <Suspense fallback={<div className="text-slate-400">Loading workspace...</div>}>
            {children}
          </Suspense>
        </main>
      </body>
    </html>
  );
}