import { test, expect } from '@playwright/test';

test.describe('Admin session resilience', () => {
  test('failed node detail request does not create an infinite polling loop', async ({ page }) => {
    await page.addInitScript(() => {
      localStorage.setItem('avari_mock_fail_node', '4');
      localStorage.setItem('avari_mock_node_calls', '0');
    });

    await page.goto('/admin/nodes/4');

    const adminDemo = page.getByRole('button', { name: /Админ \(Forve\)/i }).first();
    if (await adminDemo.isVisible({ timeout: 3000 }).catch(() => false)) {
      await adminDemo.click();
    }

    await expect(page.getByText(/Unauthorized|Ошибка загрузки данных сервера/i).first()).toBeVisible({
      timeout: 8000,
    });

    // Give React time to run effects and any retry loop.
    await page.waitForTimeout(2000);
    const calls = await page.evaluate(() => Number(localStorage.getItem('avari_mock_node_calls') || '0'));
    expect(calls).toBeGreaterThan(0);
    expect(calls).toBeLessThan(10);
  });
});
