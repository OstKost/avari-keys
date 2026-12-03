---
name: playwright
description: >-
  Write or run Playwright E2E tests for Avari Keys, verify mobile and desktop layouts,
  and diagnose frontend regressions in the standalone mock app.
---

# Браузерные проверки Avari Keys

Команды запускаются из `apps/frontend`.

```bash
npx playwright test
npx playwright test --project='Mobile (iPhone 13)'
npx playwright test --project='Mobile (Pixel 5)'
npx playwright test e2e/key-creation.spec.ts
```

[Конфигурация](../../../apps/frontend/playwright.config.ts) использует Chrome и запускает Vite с `npm run dev:mock` на `localhost:5173`. При локальном повторном использовании сервера проверь, что на этом порту запущен mock-режим.

Для изменений мастера создания ключей проверь порядок выбора протокола, состояние несовместимых нод, доступность PSK только для AWG и отсутствие наложений в раскрытых деталях сервера. Для диагностики серверов используй [server-checks.spec.ts](../../../apps/frontend/e2e/server-checks.spec.ts). В отчёте укажи сценарий, проект Playwright и результат.
