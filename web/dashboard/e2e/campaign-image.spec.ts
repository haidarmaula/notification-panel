import { expect, test } from '@playwright/test';

const app = '11111111-1111-4111-8111-111111111111';
const png = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAADAAAAAYCAIAAAAzn+mLAAAAMklEQVR4nO3OMQ0AMAgAMJSgCSUTthuBmOCjSQU0sv6K6rcihISEhISEhISEhISEboUGx+C2zNFST4MAAAAASUVORK5CYII=',
  'base64',
);

for (const width of [390, 1200]) {
  test(`campaign image selection, preview and save at ${width}px`, async ({ page }) => {
    await page.setViewportSize({ width, height: 900 });
    await page.route(`**/bff/api/apps/${app}`, async (route) => {
      const response = await route.fetch();
      const body = await response.json();
      body.data.campaign_images_enabled = true;
      await route.fulfill({ response, json: body });
    });
    await page.goto('/login');
    await page.getByLabel('Email').fill('staff@example.invalid');
    await page.getByRole('textbox', { name: 'Password' }).fill('fixture-only');
    await page.getByRole('button', { name: 'Sign in' }).click();
    await expect(page.getByRole('heading', { name: 'Choose application' })).toBeVisible();
    await page.goto(`/apps/${app}/campaigns/new`);
    await expect(page.getByRole('button', { name: 'Choose image' })).toBeVisible();
    const input = page.locator('input[type=file]');
    await input.setInputFiles({
      name: 'note.txt',
      mimeType: 'text/plain',
      buffer: Buffer.from('note'),
    });
    await expect(page.getByRole('alert').filter({ hasText: 'Choose a JPG or PNG' })).toBeVisible();
    await input.setInputFiles({ name: 'sample.png', mimeType: 'image/png', buffer: png });
    const preview = page.getByRole('img', { name: 'Notification image' });
    await expect(preview).toBeVisible();
    await page.getByRole('button', { name: 'Remove image' }).click();
    await expect(preview).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Choose image' })).toBeFocused();
    await input.setInputFiles({ name: 'sample.png', mimeType: 'image/png', buffer: png });
    await expect(preview).toBeVisible();
    await page.getByLabel('Notification title').fill('Image broadcast');
    await page.getByRole('textbox', { name: /^Message/ }).fill('Preview then review');
    await page.getByRole('checkbox', { name: 'All recipients in this application' }).check();
    const submitted = page.waitForRequest(
      (request) => request.method() === 'POST' && request.url().endsWith(`/apps/${app}/campaigns`),
    );
    await page.getByRole('button', { name: 'Save draft' }).click();
    expect((await submitted).postDataJSON()).toMatchObject({
      image: png.toString('base64'),
      targets: [{ type: 'BROADCAST' }],
    });
    await expect(page.getByRole('img', { name: 'Notification image' })).toBeVisible();
  });
}
