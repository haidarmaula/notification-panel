import type { CampaignReportRow } from '../../lib/api/types';
import { campaignReportHeader, campaignReportValues } from './campaign-report-data';

function cell(value: string | number): string {
  const text = String(value);
  // Spreadsheet applications may interpret even quoted, user-supplied text as a formula.
  const safe =
    typeof value === 'string' && /^[\s\p{Cc}]*[=+\-@＝＋－＠]|^[\t\r\n]/u.test(text)
      ? "'" + text
      : text;
  return `"${safe.replaceAll('"', '""')}"`;
}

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
      .map((value) => cell(value ?? ''))
      .join(',');
  });
  return '\uFEFF' + [campaignReportHeader.map(cell).join(','), ...lines].join('\r\n') + '\r\n';
}
