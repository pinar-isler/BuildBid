'use client';

import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Archive, Lock, MessageSquare, RefreshCw, Send } from 'lucide-react';
import { apiRequest } from '@/lib/api';

interface ChatThread {
  project_id: number;
  project_code: string;
  project_title: string;
  project_status?: string;
  is_archived?: boolean;
  unread_count?: number;
  contractor_id: number;
  peer_name: string;
  peer_role: string;
  peer_logo_url?: string;
  last_message?: string;
  last_at?: string;
}

interface ChatMessageItem {
  id: number;
  procurement_project_id: number;
  contractor_id: number;
  sender_id: number;
  sender_name: string;
  sender_role: string;
  body: string;
  created_at: string;
}

interface SessionUser {
  id: number;
  role: string;
  full_name?: string;
}

function formatTime(iso?: string): string {
  if (!iso) return '';
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  return d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
}

export default function ChatPage() {
  const [me, setMe] = useState<SessionUser | null>(null);
  const [threads, setThreads] = useState<ChatThread[]>([]);
  const [tab, setTab] = useState<'active' | 'archived'>('active');
  const [selectedThread, setSelectedThread] = useState<ChatThread | null>(null);
  const [messages, setMessages] = useState<ChatMessageItem[]>([]);
  const [search, setSearch] = useState('');
  const [draft, setDraft] = useState('');
  const [loadingThreads, setLoadingThreads] = useState(true);
  const [loadingMessages, setLoadingMessages] = useState(false);
  const [sending, setSending] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const bottomRef = useRef<HTMLDivElement | null>(null);
  const messagesInFlightRef = useRef(false);
  const selectedKey = selectedThread ? `${selectedThread.project_id}-${selectedThread.contractor_id}` : '';
  const selectedThreadRef = useRef<ChatThread | null>(null);
  selectedThreadRef.current = selectedThread;

  const loadThreads = useCallback(async () => {
    try {
      const data = await apiRequest<ChatThread[]>('/api/v1/chat/threads?scope=all');
      const rawList = Array.isArray(data) ? data : [];
      // Strictly deduplicate by (project_id, contractor_id) so archived threads never duplicate active ones.
      const dedupMap = new Map<string, ChatThread>();
      for (const item of rawList) {
        const key = `${item.project_id}-${item.contractor_id}`;
        if (!dedupMap.has(key)) {
          dedupMap.set(key, item);
        }
      }
      const list = Array.from(dedupMap.values());
      setThreads(list);
      setSelectedThread((prev) => {
        if (prev) {
          const match = list.find(
            (t) => t.project_id === prev.project_id && t.contractor_id === prev.contractor_id
          );
          if (match) return match;
        }
        return list.find((t) => !t.is_archived) ?? list[0] ?? null;
      });
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Unable to load chat conversations.');
    } finally {
      setLoadingThreads(false);
    }
  }, []);

  const markThreadRead = useCallback(async (projectId: number) => {
    try {
      await apiRequest(`/api/v1/projects/${projectId}/chat/read`, { method: 'POST' });
      setThreads((prev) =>
        prev.map((t) => (t.project_id === projectId ? { ...t, unread_count: 0 } : t))
      );
      window.dispatchEvent(new Event('notifications:refresh'));
    } catch {
      // non-fatal
    }
  }, []);

  const loadMessages = useCallback(async (thread: ChatThread, silent = false) => {
    if (silent && messagesInFlightRef.current) return;
    messagesInFlightRef.current = true;
    if (!silent) setLoadingMessages(true);
    try {
      const qs = `?contractor_id=${thread.contractor_id}`;
      const data = await apiRequest<ChatMessageItem[]>(
        `/api/v1/projects/${thread.project_id}/chat/messages${qs}`
      );
      setMessages(Array.isArray(data) ? data : []);
      setError(null);
    } catch (err) {
      if (!silent) {
        setError(err instanceof Error ? err.message : 'Unable to load messages.');
      }
    } finally {
      messagesInFlightRef.current = false;
      if (!silent) setLoadingMessages(false);
    }
  }, []);

  useEffect(() => {
    let active = true;
    (async () => {
      try {
        const user = await apiRequest<SessionUser>('/api/v1/auth/me');
        if (active) setMe(user);
      } catch {
        // handled by proxy/API
      }
      if (active) await loadThreads();
    })();
    return () => {
      active = false;
    };
  }, [loadThreads]);

  useEffect(() => {
    const current = selectedThreadRef.current;
    if (!selectedKey || !current) {
      return;
    }
    const initTimer = window.setTimeout(() => {
      void loadMessages(current, false);
      if (!current.is_archived && (current.unread_count ?? 0) > 0) {
        void markThreadRead(current.project_id);
      }
    }, 0);

    // Archived conversations are read-only and do not poll for live updates or notifications.
    if (current.is_archived) {
      return () => {
        window.clearTimeout(initTimer);
      };
    }

    const timer = window.setInterval(() => {
      const latest = selectedThreadRef.current;
      if (latest && !latest.is_archived && document.visibilityState === 'visible') {
        void loadMessages(latest, true);
      }
    }, 8000);

    const onVisibility = () => {
      const latest = selectedThreadRef.current;
      if (latest && !latest.is_archived && document.visibilityState === 'visible') {
        void loadMessages(latest, true);
      }
    };
    document.addEventListener('visibilitychange', onVisibility);

    return () => {
      window.clearTimeout(initTimer);
      window.clearInterval(timer);
      document.removeEventListener('visibilitychange', onVisibility);
    };
  }, [selectedKey, loadMessages, markThreadRead]);

  useEffect(() => {
    bottomRef.current?.scrollIntoView({ behavior: 'smooth' });
  }, [messages.length]);

  const activeThreads = useMemo(() => threads.filter((t) => !t.is_archived), [threads]);
  const archivedThreads = useMemo(() => threads.filter((t) => Boolean(t.is_archived)), [threads]);

  const filteredThreads = useMemo(() => {
    const pool = tab === 'archived' ? archivedThreads : activeThreads;
    const q = search.trim().toLowerCase();
    if (!q) return pool;
    return pool.filter(
      (t) =>
        t.project_code.toLowerCase().includes(q) ||
        t.project_title.toLowerCase().includes(q) ||
        t.peer_name.toLowerCase().includes(q)
    );
  }, [tab, activeThreads, archivedThreads, search]);

  const handleSend = async (e?: React.FormEvent) => {
    e?.preventDefault();
    if (!selectedThread || selectedThread.is_archived) return;
    const text = draft.trim();
    if (!text || sending) return;

    setSending(true);
    setError(null);
    try {
      const created = await apiRequest<ChatMessageItem>(
        `/api/v1/projects/${selectedThread.project_id}/chat/messages`,
        {
          method: 'POST',
          body: JSON.stringify({
            contractor_id: selectedThread.contractor_id,
            body: text,
          }),
        }
      );
      setMessages((prev) => [...prev, created]);
      setThreads((prev) =>
        prev.map((t) =>
          t.project_id === selectedThread.project_id &&
          t.contractor_id === selectedThread.contractor_id
            ? { ...t, last_message: created.body, last_at: created.created_at }
            : t
        )
      );
      setDraft('');
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to send message.');
    } finally {
      setSending(false);
    }
  };

  return (
    <main className="max-w-7xl mx-auto px-4 sm:px-6 py-6">
      <div className="grid grid-cols-1 lg:grid-cols-[320px_minmax(0,1fr)] gap-5 h-[calc(100vh-7rem)] min-h-[520px]">
        {/* Conversations sidebar */}
        <aside className="rounded-2xl border border-slate-800 bg-slate-900 flex flex-col overflow-hidden">
          <div className="p-4 border-b border-slate-800 space-y-3">
            <div className="flex items-center justify-between">
              <div className="flex items-center gap-2">
                <MessageSquare size={16} className="text-amber-400" />
                <h1 className="text-sm font-bold text-white">Tender Chat</h1>
              </div>
              <button
                type="button"
                onClick={() => void loadThreads()}
                className="rounded-lg border border-slate-700 bg-slate-800 hover:bg-slate-700 p-1.5 text-slate-300 transition"
                title="Refresh conversations"
              >
                <RefreshCw size={13} />
              </button>
            </div>
            <div className="grid grid-cols-2 gap-1.5 rounded-xl bg-slate-950 p-1 border border-slate-800">
              <button
                type="button"
                onClick={() => {
                  setTab('active');
                  if (selectedThread?.is_archived) {
                    setSelectedThread(activeThreads[0] ?? null);
                  }
                }}
                className={`rounded-lg py-1.5 text-xs font-semibold transition ${
                  tab === 'active'
                    ? 'bg-amber-500 text-slate-950'
                    : 'text-slate-400 hover:text-white'
                }`}
              >
                Active ({activeThreads.length})
              </button>
              <button
                type="button"
                onClick={() => {
                  setTab('archived');
                  if (!selectedThread?.is_archived) {
                    setSelectedThread(archivedThreads[0] ?? null);
                  }
                }}
                className={`rounded-lg py-1.5 text-xs font-semibold transition inline-flex items-center justify-center gap-1 ${
                  tab === 'archived'
                    ? 'bg-slate-700 text-white'
                    : 'text-slate-400 hover:text-white'
                }`}
              >
                <Archive size={11} /> Archived ({archivedThreads.length})
              </button>
            </div>
            <input
              type="text"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="Search tender or contact..."
              className="w-full rounded-xl border border-slate-700 bg-slate-950 px-3 py-2 text-xs text-white placeholder-slate-500 focus:border-amber-500 focus:outline-none"
            />
          </div>

          <div className="flex-1 overflow-y-auto divide-y divide-slate-800/70">
            {loadingThreads ? (
              <p className="p-5 text-xs text-slate-400">Loading conversations...</p>
            ) : filteredThreads.length === 0 ? (
              <p className="p-5 text-xs text-slate-400">
                {tab === 'archived'
                  ? 'No archived conversations. Closed or completed tenders appear here in read-only mode.'
                  : 'No active conversations yet. Contractors appear here once they join a tender.'}
              </p>
            ) : (
              filteredThreads.map((t) => {
                const active =
                  selectedThread?.project_id === t.project_id &&
                  selectedThread?.contractor_id === t.contractor_id;
                return (
                  <button
                    key={`${t.project_id}-${t.contractor_id}`}
                    type="button"
                    onClick={() => setSelectedThread(t)}
                    className={`w-full text-left px-4 py-3 transition ${
                      t.is_archived ? 'opacity-75' : ''
                    } ${
                      active
                        ? t.is_archived
                          ? 'bg-slate-800/80 border-l-2 border-l-slate-400'
                          : 'bg-amber-500/10 border-l-2 border-l-amber-400'
                        : 'hover:bg-slate-800/60'
                    }`}
                  >
                    <div className="flex items-center justify-between gap-2">
                      <div className="flex items-center gap-1.5 min-w-0">
                        <span className={`font-mono text-[11px] font-semibold truncate ${t.is_archived ? 'text-slate-400' : 'text-amber-400'}`}>
                          {t.project_code}
                        </span>
                        {t.is_archived && (
                          <span className="inline-flex items-center gap-0.5 rounded bg-slate-800 border border-slate-700 px-1.5 py-0.5 text-[9px] font-semibold text-slate-400">
                            <Lock size={8} /> Read-only
                          </span>
                        )}
                      </div>
                      <div className="flex items-center gap-1.5 shrink-0">
                        {!t.is_archived && (t.unread_count ?? 0) > 0 && (
                          <span className="inline-flex items-center justify-center rounded-full bg-amber-500 px-1.5 text-[10px] font-bold text-slate-950">
                            {t.unread_count}
                          </span>
                        )}
                        <span className="text-[10px] text-slate-500">
                          {formatTime(t.last_at)}
                        </span>
                      </div>
                    </div>
                    <div className="flex items-center gap-2 mt-1">
                      {t.peer_logo_url ? (
                        // eslint-disable-next-line @next/next/no-img-element
                        <img
                          src={t.peer_logo_url}
                          alt={t.peer_name}
                          className="h-5 w-5 rounded-full object-cover border border-slate-700 shrink-0"
                        />
                      ) : null}
                      <p className="text-xs font-semibold text-white truncate">
                        {t.peer_name}
                      </p>
                    </div>
                    <p className="text-[11px] text-slate-400 truncate">{t.project_title}</p>
                    {t.last_message && (
                      <p className="text-[11px] text-slate-500 mt-1 truncate">{t.last_message}</p>
                    )}
                  </button>
                );
              })
            )}
          </div>
        </aside>

        {/* Active conversation */}
        <section className="rounded-2xl border border-slate-800 bg-slate-900 flex flex-col overflow-hidden">
          {!selectedThread ? (
            <div className="flex-1 flex flex-col items-center justify-center p-8 text-center text-slate-400">
              <MessageSquare size={32} className="text-slate-600 mb-3" />
              <p className="text-sm font-medium text-slate-200">Select a tender conversation</p>
              <p className="text-xs text-slate-500 mt-1 max-w-sm">
                Choose a thread on the left to message directly with the landowner or contractor for that tender.
              </p>
            </div>
          ) : (
            <>
              <div className="px-5 py-3.5 border-b border-slate-800 bg-slate-900/95 flex items-center justify-between gap-3">
                <div className="min-w-0">
                  <div className="flex items-center gap-2">
                    <h2 className="text-sm font-bold text-white truncate">
                      {selectedThread.peer_name}
                    </h2>
                    <span
                      className={`rounded px-2 py-0.5 text-[10px] font-semibold ${
                        selectedThread.peer_role === 'LANDOWNER'
                          ? 'bg-amber-500/15 text-amber-300 border border-amber-500/30'
                          : 'bg-blue-500/15 text-blue-300 border border-blue-500/30'
                      }`}
                    >
                      {selectedThread.peer_role}
                    </span>
                  </div>
                  <p className="text-xs text-slate-400 truncate">
                    <span className="font-mono text-amber-400">{selectedThread.project_code}</span>{' '}
                    &bull; {selectedThread.project_title}
                  </p>
                </div>
              </div>

              {error && (
                <div className="mx-5 mt-3 rounded-xl border border-red-500/40 bg-red-950/50 px-3.5 py-2 text-xs text-red-200">
                  {error}
                </div>
              )}

              <div className="flex-1 overflow-y-auto p-5 space-y-3 bg-slate-950/40">
                {loadingMessages ? (
                  <p className="text-xs text-slate-400 text-center py-8">Loading messages...</p>
                ) : messages.length === 0 ? (
                  <p className="text-xs text-slate-500 text-center py-8">
                    No messages yet. Say hello to start the conversation.
                  </p>
                ) : (
                  messages.map((m) => {
                    const isMine = me?.id === m.sender_id;
                    return (
                      <div
                        key={m.id}
                        className={`flex flex-col ${isMine ? 'items-end' : 'items-start'}`}
                      >
                        <div className="flex items-center gap-1.5 mb-1 px-1">
                          <span className="text-[11px] font-medium text-slate-400">
                            {isMine ? 'You' : m.sender_name}
                          </span>
                          <span className="text-[10px] text-slate-500">
                            {formatTime(m.created_at)}
                          </span>
                        </div>
                        <div
                          className={`max-w-[78%] rounded-2xl px-4 py-2.5 text-xs whitespace-pre-wrap break-words ${
                            isMine
                              ? 'bg-amber-500 text-slate-950 font-medium rounded-br-sm'
                              : 'bg-slate-800 text-slate-100 border border-slate-700 rounded-bl-sm'
                          }`}
                        >
                          {m.body}
                        </div>
                      </div>
                    );
                  })
                )}
                <div ref={bottomRef} />
              </div>

              {selectedThread.is_archived ? (
                <div className="px-5 py-3.5 border-t border-slate-800 bg-slate-950/80 flex items-center justify-center gap-2 text-xs text-slate-400">
                  <Lock size={13} className="text-slate-500" />
                  This conversation is archived and read-only. Notifications and new messages are disabled.
                </div>
              ) : (
                <form
                  onSubmit={handleSend}
                  className="p-4 border-t border-slate-800 bg-slate-900 flex items-end gap-3"
                >
                  <textarea
                    rows={1}
                    value={draft}
                    onChange={(e) => setDraft(e.target.value)}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter' && !e.shiftKey) {
                        e.preventDefault();
                        void handleSend();
                      }
                    }}
                    placeholder="Write a message... (Enter to send, Shift+Enter for newline)"
                    className="flex-1 resize-none rounded-xl border border-slate-700 bg-slate-950 px-3.5 py-2.5 text-xs text-white placeholder-slate-500 focus:border-amber-500 focus:outline-none"
                  />
                  <button
                    type="submit"
                    disabled={!draft.trim() || sending}
                    className="inline-flex items-center gap-1.5 rounded-xl bg-amber-500 hover:bg-amber-400 disabled:opacity-40 px-4 py-2.5 text-xs font-semibold text-slate-950 transition"
                  >
                    <Send size={13} />
                    {sending ? 'Sending...' : 'Send'}
                  </button>
                </form>
              )}
            </>
          )}
        </section>
      </div>
    </main>
  );
}
