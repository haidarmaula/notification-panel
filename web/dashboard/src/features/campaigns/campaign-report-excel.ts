import writeExcelFile, { type Row } from 'write-excel-file/browser';
import type { CampaignReportRow } from '../../lib/api/types';
import { campaignReportHeader, campaignReportValues } from './campaign-report-data';

export function campaignReportExcel(rows: CampaignReportRow[]): Promise<Blob> {
  const header: Row = campaignReportHeader.map((value) => ({ value, fontWeight: 'bold' }));
  const data: Row[] = rows.map((row) => {
    const values = campaignReportValues(row);
    const rate = values[8];
    return [...values.slice(0, -1), rate === null ? null : { value: rate, format: '0.00%' }];
  });
  return writeExcelFile(
    [header, ...data],
    {
      sheet: 'Campaigns',
      columns: [22, 44, 29, 20, 18, 18, 18, 27, 16].map((width) => ({ width })),
      stickyRowsCount: 1,
      autoFilter: {
        from: { row: 1, column: 1 },
        to: { row: data.length + 1, column: header.length },
      },
    },
    // The dashboard CSP allows same-origin scripts and blocks blob-based workers.
    { worker: false },
  ).toBlob();
}
