'use client';

import { memo, useState } from 'react';
import { UploadDropzone } from '@/components/UploadDropzone';
import { ButtonSpinner, Card } from '@/components/ui';
import { ALLOWED_BOQ_EXTENSIONS } from '@/lib/messages';
import { formatMoneyMajor } from '@/lib/format';
import { useI18n } from '@/lib/i18n';
import type { MasterBOQItem } from '@/lib/types';

interface BoqSectionProps {
  boqItems: MasterBOQItem[];
  currency: string;
  uploadingBoq: boolean;
  onUploadBoq: (file: File) => Promise<boolean>;
  onValidationError: (msg: string | null) => void;
}

export function BoqUploadCard({
  uploadingBoq,
  onUploadBoq,
  onValidationError,
}: Pick<BoqSectionProps, 'uploadingBoq' | 'onUploadBoq' | 'onValidationError'>) {
  const { t } = useI18n();
  const [boqFiles, setBoqFiles] = useState<File[]>([]);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!boqFiles[0]) return;
    const ok = await onUploadBoq(boqFiles[0]);
    if (ok) setBoqFiles([]);
  };

  return (
    <Card className="p-6">
      <form onSubmit={handleSubmit} className="space-y-4">
        <div>
          <h2 className="text-base font-bold text-white">{t('boq.cardTitle')}</h2>
          <p className="text-xs text-slate-400 mt-0.5">
            {t('boq.cardDesc')}
          </p>
        </div>
        <UploadDropzone
          files={boqFiles}
          onFilesChange={setBoqFiles}
          multiple={false}
          allowedExtensions={ALLOWED_BOQ_EXTENSIONS}
          label={t('boq.fileLabel')}
          helperText={t('boq.helper')}
          onValidationError={onValidationError}
        />
        <div className="flex justify-end">
          <button
            type="submit"
            disabled={boqFiles.length === 0 || uploadingBoq}
            aria-busy={uploadingBoq || undefined}
            className="inline-flex items-center justify-center rounded-xl bg-amber-500 hover:bg-amber-400 disabled:opacity-50 px-4 py-2 text-xs font-semibold text-slate-950 transition"
          >
            {uploadingBoq ? <ButtonSpinner /> : t('boq.uploadBtn')}
          </button>
        </div>
      </form>
    </Card>
  );
}

export const BoqItemsTable = memo(function BoqItemsTable({
  boqItems,
  currency,
}: Pick<BoqSectionProps, 'boqItems' | 'currency'>) {
  const { t } = useI18n();
  return (
    <Card className="p-6 space-y-4">
      <h2 className="text-base font-bold text-white">{t('ws.masterBoq')} ({boqItems.length})</h2>
      {boqItems.length === 0 ? (
        <p className="text-sm text-slate-400 py-4">{t('ws.noBoq')}</p>
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full text-left text-xs text-slate-300">
            <thead className="border-b border-slate-800 text-slate-400 uppercase">
              <tr>
                <th className="py-2.5 pr-4">{t('common.code')}</th>
                <th className="py-2.5 pr-4">{t('common.description')}</th>
                <th className="py-2.5 pr-4">{t('common.quantity')}</th>
                <th className="py-2.5 pr-4">{t('common.unit')}</th>
                <th className="py-2.5 text-right">{t('boq.estUnitPrice')}</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-slate-800/70">
              {boqItems.map((item) => (
                <tr key={item.id}>
                  <td className="py-2.5 pr-4 font-mono text-amber-300">{item.item_code}</td>
                  <td className="py-2.5 pr-4 text-white">{item.description}</td>
                  <td className="py-2.5 pr-4 font-mono">{item.estimated_quantity}</td>
                  <td className="py-2.5 pr-4">{item.unit_of_measure}</td>
                  <td className="py-2.5 text-right font-mono">
                    {formatMoneyMajor(item.estimated_unit_price, currency)}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Card>
  );
});
