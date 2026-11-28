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

    const modal = page.locator('.modal-presence:not(.modal-leaving)').first();
    await expect(modal.getByRole('heading', { name: /Подключить устройство/i })).toBeVisible();

    // 2. Casual mode should be default and visible
    const casualTab = modal.locator('#wizard-mode-casual');
    await expect(casualTab).toBeVisible();

    // 3. Verify 4 Goal Scenario cards are present
    await expect(modal.getByText('Умный режим').first()).toBeVisible();
    await expect(modal.getByText('Ультра-скорость').first()).toBeVisible();
    await expect(modal.getByText('Надежность').first()).toBeVisible();
    await expect(modal.getByText('Макс. скрытность').first()).toBeVisible();

    // 4. Select "Ультра-скорость" goal
    const speedGoal = modal.getByText('Ультра-скорость').first();
    await speedGoal.click();

    // Verify Hysteria 2 protocol is automatically recommended
    await expect(modal.getByText(/Рекомендованный протокол/i)).toBeVisible();
    await expect(modal.getByText(/Hysteria 2/i).first()).toBeVisible();

    // 5. Verify Split Tunneling toggle is available
    const splitToggle = modal.locator('#split-tunneling-toggle');
    await expect(splitToggle).toBeVisible();
    await expect(splitToggle).toBeChecked();

    // 6. Test Quick Suggestion Chips for device name
    const iphoneChip = modal.getByRole('button', { name: 'iPhone' });
    await expect(iphoneChip).toBeVisible();
    await iphoneChip.click();

    const deviceInput = modal.locator('#device-name');
    await expect(deviceInput).toHaveValue('iPhone');

    // 7. Verify Client Guidance recommendation
    await expect(modal.getByText(/Рекомендуемый клиент для/i)).toBeVisible();

    // 8. Submit and verify key creation
    const submitBtn = modal.getByRole('button', { name: /Создать профиль/i });
    await submitBtn.click();

    // KeyModal should open with One-Tap Connect button and Recommended Apps
    await expect(page.getByRole('button', { name: /Открыть в приложении/i })).toBeVisible({ timeout: 8000 });
    await expect(page.getByText(/Рекомендуемые приложения для/i).first()).toBeVisible();
  });

  test('expert mode: opens modal, switches protocols, grays out incompatible servers and creates key', async ({ page }) => {
    // 1. Open Create Key Modal
    const createKeyBtn = page.getByRole('button', { name: /Создать ключ|Подключить устройство/i }).first();
    await createKeyBtn.click();

    const modal = page.locator('.modal-presence:not(.modal-leaving)').first();
    await expect(modal.getByRole('heading', { name: /Подключить устройство/i })).toBeVisible();

    // Switch to Expert Mode
    const expertTab = modal.locator('#wizard-mode-expert');
    await expertTab.click();

    // 2. Test Device Name Quick Chips
    const macChip = modal.getByRole('button', { name: 'MacBook' });
    await expect(macChip).toBeVisible();
    await macChip.click();

    const deviceInput = modal.locator('#device-name');
    await expect(deviceInput).toHaveValue('MacBook');

    // 3. AmneziaWG Protocol Default & PSK Visibility
    const awgCard = modal.getByRole('button', { name: /^AmneziaWG/i });
    await expect(awgCard).toBeVisible();

    // Shadowrocket (PSK) option MUST be visible under AmneziaWG
    const pskOption = modal.getByText(/Совместимость с Shadowrocket \(PSK\)/i);
    await expect(pskOption).toBeVisible();

    // 4. Switch Protocol to Hysteria 2
    const h2Card = modal.getByRole('button', { name: /^Hysteria 2/i });
    await h2Card.click();

    // PSK option MUST be hidden under Hysteria 2
    await expect(pskOption).not.toBeVisible();

    // Incompatible servers (e.g. Node 1) must show badge "Нет Hysteria 2"
    const noH2Badge = modal.getByText(/Нет Hysteria 2/i).first();
    await expect(noH2Badge).toBeVisible();

    // 5. Switch Protocol to VLESS+Reality
    const vlessCard = modal.getByRole('button', { name: /^VLESS\+Reality/i });
    await vlessCard.click();

    // PSK option MUST still be hidden under VLESS
    await expect(pskOption).not.toBeVisible();

    // Cascade servers must show badge "Нет VLESS+Reality"
    const noVlessBadge = modal.getByText(/Нет VLESS\+Reality/i).first();
    await expect(noVlessBadge).toBeVisible();

    // 6. Switch back to AmneziaWG
    await awgCard.click();
    await expect(pskOption).toBeVisible();

    // 7. Toggle PSK option
    const pskCheckbox = modal.locator('#psk-toggle');
    await pskCheckbox.click();
    await expect(pskCheckbox).toBeChecked();

    // 8. Submit and verify key creation
    const submitBtn = modal.getByRole('button', { name: /Создать профиль/i });
    await submitBtn.click();

    // Modal should close and KeyModal should show the device name
    await expect(page.getByRole('heading', { name: 'MacBook', exact: true }).first()).toBeVisible({ timeout: 8000 });
  });

  test('expert mode: validates incompatible server clicking and error notifications', async ({ page }) => {
    // Open Create Key Modal
    const createKeyBtn = page.getByRole('button', { name: /Создать ключ|Подключить устройство/i }).first();
    await createKeyBtn.click();

    const modal = page.locator('.modal-presence:not(.modal-leaving)').first();
    await expect(modal.getByRole('heading', { name: /Подключить устройство/i })).toBeVisible();

    // Switch to Expert Mode
    const expertTab = modal.locator('#wizard-mode-expert');
    await expertTab.click();

    // Select Hysteria 2
    const h2Card = modal.getByRole('button', { name: /^Hysteria 2/i });
    await h2Card.click();

    // Find first incompatible server card inside modal form and click it
    const node1Card = modal.locator('form').getByText(/Каскад M0 \(Москва\) -> S1/i);
    await node1Card.click();

    // Error notification must be displayed explaining that node doesn't support Hysteria 2
    await expect(modal.getByText(/не поддерживает протокол Hysteria 2/i)).toBeVisible();
  });
});
