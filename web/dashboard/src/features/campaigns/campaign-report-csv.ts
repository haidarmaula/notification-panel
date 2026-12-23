import type { CampaignReportRow } from '../../lib/api/types';
import { csvCell } from '../../lib/csv';
import { campaignReportHeader, campaignReportValues } from './campaign-report-data';

export function campaignReportCsv(rows: CampaignReportRow[]): string {
  const lines = rows.map((row) => {
    const [id, title, queuedAt, status, targeted, received, opened, failed, openRate] =
      campaignReportValues(row);
    // Preserve identifiers that exceed spreadsheet numeric precision.
    return [
      id.length > 15 ? "'" + id : id,
      title,
      queuedAt,
      status,
      targeted,
      received,
      opened,
      failed,
      openRate === null ? null : (100 * openRate).toFixed(2) + '%',
    ]
      .map((value) => csvCell(value ?? ''))
      .join(',');
  });
  return '\uFEFF' + [campaignReportHeader.map(csvCell).join(','), ...lines].join('\r\n') + '\r\n';
}
