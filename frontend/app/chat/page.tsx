'use client';

import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { Archive, ArchiveRestore, MessageSquare, RefreshCw, Send, Trash2 } from 'lucide-react';
import { ConfirmDialog, EmptyState, Spinner, Toast, type ToastVariant } from '@/components/ui';
import { usePolling } from '@/hooks/usePolling';
import { apiRequest } from '@/lib/api';
import { formatTime } from '@/lib/format';
import type { ChatMessageItem, ChatThread, NotificationItem, SessionUser } from '@/lib/types';

const CHAT_PAGE_SIZE = 50;

export default function ChatPage() {
  const [me, setMe] = useState<SessionUser | null>(null);
  const [threads, setThreads] = useState<ChatThread[]>([]);
  const [selectedThread, setSelectedThread] = useState<ChatThread | null>(null);
  const [messages, setMessages] = useState<ChatMessageItem[]>([]);
  const [search, setSearch] = useState('');
  const [showArchived, setShowArchived] = useState(false);
  const [draft, setDraft] = useState('');
  const [loadingThreads, setLoadingThreads] = useState(true);
  const [loadingMessages, setLoadingMessages] = useState(false);
  const [loadingOlder, setLoadingOlder] = useState(false);
  const [hasMoreOlder, setHasMoreOlder] = useState(false);
  const [sending, setSending] = useState(false);
  const [archiving, setArchiving] = useState(false);
  const [confirmDeleteOpen, setConfirmDeleteOpen] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const [toast, setToast] = useState<{ message: string; variant: ToastVariant } | null>(null);
  const [error, setError] = useState<string | null>(null);

  const bottomRef = useRef<HTMLDivElement | null>(null);
  const scrollContainerRef = useRef<HTMLDivElement | null>(null);
  const selectedThreadRef = useRef<ChatThread | null>(null);
  const shouldScrollBottomRef = useRef(true);

  useEffect(() => {
    selectedThreadRef.current = selectedThread;
  }, [selectedThread]);

  const loadThreads = useCallback(async () => {
    try {
      const data = await apiRequest<ChatThread[]>('/chat/threads');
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
    if (!silent) {
      setLoadingMessages(true);
      shouldScrollBottomRef.current = true;
    }
    try {
      const qs = `?contractor_id=${thread.contractor_id}&limit=${CHAT_PAGE_SIZE}`;
      const data = await apiRequest<ChatMessageItem[]>(
        `/projects/${thread.project_id}/chat/messages${qs}`
      );
      const list = Array.isArray(data) ? data : [];
      setMessages((prev) => {
        if (!silent || prev.length <= CHAT_PAGE_SIZE) {
          setHasMoreOlder(list.length === CHAT_PAGE_SIZE);
          return list;
        }
        const existingById = new Map(prev.map((m) => [m.id, m]));
        for (const m of list) {
          existingById.set(m.id, m);
        }
        return Array.from(existingById.values()).sort((a, b) => a.id - b.id);
      });
      setThreads((prev) =>
        prev.map((t) =>
          t.project_id === thread.project_id && t.contractor_id === thread.contractor_id
            ? { ...t, unread_count: 0 }
            : t
        )
      );
      setError(null);
    } catch (err) {
      if (!silent) {
        setError(err instanceof Error ? err.message : 'Unable to load messages.');
      }
    } finally {
      if (!silent) setLoadingMessages(false);
    }
  }, []);

  const loadOlderMessages = useCallback(async () => {
    const thread = selectedThreadRef.current;
    if (!thread || loadingOlder || !hasMoreOlder || messages.length === 0) return;

    const oldestId = messages[0].id;
    const container = scrollContainerRef.current;
    const prevScrollHeight = container?.scrollHeight ?? 0;

    setLoadingOlder(true);
    shouldScrollBottomRef.current = false;
    try {
      const qs = `?contractor_id=${thread.contractor_id}&limit=${CHAT_PAGE_SIZE}&before_id=${oldestId}`;
      const older = await apiRequest<ChatMessageItem[]>(
        `/projects/${thread.project_id}/chat/messages${qs}`
      );
      const olderList = Array.isArray(older) ? older : [];
      setHasMoreOlder(olderList.length === CHAT_PAGE_SIZE);
      if (olderList.length > 0) {
        setMessages((prev) => {
          const seen = new Set(prev.map((m) => m.id));
          const uniqueOlder = olderList.filter((m) => !seen.has(m.id));
          return [...uniqueOlder, ...prev];
        });
        window.requestAnimationFrame(() => {
          if (container) {
            container.scrollTop = container.scrollHeight - prevScrollHeight;
          }
        });
      }
    } catch {
      // ignore transient pagination errors
    } finally {
      setLoadingOlder(false);
    }
  }, [hasMoreOlder, loadingOlder, messages]);

  useEffect(() => {
    let active = true;
    (async () => {
      try {
        const user = await apiRequest<SessionUser>('/auth/me');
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
    if (!selectedThread) return;
    const initTimer = window.setTimeout(() => {
      void loadMessages(selectedThread, false);
    }, 0);
    return () => window.clearTimeout(initTimer);
  }, [selectedThread, loadMessages]);

  const pollSelectedThread = useCallback(() => {
    if (selectedThreadRef.current) {
      void loadMessages(selectedThreadRef.current, true);
    }
  }, [loadMessages]);

  usePolling(pollSelectedThread, 8000, Boolean(selectedThread));

  // Live SSE updates: refresh threads and active conversation when a CHAT_MESSAGE notification arrives.
  useEffect(() => {
    const onIncomingNotification = (event: Event) => {
      const notif = (event as CustomEvent<NotificationItem>).detail;
      if (!notif || notif.type !== 'CHAT_MESSAGE') return;
      void loadThreads();
      const active = selectedThreadRef.current;
      if (active && notif.project_id === active.project_id) {
        shouldScrollBottomRef.current = true;
        void loadMessages(active, true);
      }
    };

    window.addEventListener('notifications:incoming', onIncomingNotification);
    return () => {
      window.removeEventListener('notifications:incoming', onIncomingNotification);
    };
  }, [loadMessages, loadThreads]);

  useEffect(() => {
    if (shouldScrollBottomRef.current) {
      bottomRef.current?.scrollIntoView({ behavior: 'smooth' });
    }
  }, [messages.length]);

  const activeCount = useMemo(
    () => threads.filter((t) => !t.is_archived).length,
    [threads]
  );
  const archivedCount = useMemo(
    () => threads.filter((t) => Boolean(t.is_archived)).length,
    [threads]
  );

  const filteredThreads = useMemo(() => {
    const q = search.trim().toLowerCase();
    return threads.filter((t) => {
      if (Boolean(t.is_archived) !== showArchived) return false;
      if (!q) return true;
      return (
        t.project_code.toLowerCase().includes(q) ||
        t.project_title.toLowerCase().includes(q) ||
        t.peer_name.toLowerCase().includes(q)
      );
    });
  }, [threads, search, showArchived]);

  const handleToggleArchive = async () => {
    if (!selectedThread || archiving) return;
    const nextArchived = !Boolean(selectedThread.is_archived);
    setArchiving(true);
    try {
      await apiRequest(`/projects/${selectedThread.project_id}/chat/archive`, {
        method: 'PATCH',
        body: JSON.stringify({
          contractor_id: selectedThread.contractor_id,
          archived: nextArchived,
        }),
      });
      setThreads((prev) =>
        prev.map((t) =>
          t.project_id === selectedThread.project_id &&
          t.contractor_id === selectedThread.contractor_id
            ? { ...t, is_archived: nextArchived }
            : t
        )
      );
      setSelectedThread((prev) => (prev ? { ...prev, is_archived: nextArchived } : null));
      setToast({
        message: nextArchived ? 'Conversation archived.' : 'Conversation moved back to active.',
        variant: 'success',
      });
    } catch (err) {
      setToast({
        message: err instanceof Error ? err.message : 'Failed to update archive state.',
        variant: 'error',
      });
    } finally {
      setArchiving(false);
    }
  };

  const handleDeleteChat = async () => {
    if (!selectedThread || deleting) return;
    setDeleting(true);
    try {
      await apiRequest(
        `/projects/${selectedThread.project_id}/chat?contractor_id=${selectedThread.contractor_id}`,
        { method: 'DELETE' }
      );
      setMessages([]);
      setThreads((prev) =>
        prev.map((t) =>
          t.project_id === selectedThread.project_id &&
          t.contractor_id === selectedThread.contractor_id
            ? { ...t, last_message: undefined, last_at: undefined, unread_count: 0 }
            : t
        )
      );
      setConfirmDeleteOpen(false);
      setToast({ message: 'Chat messages deleted.', variant: 'success' });
    } catch (err) {
      setToast({
        message: err instanceof Error ? err.message : 'Failed to delete chat.',
        variant: 'error',
      });
    } finally {
      setDeleting(false);
    }
  };

  const handleSend = async (e?: React.FormEvent) => {
    e?.preventDefault();
    if (!selectedThread) return;
    const text = draft.trim();
    if (!text || sending) return;

    setSending(true);
    setError(null);
    shouldScrollBottomRef.current = true;
    try {
      const created = await apiRequest<ChatMessageItem>(
        `/projects/${selectedThread.project_id}/chat/messages`,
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
            ? { ...t, last_message: created.body, last_at: created.created_at, unread_count: 0 }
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
            <div className="grid grid-cols-2 gap-1.5 rounded-xl bg-slate-950 p-1 border border-slate-800">
              <button
                type="button"
                onClick={() => setShowArchived(false)}
                className={`rounded-lg py-1 text-[11px] font-semibold transition ${
                  !showArchived ? 'bg-amber-500 text-slate-950' : 'text-slate-400 hover:text-white'
                }`}
              >
                Active ({activeCount})
              </button>
              <button
                type="button"
                onClick={() => setShowArchived(true)}
                className={`rounded-lg py-1 text-[11px] font-semibold transition ${
                  showArchived ? 'bg-amber-500 text-slate-950' : 'text-slate-400 hover:text-white'
                }`}
              >
                Archived ({archivedCount})
              </button>
            </div>
          </div>

          <div className="flex-1 overflow-y-auto divide-y divide-slate-800/70">
            {loadingThreads ? (
              <div className="p-5">
                <Spinner label="Loading conversations..." />
              </div>
            ) : filteredThreads.length === 0 ? (
              <p className="p-5 text-xs text-slate-400">
                No conversations yet. Contractors appear here once they join a tender.
              </p>
            ) : (
              filteredThreads.map((t) => {
                const active =
                  selectedThread?.project_id === t.project_id &&
                  selectedThread?.contractor_id === t.contractor_id;
                const unread = t.unread_count ?? 0;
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
                      <div className="flex items-center gap-1.5 shrink-0">
                        {unread > 0 && (
                          <span className="rounded-full bg-red-600 px-1.5 py-0.5 text-[10px] font-bold text-white">
                            {unread}
                          </span>
                        )}
                        <span className="text-[10px] text-slate-500">
                          {formatTime(t.last_at)}
                        </span>
                      </div>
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

        <section className="rounded-2xl border border-slate-800 bg-slate-900 flex flex-col overflow-hidden">
          {!selectedThread ? (
            <div className="flex-1 flex items-center justify-center">
              <EmptyState
                icon={<MessageSquare size={32} />}
                title="Select a tender conversation"
                description="Choose a thread on the left to message directly with the landowner or contractor for that tender."
              />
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
                    {selectedThread.is_archived && (
                      <span className="rounded px-2 py-0.5 text-[10px] font-semibold bg-slate-800 text-slate-300 border border-slate-700 uppercase">
                        Read-only
                      </span>
                    )}
                  </div>
                  <p className="text-xs text-slate-400 truncate">
                    <span className="font-mono text-amber-400">{selectedThread.project_code}</span>{' '}
                    &bull; {selectedThread.project_title}
                  </p>
                </div>
                <div className="flex items-center gap-2 shrink-0">
                  <button
                    type="button"
                    onClick={() => void handleToggleArchive()}
                    disabled={archiving}
                    className="inline-flex items-center gap-1.5 rounded-xl border border-slate-700 bg-slate-800 hover:bg-slate-700 disabled:opacity-50 px-3 py-1.5 text-xs font-medium text-slate-200 transition"
                    title={selectedThread.is_archived ? 'Unarchive chat' : 'Archive chat'}
                  >
                    {selectedThread.is_archived ? (
                      <>
                        <ArchiveRestore size={13} /> Unarchive
                      </>
                    ) : (
                      <>
                        <Archive size={13} /> Archive
                      </>
                    )}
                  </button>
                  <button
                    type="button"
                    onClick={() => setConfirmDeleteOpen(true)}
                    disabled={deleting}
                    className="inline-flex items-center gap-1.5 rounded-xl border border-red-500/40 bg-red-950/40 hover:bg-red-900/50 disabled:opacity-50 px-3 py-1.5 text-xs font-medium text-red-200 transition"
                    title="Delete chat history"
                  >
                    <Trash2 size={13} /> Delete
                  </button>
                </div>
              </div>

              {error && (
                <div className="mx-5 mt-3 rounded-xl border border-red-500/40 bg-red-950/50 px-3.5 py-2 text-xs text-red-200">
                  {error}
                </div>
              )}

              <div
                ref={scrollContainerRef}
                onScroll={(e) => {
                  if (e.currentTarget.scrollTop <= 24) {
                    void loadOlderMessages();
                  }
                }}
                className="flex-1 overflow-y-auto p-5 space-y-3 bg-slate-950/40"
              >
                {loadingOlder && (
                  <div className="flex justify-center pb-2">
                    <Spinner label="Loading older messages..." />
                  </div>
                )}
                {loadingMessages ? (
                  <div className="flex justify-center py-8">
                    <Spinner label="Loading messages..." />
                  </div>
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

              {selectedThread.is_archived && (
                <div className="mx-5 mt-3 rounded-xl border border-slate-700 bg-slate-900/80 px-3.5 py-2 text-xs text-slate-300">
                  This conversation is archived and read-only. You can still review history or delete it.
                </div>
              )}

              <form
                onSubmit={handleSend}
                className="p-4 border-t border-slate-800 bg-slate-900 flex items-end gap-3"
              >
                <textarea
                  rows={1}
                  value={draft}
                  disabled={selectedThread.is_archived}
                  onChange={(e) => setDraft(e.target.value)}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' && !e.shiftKey) {
                      e.preventDefault();
                      void handleSend();
                    }
                  }}
                  placeholder={
                    selectedThread.is_archived
                      ? 'Archived conversation (read-only)'
                      : 'Write a message... (Enter to send, Shift+Enter for newline)'
                  }
                  className="flex-1 resize-none rounded-xl border border-slate-700 bg-slate-950 disabled:opacity-50 px-3.5 py-2.5 text-xs text-white placeholder-slate-500 focus:border-amber-500 focus:outline-none"
                />
                <button
                  type="submit"
                  disabled={selectedThread.is_archived || !draft.trim() || sending}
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

      <ConfirmDialog
        open={confirmDeleteOpen}
        title="Delete Chat"
        description={
          selectedThread
            ? `Permanently delete all messages in "${selectedThread.project_title}" with ${selectedThread.peer_name}?`
            : 'Permanently delete all messages in this conversation?'
        }
        confirmLabel="Delete Chat"
        busy={deleting}
        onConfirm={() => void handleDeleteChat()}
        onCancel={() => setConfirmDeleteOpen(false)}
      />

      <Toast
        message={toast?.message ?? null}
        variant={toast?.variant ?? 'info'}
        onDismiss={() => setToast(null)}
      />
    </main>
  );
}
