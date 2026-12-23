import { expect, test } from '@playwright/test';

const app = '11111111-1111-4111-8111-111111111111';
const source = '9007199254740994';

for (const width of [390, 1440]) {
  test(`preview failed-device retry at ${width}px`, async ({ page }, info) => {
    await page.setViewportSize({ width, height: 900 });
    await page.emulateMedia({ colorScheme: 'dark' });
    await page.goto('/login');
    await page.getByLabel('Email').fill('staff@example.invalid');
    await page.getByRole('textbox', { name: 'Password' }).fill('fixture-only');
    await page.getByRole('button', { name: 'Sign in' }).click();
    await expect(page.getByRole('heading', { name: 'Choose application' })).toBeVisible();
    await page.goto(`/apps/${app}/campaigns/${source}/results`);

    let posts = 0;
    page.on('request', (request) => {
      if (
        request.method() === 'POST' &&
        new URL(request.url()).pathname.endsWith('/retry-failed')
      ) {
        posts++;
        expect(request.postDataJSON()).toEqual({ expected_devices: 15 });
      }
    });
    const trigger = page.getByRole('button', { name: 'Retry failed devices', exact: true });
    await trigger.click();
    const dialog = page.getByRole('dialog', { name: 'Retry failed devices' });
    await expect(dialog.getByText(/15 eligible failed devices/)).toBeVisible();
    await expect(dialog.getByText(/1 of 16 failed devices/)).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    expect(await dialog.evaluate((node) => node.clientWidth >= node.scrollWidth)).toBe(true);
    expect(posts).toBe(0);
    await page.evaluate(() => document.fonts.ready);
    await page.screenshot({
      path: info.outputPath(`retry-confirmation-${width}.png`),
      animations: 'disabled',
    });
    await dialog.getByRole('button', { name: 'Cancel', exact: true }).click();
    await expect(dialog).toBeHidden();
    await expect(trigger).toBeFocused();
    expect(posts).toBe(0);

    if (width === 1440) {
      await trigger.click();
      await dialog.getByRole('button', { name: 'Queue retry', exact: true }).click();
      await expect(dialog.getByText('Retry queued', { exact: true })).toBeVisible();
      expect(posts).toBe(1);
      await page.screenshot({
        path: info.outputPath('retry-queued-1440.png'),
        animations: 'disabled',
      });
      await dialog.getByRole('link', { name: 'View retry results' }).click();
      await expect(page.getByRole('link', { name: 'Original delivery results' })).toHaveAttribute(
        'href',
        `/apps/${app}/campaigns/${source}/results`,
      );
      await page.getByRole('link', { name: 'Original delivery results' }).click();
      await page.reload();
      const view = page.getByRole('link', { name: 'View retry results', exact: true });
      await expect(view).toHaveAttribute('href', `/apps/${app}/campaigns/9007199254740995/results`);
      await expect(trigger).toHaveCount(0);
      await expect(dialog).toBeHidden();
      await page.screenshot({
        path: info.outputPath('view-retry-results-1440.png'),
        animations: 'disabled',
      });
      await view.click();
      await expect(page).toHaveURL(/9007199254740995\/results$/);
      await expect(dialog).toBeHidden();
      expect(posts).toBe(1);
    }
  });
}
