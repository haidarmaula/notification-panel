import { expect, test } from '@playwright/test';
import { execFileSync } from 'node:child_process';
import { readFile } from 'node:fs/promises';

const app = '11111111-1111-4111-8111-111111111111';

for (const width of [320, 1200]) {
  test(`download a campaign report at ${width}px`, async ({ page }, testInfo) => {
    await page.setViewportSize({ width, height: 900 });
    await page.goto('/login');
    await page.getByLabel('Email').fill('staff@example.invalid');
    await page.getByRole('textbox', { name: 'Password' }).fill('fixture-only');
    await page.getByRole('button', { name: 'Sign in' }).click();
    await expect(page.getByRole('heading', { name: 'Choose application' })).toBeVisible();
    await page.goto(`/apps/${app}/campaigns`);
    const trigger = page.getByRole('button', { name: 'Export report' });
    await trigger.click();
    const dialog = page.getByRole('dialog', { name: 'Export campaign report' });
    const start = dialog.getByLabel(/Start date/);
    const end = dialog.getByLabel(/End date/);
    const submit = dialog.getByRole('button', { name: 'Download CSV' });
    await expect(dialog).toBeVisible();
    await expect(submit).toBeEnabled();
    await start.fill('2026-01-03');
    await end.fill('2026-01-02');
    await expect(submit).toBeDisabled();
    await end.fill('2026-01-03');
    await submit.click();
    await expect(
      dialog.getByRole('status').filter({ hasText: 'No campaigns were queued' }),
    ).toBeVisible();

    await start.fill('2026-01-01');
    await end.fill('2026-01-01');
    await expect(dialog.getByText(/No campaigns were queued/)).toHaveCount(0);
    await page.screenshot({ path: testInfo.outputPath('campaign-report-dialog.png') });
    const pending = page.waitForEvent('download');
    await submit.click();
    const download = await pending;
    expect(download.suggestedFilename()).toBe('campaign-report-2026-01-01-to-2026-01-01.csv');
    const path = await download.path();
    const csv = await readFile(path!, 'utf8');
    expect(csv.trim().split('\r\n')).toHaveLength(2);
    expect(csv).toContain(
      '"Targeted users","Received users","Opened users","Failed device deliveries","Open rate"',
    );
    expect(csv).toContain(
      '"Member update","2026-01-01T10:00:00+07:00","COMPLETED","3","2","1","1","50.00%"',
    );
    await expect(
      dialog.getByRole('status').filter({ hasText: 'Downloaded 1 campaign.' }),
    ).toBeVisible();

    await dialog.getByRole('combobox', { name: 'File format' }).click();
    await page.getByRole('option', { name: 'Excel (.xlsx)', exact: true }).click();
    const excelPending = page.waitForEvent('download');
    await dialog.getByRole('button', { name: 'Download Excel' }).click();
    const excel = await excelPending;
    expect(excel.suggestedFilename()).toBe('campaign-report-2026-01-01-to-2026-01-01.xlsx');
    const excelPath = (await excel.path())!;
    const readWorkbookPart = (file: string) =>
      execFileSync('unzip', ['-p', excelPath, file], { encoding: 'utf8' });
    const sheet = readWorkbookPart('xl/worksheets/sheet1.xml');
    const strings = readWorkbookPart('xl/sharedStrings.xml');
    expect(strings).toContain('Member update');
    expect(strings).toContain('Open rate');
    expect(strings).toContain('9007199254740993');
    expect(sheet).toContain('<autoFilter ref="A1:I2"/>');
    expect(sheet).toMatch(/<c r="E2"[^>]*><v>3<\/v><\/c>/);
    expect(sheet).toMatch(/<c r="I2"[^>]*><v>0\.5<\/v><\/c>/);
    await expect(
      dialog.getByRole('status').filter({ hasText: 'Downloaded 1 campaign.' }),
    ).toBeVisible();
    await dialog.getByRole('button', { name: 'Close' }).click();
    await expect(trigger).toBeFocused();
  });
}
