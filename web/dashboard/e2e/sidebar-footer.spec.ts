import { expect, test } from '@playwright/test';

for (const width of [1440, 390]) {
  test(`header appearance controls and account menu work at ${width}px`, async ({ page }) => {
    const email = 'staff-with-a-long-operational-account-name@example.invalid';
    await page.route('**/bff/api/profile', async (route) => {
      const response = await route.fetch();
      const payload = await response.json();
      await route.fulfill({ response, json: { ...payload, data: { ...payload.data, email } } });
    });
    await page.setViewportSize({ width, height: 1000 });
    await page.goto('/login');
    await page.getByLabel('Email').fill('staff@example.invalid');
    await page.locator('input[name="password"]').fill('fixture-only');
    await page.getByRole('button', { name: 'Sign in', exact: true }).click();
    await expect(page.getByRole('heading', { name: 'Choose application' })).toBeVisible();
    if (width < 768) await page.getByRole('button', { name: 'Open navigation' }).click();
    const sidebar = page.getByRole('navigation', { name: 'Side navigation' });
    const account = page.getByRole('button', { name: /Account menu/ });
    await expect(account).toHaveAttribute('aria-expanded', 'false');
    expect(await account.getAttribute('aria-controls')).toBeNull();
    await expect(account).toHaveAccessibleName(new RegExp(email.replace('.', '\\.')));
    await expect(account.getByRole('img')).toBeVisible();
    if (width < 768) await page.keyboard.press('Escape');
    await page.getByRole('button', { name: 'Use dark mode', exact: true }).click();
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
    await expect(page.getByRole('button', { name: 'Use light mode', exact: true })).toBeVisible();
    if (width >= 768) {
      const collapse = sidebar.getByRole('button', { name: 'Collapse sidebar', exact: true });
      const railBounds = (await sidebar.boundingBox())!;
      const toggleBounds = (await collapse.boundingBox())!;
      const accountBounds = (await account.boundingBox())!;
      expect(toggleBounds.y - railBounds.y).toBeLessThan(24);
      expect(
        railBounds.x + railBounds.width - toggleBounds.x - toggleBounds.width,
      ).toBeLessThanOrEqual(16);
      expect((await account.getByRole('img').boundingBox())!.x - accountBounds.x).toBeLessThan(24);
      await collapse.click();
      expect((await sidebar.boundingBox())!.width).toBeLessThan(100);
      await expect(
        sidebar.getByRole('button', { name: 'Expand sidebar', exact: true }),
      ).toBeFocused();
      await expect(account).toBeVisible();
      await expect(page.getByRole('button', { name: 'Use light mode', exact: true })).toBeVisible();
      await sidebar.getByRole('button', { name: 'Expand Sidebar' }).click();
    }
    if (width < 768) await page.getByRole('button', { name: 'Open navigation' }).click();
    const emailText = account.getByText(email, { exact: true });
    await expect
      .poll(() =>
        emailText.evaluate((element) => {
          const chevron = element.closest('button')?.querySelector('.astryx-icon');
          return chevron
            ? chevron.getBoundingClientRect().left - element.getBoundingClientRect().right
            : 0;
        }),
      )
      .toBeGreaterThanOrEqual(8);
    expect(await emailText.evaluate((element) => element.scrollWidth > element.clientWidth)).toBe(
      true,
    );
    await account.click();
    await expect(page.getByRole('menuitem', { name: 'Sign out', exact: true })).toBeVisible();
    await expect(account).toHaveAttribute('aria-expanded', 'true');
    expect(
      await account.evaluate((button) =>
        Boolean(document.getElementById(button.getAttribute('aria-controls') ?? '')),
      ),
    ).toBe(true);
    await page.getByRole('menuitem', { name: 'My account', exact: true }).click();
    await expect(page).toHaveURL('/apps/settings');
    if (width < 768) await expect(sidebar).not.toBeVisible();
    const theme = page.getByRole('combobox', { name: 'Design theme' });
    await theme.click();
    await page.getByRole('option', { name: 'Y2K', exact: true }).click();
    await expect(theme).toContainText('Y2K');
    await expect(page.locator('html')).toHaveAttribute('data-theme', 'dark');
    expect(await page.evaluate(() => localStorage.getItem('hello.design-theme'))).toBe('y2k');
  });
}

test('shows the active application and organizes workspace navigation around it', async ({
  page,
}) => {
  const app = '/apps/11111111-1111-4111-8111-111111111111';
  const name = 'Aplikasi Operasional dengan Nama yang Sangat Panjang untuk Pengiriman Kampanye';
  await page.setViewportSize({ width: 320, height: 844 });
  await page.goto('/login');
  await page.getByLabel('Email').fill('staff@example.invalid');
  await page.locator('input[name="password"]').fill('fixture-only');
  await page.getByRole('button', { name: 'Sign in', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Choose application' })).toBeVisible();
  await page.route(`**/bff/api${app}`, async (route) => {
    const response = await route.fetch();
    const payload = await response.json();
    await route.fulfill({ response, json: { ...payload, data: { ...payload.data, name } } });
  });
  await page.goto(`${app}/campaigns`);
  await expect(page.getByRole('heading', { name: 'Campaigns', exact: true })).toBeVisible();
  const top = page.getByRole('navigation', { name: 'Top navigation' });
  const switcher = top.getByRole('link', { name: `Switch application: ${name}`, exact: true });
  const sidebar = page.getByRole('navigation', { name: 'Side navigation' });
  const toggle = top.getByRole('button', { name: 'Open navigation', exact: true });
  await toggle.click();
  const drawer = page.getByRole('dialog');
  await expect(drawer.getByText(name, { exact: true })).toBeVisible();
  await expect(drawer.getByText('fixture-app', { exact: true })).toBeVisible();
  await page.keyboard.press('Escape');
  await expect(toggle).toBeFocused();
  for (const width of [320, 640, 767, 768, 1440]) {
    await page.setViewportSize({ width, height: 844 });
    await expect(switcher).toBeInViewport({ ratio: 1 });
    const brand = (await top.getByRole('link', { name: 'hello.', exact: true }).boundingBox())!;
    const destination = (await switcher.boundingBox())!;
    const scheme = (await top
      .getByRole('button', { name: 'Use dark mode', exact: true })
      .boundingBox())!;
    expect(destination.width).toBeGreaterThanOrEqual(72);
    expect(destination.x).toBeGreaterThanOrEqual(brand.x + brand.width);
    expect(scheme.x).toBeGreaterThanOrEqual(destination.x + destination.width);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)).toBe(
      true,
    );
    if (width < 768) await expect(toggle).toBeInViewport({ ratio: 1 });
  }
  for (const title of ['Operations', 'Campaign setup', 'Application', 'Administration', 'Help']) {
    await expect(sidebar.getByText(title, { exact: true })).toBeVisible();
  }
  await expect(sidebar.getByRole('link', { name: 'Campaigns', exact: true })).toHaveAttribute(
    'aria-current',
    'page',
  );
  await expect(sidebar.getByRole('link', { name: 'My account', exact: true })).toHaveCount(0);
  await switcher.hover();
  const collapse = sidebar.getByRole('button', { name: 'Collapse sidebar', exact: true });
  await collapse.click();
  await expect(sidebar.getByRole('button', { name: 'Expand sidebar', exact: true })).toBeVisible();
  await expect(switcher).toBeInViewport({ ratio: 1 });
  await expect(sidebar.getByRole('link', { name: 'Delivery logs', exact: true })).toBeVisible();
  await page.setViewportSize({ width: 320, height: 844 });
  await expect(switcher).toBeInViewport({ ratio: 1 });
  await expect
    .poll(() =>
      page.getByRole('main').evaluate((main) => {
        const { left, right } = main.getBoundingClientRect();
        return left >= -1 && right <= innerWidth + 1;
      }),
    )
    .toBe(true);
  await switcher.focus();
  await page.keyboard.press('Enter');
  await expect(page.getByRole('heading', { name: 'Choose application' })).toBeVisible();
  await expect(switcher).toHaveCount(0);
});
