import writeExcelFile, { type Row } from 'write-excel-file/browser';

export function recipientReportExcel(
  header: string[],
  values: (string | number)[][],
): Promise<Blob> {
  const headings: Row = header.map((value) => ({ value, fontWeight: 'bold' }));
  return writeExcelFile(
    [headings, ...values],
    {
      sheet: 'Recipients',
      columns: [24, 16, 18, 16, 18, 36].map((width) => ({ width })),
      stickyRowsCount: 1,
      autoFilter: {
        from: { row: 1, column: 1 },
        to: { row: values.length + 1, column: header.length },
      },
    },
    // The dashboard CSP blocks blob-based workers.
    { worker: false },
  ).toBlob();
}
