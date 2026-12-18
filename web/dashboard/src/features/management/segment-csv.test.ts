import { describe, expect, it } from 'vitest';
import { parseSegmentCsv } from './segment-csv';

describe('parseSegmentCsv', () => {
  it('preserves identifiers and repeated rows from spreadsheets', () => {
    expect(
      parseSegmentCsv('\uFEFFname,external_id\r\n"A, B",0007\r\nY,"X""2"\r\nZ,0007\r\n'),
    ).toEqual(['0007', 'X"2', '0007']);
  });

  it.each([
    ['id\n123', 'exactly one column'],
    ['external_id,external_id\n123,456', 'exactly one column'],
    ['external_id\n"unclosed', 'invalid quoted'],
    ['external_id,name\n123', 'match the CSV header'],
    ['external_id\n""\n', 'no External IDs'],
    ['external_id\n' + 'x'.repeat(101), '1 and 100'],
    ['external_id\n' + 'x\n'.repeat(1001), '1,000 data rows'],
  ])('rejects invalid files', (source, message) => {
    expect(() => parseSegmentCsv(source)).toThrow(message);
  });
});
