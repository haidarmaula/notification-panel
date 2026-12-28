import { test, expect, type Page } from '@playwright/test';
const app = '11111111-1111-4111-8111-111111111111';
async function login(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Email').fill('staff@example.invalid');
  await page.locator('input[name="password"]').fill('fixture-only');
  await page.getByRole('button', { name: 'Sign in' }).click();
  await expect(page.getByRole('heading', { name: 'Choose application' })).toBeVisible();
}
async function selectSignOut(page: Page) {
  await page.getByRole('button', { name: /Account menu/ }).click();
  await page.getByRole('menuitem', { name: 'Sign out', exact: true }).click();
}
test('logs in through the real BFF, keeps credentials server-side, and logs out', async ({
  page,
}) => {
  await login(page);
  expect(
    await page.evaluate(() => ({ local: localStorage.length, session: sessionStorage.length })),
  ).toEqual({ local: 0, session: 0 });
  const session = await page.request.get('/bff/session');
  const text = await session.text();
  expect(text).not.toContain('access_token');
  expect(text).not.toContain('refresh_token');
  const cookies = await page.context().cookies();
  expect(cookies.find((item) => item.name === 'hello_dev_session')?.httpOnly).toBe(true);
  const sidebar = page.getByRole('navigation', { name: 'Side navigation' });
  await expect(
    sidebar
      .getByRole('button', { name: /Account menu/ })
      .getByText('Staf Pengujian', { exact: true }),
  ).toBeVisible();
  await expect(
    sidebar
      .getByRole('button', { name: /Account menu/ })
      .getByText('staff@example.invalid', { exact: true }),
  ).toBeVisible();
  await expect(sidebar.locator('.astryx-avatar')).toBeVisible();
  await page.getByRole('button', { name: /Account menu/ }).click();
  const account = page.getByRole('menuitem', { name: 'My account', exact: true });
  await expect(account).toHaveAttribute('href', '/apps/settings');
  await page.keyboard.press('Escape');
  await selectSignOut(page);
  await expect(page.getByRole('heading', { name: 'Welcome back' })).toBeVisible();
});
test('shows invalid credentials without creating an authenticated session', async ({ page }) => {
  await page.goto('/login');
  await page.getByLabel('Email').fill('staff@example.invalid');
  await page.locator('input[name="password"]').fill('wrong');
  await page.getByRole('button', { name: 'Sign in' }).click();
  await expect(page.getByText('Email or password is incorrect.')).toBeVisible();
});
test('creates and edits a draft using scoped recipients without sending', async ({ page }) => {
  await login(page);
  await page.getByRole('link', { name: /Aplikasi Uji/ }).click();
  await page.getByRole('link', { name: 'Create campaign', exact: true }).click();
  await page.getByLabel('Notification title').fill('Draft dari pengujian');
  await page.getByLabel('Message').fill('Isi pesan fixture tanpa provider.');
  await page.getByRole('button', { name: 'Add Penerima Uji #42' }).click();
  await page.getByRole('button', { name: 'Save draft' }).click();
  await expect(
    page.getByRole('heading', { name: 'Draft dari pengujian', exact: true }),
  ).toBeVisible();
  await page.getByRole('link', { name: 'Edit draft' }).click();
  await page.getByLabel('Message').fill('Pesan yang diperbarui.');
  await page.getByRole('button', { name: 'Save draft' }).click();
  await expect(page.getByText('Pesan yang diperbarui.', { exact: true }).first()).toBeVisible();
});
test('shows held acceptance and preserves the draft results state', async ({ page }) => {
  await login(page);
  await page.goto(`/apps/${app}/campaigns/9007199254740993`);
  await page.getByRole('button', { name: 'Review send' }).click();
  await expect(page.getByRole('dialog')).toContainText('Aplikasi Uji');
  await expect(page.getByRole('dialog')).toContainText('Send now');
  await expect(page.getByRole('dialog')).toContainText('Penerima Uji');
  await expect(page.getByRole('dialog')).toContainText('User #42');
  await page.getByRole('button', { name: 'Confirm send' }).click();
  await expect(page.getByRole('alert')).toContainText('Dispatch is held');
  await page.getByRole('button', { name: 'Back', exact: true }).click();
  await page.getByRole('link', { name: 'Campaign history and results' }).click();
  await expect(page.getByRole('heading', { name: 'Campaign has not been sent' })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'Statistics are incomplete' })).toHaveCount(0);
});
test('mobile navigation and list fit a narrow screen', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await login(page);
  await page.getByRole('link', { name: /Aplikasi Uji/ }).click();
  await expect(page.getByRole('heading', { name: 'Campaigns', exact: true })).toBeVisible();
  expect(
    await page.evaluate(
      () => document.documentElement.scrollWidth <= document.documentElement.clientWidth,
    ),
  ).toBe(true);
  await page.getByRole('button', { name: 'Open navigation' }).click();
  await expect(page.getByRole('button', { name: 'Open navigation' })).toHaveAttribute(
    'aria-expanded',
    'true',
  );
});

test('message preview updates locally without a draft write', async ({ page }) => {
  let draftWrites = 0;
  page.on('request', (request) => {
    if (
      request.method() === 'POST' &&
      /\/bff\/api\/apps\/[^/]+\/campaigns$/.test(new URL(request.url()).pathname)
    )
      draftWrites++;
  });
  await login(page);
  await page.getByRole('link', { name: /Aplikasi Uji/ }).click();
  await expect(page.getByRole('heading', { name: 'Campaigns', exact: true })).toBeVisible();
  await page.screenshot({ path: 'test-results/dashboard-campaigns.png', fullPage: true });
  await page.getByRole('link', { name: 'Create campaign', exact: true }).click();
  await page.getByLabel('Notification title').fill('Pengingat layanan besok');
  await page
    .getByLabel('Message')
    .fill('Layanan tersedia mulai pukul 09.00. Silakan buka aplikasi untuk melihat rinciannya.');
  await expect(
    page.getByRole('heading', { name: 'Pengingat layanan besok', exact: true }),
  ).toBeVisible();
  expect(draftWrites).toBe(0);
  await page.screenshot({ path: 'test-results/dashboard-editor.png', fullPage: true });
});

test('persists appearance and desktop sidebar preference without storing account data', async ({
  page,
}) => {
  await login(page);
  await page.goto(`/apps/${app}/settings`);
  await page.getByRole('button', { name: 'Use dark mode', exact: true }).click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  const sidebar = page.getByRole('navigation', { name: 'Side navigation' });
  await expect(
    sidebar
      .getByRole('button', { name: /Account menu/ })
      .getByText('Staf Pengujian', { exact: true }),
  ).toBeVisible();
  await expect(
    sidebar
      .getByRole('button', { name: /Account menu/ })
      .getByText('staff@example.invalid', { exact: true }),
  ).toBeVisible();
  await expect(sidebar.locator('.astryx-avatar')).toBeVisible();
  await sidebar.getByRole('button', { name: 'Collapse Sidebar' }).click();
  await expect(sidebar).toBeVisible();
  await expect(sidebar.getByRole('link', { name: 'Campaigns', exact: true })).toBeVisible();
  expect((await sidebar.boundingBox())!.width).toBeLessThan(100);
  await expect(
    sidebar
      .getByRole('button', { name: /Account menu/ })
      .getByText('Staf Pengujian', { exact: true }),
  ).toHaveCount(0);
  await expect(
    sidebar
      .getByRole('button', { name: /Account menu/ })
      .getByText('staff@example.invalid', { exact: true }),
  ).toHaveCount(0);
  await expect(sidebar.locator('.astryx-avatar')).toBeVisible();
  await page.reload();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
  await expect(sidebar.getByRole('button', { name: 'Expand Sidebar' })).toBeVisible();
  await expect(sidebar).toBeVisible();
  expect((await sidebar.boundingBox())!.width).toBeLessThan(100);
  await sidebar.getByRole('button', { name: 'Expand Sidebar' }).click();
  await expect(page.getByRole('navigation', { name: 'Side navigation' })).toBeVisible();
  await expect(
    sidebar
      .getByRole('button', { name: /Account menu/ })
      .getByText('Staf Pengujian', { exact: true }),
  ).toBeVisible();
  await expect(
    sidebar
      .getByRole('button', { name: /Account menu/ })
      .getByText('staff@example.invalid', { exact: true }),
  ).toBeVisible();
  await expect(sidebar.locator('.astryx-avatar')).toBeVisible();
  expect(await page.evaluate(() => Object.keys(localStorage).sort())).toEqual([
    'hello.sidebar',
    'hello.theme',
  ]);
  await page.screenshot({ path: 'test-results/dashboard-settings-dark.png', fullPage: true });
  await page.emulateMedia({ colorScheme: 'light' });
  await page.getByRole('combobox', { name: 'Appearance' }).click();
  await page.getByRole('option', { name: 'System', exact: true }).click();
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'light');
  await page.emulateMedia({ colorScheme: 'dark' });
  await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
});

test('finds a saved template from a new campaign and saves a prefilled draft', async ({ page }) => {
  await login(page);
  await page.goto(`/apps/${app}/templates`);
  await page.getByRole('link', { name: 'Create template', exact: true }).click();
  await page.getByLabel('Template name').fill('Template layanan');
  await page.getByLabel('Notification title').fill('Informasi layanan');
  await page.getByRole('textbox', { name: /^Message/ }).fill('Jadwal layanan diperbarui.');
  await page.getByRole('button', { name: 'Save template', exact: true }).click();
  await page.getByRole('link', { name: 'Template layanan', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Edit template' })).toBeVisible();
  await expect(page.getByRole('link', { name: 'Start campaign draft' })).toBeVisible();
  await page.getByRole('textbox', { name: /^Message/ }).fill('Jadwal layanan terbaru.');
  await page.getByRole('button', { name: 'Save template', exact: true }).click();
  await page.getByRole('link', { name: 'Campaigns', exact: true }).click();
  await page.getByRole('link', { name: 'Create campaign', exact: true }).click();
  const title = page.getByLabel('Notification title');
  await title.fill('Unsaved title');
  const browse = page.getByRole('link', { name: 'Browse templates' });
  await browse.click();
  await page.getByRole('button', { name: 'Stay', exact: true }).click();
  await expect(title).toHaveValue('Unsaved title');
  await browse.click();
  await page.getByRole('button', { name: 'Leave page', exact: true }).click();
  const row = page.getByRole('row').filter({ hasText: 'Template layanan' });
  await row.getByRole('link', { name: 'Start campaign draft', exact: true }).click();
  await expect(page.getByRole('textbox', { name: /^Message/ })).toHaveValue(
    'Jadwal layanan terbaru.',
  );
  await page.getByRole('button', { name: 'Add Penerima Uji #42' }).click();
  await page.getByRole('button', { name: 'Save draft', exact: true }).click();
  await expect(
    page.getByRole('heading', { name: 'Informasi layanan', exact: true, level: 1 }),
  ).toBeVisible();
  await expect(page.getByText('Draft', { exact: true })).toBeVisible();
});

test('protects referenced templates and deletes them after the campaign is removed', async ({
  page,
}) => {
  const list = `/apps/${app}/templates`;
  const savedName = 'Template deletion fixture';
  await login(page);
  await page.goto(list);
  await page.getByRole('link', { name: 'Create template', exact: true }).click();
  await page.getByLabel('Template name').fill(savedName);
  await page.getByLabel('Notification title').fill('Template draft fixture');
  await page.getByRole('textbox', { name: /^Message/ }).fill('Draft fixture message.');
  await page.getByRole('button', { name: 'Save template', exact: true }).click();
  await page.getByRole('link', { name: savedName, exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Edit template' })).toBeVisible();
  const templatePath = new URL(page.url()).pathname;
  await page.getByRole('link', { name: 'Start campaign draft' }).click();
  await page.getByRole('button', { name: 'Add Penerima Uji #42' }).click();
  await page.getByRole('button', { name: 'Save draft', exact: true }).click();
  await expect(
    page.getByRole('heading', { name: 'Template draft fixture', exact: true, level: 1 }),
  ).toBeVisible();
  const campaignPath = new URL(page.url()).pathname;

  await page.goto(templatePath);
  const name = page.getByLabel('Template name');
  await name.fill('Unsaved template name');
  const remove = page.getByRole('button', { name: 'Delete template', exact: true });
  const dialog = page.getByRole('alertdialog', { name: `Delete template “${savedName}”?` });
  const confirm = dialog.getByRole('button', { name: 'Delete template', exact: true });
  await remove.click();
  await expect(dialog.getByRole('button', { name: 'Cancel' })).toBeFocused();
  await page.screenshot({
    path: 'test-results/template-delete-desktop.png',
    animations: 'disabled',
  });
  await page.keyboard.press('Escape');
  await expect(dialog).toBeHidden();
  await expect(remove).toBeFocused();

  await page.setViewportSize({ width: 320, height: 844 });
  await remove.click();
  await expect(confirm).toBeInViewport();
  await page.screenshot({
    path: 'test-results/template-delete-mobile.png',
    animations: 'disabled',
  });
  await confirm.click();
  const conflict = page
    .getByRole('alert')
    .filter({ hasText: 'This template is used by a campaign' });
  await expect(conflict).toContainText('clear Active for new campaigns and save');
  await expect(name).toHaveValue('Unsaved template name');
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(320);
  await page.screenshot({
    path: 'test-results/template-delete-conflict.png',
    animations: 'disabled',
  });
  const active = page.getByRole('checkbox', { name: 'Active for new campaigns' });
  await page.getByRole('button', { name: 'Review active setting' }).click();
  await expect(active).toBeFocused();
  await active.uncheck();
  await name.fill(savedName);
  await page.getByRole('button', { name: 'Save template', exact: true }).click();
  await expect(page.getByRole('row').filter({ hasText: savedName })).toContainText('Inactive');

  await page.goto(templatePath);
  await remove.click();
  await confirm.click();
  await expect(conflict).toContainText('This template is already inactive.');
  await page.goto(campaignPath);
  await page.getByRole('button', { name: 'Delete draft', exact: true }).click();
  await page
    .getByRole('dialog', { name: 'Delete this draft?' })
    .getByRole('button', { name: 'Delete draft', exact: true })
    .click();
  await expect(page.getByRole('heading', { name: 'Campaigns', exact: true })).toBeVisible();

  await page.goto(templatePath);
  await remove.click();
  await confirm.click();
  await expect(page).toHaveURL(list);
  await expect(page.getByRole('link', { name: savedName, exact: true })).toHaveCount(0);
  const deleted = await page.request.get(`/bff/api${templatePath}`);
  expect(deleted.status()).toBe(404);
});

test('manages a manual segment and its membership through the real BFF', async ({ page }) => {
  await login(page);
  await page.goto(`/apps/${app}/segments`);
  await page.getByRole('link', { name: 'Create segment', exact: true }).click();
  await page.getByLabel('Segment name').fill('Pilot internal');
  await page.getByLabel('Description', { exact: true }).fill('Pengguna uji internal');
  await page.getByRole('button', { name: 'Save segment', exact: true }).click();
  await page.getByRole('button', { name: 'Add member', exact: true }).click();
  await page.getByRole('button', { name: 'Add Penerima Uji', exact: true }).click();
  await expect(
    page.getByRole('button', { name: 'Remove Penerima Uji', exact: true }),
  ).toBeVisible();
  await page.screenshot({ path: 'test-results/dashboard-segment.png', fullPage: true });
  await page.getByLabel('Description', { exact: true }).fill('Anggota diperbarui');
  await page.getByRole('button', { name: 'Save segment', exact: true }).click();
  await expect(page.getByLabel('Description', { exact: true })).toHaveValue('Anggota diperbarui');
  await page.getByRole('button', { name: 'Remove Penerima Uji', exact: true }).click();
  await page
    .getByRole('alertdialog')
    .getByRole('button', { name: 'Remove member', exact: true })
    .click();
  await expect(page.getByRole('heading', { name: 'No members in this segment' })).toBeVisible();
  await page.getByRole('button', { name: 'Add Penerima Uji', exact: true }).click();
  const member = page.getByRole('button', { name: 'Remove Penerima Uji', exact: true });
  await expect(member).toBeVisible();

  const name = page.getByLabel('Segment name');
  await name.fill('Unsaved name');
  const remove = page.getByRole('button', { name: 'Delete segment', exact: true });
  const confirmation = page.getByRole('alertdialog', { name: 'Delete segment “Pilot internal”?' });
  await remove.click();
  await expect(confirmation.getByRole('button', { name: 'Cancel' })).toBeFocused();
  await expect(confirmation).toHaveAccessibleDescription(
    'This permanently deletes the segment and removes all its memberships. Users stay in the application.',
  );
  await page.screenshot({
    path: 'test-results/dashboard-segment-delete-desktop.png',
    animations: 'disabled',
  });
  await page.keyboard.press('Escape');
  await expect(confirmation).toBeHidden();
  await expect(remove).toBeFocused();
  await expect(member).toBeVisible();

  await page.route(`**/bff/api${new URL(page.url()).pathname}`, (route) => {
    if (route.request().method() !== 'DELETE') return route.fallback();
    return route.fulfill({
      status: 409,
      json: { success: false, message: 'segment is still referenced' },
    });
  });
  await remove.click();
  for (const width of [390, 320]) {
    await page.setViewportSize({ width, height: 844 });
    await expect(confirmation).toBeVisible();
    expect(await confirmation.evaluate((dialog) => dialog.scrollWidth)).toBeLessThanOrEqual(width);
    await expect(confirmation.getByRole('button', { name: 'Cancel' })).toBeInViewport();
  }
  await page.screenshot({
    path: 'test-results/dashboard-segment-delete-mobile.png',
    animations: 'disabled',
  });
  await confirmation.getByRole('button', { name: 'Delete segment', exact: true }).click();
  await expect(
    page.getByRole('alert').filter({ hasText: 'This segment is used by a campaign' }),
  ).toBeVisible();
  await expect(member).toBeVisible();
  await expect(name).toHaveValue('Unsaved name');
  await page.unroute(`**/bff/api${new URL(page.url()).pathname}`);

  await remove.click();
  await confirmation.getByRole('button', { name: 'Delete segment', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Segments', exact: true })).toBeVisible();
  await expect(page.getByRole('link', { name: 'Pilot internal', exact: true })).toHaveCount(0);
});

test('reviews and confirms a CSV segment import through the real BFF', async ({ page }) => {
  await login(page);
  await page.goto(`/apps/${app}/segments/new`);
  await page.getByLabel('Segment name').fill('CSV audience');
  await page.locator('input[type=file]').setInputFiles({
    name: 'members.csv',
    mimeType: 'text/csv',
    buffer: Buffer.from('external_id\nfixture-recipient\nfixture-recipient\n000404\n'),
  });
  const preview = page.getByRole('table', { name: 'CSV import preview' });
  await expect(
    page.getByRole('status').filter({ hasText: '1 matched · 1 duplicate · 1 not found' }),
  ).toBeVisible();
  await expect(preview.getByRole('row', { name: 'fixture-recipient Matched' })).toBeVisible();
  await expect(preview.getByRole('row', { name: 'fixture-recipient Duplicate' })).toBeVisible();
  await expect(preview.getByRole('row', { name: '000404 Not found' })).toBeVisible();
  await page.screenshot({ path: 'test-results/dashboard-segment-csv-desktop.png', fullPage: true });
  await page.setViewportSize({ width: 320, height: 844 });
  await expect(preview.getByRole('row', { name: '000404 Not found' })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(320);
  await page.setViewportSize({ width: 390, height: 844 });
  await page.screenshot({ path: 'test-results/dashboard-segment-csv.png', fullPage: true });
  await page.getByRole('button', { name: 'Review and save' }).click();
  const confirm = page.getByRole('alertdialog');
  await expect(confirm).toBeVisible();
  await confirm.getByRole('button', { name: 'Create segment' }).click();
  await expect(page.getByRole('button', { name: 'Remove Penerima Uji' })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Add member' })).toBeVisible();
});

test('filters CSV preview rows and returns keyboard focus after removing the file', async ({
  page,
}) => {
  await page.setViewportSize({ width: 320, height: 844 });
  await login(page);
  await page.goto(`/apps/${app}/segments/new`);
  const templateDownload = page.waitForEvent('download');
  await page.getByRole('link', { name: 'Download CSV template' }).click();
  expect((await templateDownload).suggestedFilename()).toBe('segment-members-template.csv');
  await page.route('**/segments/import-preview', (route) =>
    route.fulfill({
      json: {
        success: true,
        data: {
          matched: Array.from({ length: 23 }, (_, i) => `member-${i}`),
          duplicates: ['member-0'],
          not_found: ['000404'],
        },
      },
    }),
  );
  await page.locator('input[type=file]').setInputFiles({
    name: 'large.csv',
    mimeType: 'text/csv',
    buffer: Buffer.from('external_id\nfixture-recipient\n'),
  });
  const table = page.getByRole('table', { name: 'CSV import preview' });
  await expect(table.getByRole('row', { name: '000404 Not found' })).toHaveCount(0);
  await page.getByRole('button', { name: 'Next', exact: true }).click();
  const filter = page.getByRole('combobox', { name: 'Filter preview results' });
  await filter.click();
  await page.getByRole('option', { name: 'Not found', exact: true }).click();
  await expect(table.getByRole('row', { name: '000404 Not found' })).toBeVisible();
  await expect(table.getByRole('row', { name: /Matched|Duplicate/ })).toHaveCount(0);
  await filter.click();
  await page.getByRole('option', { name: 'Duplicate', exact: true }).click();
  await expect(table.getByRole('row', { name: 'member-0 Duplicate' })).toBeVisible();
  await expect(table.getByRole('row', { name: /Matched|Not found/ })).toHaveCount(0);
  await filter.click();
  await page.getByRole('option', { name: 'All results', exact: true }).click();
  await expect(table.getByRole('row', { name: 'member-0 Matched' })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(320);
  await page.getByRole('button', { name: 'Remove CSV' }).press('Enter');
  await expect(page.getByRole('button', { name: 'Choose CSV' })).toBeFocused();
  await expect(page.getByRole('status').filter({ hasText: 'CSV removed.' })).toBeVisible();
  await page.locator('input[type=file]').setInputFiles({
    name: 'bad-header.csv',
    mimeType: 'text/csv',
    buffer: Buffer.from('id\n123\n'),
  });
  await expect(
    page
      .getByRole('status')
      .filter({ hasText: 'The CSV needs exactly one column named external_id.' }),
  ).toHaveCount(1);
});

test('keeps a valid CSV preview on duplicate names and refreshes stale matches', async ({
  page,
}) => {
  await login(page);
  await page.goto(`/apps/${app}/segments/new`);
  const name = page.getByLabel('Segment name');
  await name.fill('CSV conflict fixture');
  await page.locator('input[type=file]').setInputFiles({
    name: 'members.csv',
    mimeType: 'text/csv',
    buffer: Buffer.from('external_id\nfixture-recipient\nfixture-recipient\n000404\n'),
  });
  const preview = page.getByRole('table', { name: 'CSV import preview' });
  await expect(preview.getByRole('row', { name: 'fixture-recipient Matched' })).toBeVisible();
  const conflicts = [
    'segment name already exists',
    'segment import matches changed; run the preview again',
  ];
  await page.route(`**/bff/api/apps/${app}/segments`, (route) => {
    const message = conflicts.shift();
    return message
      ? route.fulfill({ status: 409, json: { success: false, message } })
      : route.fallback();
  });
  const submit = async () => {
    await page.getByRole('button', { name: 'Review and save' }).click();
    await page.getByRole('alertdialog').getByRole('button', { name: 'Create segment' }).click();
  };
  await submit();
  await expect(name).toBeFocused();
  await expect(name).toHaveAttribute('aria-invalid', 'true');
  await expect(preview.getByRole('row', { name: 'fixture-recipient Matched' })).toBeVisible();
  await name.fill('CSV corrected name');
  await submit();
  await expect(preview).toHaveCount(0);
  await expect(
    page.getByRole('status').filter({ hasText: 'Some users changed after the preview.' }),
  ).toHaveCount(1);
  await page.getByRole('button', { name: 'Retry preview' }).click();
  await expect(preview.getByRole('row', { name: 'fixture-recipient Matched' })).toBeVisible();
  await submit();
  await expect(page.getByRole('button', { name: 'Remove Penerima Uji' })).toBeVisible();
});

test('opens scoped device registrations and saves the staff profile', async ({ page }) => {
  await login(page);
  await page.goto(`/apps/${app}/audience`);
  await page.getByRole('link', { name: 'Penerima Uji', exact: true }).click();
  await expect(page.getByRole('cell', { name: 'ANDROID', exact: true })).toBeVisible();
  await page.getByRole('link', { name: 'Application settings', exact: true }).click();
  await page.getByLabel('Name').fill('Staf Operasional');
  await page.getByRole('button', { name: 'Save profile', exact: true }).click();
  await expect(page.getByText('Profile updated successfully.', { exact: true })).toBeVisible();
  await expect(
    page
      .getByRole('button', { name: /Account menu/ })
      .getByText('Staf Operasional', { exact: true }),
  ).toBeVisible();
});

test('mobile navigation contains focus, closes with Escape, and restores focus', async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await login(page);
  await page.goto(`/apps/${app}/segments`);
  const opener = page.getByRole('button', { name: 'Open navigation', exact: true });
  await opener.click();
  const drawer = page.getByRole('dialog');
  await expect(drawer).toBeVisible();
  await expect
    .poll(() => drawer.evaluate((node) => node.contains(document.activeElement)))
    .toBe(true);
  for (let index = 0; index < 5; index++) {
    await page.keyboard.press('Tab');
    await expect
      .poll(() => drawer.evaluate((node) => node.contains(document.activeElement)))
      .toBe(true);
  }
  await page.keyboard.press('Escape');
  await expect(opener).toBeFocused();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
});

test('accepted fixture campaign immediately removes draft actions and refreshes list state', async ({
  page,
}) => {
  await login(page);
  await page.goto(`/apps/${app}/campaigns/new`);
  await page.getByLabel('Notification title').fill('Fixture acceptance');
  await page.getByLabel('Message').fill('Isolated fixture, never sent to a provider.');
  await page.getByRole('button', { name: 'Add Penerima Uji #42' }).click();
  await page.getByRole('button', { name: 'Save draft', exact: true }).click();
  await page.getByRole('button', { name: 'Review send', exact: true }).click();
  await page.getByRole('button', { name: 'Confirm send', exact: true }).click();
  await expect(page.getByText('Queued', { exact: true })).toBeVisible();
  await expect(page.getByRole('link', { name: 'Edit draft', exact: true })).toHaveCount(0);
  await expect(page.getByRole('button', { name: 'Review send', exact: true })).toHaveCount(0);
  await page
    .getByRole('region', { name: 'Page header', exact: true })
    .getByRole('link', { name: 'Back to campaigns', exact: true })
    .click();
  await expect(page.getByRole('row').filter({ hasText: 'Fixture acceptance' })).toContainText(
    'Queued',
  );
});

test('uncertain campaign acceptance blocks a second submission in the open dialog', async ({
  page,
}) => {
  await login(page);
  await page.goto(`/apps/${app}/campaigns/9007199254740993`);
  const campaignUrl = `**/bff/api/apps/${app}/campaigns/9007199254740993`;
  let submissions = 0;
  let queued = false;
  await page.route(campaignUrl, async (route) => {
    const response = await route.fetch();
    const envelope = await response.json();
    if (queued) envelope.data.status = 'QUEUED';
    await route.fulfill({ response, json: envelope });
  });
  await page.route(`**/bff/api/apps/${app}/campaigns/9007199254740993/send`, async (route) => {
    submissions++;
    await route.abort('failed');
  });
  await page.getByRole('button', { name: 'Review send', exact: true }).click();
  const confirm = page.getByRole('button', { name: 'Confirm send', exact: true });
  await confirm.click();
  await expect(confirm).toBeDisabled();
  await page.keyboard.press('Enter');
  expect(submissions).toBe(1);
  const dialog = page.getByRole('dialog');
  await expect(dialog).toContainText('The campaign still shows Draft');
  const check = dialog.getByRole('button', { name: 'Check campaign status' });
  await check.click();
  await expect(dialog).toContainText('The campaign still shows Draft');
  await expect(confirm).toBeDisabled();
  queued = true;
  await check.click();
  await expect(dialog).toContainText('Campaign status updated');
  await expect(dialog).toContainText('Queued');
  await expect(confirm).toBeDisabled();
  await dialog.getByRole('button', { name: 'Back', exact: true }).click();
  await expect(page.getByRole('link', { name: 'View results', exact: true })).toBeVisible();
  expect(submissions).toBe(1);
});

test('campaign polling stops after a terminal status', async ({ page }) => {
  await login(page);
  let reads = 0;
  await page.route(`**/bff/api/apps/${app}/campaigns/9007199254740993`, async (route) => {
    const response = await route.fetch();
    const payload = await response.json();
    reads++;
    payload.data.status = reads === 1 ? 'PROCESSING' : 'SENT';
    await route.fulfill({ response, json: payload });
  });
  await page.goto(`/apps/${app}/campaigns/9007199254740993`);
  await expect.poll(() => reads, { timeout: 10000 }).toBe(2);
  await page.waitForTimeout(6000);
  expect(reads).toBe(2);
});

test('a delayed template cannot overwrite an editable message', async ({ page }) => {
  await login(page);
  let release: () => void = () => {};
  const gate = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(`**/bff/api/apps/${app}/templates/3`, async (route) => {
    await gate;
    await route.continue();
  });
  await page.goto(`/apps/${app}/campaigns/new?template=3`);
  await expect(page.getByLabel('Notification title')).toBeDisabled();
  await expect(page.getByLabel('Message')).toBeDisabled();
  release();
  await expect(page.getByLabel('Message')).toHaveValue('Buka aplikasi untuk melihat informasi.');
  await expect(page.getByLabel('Message')).toBeEnabled();
});

test('management screens fit a narrow viewport', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await login(page);
  for (const route of [
    'overview',
    'settings',
    'templates',
    'segments/7',
    'audience',
    'audience/42',
    'logs',
  ]) {
    await page.goto(`/apps/${app}/${route}`);
    await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
    expect(
      await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth),
      route,
    ).toBe(true);
  }
  await page.screenshot({ path: 'test-results/dashboard-mobile-logs.png', fullPage: true });
});

test('closed mobile navigation is skipped by keyboard and resets on desktop resize', async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await login(page);
  await page.goto(`/apps/${app}/campaigns`);
  const opener = page.getByRole('button', { name: 'Open navigation', exact: true });
  await expect(page.getByRole('button', { name: /sidebar/ })).toHaveCount(0);
  await page.getByRole('link', { name: 'Skip to content' }).focus();
  for (let index = 0; index < 4; index++) {
    await page.keyboard.press('Tab');
    expect(
      await page.evaluate(
        () => document.activeElement?.closest('[aria-label="Side navigation"]') !== null,
      ),
    ).toBe(false);
  }
  await opener.click();
  await page.getByRole('link', { name: 'Templates', exact: true }).click();
  await expect(opener).toBeFocused();
  await expect(page.getByRole('navigation', { name: 'Side navigation' })).toHaveCount(0);
  await opener.click();
  await page.setViewportSize({ width: 1440, height: 1000 });
  await expect(page.getByRole('main')).not.toHaveAttribute('inert');
  await expect(page.getByRole('heading', { name: 'Templates', exact: true })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Collapse Sidebar' })).toBeVisible();
});

test('dark login uses the official card composition and supports password visibility', async ({
  page,
}) => {
  await page.addInitScript(() => localStorage.setItem('hello.theme', 'dark'));
  await page.goto('/login');
  await expect(page.getByRole('heading', { name: 'Welcome back' })).toBeVisible();
  await expect(page.getByLabel('Email')).toHaveAttribute('type', 'email');
  await expect(page.locator('.astryx-card')).toHaveCount(1);
  await expect(page.getByText('hello.', { exact: true })).toBeVisible();
  const photograph = page.locator('img[src*="autumn-600"]');
  await expect(photograph).toBeVisible();
  await expect(photograph).toHaveAttribute('alt', '');
  await expect
    .poll(() => photograph.evaluate((image: HTMLImageElement) => image.naturalWidth))
    .toBeGreaterThan(0);
  expect(
    await photograph.evaluate(
      (image: HTMLImageElement) =>
        (performance.getEntriesByName(image.currentSrc)[0] as PerformanceResourceTiming)
          .encodedBodySize,
    ),
  ).toBeLessThan(150 * 1024);
  await page.locator('input[name="password"]').fill('fixture-only');
  await page.getByRole('button', { name: 'Show password' }).click();
  await expect(page.locator('input[name="password"]')).toHaveAttribute('type', 'text');
  await page.getByRole('button', { name: 'Hide password' }).click();
  await expect(page.locator('input[name="password"]')).toHaveAttribute('type', 'password');
  await page.screenshot({ path: 'test-results/dashboard-login-dark.png', fullPage: true });
  await page.setViewportSize({ width: 390, height: 844 });
  await expect(photograph).toHaveCount(0);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await page.screenshot({ path: 'test-results/dashboard-login-mobile-dark.png', fullPage: true });
  await page.getByLabel('Email').fill('staff@example.invalid');
  await page.locator('input[name="password"]').fill('wrong');
  await page.getByRole('button', { name: 'Sign in' }).click();
  await expect(page.getByText('Email or password is incorrect.')).toBeVisible();
});

test('dark editor keeps readable enabled recipients and notification content', async ({ page }) => {
  await login(page);
  await page.goto(`/apps/${app}/settings`);
  await page.getByRole('combobox', { name: 'Appearance' }).click();
  await page.getByRole('option', { name: 'Dark', exact: true }).click();
  await page.goto(`/apps/${app}/campaigns/new`);
  await expect(page.getByRole('button', { name: 'Add Penerima Uji #42' })).toBeEnabled();
  const contrast = await page.evaluate(() => {
    const rgb = (value: string) =>
      value
        .match(/[\d.]+/g)!
        .slice(0, 3)
        .map(Number);
    const luminance = (value: number[]) =>
      value
        .map((channel) => {
          channel /= 255;
          return channel <= 0.04045 ? channel / 12.92 : ((channel + 0.055) / 1.055) ** 2.4;
        })
        .reduce((sum, channel, index) => sum + channel * [0.2126, 0.7152, 0.0722][index], 0);
    const elements = [
      {
        selector: 'recipient option',
        element: Array.from(document.querySelectorAll<HTMLElement>('button')).find(
          (item) => item.getAttribute('aria-label') === 'Add Penerima Uji #42',
        ),
      },
      {
        selector: 'notification preview',
        element: Array.from(document.querySelectorAll<HTMLElement>('*')).find(
          (item) =>
            item.children.length === 0 &&
            item.textContent?.trim() === 'Your message will appear here as you type.',
        ),
      },
      {
        selector: 'back link',
        element: Array.from(document.querySelectorAll<HTMLElement>('a')).find((item) =>
          item.textContent?.includes('Back to campaigns'),
        ),
      },
    ];
    return elements.map(({ selector, element }) => {
      if (!element) throw new Error(`Missing ${selector} element`);
      let parent: HTMLElement | null = element;
      while (parent && getComputedStyle(parent).backgroundColor === 'rgba(0, 0, 0, 0)')
        parent = parent.parentElement;
      const foreground = luminance(rgb(getComputedStyle(element).color));
      const background = luminance(rgb(getComputedStyle(parent!).backgroundColor));
      return {
        selector,
        ratio:
          (Math.max(foreground, background) + 0.05) / (Math.min(foreground, background) + 0.05),
      };
    });
  });
  for (const item of contrast) expect(item.ratio, item.selector).toBeGreaterThanOrEqual(4.5);
  await page.screenshot({ path: 'test-results/dashboard-editor-dark.png', fullPage: true });
});

test('draft validation identifies fields, restores focus, and preserves field geometry', async ({
  page,
}) => {
  await login(page);
  await page.goto(`/apps/${app}/campaigns/new`);
  const title = page.getByLabel('Notification title');
  const body = page.getByLabel('Message');
  const before = await body.boundingBox();
  await page.getByRole('button', { name: 'Save draft', exact: true }).click();
  await expect(title).toBeFocused();
  await expect(title).toHaveAttribute('aria-invalid', 'true');
  await expect(title).toHaveAccessibleDescription(/Title is required/);
  await expect(body).toHaveAttribute('aria-invalid', 'true');
  const after = await body.boundingBox();
  expect(Math.abs(after!.y + (await page.evaluate(() => scrollY)) - before!.y)).toBeLessThanOrEqual(
    2,
  );
  await title.fill('Judul valid');
  await body.fill('Pesan valid');
  await page.getByRole('button', { name: 'Save draft', exact: true }).click();
  const recipientSearch = page.getByRole('searchbox', { name: 'Search users' });
  await expect(recipientSearch).toBeFocused();
  await expect(recipientSearch).toHaveAccessibleDescription('Select at least one recipient.');
  await page.getByRole('button', { name: 'Add Penerima Uji #42' }).click();
  await expect(recipientSearch).not.toHaveAttribute('aria-invalid', 'true');
  await title.fill('é'.repeat(61));
  await body.fill('a'.repeat(351));
  await page.getByRole('button', { name: 'Save draft', exact: true }).click();
  await expect(title).toBeFocused();
  await expect(title).toHaveAccessibleDescription(/61 \/ 60 characters.*at most 60 characters/);
  await expect(body).toHaveAccessibleDescription(/351 \/ 350 characters.*at most 350 characters/);
  await title.fill('é'.repeat(60));
  await body.fill('a'.repeat(350));
  await expect(title).not.toHaveAttribute('aria-invalid', 'true');
  await expect(body).not.toHaveAttribute('aria-invalid', 'true');
  await page.getByRole('button', { name: 'Save draft', exact: true }).click();
  await expect(page.getByRole('link', { name: 'Edit draft', exact: true })).toBeVisible();
});

test('recipient names survive broadcast toggles, draft editing, and send review', async ({
  page,
}) => {
  await login(page);
  await page.goto(`/apps/${app}/campaigns/new`);
  await page.getByLabel('Notification title').fill('Named recipients');
  await page.getByLabel('Message').fill('Isolated draft with named recipients.');
  await page.getByRole('button', { name: 'Add Penerima Uji #42' }).click();
  await page.getByRole('main').getByRole('button', { name: 'Segments', exact: true }).click();
  await page.getByRole('button', { name: 'Add Segmen Uji #7' }).click();
  const selectionToggle = page.getByRole('button', { name: 'Selected recipients (2)' });
  await selectionToggle.click();
  const selected = page.getByRole('group', { name: 'Selected recipients' });
  await expect(selected).toContainText('Penerima Uji');
  await expect(selected).toContainText('fixture-recipient');
  await expect(selected).toContainText('Segmen Uji');
  const broadcast = page.getByLabel('All recipients in this application');
  await broadcast.check();
  await broadcast.uncheck();
  await selectionToggle.click();
  await expect(selected).toContainText('Penerima Uji');
  await expect(selected).toContainText('Segmen Uji');
  await page.getByRole('button', { name: 'Save draft', exact: true }).click();
  const recipients = page.getByRole('group', { name: 'Recipients' });
  await expect(recipients).toContainText('Penerima Uji');
  await expect(recipients).toContainText('Segmen Uji');
  await page.getByRole('link', { name: 'Edit draft', exact: true }).click();
  await selectionToggle.click();
  await expect(selected).toContainText('Penerima Uji');
  await expect(selected).toContainText('Segmen Uji');
  await page.getByRole('button', { name: 'Save draft', exact: true }).click();
  await page.getByRole('button', { name: 'Review send', exact: true }).click();
  await expect(page.getByRole('dialog')).toContainText('Penerima Uji');
  await expect(page.getByRole('dialog')).toContainText('Segmen Uji');
  await expect(page.getByRole('dialog')).not.toContainText('INDIVIDUAL');
});

test('mobile editor starts with fields and keeps save reachable with a collapsible preview', async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await login(page);
  await page.goto(`/apps/${app}/campaigns/new`);
  const title = page.getByLabel('Notification title');
  await expect(title).toBeInViewport();
  await expect(page.getByRole('button', { name: 'Notification preview' })).toHaveAttribute(
    'aria-expanded',
    'false',
  );
  const save = page.getByRole('button', { name: 'Save draft', exact: true });
  await expect(save).toBeInViewport();
  await title.fill('Pesan mobile');
  await page.getByLabel('Message').fill('Isi pratinjau mobile.');
  await page.getByRole('button', { name: 'Notification preview' }).click();
  await expect(
    page
      .getByRole('region', { name: 'Notification preview' })
      .getByText('Isi pratinjau mobile.', { exact: true }),
  ).toContainText('Isi pratinjau mobile.');
  await expect(save).toBeInViewport();
  await page.setViewportSize({ width: 320, height: 740 });
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await page.screenshot({ path: 'test-results/dashboard-editor-mobile.png', fullPage: true });
});

test('campaign loading and empty states hide pagination and keep ID lookup secondary', async ({
  page,
}) => {
  await login(page);
  let release: () => void = () => {};
  const gate = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(`**/bff/api/apps/${app}/campaigns?*`, async (route) => {
    await gate;
    await route.fulfill({
      status: 200,
      contentType: 'application/json',
      body: JSON.stringify({ success: true, data: { items: [], next_after_id: null } }),
    });
  });
  await page.goto(`/apps/${app}/campaigns`);
  await expect(page.getByRole('status')).toContainText('Loading data');
  const footer = page.getByRole('region', { name: 'Page footer' });
  await expect(footer).toHaveCount(0);
  release();
  await expect(page.getByRole('heading', { name: 'Start with your first message' })).toBeVisible();
  await expect(footer).toHaveCount(0);
  await expect(page.getByLabel('Open by campaign ID')).not.toBeVisible();
  await page.getByRole('button', { name: 'Open by campaign ID' }).click();
  const campaignId = page.getByLabel('Open by campaign ID');
  await expect(campaignId).toBeVisible();
  for (const [invalid, message] of [
    ['', 'Enter a campaign ID.'],
    ['0', 'Enter 1 to 19 digits without a leading zero.'],
    ['9223372036854775808', 'Enter a campaign ID of 9223372036854775807 or less.'],
  ]) {
    await campaignId.fill(invalid);
    await campaignId.press('Enter');
    await expect(campaignId).toHaveAttribute('aria-invalid', 'true');
    await expect(campaignId).toHaveAccessibleDescription(message);
  }
  await campaignId.fill(' 9007199254740993 ');
  await expect(campaignId).not.toHaveAttribute('aria-invalid', 'true');
  await page.getByRole('button', { name: 'Open', exact: true }).click();
  await expect(
    page.getByRole('heading', { name: 'Pengingat jadwal layanan', level: 1, exact: true }),
  ).toBeVisible();
});

test('finds campaigns by title and status and keeps delivery logs focused on dispatch', async ({
  page,
}) => {
  await page.setViewportSize({ width: 320, height: 740 });
  await login(page);
  await page.goto(`/apps/${app}/campaigns`);
  await expect(page.getByRole('heading', { name: 'Campaigns', exact: true })).toBeFocused();
  const search = page.getByRole('searchbox', { name: 'Search campaigns' });
  await search.fill('jadwal');
  await expect(
    page.getByRole('link', { name: 'Pengingat jadwal layanan', exact: true }),
  ).toHaveCount(1);
  await expect(page.getByRole('link', { name: 'Pembaruan aplikasi', exact: true })).toHaveCount(0);
  await page.getByRole('combobox', { name: 'Status' }).click();
  await page.getByRole('option', { name: 'Completed', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'No matching campaigns' })).toBeVisible();
  await page.goto(`/apps/${app}/logs`);
  await expect(page.getByRole('heading', { name: 'Delivery logs', exact: true })).toBeFocused();
  await expect(page.getByRole('link', { name: 'Create campaign' })).toHaveCount(0);
  await expect(page.getByRole('link', { name: 'Pembaruan aplikasi', exact: true })).toBeVisible();
  await expect(
    page.getByRole('link', { name: 'Pengingat jadwal layanan', exact: true }),
  ).toHaveCount(0);
  await expect(page.getByText(/^Updated /).first()).toBeVisible();
  const record = page.getByRole('row').filter({ hasText: 'Pembaruan aplikasi' });
  const completed = record.getByText('Completed', { exact: true });
  await expect(completed).toBeInViewport({ ratio: 1 });
  expect(
    await completed.evaluate((label) => label.scrollWidth - label.clientWidth),
  ).toBeLessThanOrEqual(1);
});

test('filters archived delivery logs and keeps the audit view when returning from results', async ({
  page,
}) => {
  await page.setViewportSize({ width: 320, height: 740 });
  await login(page);
  const logs = `/apps/${app}/logs`;
  await page.goto(`${logs}?pages=42`);
  await expect(page.getByRole('link', { name: 'Pembaruan aplikasi', exact: true })).toBeVisible();
  await expect(page.getByText('Targeted users · 3', { exact: true })).toBeVisible();
  const archivedCampaign = page.getByRole('link', { name: 'Archived service notice', exact: true });
  await expect(archivedCampaign).toHaveCount(0);

  await page.getByRole('combobox', { name: 'Campaign archive' }).click();
  await page.getByRole('option', { name: 'Archived campaigns', exact: true }).click();
  await expect(page).toHaveURL(`${logs}?archive=archived`);
  await expect(archivedCampaign).toBeVisible();
  await expect(page.getByText('Targeted users · 0', { exact: true })).toBeVisible();
  await expect(page.getByRole('link', { name: 'Pembaruan aplikasi', exact: true })).toHaveCount(0);
  await archivedCampaign.click();
  await expect(page.getByRole('link', { name: 'Campaign details', exact: true })).toBeVisible();
  await page.getByRole('link', { name: 'Back to delivery logs' }).click();
  await expect(page).toHaveURL(`${logs}?archive=archived`);
  await expect(archivedCampaign).toBeVisible();
  await page.setViewportSize({ width: 1440, height: 900 });
  await expect(page.getByRole('columnheader', { name: 'Targeted users' })).toBeVisible();
});

test('keeps application audience totals separate from search results', async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await login(page);
  await page.goto(`/apps/${app}/audience`);
  const summary = page.getByLabel('Audience summary');
  await expect(summary.getByText('Total users', { exact: true })).toBeVisible();
  await expect(summary.getByText('Users with active devices', { exact: true })).toBeVisible();
  await expect(summary.getByText('Active devices', { exact: true })).toBeVisible();
  await expect(summary.getByText('1', { exact: true })).toHaveCount(3);
  const search = page.getByRole('searchbox', { name: 'Search users' });
  await search.fill('fixture-recipient');
  await expect(page.getByText('1 matching user', { exact: true })).toBeVisible();
  await search.fill('no such user');
  await expect(page.getByText('0 matching users', { exact: true })).toBeVisible();
  await expect(page.getByRole('heading', { name: 'No matching users' })).toBeVisible();
  await expect(summary.getByText('1', { exact: true })).toHaveCount(3);
});

test('searches within recipient type without losing selections or submitting the draft', async ({
  page,
}) => {
  await login(page);
  await page.goto(`/apps/${app}/campaigns/new`);
  await expect(page.getByRole('heading', { name: 'Create campaign', exact: true })).toBeFocused();
  const search = page.getByRole('searchbox', { name: 'Search users' });
  await search.fill('does not exist');
  await search.press('Enter');
  await expect(page.getByText('No matches. Try a different name or ID.')).toBeVisible();
  await search.fill('fixture-recipient');
  await page.getByRole('button', { name: 'Add Penerima Uji #42', exact: true }).click();
  await expect(page.getByText('Audience: 1 user', { exact: true })).toBeVisible();
  await page.getByRole('main').getByRole('button', { name: 'Segments', exact: true }).click();
  await page.getByRole('searchbox', { name: 'Search segments' }).fill('segmen');
  await page.getByRole('button', { name: 'Add Segmen Uji #7', exact: true }).click();
  await expect(page.getByText('Audience: 1 user, 1 segment', { exact: true })).toBeVisible();
  await page.getByRole('button', { name: 'Selected recipients (2)' }).click();
  await expect(page.getByRole('group', { name: 'Selected recipients' })).toContainText(
    'Penerima Uji',
  );
  await expect(page.getByLabel('Notification title')).not.toHaveAttribute('aria-invalid', 'true');
});

test('returns to the same filtered campaign and delivery lists', async ({ page }) => {
  await login(page);
  const campaigns = `/apps/${app}/campaigns?q=jadwal&status=DRAFT&pages=42`;
  await page.goto(campaigns);
  await page.getByRole('link', { name: 'Pengingat jadwal layanan', exact: true }).click();
  await page.getByRole('link', { name: 'Edit draft', exact: true }).click();
  await page.getByRole('link', { name: 'Back to campaigns' }).click();
  await expect(page).toHaveURL(campaigns);
  await expect(page.getByRole('searchbox', { name: 'Search campaigns' })).toHaveValue('jadwal');
  await expect(page.getByText('Page 2', { exact: true })).toBeVisible();

  await page.getByRole('searchbox', { name: 'Search campaigns' }).fill('no match');
  await page.getByRole('button', { name: 'Clear filters' }).click();
  await expect(page).toHaveURL(`/apps/${app}/campaigns`);
  await expect(page.getByRole('searchbox', { name: 'Search campaigns' })).toHaveValue('');

  const logs = `/apps/${app}/logs?q=Pembaruan&status=COMPLETED`;
  await page.goto(logs);
  await page.getByRole('link', { name: 'Pembaruan aplikasi', exact: true }).click();
  await expect(page.getByRole('link', { name: 'Campaign details', exact: true })).toBeVisible();
  await page.getByRole('link', { name: 'Back to delivery logs' }).click();
  await expect(page).toHaveURL(logs);
});

test('keeps edited text available when the campaign stops being a draft', async ({
  page,
  context,
}) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await login(page);
  await context.grantPermissions(['clipboard-read', 'clipboard-write']);
  const path = `/apps/${app}/campaigns/9007199254740993`;
  await page.goto(`${path}/edit`);
  await page.getByLabel('Notification title').fill('Retain this title');
  await page.getByLabel('Message').fill('Retain this local edit.');
  let closed = false;
  await page.route(`**/bff/api${path}`, async (route) => {
    if (route.request().method() === 'PUT') {
      closed = true;
      await route.fulfill({ status: 409, json: { message: 'campaign is not a draft' } });
      return;
    }
    const response = await route.fetch();
    const payload = await response.json();
    if (closed) payload.data.status = 'SCHEDULED';
    await route.fulfill({ response, json: payload });
  });
  await page.getByRole('button', { name: 'Save draft', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Keep your message' })).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await expect(page.getByRole('button', { name: 'Save draft', exact: true })).toHaveCount(0);
  const copy = page.getByRole('button', { name: 'Copy title and message', exact: true });
  await copy.click();
  await expect(page.getByText('Title and message copied.')).toBeVisible();
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(
    'Retain this title\n\nRetain this local edit.',
  );
  await page.evaluate(() => {
    Object.defineProperty(navigator, 'clipboard', { value: undefined, configurable: true });
  });
  await copy.click();
  await expect(page.getByRole('textbox', { name: 'Draft text' })).toHaveValue(
    'Retain this title\n\nRetain this local edit.',
  );
});

test('sign-in resumes a protected filtered page and rejects external return URLs', async ({
  page,
}) => {
  const destination = `/apps/${app}/campaigns?q=jadwal&status=DRAFT`;
  async function authenticate() {
    await expect(page.getByRole('heading', { name: 'Welcome back' })).toBeVisible();
    await page.getByLabel('Email').fill('staff@example.invalid');
    await page.locator('input[name="password"]').fill('fixture-only');
    await page.getByRole('button', { name: 'Sign in' }).click();
  }
  await page.goto(destination);
  await authenticate();
  await expect(page).toHaveURL(destination);
  await expect(page.getByRole('searchbox', { name: 'Search campaigns' })).toHaveValue('jadwal');

  const resumedDestination = `/apps/${app}/campaigns?q=jadwal+layanan&status=DRAFT`;
  await page.route(
    (url) =>
      url.pathname === `/bff/api/apps/${app}/campaigns` &&
      url.searchParams.get('q') === 'jadwal layanan',
    async (route) => {
      await page.context().clearCookies();
      await route.fulfill({ status: 401, json: {} });
    },
    { times: 1 },
  );
  await page.getByRole('searchbox', { name: 'Search campaigns' }).fill('jadwal layanan');
  await expect(page).toHaveURL(
    (url) =>
      url.pathname === '/login' &&
      new URLSearchParams(url.hash.slice(1)).get('returnTo') === resumedDestination,
  );
  await authenticate();
  await expect(page).toHaveURL(resumedDestination);
  await page.goto('/login#returnTo=https%3A%2F%2Fexample.invalid', { waitUntil: 'commit' });
  await expect(page).toHaveURL('/apps');
});

test('directory search stays application-scoped and returns to the same filter', async ({
  page,
}) => {
  await page.setViewportSize({ width: 320, height: 844 });
  await login(page);
  const base = `/apps/${app}`;
  await page.goto(`${base}/audience`);
  const users = page.getByRole('searchbox', { name: 'Search users' });
  await users.fill('absent-user');
  await expect(page.getByRole('heading', { name: 'No matching users' })).toBeVisible();
  await users.fill('fixture-recipient');
  await expect(page.getByText(/External ID: fixture-recipient/)).toBeVisible();
  await page.getByRole('link', { name: 'Penerima Uji', exact: true }).click();
  await page.getByRole('link', { name: 'Back to users' }).click();
  await expect(users).toHaveValue('fixture-recipient');
  await page.goto(`${base}/segments`);
  await page.getByRole('searchbox', { name: 'Search segments' }).fill('Segmen Uji');
  await page.getByRole('link', { name: 'Segmen Uji', exact: true }).click();
  await page.getByRole('button', { name: 'Add member', exact: true }).click();
  await page.getByRole('searchbox', { name: 'Search users to add' }).fill('absent-user');
  await expect(page.getByText('No matching users.', { exact: true })).toBeVisible();
  await page.getByRole('searchbox', { name: 'Search users to add' }).fill('fixture-recipient');
  await expect(page.getByRole('button', { name: 'Add Penerima Uji', exact: true })).toBeVisible();
  await page.getByRole('link', { name: 'Back to segments' }).click();
  await expect(page.getByRole('searchbox', { name: 'Search segments' })).toHaveValue('Segmen Uji');
});

test('overview shows the newest campaigns first without excluding drafts', async ({ page }) => {
  await login(page);
  await page.goto(`/apps/${app}/overview`);
  const recent = page.getByRole('table', { name: 'Recent campaigns' });
  await expect(recent.getByRole('row').nth(1)).toContainText('Pembaruan aplikasi');
  await expect(recent.getByRole('row').nth(2)).toContainText('Pengingat jadwal layanan');
  await expect(recent.getByRole('row').nth(2)).toContainText('Draft');
});
