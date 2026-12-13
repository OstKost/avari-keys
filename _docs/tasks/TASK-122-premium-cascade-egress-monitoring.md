# TASK-122 — Мониторинг премиум-каскада S0 → S5P

Приоритет P2. Статус To Do.

## Подтверждённый сбой

2026-12-13 премиум-каскад S0 → S5P не работал:

- на S0 интерфейс `awg5` и парный peer премиум-туннеля на S5P не выполняли
  handshake около 5 суток 14 часов;
- публичные ключи, endpoint и obfuscation-параметры с обеих сторон
  совпадали;
- `tcpdump` на обеих сторонах показывал исходящие UDP-пакеты, но ни одна
  сторона не получала входящие;
- `GET /api/v1/cascade/egress` для узла премиум-каскада возвращал
  `available: false` для активного `awg5`, без `reason` и без списка
  проверок;
- в журнале Master и в Telegram не было ни ошибки, ни алерта.

Причина отсутствия алерта: health checker реагирует на `IsFrozen`, а блок
«down/frozen» и авто-failover выполняет только при
`auto_failover_enabled`. У премиум-каскада failover выключен, поэтому
недоступный активный egress остаётся незамеченным. Пользовательские ключи
премиум-каскада при этом не работают.

## Скоуп

- Health checker: логировать и отправлять алерт, когда у любого
  cascade-узла активный egress имеет `Available=false`, независимо от
  `auto_failover_enabled`. Сохранить anti-flapping и уведомление о
  восстановлении.
- Вернуть в premium-egress ответ `reason`, `passed_checks`,
  `total_checks`, `checks`, `handshake_age_sec` и `recommendation`, чтобы
  администратор видел причину, а не только `available: false`.
- Проверить UDP-путь S0 ↔ S5P:
  - сравнить поведение на текущем порту и на 443/udp;
  - проверить, не блокирует ли провайдер нестандартный UDP-порт;
  - при необходимости перевести премиум-туннель на 443/udp или другой
    поддерживаемый порт, обновив приватную конфигурацию.
- Добавить в `cluster-ctl doctor`/`--check` проверку handshake и
  двусторонней UDP-доступности для премиум-туннеля.
- Документировать runbook диагностики и восстановления премиум-каскада в
  `_docs/operations/`.

## Контракты API и DTO

`EgressTarget` уже содержит нужные поля (`reason`, `checks`,
`passed_checks`, `total_checks`, `handshake_age_sec`, `recommendation`).
Нужно заполнять их для premium-egress и не менять существующие имена полей.
При изменении ответа синхронизировать `client.ts` и `mockClient.ts`.

## Затронутые модули

- `apps/backend/internal/monitor/healthchecker.go`
- `apps/backend/internal/models/contracts.go`
- `apps/backend/internal/runner/real_runner.go`
- `apps/backend/internal/slave/server.go`
- `deploy/cluster-ctl` — doctor/--check.
- `_docs/operations/` — runbook.
- Тесты health checker и egress-контрактов.

## Приёмка

- [ ] При `available=false` на премиум-каскаде появляется лог и Telegram-алерт
  с понятной причиной и cooldown; при восстановлении — уведомление о
  восстановлении.
- [ ] Premium-egress отдаёт причину и результаты проверок, а не только
  `available: false`.
- [ ] Причина UDP-сбоя установлена; выбран рабочий порт/маршрут, проверка
  выполнена на реальном премиум-ключе.
- [ ] `cluster-ctl doctor` обнаруживает отсутствие handshake и недоступность
  премиум-туннеля.
- [ ] Runbook обновлён; `make check-ci` проходит.

## Связанные задачи

- [TASK-086](./TASK-086-cascade-egress-fast-probe-and-switcher-resilience.md) —
  устойчивость egress-проб.
- [TASK-088](./TASK-088-cascade-egress-recovery-and-concise-alerts.md) —
  алерты восстановления egress.
- [TASK-080](./TASK-080-cascade-egress-stall-watchdog.md) — watchdog
  зависших туннелей.
- [TASK-109](./TASK-109-egress-frozen-detection.md) — детекция frozen.
