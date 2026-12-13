# TASK-115 — Диагностика несовместимого Server Gate и Xray drift для VLESS

Приоритет P1. Статус To Do.

2026-12-07 создание VLESS на S2 возвращало `503`. Причина оказалась двойной:
на ноде стоял Server Gate v1.0.0 без `/v1/vless/clients`, а после обновления
`xray.service` через installer drop-in загружал пустой
`/usr/local/etc/xray/config.json` вместо Gate-конфигурации
`/etc/xray/config.json`. Gate при этом показывал `configured: true` и
`systemd_active: true`, хотя порт 8443 не слушался. Вручную развёрнут Gate
v1.1.0 и drop-in `20-avari-gate.conf`, создание/отзыв VLESS через Master
проверены.

Третий слой обнаружился при попытке подключения клиента: UFW на S2 пропускал
только 22, 80, 443, 51820 и 28443, поэтому входящий TCP 8443 отбрасывался,
хотя Xray слушал `*:8443` и Slave сообщал `vless_available: true`. Проверка
Gate/Slave идёт через loopback и не видит внешний firewall. После
`ufw allow 8443/tcp` реальное подключение Xray-клиента из внешней сети прошло,
сервер принял UUID клиента. Нужна автоматическая защита от повторения на других
нодах. Отдельно fail2ban c UFW-действием банит IP на всех портах, а не только
на SSH, поэтому забаненный пользователь теряет и VPN; это вынесено в
[TASK-117](./TASK-117-fail2ban-all-ports-vpn.md).

## Скоуп и контракты

- Master: при `503` VLESS возвращать машиночитаемую причину (`gate_version`,
  `capabilities`, `listener`, `slave_health`) вместо общего текста. Причина не
  должна раскрывать токены, UUID, приватные ключи и закрытые адреса.
  `GET /api/v1/admin/nodes/{id}/diagnose` и админ-карточка узла показывают
  причину и рекомендацию оператору.
- Slave `/health`: дополнить безопасным признаком причины недоступности VLESS
  (например `vless_reason`: `gate_capabilities`, `listener`, `gate_token`,
  `config`), не меняя текущее поведение `vless_available`.
- `cluster-ctl`: read-only проверка существующей ноды (doctor/`--check`)
  валидирует версию и capabilities Gate, фактический
  `systemctl show xray -p ExecStart`, listener VLESS-порта и Slave `/health`.
  Дополнительно проверяются внешняя достижимость VLESS-порта с отдельного
  probe-хоста (а не только loopback) и наличие правила `ufw allow <vless>/tcp`.
  При drift команда завершается ненулевым кодом и печатает этап без секретов.
  Отдельная документированная идемпотентная процедура обновления Gate не должна
  пересоздавать ноду, менять рабочие ключи или терять старый бинарник.
- Bootstrap чистого узла: открывает в UFW ровно необходимые порты, включая
  VLESS-порт Gate (по умолчанию 8443/tcp), идемпотентно и с явным отчётом.
  Доступ к loopback API и порту SSH не расширяется.
- Server Gate (внешний `OstKost/avari-server-gate`, связано с TASK-104):
  `status` и применение VLESS-конфигурации проверяют, что активный unit
  действительно загружает Gate-конфиг и listener открыт. При расхождении Gate
  не сообщает `configured`/успех, а возвращает явную ошибку и откатывает
  изменение.
- Frontend и `mockClient.ts`: понятное сообщение о недоступном VLESS и ссылка на
  диагностику узла; контракт в `apps/frontend/src/api/client.ts` синхронизирован.
  Автономный режим `make dev-ui-mock` сохраняется.

## Приёмка

- [ ] На одноразовой Ubuntu с Xray installer drop-in на пустой
  `/usr/local/etc/xray/config.json`, Gate v1.1.0 и Slave v1.18.2 проверка
  обнаруживает drift до выдачи ключа, а Master `503` содержит причину.
- [ ] Исправление/обновление идемпотентно: старый бинарник сохранён, повторный
  запуск не меняет существующие ключи и listener.
- [ ] Создание и отзыв VLESS через Master подтверждены; проверены listener,
  реальное соединение тестового клиента и удаление временного ключа.
- [ ] Внешняя сеть (не loopback) подключается к VLESS-порту; закрытый UFW-портом
  узел помечается как недоступный до выдачи ключа.
- [ ] Gate не возвращает успех при неактивном/чужом Xray unit или закрытом
  listener.
- [ ] `go test -race` затронутых пакетов, frontend build и проверка mock-режима;
  секреты, UUID и приватные адреса не попадают в ответы, журналы и отчёты.

## Затронутые модули

- `apps/backend/internal/master/handlers_keys.go`, `handlers_admin.go`,
  `apps/backend/internal/client/slave_client.go`,
  `apps/backend/internal/slave/server.go`, `apps/backend/internal/models/`.
- `deploy/cluster-ctl/internal/bootstrap/` и `internal/probe/` (read-only doctor).
- `apps/frontend/src/api/client.ts`, `mockClient.ts`, страница узла и сообщение
  создания ключа.
- Внешний `OstKost/avari-server-gate`: `internal/service/vless*.go`,
  `internal/transport/http/`, OpenAPI и contract tests.

## Проверки

- `(cd apps/backend && go test -race ./internal/master ./internal/client ./internal/slave ./internal/models)`
- `(cd deploy/cluster-ctl && go test -race ./...)`
- `make build-frontend` и `make dev-ui-mock` smoke.
- Linux VM/container с намеренно расходящимся `xray.service`; рабочие ноды в
  тестах не изменяются.
