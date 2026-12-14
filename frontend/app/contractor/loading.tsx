export default function ContractorLoading() {
  return (
    <main className="w-full px-3 sm:px-5 py-6 animate-pulse">
      <div className="grid grid-cols-1 lg:grid-cols-[340px_minmax(0,1fr)] gap-6">
        <div className="h-[520px] rounded-2xl border border-slate-800 bg-slate-900/70" />
        <div className="space-y-6">
          <div className="h-12 w-72 rounded-lg bg-slate-800/80" />
          <div className="h-64 rounded-2xl border border-slate-800 bg-slate-900/70" />
        </div>
      </div>
    </main>
  );
}
