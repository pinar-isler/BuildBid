import { apiRequest } from '@/lib/api';

const SAFE_PROXY_BATCH_BYTES = 4 * 1024 * 1024;
const MAX_PARALLEL_UPLOADS = 3;

export interface BatchUploadItemResult {
  filename: string;
  cached?: boolean;
  auto_reconciled?: boolean;
  error?: string;
}

export interface BatchUploadSummary {
  total: number;
  succeeded: number;
  results: BatchUploadItemResult[];
}

/**
 * Uploads multiple quotation files to a project.
 * If the combined payload exceeds Vercel's 4.5 MB proxy cap, files are uploaded
 * individually (up to 3 in parallel) so each file <= 4 MB stays same-origin
 * with zero CORS requirements, while any single file > 4 MB uses the direct
 * bearer-token upload path inside apiRequest.
 */
export async function uploadQuotationBatch(
  projectId: string | number,
  files: File[],
  vendorName: string
): Promise<BatchUploadSummary> {
  const totalBytes = files.reduce((sum, f) => sum + f.size, 0);
  const trimmedVendor = vendorName.trim();

  if (totalBytes <= SAFE_PROXY_BATCH_BYTES) {
    const formData = new FormData();
    if (trimmedVendor) formData.append('vendor_name', trimmedVendor);
    for (const file of files) formData.append('files', file);

    return apiRequest<BatchUploadSummary>(`/projects/${projectId}/quotations/upload-batch`, {
      method: 'POST',
      body: formData,
    });
  }

  const results: BatchUploadItemResult[] = new Array(files.length);
  let nextIdx = 0;

  const worker = async () => {
    while (nextIdx < files.length) {
      const idx = nextIdx++;
      const file = files[idx];
      const formData = new FormData();
      if (trimmedVendor) formData.append('vendor_name', trimmedVendor);
      formData.append('file', file);

      try {
        const res = await apiRequest<{ cached?: boolean; auto_reconciled?: boolean }>(
          `/projects/${projectId}/quotations/upload`,
          { method: 'POST', body: formData }
        );
        results[idx] = {
          filename: file.name,
          cached: Boolean(res?.cached),
          auto_reconciled: Boolean(res?.auto_reconciled),
        };
      } catch (err) {
        results[idx] = {
          filename: file.name,
          error: err instanceof Error ? err.message : 'Upload failed.',
        };
      }
    }
  };

  const workers = Array.from({ length: Math.min(MAX_PARALLEL_UPLOADS, files.length) }, () =>
    worker()
  );
  await Promise.all(workers);

  const succeeded = results.filter((r) => !r.error).length;
  return { total: files.length, succeeded, results };
}
