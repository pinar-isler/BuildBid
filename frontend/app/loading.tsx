export default function Loading() {
  return (
    <main className="max-w-7xl mx-auto px-6 py-8 space-y-6 animate-pulse">
      <div className="h-8 w-56 rounded-lg bg-slate-800/80" />
      <div className="grid gap-4 md:grid-cols-2 lg:grid-cols-3">
        {[1, 2, 3, 4, 5, 6].map((n) => (
          <div key={n} className="h-44 rounded-2xl border border-slate-800 bg-slate-900/70 p-5" />
        ))}
      </div>
    </main>
  );
}
