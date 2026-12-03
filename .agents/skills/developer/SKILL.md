---
name: developer
description: >-
  Implement or debug Avari Keys changes in Go Master and Slave, SQLite migrations,
  API contracts, React and TypeScript, mockClient.ts, and unit or contract tests.
---

# Разработка Avari Keys

1. Сверь [правила проекта](../../../AGENTS.md), спецификацию задачи, если она есть, и справочник затронутой подсистемы из [архитектурного индекса](../../../_docs/architecture/INDEX.md). Для обзора модулей используй [карту репозитория](../../../_docs/agent-guides/repository-map.md).
2. Для изменения API начни с существующего доменного обработчика Master или Slave и Go DTO в [models](../../../apps/backend/internal/models/). Маршруты регистрируются в `server.go` соответствующего сервиса. Сверь ответ с TypeScript-типами и обнови оба клиента по правилам проекта. Проверь контракт и демо-режим с изменёнными данными.
3. Для изменений SQLite используй `database/sql` и параметризованные запросы. Добавляй обратно совместимые шаги в [существующие миграции](../../../apps/backend/internal/storage/sqlite.go). Для операций AWG используй [Runner](../../../apps/backend/internal/runner/runner.go), а в unit- и контрактных тестах — Mock Runner.
4. Во фронтенде переиспользуй существующие компоненты и токены оформления. Для диалогов используй [animatedPortal.tsx](../../../apps/frontend/src/components/animatedPortal.tsx), для переходов — [route.ts](../../../apps/frontend/src/utils/route.ts). Сохраняй демо-данные при изменении моков.
5. Для запуска проверок и разбора ошибок используй [qa-tester](../qa-tester/SKILL.md), для браузерных сценариев — [playwright](../playwright/SKILL.md). При передаче реализации сообщи, что проверено и применим ли mock-режим, по [протоколу передачи](../orchestrator/SKILL.md#передача-работы).
