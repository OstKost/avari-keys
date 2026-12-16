import { expect, test } from '@playwright/test';

const routes = [
  '/keys', '/keys/new', '/dashboard', '/news', '/billing', '/profile',
  '/miniapp', '/admin/overview', '/admin/nodes', '/admin/users',
  '/admin/keys', '/admin/logs', '/admin/settings',
];

test('mobile routes fit the viewport', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 640 });
  for (const route of routes) {
    await page.goto(route);
    await expect(page.locator('body')).toBeVisible();
    await page.waitForLoadState('networkidle');
    await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth), {
      message: `${route} should not create page-wide horizontal scrolling`,
    }).toBeLessThanOrEqual(320);
  }
});

test('network details and news actions are not clipped at mobile widths', async ({ page }) => {
  for (const width of [320, 375, 390, 414, 768]) {
    await page.setViewportSize({ width, height: 640 });
    await page.goto('/dashboard');
    const peers = page.getByText('Пиров подключено:').first().locator('..');
    await expect(peers).toBeVisible();
    const overflow = await peers.evaluate((row) => {
      const value = row.querySelector('span:last-child');
      return value ? value.getBoundingClientRect().right - row.getBoundingClientRect().right : Infinity;
    });
    expect(overflow).toBeLessThanOrEqual(1);

    await page.goto('/news');
    const publish = page.getByRole('button', { name: /Опубликовать новость/ });
    await expect(publish).toBeVisible();
    const bounds = await publish.boundingBox();
    expect(bounds && bounds.x + bounds.width).toBeLessThanOrEqual(width);
  }
});

test('cascade status and long confirmation actions fit a narrow screen', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 640 });
  await page.goto('/admin/overview');
  const bar = page.getByText('Каскадный Egress:').locator('..');
  await expect(bar.getByText(/S1/)).toBeVisible();
  const bounds = await bar.boundingBox();
  expect(bounds && bounds.x + bounds.width).toBeLessThanOrEqual(320);
  await page.getByRole('button', { name: /S2.*Финляндия/ }).first().click();
  const confirm = page.getByRole('button', { name: 'Переключить сейчас' });
  await expect(confirm).toBeVisible();
  const confirmBounds = await confirm.boundingBox();
  expect(confirmBounds && confirmBounds.x + confirmBounds.width).toBeLessThanOrEqual(320);
});

test('Telegram key creation remains scrollable on a short screen', async ({ page }) => {
  await page.setViewportSize({ width: 320, height: 480 });
  await page.goto('/miniapp');
  await page.getByRole('button', { name: /^Ключи/ }).click();
  await page.getByRole('button', { name: /Создать (новый|первый) ключ/i }).click();
  const submit = page.getByRole('button', { name: 'Создать ключ', exact: true });
  await submit.scrollIntoViewIfNeeded();
  await expect(submit).toBeInViewport();
  await expect(page.getByLabel('Имя устройства')).toBeAttached();
});

for (const viewport of [{ width: 320, height: 480 }, { width: 640, height: 320 }]) {
  test(`payment and news dialogs are usable at ${viewport.width}x${viewport.height}`, async ({ page }) => {
    await page.setViewportSize(viewport);
    await page.goto('/billing');
    await page.getByRole('button', { name: 'Я оплатил взнос' }).click();
    const payment = page.locator('body > .modal-presence > .fixed').last();
    await expect(payment.getByRole('heading', { name: 'Сообщить об оплате' })).toBeVisible();
    const paymentAction = payment.getByRole('button', { name: /отправить заявку/i });
    await paymentAction.scrollIntoViewIfNeeded();
    await expect(paymentAction).toBeInViewport();
    await payment.getByRole('button', { name: 'Отмена' }).click();

    await page.goto('/news');
    await page.getByRole('button', { name: 'Опубликовать новость' }).click();
    const editor = page.locator('body > .modal-presence > .fixed').last();
    await expect(editor.getByRole('heading', { name: 'Новая публикация' })).toBeVisible();
    const publish = editor.getByRole('button', { name: 'Опубликовать', exact: true });
    await publish.scrollIntoViewIfNeeded();
    await expect(publish).toBeInViewport();
    await editor.getByRole('button', { name: 'Отмена' }).click();
  });
}

test('onboarding controls remain reachable in landscape', async ({ page }) => {
  await page.setViewportSize({ width: 640, height: 320 });
  await page.goto('/keys');
  await page.getByRole('button', { name: 'Открыть помощника Ари' }).click();
  await page.getByRole('button', { name: 'Пройти обучение заново' }).click();
  for (let step = 1; step <= 4; step++) {
    const next = page.getByRole('button', { name: step === 4 ? 'Завершить' : 'Далее', exact: true });
    await next.scrollIntoViewIfNeeded();
    await expect(next).toBeInViewport();
    await next.click();
  }
});

test('Telegram key creation works in landscape', async ({ page }) => {
  await page.setViewportSize({ width: 640, height: 320 });
  await page.goto('/miniapp');
  await page.getByRole('button', { name: /^Ключи/ }).click();
  await page.getByRole('button', { name: /Создать (новый|первый) ключ/i }).click();
  const submit = page.getByRole('button', { name: 'Создать ключ', exact: true });
  await submit.scrollIntoViewIfNeeded();
  await expect(submit).toBeInViewport();
  await page.getByRole('button', { name: 'Отмена', exact: true }).click();
});

test('admin and proxy dialogs keep actions reachable in landscape', async ({ page }) => {
  await page.setViewportSize({ width: 640, height: 320 });
  await page.goto('/admin/nodes');
  await page.getByRole('button', { name: 'Добавить Сервер', exact: true }).click();
  let modal = page.locator('body > .modal-presence > .fixed').last();
  const add = modal.getByRole('button', { name: 'Сохранить и подключить' });
  await add.scrollIntoViewIfNeeded();
  await expect(add).toBeInViewport();
  await modal.getByRole('button', { name: 'Отмена' }).click();

  await page.getByRole('button', { name: 'Бот', exact: true }).click();
  modal = page.locator('body > .modal-presence > .fixed').last();
  const save = modal.getByRole('button', { name: 'Сохранить', exact: true });
  await save.scrollIntoViewIfNeeded();
  await expect(save).toBeInViewport();
  await modal.getByRole('button', { name: 'Отмена' }).click();

  await page.goto('/keys');
  await page.getByRole('button', { name: 'Telegram Прокси' }).click();
  modal = page.locator('body > .modal-presence > .fixed').last();
  const open = modal.getByRole('button', { name: 'Открыть в Telegram' });
  await open.scrollIntoViewIfNeeded();
  await expect(open).toBeInViewport();
  await modal.getByTitle('Закрыть').click();
});

test('Telegram mock roles fit the landscape viewport', async ({ page }) => {
  await page.setViewportSize({ width: 640, height: 320 });
  await page.goto('/miniapp');
  await page.getByRole('button', { name: '👑 Admin' }).click();
  await expect(page.getByText('Кластер Avari Keys')).toBeVisible();
  await page.getByRole('button', { name: 'Каскад', exact: true }).click();
  await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(640);
  await page.getByRole('button', { name: '🚫 Unlinked' }).click();
  await expect(page.getByText('Доступ ограничен')).toBeVisible();
  await expect.poll(() => page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(640);
});
