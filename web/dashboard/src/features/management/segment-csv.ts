export const MAX_SEGMENT_CSV_BYTES = 512 * 1024;
const MAX_ROWS = 1_000;

export function parseSegmentCsv(source: string): string[] {
  const csv = source.replace(/^\uFEFF/, '');
  const field = /"(?:[^"]|"")*"|[^",\r\n]*/y;
  const externalIds: string[] = [];
  let column = -1;
  let width = 0;
  let offset = 0;

  while (offset < csv.length) {
    const cells: string[] = [];
    let next: string | undefined;
    do {
      field.lastIndex = offset;
      const value = field.exec(csv)![0];
      cells.push(value.startsWith('"') ? value.slice(1, -1).replace(/""/g, '"') : value);
      offset += value.length;
      next = csv[offset];
      if (next === ',') offset++;
      else if (next === '\r' || next === '\n') {
        offset += csv.startsWith('\r\n', offset) ? 2 : 1;
      } else if (next !== undefined) {
        throw new Error('The file contains an invalid quoted CSV field.');
      }
    } while (next === ',');

    if (cells.length === 1 && !cells[0].trim()) continue;
    if (!width) {
      width = cells.length;
      const headers = cells.map((cell) => cell.trim());
      column = headers.indexOf('external_id');
      if (column < 0 || column !== headers.lastIndexOf('external_id')) {
        throw new Error('The CSV needs exactly one column named external_id.');
      }
      continue;
    }
    if (cells.length !== width) throw new Error('Every data row must match the CSV header.');
    const id = cells[column];
    if (!id.trim() || [...id].length > 100 || id.includes('\0') || /[\r\n]/.test(id)) {
      throw new Error('Every row needs an External ID between 1 and 100 characters.');
    }
    externalIds.push(id);
    if (externalIds.length > MAX_ROWS) throw new Error('Upload a CSV with up to 1,000 data rows.');
  }

  if (!externalIds.length) throw new Error('The CSV has no External IDs to review.');
  return externalIds;
}
