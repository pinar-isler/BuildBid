'use client';

import { useState } from 'react';
import { Button, ConfirmDialog, Modal, type ToastVariant } from '@/components/ui';
import { apiRequest } from '@/lib/api';
import { formatMoneyFromMinor } from '@/lib/format';
import { formatAccessError, TENDER_MESSAGES } from '@/lib/messages';
import { useI18n } from '@/lib/i18n';
import type { ProjectDetail } from '@/lib/types';

interface TenderLifecycleControlsProps {
  project: ProjectDetail;
  onUpdated: () => Promise<void> | void;
  onNotify: (message: string, variant?: ToastVariant) => void;
}

function defaultLocalDatetimeInput(hoursAhead = 48): string {
  const d = new Date(Date.now() + hoursAhead * 3600 * 1000);
  const pad = (n: number) => String(n).padStart(2, '0');
  return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}T${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

export function TenderLifecycleControls({
  project,
  onUpdated,
  onNotify,
}: TenderLifecycleControlsProps) {
  const { t } = useI18n();
  const status = String(project.status || '').trim().toUpperCase();
  const isDraft = status === 'DRAFT';
  const isOpen = status === 'OPEN' || status === 'READY' || status === 'NEEDS_VERIFICATION';
  const isClosed = status === 'CLOSED';

  const [deadlineModalMode, setDeadlineModalMode] = useState<'publish' | 'extend' | 'reopen' | null>(null);
  const [deadlineInput, setDeadlineInput] = useState(() => defaultLocalDatetimeInput(48));
  const [closeConfirmOpen, setCloseConfirmOpen] = useState(false);

  const [awardModalOpen, setAwardModalOpen] = useState(false);
  const [selectedQuotationId, setSelectedQuotationId] = useState<number>(
    project.vendor_quotations[0]?.id ?? 0
  );
  const [awardNote, setAwardNote] = useState('');
  const [awardConfirmOpen, setAwardConfirmOpen] = useState(false);
  const [busy, setBusy] = useState(false);

  const openDeadlineModal = (mode: 'publish' | 'extend' | 'reopen') => {
    setDeadlineInput(defaultLocalDatetimeInput(mode === 'publish' ? 72 : 48));
    setDeadlineModalMode(mode);
  };

  const handleDeadlineSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!deadlineModalMode) return;
    const parsed = new Date(deadlineInput);
    if (Number.isNaN(parsed.getTime()) || parsed.getTime() <= Date.now()) {
      onNotify('Please select a valid future date and time (local time).', 'error');
      return;
    }
    if (deadlineModalMode === 'publish' && parsed.getTime() < Date.now() + 3600 * 1000) {
      onNotify('Publish deadline must be at least 1 hour in the future.', 'error');
      return;
    }

    setBusy(true);
    try {
      const iso = parsed.toISOString();
      if (deadlineModalMode === 'publish') {
        await apiRequest(`/projects/${project.id}/publish`, {
          method: 'POST',
          body: JSON.stringify({ submission_deadline: iso }),
        });
        onNotify('Tender published.', 'success');
      } else if (deadlineModalMode === 'extend') {
        await apiRequest(`/projects/${project.id}/deadline`, {
          method: 'PATCH',
          body: JSON.stringify({ submission_deadline: iso }),
        });
        onNotify('Submission deadline extended.', 'success');
      } else {
        await apiRequest(`/projects/${project.id}/reopen`, {
          method: 'POST',
          body: JSON.stringify({ submission_deadline: iso }),
        });
        onNotify('Tender reopened.', 'success');
      }
      setDeadlineModalMode(null);
      await onUpdated();
    } catch (err) {
      onNotify(formatAccessError(err, 'Failed to update tender state.'), 'error');
    } finally {
      setBusy(false);
    }
  };

  const handleCloseNow = async () => {
    setBusy(true);
    try {
      await apiRequest(`/projects/${project.id}/close`, { method: 'POST' });
      setCloseConfirmOpen(false);
      onNotify('Tender closed.', 'success');
      await onUpdated();
    } catch (err) {
      onNotify(formatAccessError(err, 'Failed to close tender.'), 'error');
    } finally {
      setBusy(false);
    }
  };

  const handleAwardConfirm = async () => {
    if (!selectedQuotationId) return;
    setBusy(true);
    try {
      await apiRequest(`/projects/${project.id}/award`, {
        method: 'POST',
        body: JSON.stringify({ quotation_id: selectedQuotationId, note: awardNote }),
      });
      setAwardConfirmOpen(false);
      setAwardModalOpen(false);
      onNotify('Tender awarded.', 'success');
      await onUpdated();
    } catch (err) {
      onNotify(formatAccessError(err, 'Failed to award tender.'), 'error');
      setAwardConfirmOpen(false);
    } finally {
      setBusy(false);
    }
  };

  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        {isDraft && (
          <Button
            type="button"
            variant="primary"
            size="sm"
            onClick={() => openDeadlineModal('publish')}
          >
            {t('lifecycle.publish')}
          </Button>
        )}
        {isOpen && (
          <>
            <Button
              type="button"
              variant="secondary"
              size="sm"
              onClick={() => openDeadlineModal('extend')}
            >
              {t('lifecycle.extend')}
            </Button>
            <Button
              type="button"
              variant="danger"
              size="sm"
              onClick={() => setCloseConfirmOpen(true)}
            >
              {t('lifecycle.closeNow')}
            </Button>
          </>
        )}
        {isClosed && (
          <>
            <Button
              type="button"
              variant="secondary"
              size="sm"
              onClick={() => openDeadlineModal('reopen')}
            >
              {t('lifecycle.reopen')}
            </Button>
            {project.vendor_quotations.length > 0 && (
              <Button
                type="button"
                variant="primary"
                size="sm"
                onClick={() => {
                  setSelectedQuotationId(project.vendor_quotations[0]?.id ?? 0);
                  setAwardModalOpen(true);
                }}
              >
                {t('lifecycle.award')}
              </Button>
            )}
          </>
        )}
      </div>

      <Modal
        open={deadlineModalMode !== null}
        onClose={() => !busy && setDeadlineModalMode(null)}
        title={
          deadlineModalMode === 'publish'
            ? TENDER_MESSAGES.publishTitle
            : deadlineModalMode === 'extend'
            ? TENDER_MESSAGES.extendTitle
            : TENDER_MESSAGES.reopenTitle
        }
      >
        <form onSubmit={handleDeadlineSubmit} className="space-y-4">
          <div>
            <label className="block text-xs font-medium text-slate-300 mb-1">
              {t('lifecycle.deadlineLabel')}
            </label>
            <input
              type="datetime-local"
              required
              value={deadlineInput}
              onChange={(e) => setDeadlineInput(e.target.value)}
              className="w-full rounded-xl border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white"
            />
            {project.submission_deadline && (
              <p className="text-[11px] text-slate-400 mt-1">
                {t('lifecycle.currentDeadline')} {new Date(project.submission_deadline).toLocaleString()}
              </p>
            )}
          </div>
          <div className="flex justify-end gap-2">
            <Button
              type="button"
              variant="ghost"
              size="sm"
              disabled={busy}
              onClick={() => setDeadlineModalMode(null)}
            >
              {t('common.cancel')}
            </Button>
            <Button type="submit" variant="primary" size="sm" loading={busy}>
              {t('lifecycle.confirm')}
            </Button>
          </div>
        </form>
      </Modal>

      <ConfirmDialog
        open={closeConfirmOpen}
        title={TENDER_MESSAGES.closeTitle}
        description={TENDER_MESSAGES.closeConfirm}
        confirmLabel={t('lifecycle.closeTender')}
        busy={busy}
        onConfirm={handleCloseNow}
        onCancel={() => !busy && setCloseConfirmOpen(false)}
      />

      <Modal
        open={awardModalOpen}
        onClose={() => !busy && setAwardModalOpen(false)}
        title={TENDER_MESSAGES.awardTitle}
      >
        <div className="space-y-4">
          <div>
            <label className="block text-xs font-medium text-slate-300 mb-1">
              {t('lifecycle.selectWinner')}
            </label>
            <select
              value={selectedQuotationId}
              onChange={(e) => setSelectedQuotationId(Number(e.target.value))}
              className="w-full rounded-xl border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white"
            >
              {project.vendor_quotations.map((q) => (
                <option key={q.id} value={q.id}>
                  {q.vendor_name} — {formatMoneyFromMinor(q.total_quoted_amount, project.currency)}
                </option>
              ))}
            </select>
          </div>
          <div>
            <label className="block text-xs font-medium text-slate-300 mb-1">
              {t('lifecycle.awardNote')}
            </label>
            <textarea
              rows={3}
              maxLength={500}
              value={awardNote}
              onChange={(e) => setAwardNote(e.target.value)}
              placeholder={t('lifecycle.awardNotePlaceholder')}
              className="w-full rounded-xl border border-slate-700 bg-slate-950 px-3 py-2 text-sm text-white"
            />
          </div>
          <div className="flex justify-end gap-2">
            <Button
              type="button"
              variant="ghost"
              size="sm"
              onClick={() => setAwardModalOpen(false)}
            >
              {t('common.cancel')}
            </Button>
            <Button
              type="button"
              variant="primary"
              size="sm"
              disabled={!selectedQuotationId}
              onClick={() => setAwardConfirmOpen(true)}
            >
              {t('lifecycle.reviewAward')}
            </Button>
          </div>
        </div>
      </Modal>

      <ConfirmDialog
        open={awardConfirmOpen}
        title={TENDER_MESSAGES.awardTitle}
        description={TENDER_MESSAGES.awardConfirm}
        confirmLabel={t('lifecycle.award')}
        busy={busy}
        onConfirm={handleAwardConfirm}
        onCancel={() => !busy && setAwardConfirmOpen(false)}
      />
    </>
  );
}
