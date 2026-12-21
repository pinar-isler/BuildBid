export interface VendorBidCell {
  quotation_id: number;
  vendor_name: string;
  quoted_unit_price: number;
  normalized_unit_price_excl_vat?: number;
  quantity: number;
  normalized_quantity?: number;
  quantity_coverage_pct?: number;
  missing_quantity?: number;
  excess_quantity?: number;
  is_partially_quoted?: boolean;
  unit_incompatible?: boolean;
  unit_mismatch_reason?: string;
  line_total: number;
  normalized_scope_line_total?: number;
  variance_percent: number;
  is_lowest: boolean;
  is_omitted: boolean;
  is_pending?: boolean;
  is_tax_included?: boolean;
  tax_rate_pct?: number | null;
  tax_comparable?: boolean;
  not_comparable_reason?: string;
  has_mixed_tax?: boolean;
  has_duplicate_lines?: boolean;
  status?: 'matched' | 'pending' | 'omitted';
}

export interface ComparisonRow {
  master_boq_item_id: number;
  item_code: string;
  description: string;
  unit_of_measure: string;
  estimated_quantity: number;
  estimated_unit_price: number;
  baseline_line_total: number;
  vendor_bids: VendorBidCell[];
}

export interface VendorSummary {
  quotation_id: number;
  vendor_name: string;
  total_evaluated_amount: number;
  submitted_total_excl_vat?: number;
  normalized_scope_total?: number;
  variance_percent: number;
  omitted_item_count: number;
  pending_item_count?: number;
  matched_item_count?: number;
  partially_quoted_count?: number;
  incompatible_unit_count?: number;
  coverage_pct?: number;
  quantity_coverage_pct?: number;
  tax_mode?: 'included' | 'excluded' | 'mixed' | 'none';
  tax_comparable?: boolean;
  currency?: string;
  currency_mismatch?: boolean;
  currency_unknown?: boolean;
  is_comparable_rankable?: boolean;
  financial_discrepancy_minor?: number;
  financial_warning?: string;
}

export interface ComparisonMatrixResponse {
  project_id: number;
  project_title: string;
  currency: string;
  has_mixed_tax?: boolean;
  has_currency_mismatch?: boolean;
  has_uncomparable_tax?: boolean;
  total_boq_items?: number;
  baseline_total: number;
  rows: ComparisonRow[];
  vendor_summaries: VendorSummary[];
}

export function escapeCsvCell(value: string | number): string {
  const raw = String(value ?? '');
  const trimmed = raw.replace(/^ +/, '');
  const isPlainNumber = typeof value === 'number' || /^-?\d+(?:\.\d+)?$/.test(raw.trim());
  const safe =
    !isPlainNumber &&
    trimmed.length > 0 &&
    ['=', '+', '-', '@', '\t', '\r'].includes(trimmed[0])
      ? `'${raw}`
      : raw;
  if (safe.includes(',') || safe.includes('"') || safe.includes('\n')) {
    return `"${safe.replace(/"/g, '""')}"`;
  }
  return safe;
}

export function exportComparisonCsv(
  matrix: ComparisonMatrixResponse,
  rows: ComparisonRow[],
  summaries: VendorSummary[],
  vendorNames: string[],
  projectId: string
) {
  const lines: string[] = [];
  lines.push(
    [
      escapeCsvCell('Project'),
      escapeCsvCell(matrix.project_title || `Project #${projectId}`),
      escapeCsvCell('Currency'),
      escapeCsvCell(matrix.currency || 'TRY'),
      escapeCsvCell('Baseline Total'),
      escapeCsvCell((matrix.baseline_total ?? 0).toFixed(2)),
    ].join(',')
  );
  lines.push('');

  if (summaries.length > 0) {
    lines.push('Vendor,Total Evaluated Amount,Variance vs Baseline (%),Omitted Items');
    for (const s of summaries) {
      lines.push(
        [
          escapeCsvCell(s.vendor_name),
          escapeCsvCell((s.total_evaluated_amount ?? 0).toFixed(2)),
          escapeCsvCell((s.variance_percent ?? 0).toFixed(2)),
          escapeCsvCell(s.omitted_item_count ?? 0),
        ].join(',')
      );
    }
    lines.push('');
  }

  const header = [
    'Item Code',
    'Description',
    'Unit',
    'Est. Qty',
    'Baseline Unit Price',
    'Baseline Total',
    ...vendorNames.flatMap((v) => [`${v} Unit Price`, `${v} Variance (%)`, `${v} Status`]),
  ];
  lines.push(header.map(escapeCsvCell).join(','));

  for (const row of rows) {
    const baseCols = [
      row.item_code,
      row.description,
      row.unit_of_measure,
      row.estimated_quantity,
      row.estimated_unit_price.toFixed(2),
      row.baseline_line_total.toFixed(2),
    ];

    const vendorCols = vendorNames.flatMap((vendor) => {
      const cell = row.vendor_bids.find((b) => b.vendor_name === vendor);
      if (!cell || cell.is_omitted) {
        return ['OMITTED', '', 'Omitted'];
      }
      return [
        cell.quoted_unit_price.toFixed(2),
        cell.variance_percent.toFixed(2),
        cell.is_lowest ? 'Lowest' : 'Quoted',
      ];
    });

    lines.push([...baseCols, ...vendorCols].map(escapeCsvCell).join(','));
  }

  const csvContent = '\uFEFF' + lines.join('\r\n');
  const blob = new Blob([csvContent], { type: 'text/csv;charset=utf-8;' });
  const url = URL.createObjectURL(blob);
  const link = document.createElement('a');
  const safeTitle = (matrix.project_title || `project-${projectId}`)
    .replace(/[^a-zA-Z0-9_-]+/g, '_')
    .replace(/^_|_$/g, '');
  link.href = url;
  link.download = `BuildBid_Comparison_Matrix_${safeTitle}.csv`;
  document.body.appendChild(link);
  link.click();
  document.body.removeChild(link);
  URL.revokeObjectURL(url);
}

export function exportComparisonPdf(
  matrix: ComparisonMatrixResponse,
  rows: ComparisonRow[],
  summaries: VendorSummary[],
  vendorNames: string[],
  currencySymbol: string,
  selectedDivision: string
) {
  const printWindow = window.open('', '_blank', 'width=1200,height=800');
  if (!printWindow) {
    window.print();
    return;
  }

  const summaryCardsHtml = summaries
    .map(
      (s) => `
      <div class="card">
        <div class="vendor">${s.vendor_name}</div>
        <div class="amount">${currencySymbol}${(s.total_evaluated_amount ?? 0).toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 })}</div>
        <div class="meta">${s.variance_percent > 0 ? `+${s.variance_percent.toFixed(2)}%` : `${s.variance_percent.toFixed(2)}%`} vs Baseline &bull; ${s.omitted_item_count} omitted</div>
      </div>`
    )
    .join('');

  const tableHeadersHtml = vendorNames.map((v) => `<th>${v}</th>`).join('');
  const tableRowsHtml = rows
    .map((row) => {
      const vendorCells = vendorNames
        .map((vendor) => {
          const cell = row.vendor_bids.find((v) => v.vendor_name === vendor);
          if (!cell || cell.is_omitted) {
            return `<td class="omitted">OMITTED</td>`;
          }
          const sign =
            cell.variance_percent > 0
              ? `+${cell.variance_percent.toFixed(1)}%`
              : `${cell.variance_percent.toFixed(1)}%`;
          const lowestTag = cell.is_lowest ? ` <span class="lowest">★ Lowest</span>` : '';
          return `<td>${currencySymbol}${cell.quoted_unit_price.toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 })} <span class="var">(${sign})</span>${lowestTag}</td>`;
        })
        .join('');

      return `
        <tr>
          <td><strong>${row.item_code}</strong> ${row.description}</td>
          <td>${row.estimated_quantity} ${row.unit_of_measure}</td>
          <td>${currencySymbol}${row.estimated_unit_price.toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 })}</td>
          ${vendorCells}
        </tr>`;
    })
    .join('');

  printWindow.document.write(`
    <!DOCTYPE html>
    <html>
      <head>
        <meta charset="utf-8" />
        <title>BuildBid Comparison Matrix - ${matrix.project_title}</title>
        <style>
          @page { size: landscape; margin: 12mm; }
          body { font-family: Arial, Helvetica, sans-serif; color: #111827; margin: 0; padding: 16px; }
          h1 { font-size: 18px; margin: 0 0 4px; }
          .sub { font-size: 12px; color: #4b5563; margin-bottom: 14px; }
          .grid { display: flex; gap: 12px; margin-bottom: 16px; }
          .card { flex: 1; border: 1px solid #d1d5db; border-radius: 6px; padding: 10px 12px; background: #f9fafb; }
          .vendor { font-size: 11px; color: #4b5563; font-weight: bold; }
          .amount { font-size: 16px; font-weight: bold; margin: 4px 0; }
          .meta { font-size: 11px; color: #374151; }
          table { width: 100%; border-collapse: collapse; font-size: 11px; }
          th, td { border: 1px solid #d1d5db; padding: 6px 8px; text-align: left; }
          th { background: #f3f4f6; text-transform: uppercase; font-size: 10px; }
          .var { color: #6b7280; }
          .lowest { color: #059669; font-weight: bold; }
          .omitted { color: #dc2626; font-weight: bold; }
        </style>
      </head>
      <body>
        <h1>${matrix.project_title} — Deterministic Bid Comparison Matrix</h1>
        <div class="sub">Baseline Total: <strong>${currencySymbol}${(matrix.baseline_total ?? 0).toLocaleString(undefined, { minimumFractionDigits: 2, maximumFractionDigits: 2 })}</strong> &bull; Filter: ${selectedDivision}</div>
        <div class="grid">${summaryCardsHtml}</div>
        <table>
          <thead>
            <tr>
              <th>BOQ Item</th>
              <th>Qty / Unit</th>
              <th>Baseline Unit</th>
              ${tableHeadersHtml}
            </tr>
          </thead>
          <tbody>${tableRowsHtml}</tbody>
        </table>
        <script>
          window.onload = function() { window.print(); };
        </script>
      </body>
    </html>
  `);
  printWindow.document.close();
}
