'use client';

import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { MessageSquare, RefreshCw, Send } from 'lucide-react';
import { apiRequest } from '@/lib/api';

interface ChatThread {
  project_id: number;
  project_code: string;
  project_title: string;
  contractor_id: number;
  peer_name: string;
  peer_role: string;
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
  const [selectedThread, setSelectedThread] = useState<ChatThread | null>(null);
  const [messages, setMessages] = useState<ChatMessageItem[]>([]);
  const [search, setSearch] = useState('');
  const [draft, setDraft] = useState('');
  const [loadingThreads, setLoadingThreads] = useState(true);
  const [loadingMessages, setLoadingMessages] = useState(false);
  const [sending, setSending] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const bottomRef = useRef<HTMLDivElement | null>(null);

  const loadThreads = useCallback(async () => {
    try {
      const data = await apiRequest<ChatThread[]>('/api/v1/chat/threads');
      const list = Array.isArray(data) ? data : [];
      setThreads(list);
      setSelectedThread((prev) => {
        if (prev) {
          const match = list.find(
            (t) => t.project_id === prev.project_id && t.contractor_id === prev.contractor_id
          );
          if (match) return match;
        }
        return list[0] ?? null;
      });
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Unable to load chat conversations.');
    } finally {
      setLoadingThreads(false);
    }
  }, []);

  const loadMessages = useCallback(async (thread: ChatThread, silent = false) => {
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
    if (!selectedThread) {
      return;
    }
    const initTimer = window.setTimeout(() => {
      void loadMessages(selectedThread, false);
    }, 0);

    const timer = window.setInterval(() => {
      if (document.visibilityState === 'visible') {
        void loadMessages(selectedThread, true);
      }
    }, 4000);

    const onVisibility = () => {
      if (document.visibilityState === 'visible') {
        void loadMessages(selectedThread, true);
      }
    };
    document.addEventListener('visibilitychange', onVisibility);

    return () => {
      window.clearTimeout(initTimer);
      window.clearInterval(timer);
      document.removeEventListener('visibilitychange', onVisibility);
    };
  }, [selectedThread, loadMessages]);

  useEffect(() => {
    bottomRef.current?.scrollIntoView({ behavior: 'smooth' });
  }, [messages.length]);

  const filteredThreads = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return threads;
    return threads.filter(
      (t) =>
        t.project_code.toLowerCase().includes(q) ||
        t.project_title.toLowerCase().includes(q) ||
        t.peer_name.toLowerCase().includes(q)
    );
  }, [threads, search]);

  const handleSend = async (e?: React.FormEvent) => {
    e?.preventDefault();
    if (!selectedThread) return;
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
                No conversations yet. Contractors appear here once they join a tender.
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
                      active
                        ? 'bg-amber-500/10 border-l-2 border-l-amber-400'
                        : 'hover:bg-slate-800/60'
                    }`}
                  >
                    <div className="flex items-center justify-between gap-2">
                      <span className="font-mono text-[11px] font-semibold text-amber-400 truncate">
                        {t.project_code}
                      </span>
                      <span className="text-[10px] text-slate-500 shrink-0">
                        {formatTime(t.last_at)}
                      </span>
                    </div>
                    <p className="text-xs font-semibold text-white mt-0.5 truncate">
                      {t.peer_name}
                    </p>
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
            </>
          )}
        </section>
      </div>
    </main>
  );
}
