export default function WorkspaceLoading() {
  return (
    <main className="max-w-7xl mx-auto px-6 py-8 space-y-6 animate-pulse">
      <div className="h-10 w-80 rounded-lg bg-slate-800/80" />
      <div className="grid gap-6 lg:grid-cols-2">
        <div className="h-52 rounded-2xl border border-slate-800 bg-slate-900/70" />
        <div className="h-52 rounded-2xl border border-slate-800 bg-slate-900/70" />
      </div>
      <div className="h-64 rounded-2xl border border-slate-800 bg-slate-900/70" />
    </main>
  );
}
