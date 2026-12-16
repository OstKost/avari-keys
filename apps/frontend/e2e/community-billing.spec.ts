import { expect, test } from '@playwright/test';

test('payment requests, review, server cost and admin entry work in mock mode', async ({ page }) => {
  await page.goto('/billing');
  const progress = page.getByRole('progressbar', { name: 'Прогресс сбора' });
  await expect(progress).toBeVisible();
  const before = await progress.getAttribute('aria-valuenow');
  await page.getByRole('button', { name: 'Я оплатил взнос' }).click();
  const modal = page.locator('body > .modal-presence > .fixed').last();
  await modal.getByLabel('Сумма перевода (₽)').fill('450');
  await modal.getByRole('button', { name: 'Отправить заявку' }).click();
  await expect(page.getByText('На проверке').first()).toBeVisible();
  await expect(progress).toHaveAttribute('aria-valuenow', before!);

  await page.getByRole('button', { name: 'Все участники' }).click();
  const payment = page.getByRole('row').filter({ hasText: '450 ₽' });
  await expect(payment.getByText('На проверке')).toBeVisible();
  await payment.getByRole('button', { name: 'Подтвердить' }).click();
  await expect(payment.getByText('Подтверждено')).toBeVisible();
  await expect(payment.getByRole('button', { name: 'Подтвердить' })).toHaveCount(0);

  const firstCost = page.locator('input[id^="node-cost-"]').first();
  await firstCost.fill('1000');
  await firstCost.locator('..').getByRole('button', { name: 'Сохранить' }).click();
  await expect(firstCost).toHaveValue('1000');
  await page.getByLabel('Пользователь', { exact: true }).selectOption({ label: 'alice' });
  await page.getByLabel('Сумма платежа').fill('123.45');
  await page.getByRole('button', { name: 'Добавить платёж' }).click();
  await expect(page.getByRole('row').filter({ hasText: '123,45 ₽' }).getByText('Подтверждено')).toBeVisible();

  await page.getByRole('button', { name: 'Мой статус' }).click();
  await page.getByRole('button', { name: 'Я оплатил взнос' }).click();
  const second = page.locator('body > .modal-presence > .fixed').last();
  await second.getByLabel('Сумма перевода (₽)').fill('33');
  await second.getByRole('button', { name: 'Отправить заявку' }).click();
  await page.getByRole('button', { name: 'Все участники' }).click();
  const rejected = page.getByRole('row').filter({ hasText: '33 ₽' });
  await rejected.getByRole('button', { name: 'Отклонить' }).click();
  await expect(rejected.getByText('Отклонено')).toBeVisible();
});

test('Telegram Mini App lets the user enter an amount and shows pending status', async ({ page }) => {
  await page.goto('/miniapp');
  await page.getByRole('button', { name: /^Биллинг/ }).click();
  await expect(page.getByRole('progressbar', { name: 'Прогресс сбора' })).toBeVisible();
  await page.getByLabel('Сумма перевода').fill('450');
  await page.getByRole('button', { name: /Я оплатил взнос/ }).click();
  await expect(page.getByText('На проверке', { exact: true })).toBeVisible();
  await expect(page.getByText('Заявка на проверке!')).toBeVisible();
});

test('reminder leads to amount entry and stops after the request is submitted', async ({ page }) => {
  await page.route('**/src/api/mockClient.ts*', async (route) => {
    const response = await route.fetch();
    const override = `
      const originalStatus = mockApi.getBillingStatus.bind(mockApi);
      const originalPay = mockApi.payDues.bind(mockApi);
      let forceDue = true;
      mockApi.getBillingStatus = async () => { const status = await originalStatus(); return forceDue ? { ...status, is_due: true, days_remaining: 0, status: 'due' } : status; };
      mockApi.payDues = async (...args) => { forceDue = false; return originalPay(...args); };
    `;
    await route.fulfill({ response, body: `${await response.text()}\n${override}` });
  });
  await page.goto('/keys');
  const reminder = page.locator('body > .modal-presence:not(.modal-leaving)');
  await reminder.getByRole('button', { name: 'Указать оплату' }).click();
  await expect(page).toHaveURL(/\/billing$/);
  await page.getByRole('button', { name: 'Я оплатил взнос' }).click();
  const modal = page.locator('body > .modal-presence > .fixed').last();
  await modal.getByLabel('Сумма перевода (₽)').fill('250');
  await modal.getByRole('button', { name: 'Отправить заявку' }).click();
  await expect(page.getByText('На проверке').first()).toBeVisible();
  await expect(page.getByText('Кооперативный взнос', { exact: true })).toHaveCount(0);
});

for (const state of [
  { collected: 55, target: 0, expected: '0', label: 'цель не задана' },
  { collected: 250, target: 100, expected: '100', label: '250 ₽ из 100 ₽' },
]) {
  test(`collection displays ${state.label}`, async ({ page }) => {
    await page.route('**/src/api/mockClient.ts*', async (route) => {
      const response = await route.fetch();
      const override = `const billingStatusForProgress = mockApi.getBillingStatus.bind(mockApi);
        mockApi.getBillingStatus = async () => ({ ...(await billingStatusForProgress()), collection: { month: '2026-12', collected: ${state.collected}, target: ${state.target} } });`;
      await route.fulfill({ response, body: `${await response.text()}\n${override}` });
    });
    await page.goto('/billing');
    const progress = page.getByRole('progressbar', { name: 'Прогресс сбора' });
    await expect(progress).toHaveAttribute('aria-valuenow', state.expected);
    await expect(page.getByLabel('Общий сбор за месяц')).toContainText(state.label);
  });
}

test('overview links the payment count to billing', async ({ page }) => {
  await page.goto('/admin/overview');
  const card = page.getByText('Подтверждённые взносы').locator('../..');
  await expect(card).toContainText('на проверке');
  await card.click();
  await expect(page).toHaveURL(/\/billing$/);
  await expect(page.getByRole('progressbar', { name: 'Прогресс сбора' })).toBeVisible();
});
