import { expect, test } from '@playwright/test';
import { execFileSync } from 'node:child_process';
import { readFile } from 'node:fs/promises';

const app = '11111111-1111-4111-8111-111111111111';
const campaign = '9007199254740994';

for (const width of [320, 390, 1440]) {
  test(`filter and download recipient delivery results at ${width}px`, async ({ page }, info) => {
    await page.setViewportSize({ width, height: width === 1440 ? 1000 : 880 });
    await page.emulateMedia({ colorScheme: 'dark' });
    await page.goto('/login');
    await page.getByLabel('Email').fill('staff@example.invalid');
    await page.getByRole('textbox', { name: 'Password' }).fill('fixture-only');
    await page.getByRole('button', { name: 'Sign in' }).click();
    await expect(page.getByRole('heading', { name: 'Choose application' })).toBeVisible();
    await page.goto(`/apps/${app}/campaigns/${campaign}/results`);

    const table = page.getByRole('table', { name: 'Recipient delivery report' });
    await expect(table.getByRole('columnheader')).toHaveText([
      'External ID',
      'Sent',
      'Received',
      'Failed',
      'Pending',
    ]);
    await expect(page.getByText('Accepted by FCM', { exact: true })).toBeVisible();
    await expect(page.getByText('Devices · 82 users', { exact: true })).toBeVisible();
    await expect(page.getByText('Confirmed by the recipient app', { exact: true })).toBeVisible();
    await expect(page.getByText('Recorded delivery failures', { exact: true })).toBeVisible();
    await expect(table.getByRole('row').filter({ hasText: '260531' }).getByRole('cell')).toHaveText(
      ['260531', '1', '1', '1', '0'],
    );
    const trigger = table.getByRole('button', {
      name: 'View 1 failed device for External ID 260531',
    });
    await expect(trigger).toHaveCSS('text-decoration-line', 'underline');
    await expect(table.getByText('Device no longer registered', { exact: true })).toHaveCount(0);
    await expect(
      table.getByRole('row').filter({ hasText: '260530' }).getByRole('button'),
    ).toHaveCount(0);
    const detailRequest = page.waitForRequest((request) => {
      const url = new URL(request.url());
      return (
        url.pathname.endsWith('/deliveries') &&
        url.searchParams.get('user_id') === '1001' &&
        url.searchParams.get('status') === 'FAILED'
      );
    });
    await trigger.focus();
    await trigger.press('Enter');
    await detailRequest;
    const dialog = page.getByRole('dialog', { name: 'Failed devices' });
    await expect(dialog.getByText('External ID 260531', { exact: true })).toBeVisible();
    await expect(dialog.getByRole('listitem')).toHaveCount(1);
    await expect(dialog.getByText('Failed', { exact: true })).toBeVisible();
    await expect(dialog.getByText('Device no longer registered', { exact: true })).toBeVisible();
    await expect(
      dialog.getByText('12345678-abcd-4000-8000-000000000022', { exact: true }),
    ).toBeVisible();
    await expect(
      dialog.getByText('12345678-abcd-4000-8000-000000000011', { exact: true }),
    ).toHaveCount(0);
    expect(await dialog.evaluate((node) => node.scrollWidth <= node.clientWidth)).toBe(true);
    await dialog.getByRole('heading', { name: 'Failed devices' }).blur();
    await page.screenshot({
      path: info.outputPath(`failed-devices-${width}.png`),
      animations: 'disabled',
    });
    await page.keyboard.press('Escape');
    await expect(dialog).toBeHidden();
    await expect(trigger).toBeFocused();
    await page.evaluate(async () => {
      await document.fonts.ready;
      if (document.activeElement instanceof HTMLElement) document.activeElement.blur();
    });
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    await page.screenshot({
      path: info.outputPath(`recipient-report-${width}.png`),
      animations: 'disabled',
    });
    if (width < 1440) {
      const scroller = page.getByRole('group', { name: 'Recipient delivery report', exact: true });
      expect(await scroller.evaluate((node) => node.scrollWidth > node.clientWidth)).toBe(true);
    }

    const download = page.getByRole('button', { name: 'Download CSV' });
    const downloadExcel = page.getByRole('button', { name: 'Download Excel' });
    if (width === 1440) {
      await page.getByRole('button', { name: 'Next', exact: true }).click();
      await expect(table.getByText('260550', { exact: true })).toBeVisible();
      const pending = page.waitForEvent('download');
      await download.click();
      const file = await pending;
      const csv = await readFile((await file.path())!, 'utf8');
      expect(file.suggestedFilename()).toBe(`campaign-${campaign}-recipients.csv`);
      expect(csv.trim().split('\r\n')).toHaveLength(105);
      expect(csv).toContain('"260530","2","1","0","0",""');
      expect(csv).toContain('"\'=fixture-id"');

      const pendingExcel = page.waitForEvent('download');
      await downloadExcel.click();
      const excel = await pendingExcel;
      expect(excel.suggestedFilename()).toBe(`campaign-${campaign}-recipients.xlsx`);
      const workbook = (await excel.path())!;
      const sheet = execFileSync('unzip', ['-p', workbook, 'xl/worksheets/sheet1.xml'], {
        encoding: 'utf8',
      });
      const strings = execFileSync('unzip', ['-p', workbook, 'xl/sharedStrings.xml'], {
        encoding: 'utf8',
      });
      expect(sheet).toContain('<autoFilter ref="A1:F105"/>');
      expect(sheet).toMatch(/<c r="A2"[^>]*t="s"/);
      expect(sheet).toMatch(/<c r="B2"[^>]*><v>2<\/v><\/c>/);
      expect(sheet).not.toContain('<f>');
      expect(strings).toContain('=fixture-id');
    }

    const search = page.getByRole('searchbox', { name: 'Search External ID' });
    await search.fill('26053');
    await page.getByRole('combobox', { name: 'Device outcome' }).click();
    await page.getByRole('option', { name: 'Has a failed device' }).click();
    await expect(table.getByRole('row')).toHaveCount(3);
    await expect(table.getByText('260531', { exact: true })).toBeVisible();
    await expect(table.getByText('260530', { exact: true })).toHaveCount(0);
    if (width === 1440) {
      await page.screenshot({
        path: info.outputPath('recipient-report-failed.png'),
        animations: 'disabled',
      });
    }
    const filteredDownload = page.waitForEvent('download');
    await download.click();
    const filtered = await filteredDownload;
    const csv = await readFile((await filtered.path())!, 'utf8');
    expect(csv.trim().split('\r\n')).toHaveLength(3);
    expect(csv).toContain('"260531","1","1","1","0","unregistered"');
    expect(csv).not.toContain('260530');
    const filteredExcel = page.waitForEvent('download');
    await downloadExcel.click();
    const workbook = (await (await filteredExcel).path())!;
    const sheet = execFileSync('unzip', ['-p', workbook, 'xl/worksheets/sheet1.xml'], {
      encoding: 'utf8',
    });
    const strings = execFileSync('unzip', ['-p', workbook, 'xl/sharedStrings.xml'], {
      encoding: 'utf8',
    });
    expect(sheet).toContain('<autoFilter ref="A1:F3"/>');
    expect(strings).toContain('260531');
    expect(strings).not.toContain('260530');

    await search.fill('not a recipient');
    await expect(page.getByRole('heading', { name: 'No matching recipients' })).toBeVisible();
    await expect(download).toBeDisabled();
    await expect(downloadExcel).toBeDisabled();
    await page.getByRole('button', { name: 'Clear filters' }).click();
    await expect(table.getByText('260530', { exact: true })).toBeVisible();
  });
}
