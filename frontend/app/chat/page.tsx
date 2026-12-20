'use client';

import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import {
  Archive,
  ArchiveRestore,
  Bell,
  BellOff,
  Flag,
  MessageSquare,
  Paperclip,
  Pencil,
  RefreshCw,
  Reply,
  Search,
  Send,
  Trash2,
  X,
} from 'lucide-react';
import { ConfirmDialog, EmptyState, Spinner, Toast, type ToastVariant } from '@/components/ui';
import { usePolling } from '@/hooks/usePolling';
import { apiRequest } from '@/lib/api';
import { formatDaySeparator, generateClientId, renderSafeMessageText } from '@/lib/chatUtils';
import { formatTime } from '@/lib/format';
import { useI18n } from '@/lib/i18n';
import type { ChatMessageItem, ChatThread, NotificationItem, SessionUser } from '@/lib/types';

const CHAT_PAGE_SIZE = 50;
const API_BASE = process.env.NEXT_PUBLIC_API_URL || 'http://localhost:8080/api/v1';

export default function ChatPage() {
  const { t: tr } = useI18n();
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
  const [muting, setMuting] = useState(false);
  const [replyTo, setReplyTo] = useState<ChatMessageItem | null>(null);
  const [editingMsg, setEditingMsg] = useState<ChatMessageItem | null>(null);
  const [msgSearch, setMsgSearch] = useState('');
  const [peerTyping, setPeerTyping] = useState(false);
  const [attachments, setAttachments] = useState<File[]>([]);
  const [confirmDeleteOpen, setConfirmDeleteOpen] = useState(false);
  const [deleting, setDeleting] = useState(false);
  const typingTimerRef = useRef<number | null>(null);
  const lastTypingPostRef = useRef<number>(0);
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

  // Fallback poll at 60s; real-time updates arrive via the shared SSE stream.
  usePolling(pollSelectedThread, 60_000, Boolean(selectedThread));

  // Live SSE updates: handle chat.message, chat.typing, and CHAT_MESSAGE notifications.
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
    const onChatMessage = (event: Event) => {
      const msg = (event as CustomEvent<ChatMessageItem>).detail;
      if (!msg) return;
      const active = selectedThreadRef.current;
      if (
        active &&
        msg.procurement_project_id === active.project_id &&
        msg.contractor_id === active.contractor_id
      ) {
        shouldScrollBottomRef.current = true;
        setMessages((prev) =>
          prev.some((m) => m.id === msg.id || (msg.client_id && m.client_id === msg.client_id))
            ? prev.map((m) => (m.id === msg.id ? msg : m))
            : [...prev, msg]
        );
      }
      void loadThreads();
    };
    const onChatTyping = (event: Event) => {
      const ev = (event as CustomEvent<{ project_id: number; contractor_id: number }>).detail;
      const active = selectedThreadRef.current;
      if (
        active &&
        ev &&
        ev.project_id === active.project_id &&
        ev.contractor_id === active.contractor_id
      ) {
        setPeerTyping(true);
        if (typingTimerRef.current !== null) window.clearTimeout(typingTimerRef.current);
        typingTimerRef.current = window.setTimeout(() => setPeerTyping(false), 3500);
      }
    };

    window.addEventListener('notifications:incoming', onIncomingNotification);
    window.addEventListener('chat:message', onChatMessage);
    window.addEventListener('chat:typing', onChatTyping);
    return () => {
      window.removeEventListener('notifications:incoming', onIncomingNotification);
      window.removeEventListener('chat:message', onChatMessage);
      window.removeEventListener('chat:typing', onChatTyping);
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
    const targetProjectId = selectedThread.project_id;
    const targetContractorId = selectedThread.contractor_id;
    setDeleting(true);
    try {
      await apiRequest(
        `/projects/${targetProjectId}/chat?contractor_id=${targetContractorId}`,
        { method: 'DELETE' }
      );
      setMessages([]);
      setThreads((prev) => {
        const next = prev.filter(
          (t) =>
            !(t.project_id === targetProjectId && t.contractor_id === targetContractorId)
        );
        setSelectedThread(
          next.find((t) => Boolean(t.is_archived) === showArchived) ?? next[0] ?? null
        );
        return next;
      });
      setConfirmDeleteOpen(false);
      setToast({ message: 'Conversation deleted.', variant: 'success' });
    } catch (err) {
      setToast({
        message: err instanceof Error ? err.message : 'Failed to delete chat.',
        variant: 'error',
      });
    } finally {
      setDeleting(false);
    }
  };

  const handleToggleMute = async () => {
    if (!selectedThread || muting) return;
    const nextMuted = !Boolean(selectedThread.is_muted);
    setMuting(true);
    try {
      await apiRequest(`/projects/${selectedThread.project_id}/chat/mute`, {
        method: 'PATCH',
        body: JSON.stringify({ contractor_id: selectedThread.contractor_id, muted: nextMuted }),
      });
      setThreads((prev) =>
        prev.map((t) =>
          t.project_id === selectedThread.project_id &&
          t.contractor_id === selectedThread.contractor_id
            ? { ...t, is_muted: nextMuted }
            : t
        )
      );
      setSelectedThread((prev) => (prev ? { ...prev, is_muted: nextMuted } : null));
      setToast({
        message: nextMuted ? 'Conversation muted.' : 'Conversation unmuted.',
        variant: 'success',
      });
    } catch (err) {
      setToast({
        message: err instanceof Error ? err.message : 'Failed to update mute setting.',
        variant: 'error',
      });
    } finally {
      setMuting(false);
    }
  };

  const handleReportThread = async () => {
    if (!selectedThread) return;
    const reason = window.prompt('Briefly describe why you are reporting this conversation:');
    if (!reason || !reason.trim()) return;
    try {
      await apiRequest(`/projects/${selectedThread.project_id}/chat/report`, {
        method: 'POST',
        body: JSON.stringify({
          contractor_id: selectedThread.contractor_id,
          reason: reason.trim(),
        }),
      });
      setToast({ message: 'Report sent to administrators.', variant: 'success' });
    } catch (err) {
      setToast({
        message: err instanceof Error ? err.message : 'Failed to report conversation.',
        variant: 'error',
      });
    }
  };

  const handleDeleteMessage = async (msg: ChatMessageItem) => {
    if (!selectedThread) return;
    try {
      const updated = await apiRequest<ChatMessageItem>(
        `/projects/${selectedThread.project_id}/chat/messages/${msg.id}`,
        { method: 'DELETE' }
      );
      setMessages((prev) => prev.map((m) => (m.id === updated.id ? updated : m)));
    } catch (err) {
      setToast({
        message: err instanceof Error ? err.message : 'Failed to delete message.',
        variant: 'error',
      });
    }
  };

  const notifyTyping = () => {
    if (!selectedThread || selectedThread.is_archived) return;
    const now = Date.now();
    if (now - lastTypingPostRef.current < 3000) return;
    lastTypingPostRef.current = now;
    void apiRequest(`/projects/${selectedThread.project_id}/chat/typing`, {
      method: 'POST',
      body: JSON.stringify({ contractor_id: selectedThread.contractor_id }),
    }).catch(() => undefined);
  };

  const handleSend = async (e?: React.FormEvent) => {
    e?.preventDefault();
    if (!selectedThread) return;
    const text = draft.trim();
    if ((!text && attachments.length === 0) || sending) return;

    setSending(true);
    setError(null);
    shouldScrollBottomRef.current = true;
    try {
      if (editingMsg) {
        const updated = await apiRequest<ChatMessageItem>(
          `/projects/${selectedThread.project_id}/chat/messages/${editingMsg.id}`,
          {
            method: 'PATCH',
            body: JSON.stringify({ body: text }),
          }
        );
        setMessages((prev) => prev.map((m) => (m.id === updated.id ? updated : m)));
        setEditingMsg(null);
        setDraft('');
        return;
      }

      if (attachments.length > 0) {
        const fd = new FormData();
        fd.append('contractor_id', String(selectedThread.contractor_id));
        fd.append('body', text);
        attachments.slice(0, 3).forEach((f) => fd.append('files', f));
        const created = await apiRequest<ChatMessageItem>(
          `/projects/${selectedThread.project_id}/chat/messages/upload`,
          { method: 'POST', body: fd }
        );
        setMessages((prev) => (prev.some((m) => m.id === created.id) ? prev : [...prev, created]));
        setAttachments([]);
        setDraft('');
        setReplyTo(null);
        return;
      }

      const targetThread = selectedThread;
      const replyTarget = replyTo;
      const clientId = generateClientId();
      const tempId = -Date.now();
      const optimisticMsg: ChatMessageItem = {
        id: tempId,
        procurement_project_id: targetThread.project_id,
        contractor_id: targetThread.contractor_id,
        sender_id: me?.id ?? 0,
        sender_name: me?.full_name ?? 'You',
        sender_role: me?.role ?? '',
        body: text,
        client_id: clientId,
        reply_to_id: replyTarget?.id ?? null,
        created_at: new Date().toISOString(),
      };

      // Update UI immediately so sending feels instant.
      setMessages((prev) => [...prev, optimisticMsg]);
      setThreads((prev) =>
        prev.map((t) =>
          t.project_id === targetThread.project_id &&
          t.contractor_id === targetThread.contractor_id
            ? { ...t, last_message: text, last_at: optimisticMsg.created_at, unread_count: 0 }
            : t
        )
      );
      setDraft('');
      setReplyTo(null);
      setSending(false);

      try {
        const created = await apiRequest<ChatMessageItem>(
          `/projects/${targetThread.project_id}/chat/messages`,
          {
            method: 'POST',
            body: JSON.stringify({
              contractor_id: targetThread.contractor_id,
              body: text,
              client_id: clientId,
              reply_to_id: replyTarget?.id ?? null,
            }),
          }
        );
        setMessages((prev) => {
          const withoutTemp = prev.filter((m) => m.id !== tempId && m.client_id !== clientId);
          return withoutTemp.some((m) => m.id === created.id)
            ? withoutTemp
            : [...withoutTemp, created];
        });
        setThreads((prev) =>
          prev.map((t) =>
            t.project_id === targetThread.project_id &&
            t.contractor_id === targetThread.contractor_id
              ? { ...t, last_message: created.body, last_at: created.created_at, unread_count: 0 }
              : t
          )
        );
      } catch (err) {
        setMessages((prev) => prev.filter((m) => m.id !== tempId));
        setDraft((prev) => (prev ? prev : text));
        setError(err instanceof Error ? err.message : 'Failed to send message.');
      }
      return;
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
                <h1 className="text-sm font-bold text-white">{tr('chat.title')}</h1>
              </div>
              <button
                type="button"
                onClick={() => void loadThreads()}
                className="rounded-lg border border-slate-700 bg-slate-800 hover:bg-slate-700 p-1.5 text-slate-300 transition"
                title={tr('common.refresh')}
              >
                <RefreshCw size={13} />
              </button>
            </div>
            <input
              type="text"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder={tr('chat.searchPlaceholder')}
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
                {tr('chat.active')} ({activeCount})
              </button>
              <button
                type="button"
                onClick={() => setShowArchived(true)}
                className={`rounded-lg py-1 text-[11px] font-semibold transition ${
                  showArchived ? 'bg-amber-500 text-slate-950' : 'text-slate-400 hover:text-white'
                }`}
              >
                {tr('chat.archived')} ({archivedCount})
              </button>
            </div>
          </div>

          <div className="flex-1 overflow-y-auto divide-y divide-slate-800/70">
            {loadingThreads ? (
              <div className="p-5">
                <Spinner label={tr('common.loading')} />
              </div>
            ) : filteredThreads.length === 0 ? (
              <p className="p-5 text-xs text-slate-400">
                {tr('chat.noThreads')}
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
                title={tr('chat.selectPrompt')}
                description={tr('chat.selectHint')}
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
                      {selectedThread.peer_role === 'LANDOWNER'
                        ? tr('chat.roleLandowner')
                        : selectedThread.peer_role === 'CONTRACTOR'
                          ? tr('chat.roleContractor')
                          : selectedThread.peer_role}
                    </span>
                    {selectedThread.is_archived && (
                      <span className="rounded px-2 py-0.5 text-[10px] font-semibold bg-slate-800 text-slate-300 border border-slate-700 uppercase">
                        {tr('chat.readOnly')}
                      </span>
                    )}
                  </div>
                  <p className="text-xs text-slate-400 truncate">
                    <span className="font-mono text-amber-400">{selectedThread.project_code}</span>{' '}
                    &bull; {selectedThread.project_title}
                  </p>
                </div>
                <div className="flex items-center gap-1.5 shrink-0">
                  <div className="hidden md:flex items-center rounded-xl border border-slate-700 bg-slate-950 px-2.5 py-1">
                    <Search size={12} className="text-slate-500 mr-1.5" />
                    <input
                      type="text"
                      value={msgSearch}
                      onChange={(e) => setMsgSearch(e.target.value)}
                      placeholder={tr('chat.filterThread')}
                      aria-label={tr('chat.filterThread')}
                      className="w-28 bg-transparent text-[11px] text-white placeholder-slate-500 focus:outline-none"
                    />
                  </div>
                  <button
                    type="button"
                    onClick={() => void handleToggleMute()}
                    disabled={muting}
                    aria-label={selectedThread.is_muted ? tr('chat.unmute') : tr('chat.mute')}
                    title={selectedThread.is_muted ? tr('chat.unmute') : tr('chat.mute')}
                    className="inline-flex items-center justify-center rounded-xl border border-slate-700 bg-slate-800 hover:bg-slate-700 disabled:opacity-50 p-1.5 text-slate-200 transition"
                  >
                    {selectedThread.is_muted ? <BellOff size={13} /> : <Bell size={13} />}
                  </button>
                  <button
                    type="button"
                    onClick={() => void handleReportThread()}
                    aria-label={tr('chat.report')}
                    title={tr('chat.report')}
                    className="inline-flex items-center justify-center rounded-xl border border-slate-700 bg-slate-800 hover:bg-slate-700 p-1.5 text-slate-300 transition"
                  >
                    <Flag size={13} />
                  </button>
                  <button
                    type="button"
                    onClick={() => void handleToggleArchive()}
                    disabled={archiving}
                    className="inline-flex items-center gap-1.5 rounded-xl border border-slate-700 bg-slate-800 hover:bg-slate-700 disabled:opacity-50 px-2.5 py-1.5 text-xs font-medium text-slate-200 transition"
                    title={selectedThread.is_archived ? tr('chat.unarchive') : tr('chat.archive')}
                  >
                    {selectedThread.is_archived ? (
                      <>
                        <ArchiveRestore size={13} /> {tr('chat.unarchive')}
                      </>
                    ) : (
                      <>
                        <Archive size={13} /> {tr('chat.archive')}
                      </>
                    )}
                  </button>
                  <button
                    type="button"
                    onClick={() => setConfirmDeleteOpen(true)}
                    disabled={deleting}
                    className="inline-flex items-center gap-1.5 rounded-xl border border-red-500/40 bg-red-950/40 hover:bg-red-900/50 disabled:opacity-50 px-2.5 py-1.5 text-xs font-medium text-red-200 transition"
                    title={tr('chat.deleteHistoryTitle')}
                  >
                    <Trash2 size={13} /> {tr('chat.delete')}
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
                    <Spinner label={tr('chat.loadingOlder')} />
                  </div>
                )}
                {loadingMessages ? (
                  <div className="flex justify-center py-8">
                    <Spinner label={tr('chat.loadingMessages')} />
                  </div>
                ) : messages.length === 0 ? (
                  <p className="text-xs text-slate-500 text-center py-8">
                    {tr('chat.noMessages')}
                  </p>
                ) : (
                  (() => {
                    const q = msgSearch.trim().toLowerCase();
                    const visible = q
                      ? messages.filter((m) => m.body.toLowerCase().includes(q))
                      : messages;
                    let lastDay = '';
                    return visible.map((m) => {
                      const dayLabel = formatDaySeparator(m.created_at);
                      const showDay = dayLabel && dayLabel !== lastDay;
                      if (dayLabel) lastDay = dayLabel;
                      const isMine = me?.id === m.sender_id;
                      const parent = m.reply_to_id
                        ? messages.find((p) => p.id === m.reply_to_id)
                        : null;
                      const canEdit =
                        isMine &&
                        !m.is_system &&
                        !m.deleted_at &&
                        Date.now() - new Date(m.created_at).getTime() < 10 * 60 * 1000;

                      if (m.is_system) {
                        return (
                          <div key={m.id} className="space-y-2">
                            {showDay && (
                              <div className="text-center text-[10px] font-medium text-slate-500 py-1">
                                {dayLabel}
                              </div>
                            )}
                            <div className="flex justify-center">
                              <span className="rounded-full border border-slate-700 bg-slate-900/90 px-3 py-1 text-[11px] text-slate-300">
                                {m.body}
                              </span>
                            </div>
                          </div>
                        );
                      }

                      return (
                        <div key={m.id} className="space-y-2 group">
                          {showDay && (
                            <div className="text-center text-[10px] font-medium text-slate-500 py-1">
                              {dayLabel}
                            </div>
                          )}
                          <div className={`flex flex-col ${isMine ? 'items-end' : 'items-start'}`}>
                            <div className="flex items-center gap-1.5 mb-1 px-1">
                              <span className="text-[11px] font-medium text-slate-400">
                                {isMine ? tr('chat.you') : m.sender_name}
                              </span>
                              <span className="text-[10px] text-slate-500">
                                {formatTime(m.created_at)}
                              </span>
                              {m.edited_at && !m.deleted_at && (
                                <span className="text-[10px] italic text-slate-500">{tr('chat.edited')}</span>
                              )}
                              {!m.deleted_at && (
                                <span className="hidden group-hover:inline-flex items-center gap-1 ml-1">
                                  <button
                                    type="button"
                                    onClick={() => setReplyTo(m)}
                                    title={tr('chat.reply')}
                                    className="text-slate-500 hover:text-amber-300"
                                  >
                                    <Reply size={11} />
                                  </button>
                                  {canEdit && (
                                    <button
                                      type="button"
                                      onClick={() => {
                                        setEditingMsg(m);
                                        setDraft(m.body);
                                      }}
                                      title={tr('chat.editMsg')}
                                      className="text-slate-500 hover:text-amber-300"
                                    >
                                      <Pencil size={11} />
                                    </button>
                                  )}
                                  {isMine && (
                                    <button
                                      type="button"
                                      onClick={() => void handleDeleteMessage(m)}
                                      title={tr('chat.deleteMsg')}
                                      className="text-slate-500 hover:text-red-400"
                                    >
                                      <Trash2 size={11} />
                                    </button>
                                  )}
                                </span>
                              )}
                            </div>
                            <div
                              className={`max-w-[78%] rounded-2xl px-4 py-2.5 text-xs whitespace-pre-wrap break-words ${
                                m.deleted_at
                                  ? 'bg-slate-900 border border-slate-800 text-slate-500 italic'
                                  : isMine
                                    ? 'bg-amber-500 text-slate-950 font-medium rounded-br-sm'
                                    : 'bg-slate-800 text-slate-100 border border-slate-700 rounded-bl-sm'
                              }`}
                            >
                              {parent && !m.deleted_at && (
                                <div className="mb-1.5 rounded border-l-2 border-current/40 bg-black/15 px-2 py-1 text-[10px] opacity-80 truncate">
                                  {parent.sender_name}: {parent.body}
                                </div>
                              )}
                              {m.deleted_at ? tr('chat.deletedPlaceholder') : renderSafeMessageText(m.body)}
                              {Array.isArray(m.attachments) && m.attachments.length > 0 && (
                                <div className="mt-2 flex flex-wrap gap-1.5">
                                  {m.attachments.map((att) => (
                                    <a
                                      key={att.id}
                                      href={`${API_BASE}/chat/attachments/${att.id}`}
                                      target="_blank"
                                      rel="noopener noreferrer"
                                      className="inline-flex items-center gap-1 rounded-lg bg-black/20 px-2 py-1 text-[10px] underline hover:bg-black/30"
                                    >
                                      <Paperclip size={10} />
                                      {att.original_name}
                                    </a>
                                  ))}
                                </div>
                              )}
                            </div>
                          </div>
                        </div>
                      );
                    });
                  })()
                )}
                {peerTyping && (
                  <div className="text-[11px] italic text-slate-400 px-1">
                    {tr('chat.isTyping', { name: selectedThread.peer_name })}
                  </div>
                )}
                <div ref={bottomRef} />
              </div>

              {selectedThread.is_archived && (
                <div className="mx-5 mt-3 rounded-xl border border-slate-700 bg-slate-900/80 px-3.5 py-2 text-xs text-slate-300">
                  {tr('chat.readOnlyNotice')}
                </div>
              )}

              {(replyTo || editingMsg || attachments.length > 0) && (
                <div className="px-4 py-2 border-t border-slate-800 bg-slate-900/90 flex flex-wrap items-center justify-between gap-2 text-[11px] text-slate-300">
                  <div className="flex items-center gap-2 min-w-0">
                    {editingMsg && (
                      <span className="text-amber-300 font-medium truncate">
                        {tr('chat.editingPrefix')} {editingMsg.body}
                      </span>
                    )}
                    {replyTo && !editingMsg && (
                      <span className="truncate">
                        {tr('chat.replyingTo')} <strong className="text-amber-300">{replyTo.sender_name}</strong>: {replyTo.body}
                      </span>
                    )}
                    {attachments.length > 0 && (
                      <span className="text-emerald-300">
                        {tr('chat.filesAttached', { count: attachments.length })}
                      </span>
                    )}
                  </div>
                  <button
                    type="button"
                    onClick={() => {
                      setReplyTo(null);
                      setEditingMsg(null);
                      setAttachments([]);
                    }}
                    className="text-slate-400 hover:text-white"
                    aria-label={tr('chat.cancelReply')}
                  >
                    <X size={13} />
                  </button>
                </div>
              )}

              <form
                onSubmit={handleSend}
                className="p-4 border-t border-slate-800 bg-slate-900 flex items-end gap-2.5"
              >
                <label
                  title={tr('chat.attachTitle')}
                  className="inline-flex items-center justify-center rounded-xl border border-slate-700 bg-slate-800 hover:bg-slate-700 p-2.5 text-slate-300 cursor-pointer transition"
                >
                  <Paperclip size={14} />
                  <input
                    type="file"
                    multiple
                    accept=".pdf,.png,.jpg,.jpeg,.csv"
                    disabled={selectedThread.is_archived}
                    onChange={(e) => {
                      const files = Array.from(e.target.files ?? []).slice(0, 3);
                      setAttachments(files);
                      e.target.value = '';
                    }}
                    className="hidden"
                  />
                </label>
                <textarea
                  rows={1}
                  value={draft}
                  disabled={selectedThread.is_archived}
                  onChange={(e) => {
                    setDraft(e.target.value);
                    notifyTyping();
                  }}
                  onKeyDown={(e) => {
                    if (e.key === 'Enter' && !e.shiftKey) {
                      e.preventDefault();
                      void handleSend();
                    }
                  }}
                  placeholder={
                    selectedThread.is_archived
                      ? tr('chat.archivedPlaceholder')
                      : tr('chat.messagePlaceholder')
                  }
                  className="flex-1 resize-none rounded-xl border border-slate-700 bg-slate-950 disabled:opacity-50 px-3.5 py-2.5 text-xs text-white placeholder-slate-500 focus:border-amber-500 focus:outline-none"
                />
                <button
                  type="submit"
                  disabled={
                    selectedThread.is_archived ||
                    (!draft.trim() && attachments.length === 0) ||
                    sending
                  }
                  className="inline-flex items-center gap-1.5 rounded-xl bg-amber-500 hover:bg-amber-400 disabled:opacity-40 px-4 py-2.5 text-xs font-semibold text-slate-950 transition"
                >
                  <Send size={13} />
                  {sending ? tr('common.sending') : editingMsg ? tr('common.save') : tr('common.send')}
                </button>
              </form>
            </>
          )}
        </section>
      </div>

      <ConfirmDialog
        open={confirmDeleteOpen}
        title={tr('chat.deleteTitle')}
        description={
          selectedThread
            ? tr('chat.deleteDesc', { title: selectedThread.project_title, peer: selectedThread.peer_name })
            : tr('chat.deleteDescFallback')
        }
        confirmLabel={tr('chat.deleteTitle')}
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
