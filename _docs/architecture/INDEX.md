# Архитектурный навигатор и реестр подсистем Avari Keys

Выбери справочник по затронутой подсистеме. Обязательные правила описаны в [AGENTS.md](../../AGENTS.md). Для общего контекста доступны [концепция и топология](../agent-guides/concept.md), [карта репозитория](../agent-guides/repository-map.md) и [детали архитектурных ограничений](../agent-guides/invariants.md).

---

## 🧭 Навигационная матрица подсистем

| Что вы делаете? (Задача) | Целевой документ | Ключевые файлы кода |
|---|---|---|
| Добавить/изменить API эндпоинт, middleware, обработчик Master или Slave | [**BACKEND_STRUCTURE.md**](./BACKEND_STRUCTURE.md) | `apps/backend/internal/master/handlers_*.go`<br/>`apps/backend/cmd/master/main.go`<br/>`apps/backend/internal/slave/` |
| Добавить таблицу, колонку, миграцию SQLite, настроить очистку данных | [**STORAGE_AND_MIGRATIONS.md**](./STORAGE_AND_MIGRATIONS.md) | `apps/backend/internal/storage/sqlite.go`<br/>`apps/backend/internal/retention/worker.go` |
| Настроить маршрутизацию каскада, проверки доступности, Auto-Failover, Watchdog | [**CASCADE_AND_EGRESS.md**](./CASCADE_AND_EGRESS.md) | `apps/backend/internal/egress/`<br/>`apps/backend/internal/monitor/healthchecker.go` |
| Изменить продуктовые режимы, серверный сплит каскада или подбор ключа | [**CASCADE_SPLIT_AND_ROUTING_MODES.md**](./CASCADE_SPLIT_AND_ROUTING_MODES.md) | `scripts/setup_cascade_split.sh`<br/>`apps/frontend/src/components/CreateKeyPage.tsx` |
| Изменить расчет трафика, Delta Engine, учет за месяц, формулу биллинга | [**TELEMETRY_AND_BILLING.md**](./TELEMETRY_AND_BILLING.md) | `apps/backend/internal/storage/sqlite.go`<br/>`apps/backend/internal/master/handlers_billing.go` |
| Безопасность, Rate Limiting, защита от DoS, токены, права доступа, Decoy | [**SECURITY_AND_AUTH.md**](./SECURITY_AND_AUTH.md) | `apps/backend/internal/master/ratelimit.go`<br/>`apps/backend/internal/auth/`<br/>`apps/backend/internal/slave/` |
| Изменить Telegram-бота, модерацию через inline-кнопки или Telegram Mini App | [**TELEGRAM_AND_TMA.md**](./TELEGRAM_AND_TMA.md) | `apps/backend/internal/telegram/`<br/>`apps/frontend/src/components/TelegramMiniApp.tsx` |
| Создать/изменить UI экран, модалку, компонент, маршрут, синхронизировать моки | [**FRONTEND_SPA.md**](./FRONTEND_SPA.md) | `apps/frontend/src/components/`<br/>`apps/frontend/src/api/client.ts`<br/>`apps/frontend/src/api/mockClient.ts` |
