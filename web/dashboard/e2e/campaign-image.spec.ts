import { expect, test } from '@playwright/test';
import { crc32 } from 'node:zlib';

const app = '11111111-1111-4111-8111-111111111111';
const png = Buffer.from(
  'iVBORw0KGgoAAAANSUhEUgAAADAAAAAYCAIAAAAzn+mLAAAAMklEQVR4nO3OMQ0AMAgAMJSgCSUTthuBmOCjSQU0sv6K6rcihISEhISEhISEhISEboUGx+C2zNFST4MAAAAASUVORK5CYII=',
  'base64',
);
const imageLimit = 1024 * 1024;

function pngOfSize(size: number) {
  const chunk = Buffer.alloc(size - png.length);
  chunk.writeUInt32BE(chunk.length - 12);
  chunk.write('npAD', 4);
  chunk.writeUInt32BE(crc32(chunk.subarray(4, -4)), chunk.length - 4);
  return Buffer.concat([png.subarray(0, -12), chunk, png.subarray(-12)]);
}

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
    await input.setInputFiles({
      name: 'too-large.png',
      mimeType: 'image/png',
      buffer: pngOfSize(imageLimit + 1),
    });
    await expect(page.getByRole('alert').filter({ hasText: 'larger than 1 MB' })).toBeVisible();
    await input.setInputFiles({ name: 'sample.png', mimeType: 'image/png', buffer: png });
    const preview = page.getByRole('img', { name: 'Notification image' });
    await expect(preview).toBeVisible();
    await page.getByRole('button', { name: 'Remove image' }).click();
    await expect(preview).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Choose image' })).toBeFocused();
    const maxImage = pngOfSize(imageLimit);
    await input.setInputFiles({ name: '1mb.png', mimeType: 'image/png', buffer: maxImage });
    await expect(preview).toBeVisible();
    await page.getByLabel('Notification title').fill('Image broadcast');
    await page.getByRole('textbox', { name: /^Message/ }).fill('Preview then review');
    await page.getByRole('checkbox', { name: 'All recipients in this application' }).check();
    const submitted = page.waitForRequest(
      (request) => request.method() === 'POST' && request.url().endsWith(`/apps/${app}/campaigns`),
    );
    await page.getByRole('button', { name: 'Save draft' }).click();
    expect((await submitted).postDataJSON()).toMatchObject({
      image: maxImage.toString('base64'),
      targets: [{ type: 'BROADCAST' }],
    });
    await expect(page).toHaveURL(new RegExp(`/apps/${app}/campaigns/[0-9]+$`));
    await expect(page.getByRole('img', { name: 'Notification image' })).toBeVisible();
  });
}
