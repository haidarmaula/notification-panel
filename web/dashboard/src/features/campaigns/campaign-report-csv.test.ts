import { describe, expect, it } from 'vitest';
import { campaignReportCsv } from './campaign-report-csv';

describe('campaign report CSV', () => {
  it('preserves precise IDs, quotes text, and makes formula-looking titles literal', () => {
    const csv = campaignReportCsv([
      {
        id: '9007199254740993',
        title: '=A1&"x"',
        status: 'COMPLETED',
        queued_at: '2026-12-20T10:00:00+07:00',
        counts: { targeted_users: 5, received_users: 3, opened_users: 1, failed_devices: 2 },
      },
    ]);
    expect(csv).toContain(`"'9007199254740993","'=A1&""x"""`);
    expect(csv).toContain('"5","3","1","2","33.33%"\r\n');
  });

  it('leaves unknown counts and undefined open rates blank', () => {
    const base = {
      id: '10',
      title: 'Update',
      status: 'QUEUED',
      queued_at: '2026-12-20T10:00:00+07:00',
    };
    const csv = campaignReportCsv([
      { ...base, counts: null },
      {
        ...base,
        counts: { targeted_users: 8, received_users: 0, opened_users: 0, failed_devices: 0 },
      },
    ]);
    expect(csv).toContain('"QUEUED","","","","",""\r\n');
    expect(csv).toContain('"8","0","0","0",""\r\n');
  });
});
