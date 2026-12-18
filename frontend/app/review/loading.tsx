export default function ReviewLoading() {
  return (
    <main className="max-w-7xl mx-auto px-6 py-8 space-y-6 animate-pulse">
      <div className="h-10 w-64 rounded-lg bg-slate-800/80" />
      <div className="h-16 rounded-2xl border border-slate-800 bg-slate-900/70" />
      <div className="space-y-3">
        {[1, 2, 3].map((n) => (
          <div key={n} className="h-36 rounded-2xl border border-slate-800 bg-slate-900/70" />
        ))}
      </div>
    </main>
  );
}
