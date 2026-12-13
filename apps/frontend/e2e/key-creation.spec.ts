import { test, expect } from '@playwright/test';

test.describe('Mobile-First VPN Key Creation Flow', () => {
  test.beforeEach(async ({ page }) => {
    await page.goto('/');
    // Login as demo user if on login page
    const userBtn = page.getByRole('button', { name: /Войти как Пользователь/i });
    if (await userBtn.isVisible({ timeout: 2000 }).catch(() => false)) {
      await userBtn.click();
    }
    await expect(
      page.getByRole('button', { name: /Подключить устройство|Создать ключ/i }).first()
    ).toBeVisible({ timeout: 10000 });
  });

  test('casual user mode wizard guides through scenario goals, split tunneling, client guidance and creates key', async ({ page }) => {
    // 1. Open Create Key Modal
    const createKeyBtn = page.getByRole('button', { name: /Создать ключ|Подключить устройство/i }).first();
    await createKeyBtn.click();

    // 2. Casual mode should be default and visible
    const casualTab = page.locator('#wizard-mode-casual').first();
    await expect(casualTab).toBeVisible();

    // 3. Verify 4 Goal Scenario cards are present
    await expect(page.getByText('Умный режим').first()).toBeVisible();
    await expect(page.getByText('Ультра-скорость').first()).toBeVisible();
    await expect(page.getByText('Надежность').first()).toBeVisible();
    await expect(page.getByText('Макс. скрытность').first()).toBeVisible();

    // 4. Select "Ультра-скорость" goal
    const speedGoal = page.getByText('Ультра-скорость').first();
    await speedGoal.click();

    // Verify Hysteria 2 protocol is automatically recommended
    await expect(page.getByText(/Рекомендованный/i).first()).toBeVisible();
    await expect(page.getByText(/Hysteria 2/i).first()).toBeVisible();

    // 5. Verify Split Tunneling toggle is available
    const splitToggle = page.locator('#split-tunneling-toggle').first();
    await expect(splitToggle).toBeVisible();
    await expect(splitToggle).toBeChecked();

    // 6. Test Quick Suggestion Chips for device name
    const iphoneChip = page.getByRole('button', { name: 'iPhone' }).first();
    await expect(iphoneChip).toBeVisible();
    await iphoneChip.click();

    const deviceInput = page.locator('#device-name').first();
    await expect(deviceInput).toHaveValue('iPhone');

    // 7. Verify Client Guidance recommendation
    await expect(page.getByText(/Рекомендуем/i).first()).toBeVisible();

    // 8. Submit and verify key creation
    const submitBtn = page.getByRole('button', { name: /Создать профиль/i }).first();
    await submitBtn.click();

    // KeyModal should open with One-Tap Connect button and Recommended Apps
    await expect(page.getByRole('button', { name: /Открыть в приложении/i })).toBeVisible({ timeout: 8000 });
    await expect(page.getByText(/Рекомендуемые приложения для/i).first()).toBeVisible();
  });

  test('casual mode: lets the user pick a country/server and disables offline nodes', async ({ page }) => {
    const createKeyBtn = page.getByRole('button', { name: /Создать ключ|Подключить устройство/i }).first();
    await createKeyBtn.click();

    // Country/server picker is part of the casual wizard.
    await expect(page.getByText('2. Страна и сервер', { exact: true }).first()).toBeVisible();
    const form = page.locator('form');
    await expect(form.getByText('Авто (рекомендуется)').first()).toBeVisible();

    // The blocked/offline mock node is visible but cannot be selected.
    const offlineNode = form.getByRole('button', { name: /Прямой туннель S2/i }).first();
    await expect(offlineNode).toBeVisible();
    await expect(offlineNode).toBeDisabled();

    // A healthy node can be selected and is used for the profile.
    const healthyNode = form.getByRole('button', { name: /Каскад M0 \(Москва\) -> S4/i }).first();
    await expect(healthyNode).toBeEnabled();
    await healthyNode.click();

    await page.locator('#device-name').first().fill('Picker Test');
    await page.getByRole('button', { name: /Создать профиль/i }).first().click();
    await expect(page.getByRole('button', { name: /Открыть в приложении/i })).toBeVisible({ timeout: 8000 });
  });

  test('expert mode: opens modal, switches protocols, grays out incompatible servers and creates key', async ({ page }) => {
    // 1. Open Create Key Modal
    const createKeyBtn = page.getByRole('button', { name: /Создать ключ|Подключить устройство/i }).first();
    await createKeyBtn.click();

    // Switch to Expert Mode
    const expertTab = page.locator('#wizard-mode-expert').first();
    await expertTab.click();

    // 2. Test Device Name Quick Chips
    const macChip = page.getByRole('button', { name: 'MacBook' }).first();
    await expect(macChip).toBeVisible();
    await macChip.click();

    const deviceInput = page.locator('#device-name').first();
    await expect(deviceInput).toHaveValue('MacBook');

    // 3. AmneziaWG Protocol Default & PSK Visibility
    const awgCard = page.getByRole('button', { name: /^AmneziaWG/i }).first();
    await expect(awgCard).toBeVisible();

    // Shadowrocket (PSK) option MUST be visible under AmneziaWG
    const pskOption = page.getByText(/Совместимость с Shadowrocket \(PSK\)/i).first();
    await expect(pskOption).toBeVisible();

    // 4. Switch Protocol to Hysteria 2
    const h2Card = page.getByRole('button', { name: /^Hysteria 2/i }).first();
    await h2Card.click();

    // PSK option MUST be hidden under Hysteria 2
    await expect(pskOption).not.toBeVisible();

    // Incompatible servers (e.g. Node 1) must show badge "Нет Hysteria 2"
    const noH2Badge = page.getByText(/Нет Hysteria 2/i).first();
    await expect(noH2Badge).toBeVisible();

    // 5. Switch Protocol to VLESS+Reality
    const vlessCard = page.getByRole('button', { name: /^VLESS\+Reality/i }).first();
    await vlessCard.click();

    // PSK option MUST still be hidden under VLESS
    await expect(pskOption).not.toBeVisible();

    // Cascade servers must show badge "Нет VLESS+Reality"
    const noVlessBadge = page.getByText(/Нет VLESS\+Reality/i).first();
    await expect(noVlessBadge).toBeVisible();

    // 6. Switch back to AmneziaWG
    await awgCard.click();
    await expect(pskOption).toBeVisible();

    // 7. Toggle PSK option
    const pskCheckbox = page.locator('#psk-toggle').first();
    await pskCheckbox.click();
    await expect(pskCheckbox).toBeChecked();

    // 8. Submit and verify key creation
    const submitBtn = page.getByRole('button', { name: /Создать профиль/i }).first();
    await submitBtn.click();

    // Modal should close and KeyModal should show the device name
    await expect(page.getByRole('heading', { name: 'MacBook', exact: true }).first()).toBeVisible({ timeout: 8000 });
  });

  test('expert mode: validates incompatible server clicking and error notifications', async ({ page }) => {
    // Open Create Key Modal
    const createKeyBtn = page.getByRole('button', { name: /Создать ключ|Подключить устройство/i }).first();
    await createKeyBtn.click();

    // Switch to Expert Mode
    const expertTab = page.locator('#wizard-mode-expert').first();
    await expertTab.click();

    // Select Hysteria 2
    const h2Card = page.getByRole('button', { name: /^Hysteria 2/i }).first();
    await h2Card.click();

    // Find first incompatible server card inside form and click it
    const node1Card = page.locator('form').getByText(/Каскад M0 \(Москва\) -> S1/i).first();
    await node1Card.click();

    // Error notification must be displayed explaining that node doesn't support Hysteria 2
    await expect(page.getByText(/не поддерживает протокол Hysteria 2/i).first()).toBeVisible();
  });

  test('dedicated full page /keys/new: displays split warning and floating category classifier', async ({ page }) => {
    // Navigate directly to dedicated page /keys/new
    await page.goto('/keys/new');

    await expect(page.getByRole('heading', { name: /Подключить устройство/i })).toBeVisible();

    // Verify back button is visible
    const backBtn = page.getByRole('button', { name: /Назад к списку устройств/i });
    await expect(backBtn).toBeVisible();

    // In Smart mode, unchecking Split Tunneling displays warning alert
    const smartGoal = page.getByText('Умный режим').first();
    await smartGoal.click();

    const splitToggle = page.locator('#split-tunneling-toggle');
    await expect(splitToggle).toBeChecked();

    // Uncheck Split Tunneling
    await splitToggle.click();
    await expect(splitToggle).not.toBeChecked();

    // Warning alert should appear
    await expect(page.getByText(/Внимание: вы отключили раздельное туннелирование/i)).toBeVisible();

    // Check it back
    await splitToggle.click();
    await expect(splitToggle).toBeChecked();
    await expect(page.getByText(/Внимание: вы отключили раздельное туннелирование/i)).not.toBeVisible();

    // Switch to Expert Mode
    const expertTab = page.locator('#wizard-mode-expert');
    await expertTab.click();

    // Floating category classifier must be visible in Expert mode
    await expect(page.getByText(/Определенная категория сборки/i)).toBeVisible();
    await expect(page.getByText(/Умный каскад/i)).toBeVisible();

    // Click back to keys list
    await backBtn.click();
    await expect(page.getByRole('button', { name: /Подключить устройство/i }).first()).toBeVisible();
  });

  test('occupied templates offer free, editable names', async ({ page }) => {
    const open = page.getByRole('button', { name: /Подключить устройство/i }).first();
    await open.click();
    await page.getByRole('button', { name: 'iPhone', exact: true }).click();
    await page.getByRole('button', { name: /Создать профиль/i }).click();
    await expect(page.getByRole('heading', { name: 'iPhone', exact: true }).first()).toBeVisible();
    await page.getByRole('button', { name: 'Закрыть', exact: true }).first().click();

    await open.click();
    await expect(page.getByRole('button', { name: 'iPhone', exact: true })).toHaveCount(0);
    await expect(page.getByRole('button', { name: 'iPhone 2', exact: true })).toBeVisible();
    await page.getByRole('button', { name: 'iPhone — рабочий', exact: true }).click();

    const name = page.locator('#device-name');
    await expect(name).toHaveValue('iPhone — рабочий');
    await name.fill('IPHONE');
    await page.getByRole('button', { name: /Создать профиль/i }).click();
    await expect(page.getByText('У вас уже есть ключ с таким именем.', { exact: false })).toBeVisible();
    await name.fill('iPhone — для поездок');
    await page.getByRole('button', { name: /Создать профиль/i }).click();
    await expect(page.getByRole('heading', { name: 'iPhone — для поездок', exact: true }).first()).toBeVisible();
  });
});

test('Telegram Mini App suggests available suffixes after issuing a key', async ({ page }) => {
  await page.goto('/tma');
  await page.getByRole('button', { name: 'Ключи', exact: true }).click();
  const start = page.getByRole('button', { name: /Создать (новый|первый) ключ/i });
  await start.click();
  await page.getByRole('button', { name: 'iPhone', exact: true }).click();
  await page.getByRole('button', { name: 'Создать ключ', exact: true }).click();
  await expect(page.getByRole('heading', { name: 'Новый VPN-ключ' })).not.toBeVisible();
  await expect(page.getByRole('button', { name: 'Выбрать iPhone', exact: true })).toBeVisible();

  await start.click();
  await expect(page.getByRole('button', { name: 'iPhone', exact: true })).toHaveCount(0);
  await page.getByRole('button', { name: 'iPhone — личный', exact: true }).click();
  await expect(page.getByLabel('Имя устройства')).toHaveValue('iPhone — личный');
  await page.getByLabel('Имя устройства').fill('iPhone');
  await page.getByRole('button', { name: 'Создать ключ', exact: true }).click();
  await expect(page.getByRole('alert')).toContainText('У вас уже есть ключ с таким именем');
});
