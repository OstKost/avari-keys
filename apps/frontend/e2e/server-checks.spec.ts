import { test, expect } from '@playwright/test';

test.describe('Server Card Diagnostic Checks & Ports Inspection', () => {
  test.beforeEach(async ({ page }) => {
    await page.addInitScript(() => {
      localStorage.setItem('avari_app_mode', 'admin');
    });
    await page.goto('/');
    // Login as Admin if on login screen
    const adminBtn = page.getByRole('button', { name: /Войти как Администратор/i });
    if (await adminBtn.isVisible({ timeout: 2000 }).catch(() => false)) {
      await adminBtn.click();
    }
    // Navigate to Servers (Nodes) tab
    const serversTab = page.getByRole('button', { name: /Серверы/i }).first();
    await expect(serversTab).toBeVisible({ timeout: 10000 });
    await serversTab.click();
    await expect(page.getByText(/Управление Slave-нодами/i)).toBeVisible({ timeout: 15000 });
  });

  test('displays diagnostic checks, ports, and hosts on server cards in Grid View', async ({ page }) => {
    // 1. Verify "Проверки и порты:" label is present on server cards
    const checksHeaders = page.getByText(/Проверки и порты:/i);
    await expect(checksHeaders.first()).toBeVisible();

    // 2. Verify quick chips for API and ports are displayed
    const apiChip = page.getByText(/API :8081/i).first();
    await expect(apiChip).toBeVisible();

    // 3. Expand checks details on the first server card
    const expandBtn = page.getByRole('button', { name: /Подробнее/i }).first();
    await expect(expandBtn).toBeVisible();
    await expandBtn.click();

    // 4. Verify Master -> Slave API section
    await expect(page.getByText(/1\. Служебный API Master → Slave/i)).toBeVisible();
    await expect(page.getByText(/\/api\/v1\/health/i).first()).toBeVisible();
    await expect(page.getByText(/AWG \(awg0\)/i).first()).toBeVisible();

    // 5. Verify Network Probes section
    await expect(page.getByText(/2\. Публичные сетевые зонды доступности/i)).toBeVisible();
    await expect(page.getByText(/Источник: M0 \(Москва\)/i).first()).toBeVisible();

    // 6. Verify Cascade Egress section (for Node 1 Cascade)
    await expect(page.getByText(/3\. Каскадный сквозной выход в мир \(Egress\)/i).first()).toBeVisible();
    await expect(page.getByText(/api\.ipify\.org:443/i).first()).toBeVisible();

    // 7. Collapse checks details back
    const collapseBtn = page.getByRole('button', { name: /Скрыть проверки/i }).first();
    await collapseBtn.click();
    await expect(page.getByText(/1\. Служебный API Master → Slave/i)).not.toBeVisible();
  });

  test('displays TSPU filtering and Unblock Prober on blocked server card (Node 3)', async ({ page }) => {
    // Find Node 3 card specifically (Direct S2 Frankfurt)
    const node3Card = page.locator('.group').filter({ hasText: /Прямой туннель S2/i }).first();
    await expect(node3Card).toBeVisible();

    // Click "Подробнее" within Node 3 card
    const node3ExpandBtn = node3Card.getByRole('button', { name: /Подробнее/i });
    await node3ExpandBtn.click();

    // Verify TSPU warning banner
    await expect(
      node3Card.getByText(/Веб-порт TCP фильтруется ТСПУ/i).first()
    ).toBeVisible();

    // Verify Unblock Prober section (every 15 min)
    await expect(
      node3Card.getByText(/4\. Опрос снятия блокировки/i)
    ).toBeVisible();
    await expect(
      node3Card.getByText(/Каждые 15 минут/i).first()
    ).toBeVisible();
  });

  test('displays checks chips and expandable dropdown in Table View', async ({ page }) => {
    // Switch to Table View (visible on desktop)
    const tableViewBtn = page.getByRole('button', { name: /Режим таблицы/i });
    if (await tableViewBtn.isVisible({ timeout: 2000 }).catch(() => false)) {
      await tableViewBtn.click();

      // Verify ports button in table row
      const tablePortsBtn = page.getByRole('button', { name: /Порты/i }).first();
      await expect(tablePortsBtn).toBeVisible();

      // Click to expand ports in table
      await tablePortsBtn.click();

      // Verify detailed checks panel opens inside table
      await expect(page.getByText(/1\. Служебный API Master → Slave/i).first()).toBeVisible();
    }
  });

  test('shows a VLESS operator recommendation when Slave health is unavailable', async ({ page }) => {
    await page.goto('/admin/nodes/3');
    await expect(page.getByText('Проверьте маршрут к Slave и ответ /health.')).toBeVisible();
  });

  test('displays verified hosts, ports, and protocols on Server Detail Page', async ({ page }) => {
    // Click on server title to open Server Detail Page
    const serverTitleLink = page.getByRole('button', { name: /Каскад M0 \(Москва\) -> S1/i }).first();
    await serverTitleLink.click();

    // Verify on Server Detail Page
    await expect(page.getByRole('heading', { name: /Каскад M0 \(Москва\) -> S1/i })).toBeVisible({ timeout: 10000 });

    // Verify Server Status Card shows API Host, Port, and Endpoint
    await expect(page.getByText(/API Хост:/i)).toBeVisible();
    await expect(page.getByText(/API Порт:/i)).toBeVisible();
    await expect(page.getByText(/\/api\/v1\/health/i).first()).toBeVisible();

    // Verify Probes section has summary chips
    await expect(page.getByText(/Проверяемые порты и протоколы:/i)).toBeVisible();

    // Verify individual check cards show explicit Host and Port fields
    await expect(page.getByText(/Хост:/i).first()).toBeVisible();
    await expect(page.getByText(/Порт:/i).first()).toBeVisible();
  });

  test('shows Slave API states and check time in the list and details', async ({ page }) => {
    for (const label of ['Доступен', 'Через резерв', 'Заблокирован', 'Нет свежих данных']) {
      await expect(page.getByText(new RegExp(`^API: ${label}`)).first()).toBeVisible();
    }

    const failedAPI = page.getByText(/^API: Недоступен · Ошибка TLS/).first();
    await expect(failedAPI).toBeVisible();
    const checkedAt = await failedAPI.locator('time').getAttribute('datetime');
    expect(checkedAt).toBeTruthy();

    await page.getByRole('button', { name: /Каскад M0 \(Москва\) -> S4/i }).first().click();
    await expect(page.getByText(/^API: Недоступен · Ошибка TLS/).locator('time')).toHaveAttribute('datetime', checkedAt!);
  });
});
