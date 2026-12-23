import { test, expect, type Page } from '@playwright/test';

const app = '11111111-1111-4111-8111-111111111111';
const campaign = `/apps/${app}/campaigns/9007199254740993`;

async function login(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Email').fill('staff@example.invalid');
  await page.getByRole('textbox', { name: 'Password' }).fill('fixture-only');
  await page.getByRole('button', { name: 'Sign in' }).click();
  await expect(page.getByRole('heading', { name: 'Choose application' })).toBeVisible();
}

for (const [route, field] of [
  ['campaigns/new', 'Notification title'],
  ['templates/new', 'Template name'],
  ['segments/new', 'Segment name'],
  ['settings', 'Name'],
]) {
  test(`cancelling logout preserves the session and unsaved ${route}`, async ({ page }) => {
    await login(page);
    await page.goto(`/apps/${app}/${route}`);
    await page.getByLabel(field).fill('Unsaved audit value');
    let logouts = 0;
    page.on('request', (request) => {
      if (request.url().endsWith('/bff/logout')) logouts++;
    });
    const accountMenu = page.getByRole('button', { name: /Account menu/ });
    await accountMenu.click();
    const logout = page.getByRole('menuitem', { name: 'Sign out', exact: true });
    await logout.click();
    const unsaved = page.getByRole('alertdialog');
    await expect(unsaved).toBeVisible();
    await unsaved.getByRole('button', { name: 'Stay', exact: true }).click();
    await expect(accountMenu).toBeEnabled();
    expect(logouts).toBe(0);
    expect((await (await page.request.get('/bff/session')).json()).authenticated).toBe(true);
    await expect(page.getByLabel(field)).toHaveValue('Unsaved audit value');
    await accountMenu.click();
    await page.getByRole('menuitem', { name: 'Sign out', exact: true }).click();
    await page
      .getByRole('alertdialog')
      .getByRole('button', { name: 'Leave page', exact: true })
      .click();
    await expect(page).toHaveURL(/\/login$/);
    await expect(page.getByRole('heading', { name: 'Welcome back' })).toBeVisible();
    expect(logouts).toBe(1);
  });
}

test('failed logout retains unsaved navigation protection', async ({ page }) => {
  await login(page);
  await page.goto(`/apps/${app}/campaigns/new`);
  await page.getByLabel('Notification title').fill('Keep this draft');
  let releaseLogout: () => void = () => {};
  const logoutGate = new Promise<void>((resolve) => {
    releaseLogout = resolve;
  });
  await page.route('**/bff/logout', async (route) => {
    await logoutGate;
    await route.fulfill({ status: 503, contentType: 'application/json', body: '{}' });
  });
  const accountMenu = page.getByRole('button', { name: /Account menu/ });
  await accountMenu.click();
  const logoutRequest = page.waitForRequest((request) => request.url().endsWith('/bff/logout'));
  await page.getByRole('menuitem', { name: 'Sign out', exact: true }).click();
  await page
    .getByRole('alertdialog')
    .getByRole('button', { name: 'Leave page', exact: true })
    .click();
  await logoutRequest;
  await expect(accountMenu).toBeDisabled();
  releaseLogout();
  await expect(page.getByText('Sign-out failed')).toBeVisible();
  await expect(accountMenu).toBeEnabled();
  await page
    .getByRole('region', { name: 'Page header', exact: true })
    .getByRole('link', { name: 'Back to campaigns', exact: true })
    .click();
  await page.getByRole('alertdialog').getByRole('button', { name: 'Stay', exact: true }).click();
  await expect(page).toHaveURL(/\/campaigns\/new$/);
  await expect(page.getByLabel('Notification title')).toHaveValue('Keep this draft');
  expect((await (await page.request.get('/bff/session')).json()).authenticated).toBe(true);
});

test('schedule remains locked while pending and unlocks after held acceptance', async ({
  page,
}) => {
  await login(page);
  await page.goto(campaign);
  await page.getByRole('button', { name: 'Schedule delivery', exact: true }).click();
  const date = page.getByRole('textbox', { name: /Delivery date/ });
  const time = page.getByRole('textbox', { name: /Delivery time/ });
  await expect(page.getByRole('button', { name: 'Confirm schedule' })).toBeDisabled();
  await expect(date).toHaveAttribute('min', /^\d{4}-\d{2}-\d{2}$/);
  const future = new Date();
  const dateValue = `${future.getFullYear() + 1}-01-15`;
  const timeValue = '10:30';
  await date.fill(dateValue);
  await time.fill(timeValue);
  let release: () => void = () => {};
  const gate = new Promise<void>((resolve) => {
    release = resolve;
  });
  await page.route(`**/bff/api${campaign}/schedule`, async (route) => {
    await gate;
    await route.fulfill({ status: 503, contentType: 'application/json', body: '{}' });
  });
  const request = page.waitForRequest((item) => item.url().endsWith('/schedule'));
  await page.getByRole('button', { name: 'Confirm schedule' }).click();
  const submitted = await request;
  try {
    await expect(date).toBeDisabled();
    await expect(time).toBeDisabled();
    await expect(date).toHaveValue(dateValue);
    await expect(time).toHaveValue(timeValue);
    expect(submitted.postDataJSON().scheduled_at).toBe(
      await date.evaluate(
        (input: HTMLInputElement, timeInput) =>
          new Date(`${input.value}T${timeInput}`).toISOString(),
        timeValue,
      ),
    );
    await expect(page.getByRole('button', { name: 'Processing…' })).toBeDisabled();
  } finally {
    release();
  }
  await expect(page.getByRole('alert').filter({ hasText: 'Dispatch is held' })).toContainText(
    'Dispatch is held',
  );
  await expect(date).toBeEnabled();
  await expect(time).toBeEnabled();
  await expect(date).toHaveValue(dateValue);
  await expect(time).toHaveValue(timeValue);
});

test('draft results skip delivery requests and refresh into real result states', async ({
  page,
}) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await login(page);
  let status = 'DRAFT';
  let resultRequests = 0;
  await page.route(`**/bff/api${campaign}`, async (route) => {
    const response = await route.fetch();
    const payload = await response.json();
    payload.data.status = status;
    await route.fulfill({ response, json: payload });
  });
  page.on('request', (request) => {
    if (/\/(statistics|deliveries|reads|recipients)(\?|$)/.test(request.url())) resultRequests++;
  });
  await page.goto(`${campaign}/results`);
  await expect(page.getByRole('heading', { name: 'Campaign has not been sent' })).toBeVisible();
  expect(resultRequests).toBe(0);
  await expect(page.getByRole('link', { name: 'Review campaign' })).toHaveAttribute(
    'href',
    campaign,
  );
  await expect(page.getByText('A message arrived, but no receipt is shown?')).toHaveCount(0);
  status = 'SCHEDULED';
  await page.getByRole('button', { name: 'Refresh' }).click();
  await expect(
    page.getByRole('status').filter({ hasText: 'Waiting for scheduled delivery' }),
  ).toBeVisible();
  status = 'QUEUED';
  await page.getByRole('button', { name: 'Refresh' }).click();
  await expect(page.getByRole('region', { name: 'Page header' })).toContainText(
    'Pengingat jadwal layanan',
  );
  await expect(page.getByRole('status').filter({ hasText: 'Queued for delivery' })).toBeVisible();
  await expect(page.getByText('Statistics are incomplete')).toHaveCount(0);
  await expect(page.getByText(/Statistics last checked/)).toBeVisible();
  await expect(page.getByRole('heading', { name: 'No recipient records yet' })).toBeVisible();
  expect(resultRequests).toBeGreaterThanOrEqual(2);
  status = 'COMPLETED';
  await page.getByRole('button', { name: 'Refresh' }).click();
  await expect(
    page.getByRole('status').filter({ hasText: 'Statistics are incomplete' }),
  ).toBeVisible();
  await expect(page.getByText('Queued for delivery')).toHaveCount(0);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(true);
  await page.getByRole('radio', { name: 'Opens', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'No open records yet' })).toBeVisible();
});

test('results separate columns and scroll to technical IDs on narrow screens', async ({ page }) => {
  await page.setViewportSize({ width: 1680, height: 900 });
  await login(page);
  await page.route(`**/bff/api${campaign}`, async (route) => {
    const response = await route.fetch();
    const payload = await response.json();
    payload.data.status = 'COMPLETED';
    await route.fulfill({ response, json: payload });
  });
  const externalId = '000042';
  const longId = 'recipient'.repeat(11);
  let showLongId = false;
  const installationId = '12345678-abcd-4000-8000-000000000003';
  await page.route(`**/bff/api${campaign}/deliveries?*`, (route) =>
    route.fulfill({
      json: {
        success: true,
        data: {
          items: [
            {
              id: '12345678-abcd-4000-8000-000000000001',
              user_id: '9007199254740993',
              external_id: externalId,
              installation_id: installationId,
              status: 'DELIVERED',
              sent_at: '2026-11-07T08:00:00Z',
              delivered_at: '2026-11-07T08:00:10Z',
              opened_at: null,
            },
            {
              id: '12345678-abcd-4000-8000-000000000002',
              user_id: '42',
              external_id: '000128',
              installation_id: '12345678-abcd-4000-8000-000000000004',
              status: 'OPENED',
              sent_at: '2026-11-07T08:00:00Z',
              delivered_at: '2026-11-07T08:01:10Z',
              opened_at: '2026-11-07T08:14:00Z',
            },
          ],
          next_after_id: null,
        },
      },
    }),
  );
  await page.route(`**/bff/api${campaign}/reads?*`, (route) =>
    route.fulfill({
      json: {
        success: true,
        data: {
          items: [
            {
              id: '32',
              user_id: '9007199254740993',
              external_id: externalId,
              read_at: '2026-11-07T08:02:00Z',
            },
            {
              id: '33',
              user_id: '42',
              external_id: showLongId ? longId : '000128',
              read_at: '2026-11-07T08:14:00Z',
            },
            { id: '34', user_id: '43', read_at: '2026-11-07T08:03:00Z' },
          ],
          next_after_id: null,
        },
      },
    }),
  );
  await page.goto(`${campaign}/results`);
  await page.getByRole('radio', { name: 'Deliveries', exact: true }).click();
  const deliveries = page.getByRole('table', { name: 'Delivery records' });
  await expect(deliveries.getByRole('columnheader')).toHaveText([
    'External ID',
    'Device status',
    'Provider accepted',
    'Device receipt',
    'Opened at',
    'User ID',
    'Record ID',
    'Installation ID',
  ]);
  const delivered = deliveries.getByRole('row').filter({
    has: page.getByRole('cell', { name: externalId, exact: true }),
  });
  await expect(delivered.getByRole('cell').nth(4)).toHaveText('—');
  await expect(delivered.getByRole('cell').nth(5)).toHaveText('9007199254740993');
  await expect(delivered.getByRole('cell').nth(7)).toHaveText(installationId);
  await expect(deliveries.getByRole('columnheader', { name: 'Installation ID' })).toBeInViewport({
    ratio: 1,
  });
  await page.screenshot({
    path: 'test-results/results-deliveries-columns.png',
    animations: 'disabled',
  });

  const deliveryScroll = page.getByRole('group', { name: 'Delivery records', exact: true });
  for (const width of [390, 320]) {
    await page.setViewportSize({ width, height: 844 });
    await expect(deliveryScroll).toHaveAttribute('tabindex', '0');
    await deliveryScroll.scrollIntoViewIfNeeded();
    if (width === 390) {
      await page.screenshot({
        path: 'test-results/results-deliveries-mobile.png',
        animations: 'disabled',
      });
    }
    await deliveryScroll.hover();
    await page.mouse.wheel(1800, 0);
    await expect
      .poll(() =>
        deliveryScroll.evaluate((area) => area.scrollWidth - area.clientWidth - area.scrollLeft),
      )
      .toBeLessThan(2);
    await expect(
      deliveries.getByRole('columnheader', { name: 'Installation ID' }),
    ).toBeInViewport();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
    await deliveryScroll.focus();
    await deliveryScroll.press('ArrowLeft');
    await expect
      .poll(() =>
        deliveryScroll.evaluate((area) => area.scrollWidth - area.clientWidth - area.scrollLeft),
      )
      .toBeGreaterThan(2);
  }
  await deliveryScroll.hover();
  await page.mouse.wheel(1800, 0);
  await expect(deliveries.getByRole('cell', { name: installationId })).toBeInViewport();
  await page.screenshot({
    path: 'test-results/results-deliveries-mobile-scrolled.png',
    animations: 'disabled',
  });

  await page.setViewportSize({ width: 1440, height: 900 });
  await page.getByRole('radio', { name: 'Opens', exact: true }).click();
  const opens = page.getByRole('table', { name: 'Open records' });
  await expect(opens.getByRole('columnheader')).toHaveText([
    'External ID',
    'Opened at',
    'User ID',
    'Record ID',
  ]);
  const opened = opens.getByRole('row').filter({
    has: page.getByRole('cell', { name: externalId, exact: true }),
  });
  await expect(opened.getByRole('cell').nth(2)).toHaveText('9007199254740993');
  await expect(opened.getByRole('cell').nth(3)).toHaveText('32');
  const missingID = opens.getByRole('row').filter({
    has: page.getByRole('cell', { name: '43', exact: true }),
  });
  await expect(missingID.getByRole('cell').first()).toHaveText('—');
  await page.screenshot({
    path: 'test-results/results-opens-columns.png',
    animations: 'disabled',
  });

  showLongId = true;
  await page.getByRole('button', { name: 'Refresh', exact: true }).click();
  const openScroll = page.getByRole('group', { name: 'Open records', exact: true });
  for (const width of [390, 320]) {
    await page.setViewportSize({ width, height: 844 });
    await expect(opens.getByRole('cell', { name: longId, exact: true })).toHaveCount(1);
    await expect(openScroll).toHaveAttribute('tabindex', '0');
    await openScroll.scrollIntoViewIfNeeded();
    await openScroll.hover();
    await page.mouse.wheel(800, 0);
    await expect(opens.getByRole('columnheader', { name: 'Record ID' })).toBeInViewport();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(width);
  }
});

test('campaign lookup errors stay retryable without requesting delivery data', async ({ page }) => {
  await login(page);
  let unavailable = true;
  let results = 0;
  await page.route(`**/bff/api${campaign}`, async (route) => {
    if (unavailable)
      await route.fulfill({ status: 502, contentType: 'application/json', body: '{}' });
    else await route.continue();
  });
  page.on('request', (request) => {
    if (/\/(statistics|deliveries|reads|recipients)(\?|$)/.test(request.url())) results++;
  });
  await page.goto(`${campaign}/results`);
  await expect(page.getByText('Unable to complete this request')).toBeVisible();
  expect(results).toBe(0);
  unavailable = false;
  await page.getByRole('button', { name: 'Retry' }).click();
  await expect(page.getByRole('heading', { name: 'Campaign has not been sent' })).toBeVisible();
});

for (const theme of ['light', 'dark']) {
  for (const width of [1440, 390]) {
    test(`campaign actions remain reachable at ${width}px in ${theme}`, async ({ page }) => {
      await page.setViewportSize({ width, height: 844 });
      await page.addInitScript((value) => localStorage.setItem('hello.theme', value), theme);
      await login(page);
      await page.goto(`/apps/${app}/campaigns/new`);
      await expect(page.getByLabel('Notification title')).toBeVisible();
      const save = page.getByRole('button', { name: 'Save draft', exact: true });
      await expect(save).toBeInViewport({ ratio: 1 });
      await page.getByRole('button', { name: 'Add Penerima Uji #42', exact: true }).click();
      await expect(save).toBeInViewport({ ratio: 1 });
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
        true,
      );
      await page.screenshot({ path: `test-results/polish-editor-${width}-${theme}.png` });
      await page
        .getByRole('region', { name: 'Page header', exact: true })
        .getByRole('link', { name: 'Back to campaigns', exact: true })
        .click();
      await page
        .getByRole('alertdialog')
        .getByRole('button', { name: 'Leave page', exact: true })
        .click();
      await expect(page).toHaveURL(`/apps/${app}/campaigns`);
      await page.goto(campaign);
      await expect(
        page.getByRole('button', { name: 'Schedule delivery', exact: true }),
      ).toBeVisible();
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
        true,
      );
      await page.screenshot({
        path: `test-results/polish-detail-${width}-${theme}.png`,
        fullPage: true,
      });
    });
  }
}
