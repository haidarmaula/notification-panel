import { expect, test, type Page } from '@playwright/test';

const app = '/apps/11111111-1111-4111-8111-111111111111';

async function login(page: Page) {
  await page.goto('/login');
  await page.getByLabel('Email').fill('staff@example.invalid');
  await page.locator('input[name="password"]').fill('fixture-only');
  await page.getByRole('button', { name: 'Sign in', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Choose application' })).toBeVisible();
}

for (const width of [390, 1440]) {
  test(`page list pagination stays at the bottom at ${width}px`, async ({ page }) => {
    test.setTimeout(90000);
    await page.setViewportSize({ width, height: 1000 });
    await login(page);
    for (const path of [
      '/apps',
      `${app}/campaigns`,
      `${app}/logs`,
      `${app}/audience`,
      `${app}/segments`,
      `${app}/templates`,
      `${app}/uploads`,
      `${app}/uploads/17`,
      `${app}/audit`,
      '/apps/admin/staff',
      '/apps/admin/applications',
    ]) {
      await page.goto(path);
      const footer = page.getByRole('region', { name: 'Page footer', exact: true });
      await expect(footer, path).toBeVisible();
      await expect(footer.getByRole('button', { name: 'Previous', exact: true })).toBeVisible();
      await expect(footer.getByRole('button', { name: 'Next', exact: true })).toBeVisible();
      const bounds = (await footer.boundingBox())!;
      const main = (await page.getByRole('main').boundingBox())!;
      expect(Math.abs(bounds.y + bounds.height - main.y - main.height)).toBeLessThanOrEqual(2);
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
        true,
      );
    }
    await page.goto(`${app}/audience/42`);
    await expect(
      page.getByRole('heading', { name: 'Registered devices', exact: true }),
    ).toBeVisible();
    await expect(page.getByRole('region', { name: 'Page footer', exact: true })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'Previous', exact: true })).toBeVisible();
    await page.goto(`${app}/audience`);
    await expect(page.getByRole('region', { name: 'Page footer', exact: true })).toBeVisible();
    await page.evaluate(() => document.fonts.ready);
    await page.screenshot({ path: `test-results/pagination-footer-${width}.png`, fullPage: true });
  });
}

test('footer hides on initial empty data and keeps return navigation on an empty later page', async ({
  page,
}) => {
  await login(page);
  let empty = true;
  await page.route('**/bff/api/apps/*/users?*', (route) => {
    const later = new URL(route.request().url()).searchParams.has('after_id');
    return route.fulfill({
      json: {
        success: true,
        data: {
          items:
            empty || later
              ? []
              : [
                  {
                    id: '42',
                    external_id: 'fixture-recipient',
                    name: 'Recipient',
                    status: 'ACTIVE',
                  },
                ],
          next_after_id: empty || later ? null : '42',
        },
      },
    });
  });
  await page.goto(`${app}/audience`);
  await expect(page.getByRole('heading', { name: 'No users available' })).toBeVisible();
  await expect(page.getByRole('region', { name: 'Page footer', exact: true })).toHaveCount(0);
  empty = false;
  await page.reload();
  const footer = page.getByRole('region', { name: 'Page footer', exact: true });
  await footer.getByRole('button', { name: 'Next', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'No records on this page' })).toBeVisible();
  await expect(footer.getByRole('button', { name: 'Previous', exact: true })).toBeEnabled();
  await page.getByRole('button', { name: 'Back to first page', exact: true }).click();
  await expect(page.getByRole('link', { name: 'Recipient', exact: true })).toBeVisible();
});

test('empty lists explain how their first records are added', async ({ page }) => {
  test.setTimeout(90000);
  await page.setViewportSize({ width: 390, height: 844 });
  await login(page);
  const cases = [
    { path: '/apps', resource: '/apps', heading: 'No applications yet' },
    {
      path: `${app}/campaigns`,
      resource: `${app}/campaigns`,
      heading: 'Start with your first message',
      action: 'Create your first campaign',
    },
    {
      path: `${app}/logs`,
      resource: `${app}/campaigns`,
      heading: 'No delivery activity yet',
      action: 'View campaigns',
    },
    {
      path: `${app}/audience`,
      resource: `${app}/users`,
      heading: 'No users available',
      action: 'View API reference',
    },
    {
      path: `${app}/segments`,
      resource: `${app}/segments`,
      heading: 'No segments yet',
      action: 'Create your first segment',
    },
    {
      path: `${app}/templates`,
      resource: `${app}/templates`,
      heading: 'No templates yet',
      action: 'Create your first template',
    },
    {
      path: `${app}/uploads`,
      resource: `${app}/uploads`,
      heading: 'No upload history',
      action: 'View API reference',
    },
    {
      path: `${app}/uploads/17`,
      resource: `${app}/uploads/17/rows`,
      heading: 'No rows recorded',
      action: 'View upload history',
    },
    { path: `${app}/audit`, resource: `${app}/audit-logs`, heading: 'No activity recorded' },
    {
      path: '/apps/admin/staff',
      resource: '/staff',
      heading: 'No staff accounts yet',
      action: 'Add a staff account',
    },
    {
      path: '/apps/admin/applications',
      resource: '/admin/apps',
      heading: 'No applications registered',
    },
  ];
  for (const { path, resource, heading, action } of cases) {
    const endpoint = `**/bff/api${resource}?*`;
    await page.route(endpoint, (route) =>
      route.fulfill({
        json: {
          success: true,
          data:
            resource === '/staff'
              ? { data: [], total: 0, total_pages: 0 }
              : { items: [], total: 0, next_after_id: null },
        },
      }),
    );
    await page.goto(path);
    await expect(page.getByRole('heading', { name: heading, exact: true })).toBeVisible();
    await expect(page.getByRole('button', { name: 'Clear filters', exact: true })).toHaveCount(0);
    if (action) await expect(page.getByRole('link', { name: action, exact: true })).toBeVisible();
    if (resource === '/admin/apps') {
      await page.getByRole('button', { name: 'Register your first application' }).click();
      await expect(page.getByRole('textbox', { name: /^Application key/ })).toBeFocused();
    }
    await page.unroute(endpoint);
  }
});

test('filtered empty lists restore the records and return focus to the filter', async ({
  page,
}) => {
  test.setTimeout(60000);
  await page.setViewportSize({ width: 320, height: 844 });
  await login(page);
  const cases = [
    { path: `${app}/segments`, label: 'Search segments', heading: 'No matching segments' },
    { path: `${app}/audience`, label: 'Search users', heading: 'No matching users' },
    {
      path: '/apps/admin/staff',
      label: 'Search staff',
      submit: 'Search',
      heading: 'No matching staff accounts',
    },
    {
      path: '/apps/admin/applications',
      label: 'Filter by application key',
      submit: 'Apply filter',
      heading: 'No applications match this filter',
    },
  ];
  for (const { path, label, submit, heading } of cases) {
    await page.goto(path);
    const input = page.getByLabel(label, { exact: true });
    await input.fill('no-matching-fixture');
    if (submit) await page.getByRole('button', { name: submit, exact: true }).click();
    await expect(page.getByRole('heading', { name: heading })).toBeVisible();
    if (label === 'Search segments') {
      await page.screenshot({ path: 'test-results/list-empty-mobile.png', animations: 'disabled' });
    }
    await page.getByRole('button', { name: 'Clear filters', exact: true }).click();
    await expect(input).toHaveValue('');
    await expect(input).toBeFocused();
    await expect(page.getByRole('table')).toBeVisible();
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBe(320);
  }

  await page.evaluate(() => localStorage.setItem('hello.theme', 'dark'));
  await page.setViewportSize({ width: 1440, height: 900 });
  await page.goto(`${app}/audience?q=no-matching-fixture`);
  await expect(page.getByRole('heading', { name: 'No matching users' })).toBeVisible();
  await page.screenshot({ path: 'test-results/list-empty-desktop.png', animations: 'disabled' });
});
