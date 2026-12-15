import { expect, test, type Page } from '@playwright/test';

async function overrideMock(page: Page, code: string) {
  await page.route('**/src/api/mockClient.ts*', async (route) => {
    const response = await route.fetch();
    await route.fulfill({ response, body: `${await response.text()}\n${code}` });
  });
}

test('Telegram bridge initializes and user actions remain available', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 480 });
  await page.route('https://telegram.org/js/telegram-web-app.js*', (route) => route.fulfill({ body: '' }));
  await page.addInitScript(() => {
    const state = window as unknown as { telegramCalls: string[]; Telegram: unknown };
    state.telegramCalls = [];
    state.Telegram = { WebApp: {
      initData: 'test-init-data',
      ready: () => state.telegramCalls.push('ready'),
      expand: () => state.telegramCalls.push('expand'),
      setHeaderColor: () => state.telegramCalls.push('header'),
      setBackgroundColor: () => state.telegramCalls.push('background'),
    } };
  });
  await page.goto('/miniapp');
  await expect(page.getByRole('button', { name: /^Ключи/ })).toBeVisible();
  await expect.poll(() => page.evaluate(() => (window as unknown as { telegramCalls: string[] }).telegramCalls)).toEqual(
    expect.arrayContaining(['ready', 'expand', 'header', 'background']),
  );
  await page.getByRole('button', { name: /^Ключи/ }).click();
  await page.getByRole('button', { name: /Создать (новый|первый) ключ/i }).click();
  await expect(page.getByLabel('Имя устройства')).toBeVisible();
});

test('Telegram authentication failure offers retry instead of suggesting account linking', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 480 });
  await overrideMock(page, `mockApi.authenticateTelegramMiniApp = async () => { throw new Error('Сеть недоступна'); };`);
  await page.goto('/miniapp');
  await expect(page.getByRole('alert')).toContainText('Сеть недоступна');
  await expect(page.getByText('Доступ ограничен')).not.toBeVisible();
  const retry = page.getByRole('button', { name: 'Попробовать снова' });
  await expect(retry).toBeInViewport();
  await retry.click();
  await expect(page.getByRole('alert')).toContainText('Сеть недоступна');
});

test('unlinked Telegram account still shows linking instructions', async ({ page }) => {
  await overrideMock(page, `mockApi.authenticateTelegramMiniApp = async () => { throw new Error('unlinked_chat'); };`);
  await page.goto('/miniapp');
  await expect(page.getByText('Доступ ограничен')).toBeVisible();
  await expect(page.getByText('Как подключиться:')).toBeVisible();
});

test('Telegram empty key list offers key creation', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 480 });
  await overrideMock(page, `mockApi.getKeys = async () => [];`);
  await page.goto('/miniapp');
  await page.getByRole('button', { name: /^Ключи/ }).click();
  const create = page.getByRole('button', { name: /Создать первый ключ/i });
  await expect(create).toBeVisible();
  await create.click();
  await expect(page.getByLabel('Имя устройства')).toBeVisible();
});

test('due payment reminder is scrollable in landscape', async ({ page }) => {
  await page.setViewportSize({ width: 640, height: 320 });
  await overrideMock(page, `const originalBillingStatus = mockApi.getBillingStatus.bind(mockApi);
    mockApi.getBillingStatus = async () => ({ ...(await originalBillingStatus()), is_due: true, days_remaining: 0, status: 'due' });`);
  await page.goto('/keys');
  const modal = page.locator('body > .modal-presence:not(.modal-leaving)');
  const reminder = modal.getByText('Кооперативный взнос', { exact: true });
  await expect(reminder).toBeVisible();
  const snooze = modal.getByRole('button', { name: 'Напомнить завтра' });
  await snooze.scrollIntoViewIfNeeded();
  await expect(snooze).toBeInViewport();
  const details = modal.getByRole('button', { name: 'Реквизиты', exact: true });
  await details.click();
  await expect(page).toHaveURL(/\/billing$/);
});
