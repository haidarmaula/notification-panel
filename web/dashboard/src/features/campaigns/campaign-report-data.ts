import type { CampaignReportRow } from '../../lib/api/types';

export const campaignReportHeader = [
  'Campaign ID',
  'Campaign',
  'Queued at (WIB)',
  'Status',
  'Targeted users',
  'Received users',
  'Opened users',
  'Failed device deliveries',
  'Open rate',
];

export function campaignReportValues(row: CampaignReportRow) {
  const counts = row.counts;
  return [
    row.id,
    row.title,
    row.queued_at,
    row.status,
    counts?.targeted_users ?? null,
    counts?.received_users ?? null,
    counts?.opened_users ?? null,
    counts?.failed_devices ?? null,
    counts?.received_users ? counts.opened_users / counts.received_users : null,
  ] as const;
}
