---
name: qa-tester
description: >-
  Verify Avari Keys changes with make check-ci, diagnose test, race, lint, or build failures,
  and identify or monitor the GitHub Actions run for a pushed revision.
---

# Проверки Avari Keys

- Выбери проверку по затронутой подсистеме. Для полного прогона и мониторинга CI следуй [руководству по проверкам](../../../_docs/agent-guides/verification.md) и обязательным условиям из [AGENTS.md](../../../AGENTS.md).
- Для браузерных регрессий и мобильных сценариев используй [playwright](../playwright/SKILL.md).
- В результате укажи проверенную ревизию, фактически запущенные команды, итог каждой проверки и оставшиеся ошибки. Для опубликованной ревизии добавь ссылку или ID соответствующего запуска GitHub Actions.

## Диагностика

- Ошибка CGo или `libc` в Linux-сборке — проверь `CGO_ENABLED=0` и транзитивные зависимости.
- `SO_BINDTODEVICE undefined` на Darwin — проверь Linux и non-Linux build-теги в [netprobe](../../../apps/backend/internal/netprobe/).
- `database is locked` или `busy` — проверь WAL, границы транзакций и закрытие `Rows`.
- Пустой результат или 404 в `dev:mock` — проверь тот же метод, DTO и демо-состояние в [реальном клиенте](../../../apps/frontend/src/api/client.ts) и [mock-клиенте](../../../apps/frontend/src/api/mockClient.ts).
- Ошибка TypeScript об отсутствующем свойстве — сверь [типы SPA](../../../apps/frontend/src/types/index.ts) с Go DTO.
