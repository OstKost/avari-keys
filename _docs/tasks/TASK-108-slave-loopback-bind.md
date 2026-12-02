# TASK-108: Привязать Slave API к loopback

**Приоритет: P0.** [Пошаговое выполнение и приёмка](#пошаговое-выполнение-и-приёмка).

## Цели и скоуп

Не допускать прямой доступ к Slave API с внешних интерфейсов. При использовании Caddy TLS reverse proxy на 443 backend API должен слушать только `127.0.0.1:8081`.

## Затронутые модули и файлы

- `apps/backend/cmd/slave/main.go` — bind host и адрес сервера.
- `deploy/systemd/avari-slave.service` и runtime environment — передача `SLAVE_HOST`.
- `deploy/cluster-ctl/internal/bootstrap/` — генерация host bind и проверка listener.

## Шаги воспроизведения

1. Запустить `avari-slave` с `SLAVE_HOST=127.0.0.1` и `SLAVE_PORT=8081`.
2. Проверить bind командой `ss -lntp`.
3. Повторить bootstrap с активным UFW и без отдельного правила для 8081.

## Ожидаемое и фактическое поведение

- Ожидается: процесс слушает только `127.0.0.1:8081`, а внешний HTTPS доступ идёт через Caddy.
- Фактически: `cmd/slave` формирует `:8081` и игнорирует `SLAVE_HOST`, поэтому слушает `*:8081`. Сейчас UFW имеет default `deny (incoming)` и не разрешает 8081, однако безопасность зависит от firewall policy.

## Критерии готовности

- [ ] Slave учитывает bind host и по умолчанию слушает loopback за reverse proxy.
- [ ] Smoke-проверка подтверждает, что локальный health API доступен через Caddy, а `ss` не показывает wildcard bind для 8081.
- [ ] Firewall/restart bootstrap не открывает внешний 8081.
- [ ] Тест покрывает совместимость с Master API health-check.

## Результаты проверки

На S2 от 2026-11-30 `/health` через локальный backend работает, Caddy обслуживает доменный HTTPS. Slave слушает `*:8081`, хотя runtime env содержит `SLAVE_HOST=127.0.0.1`; UFW active с default deny incoming и отдельного allow для 8081 нет. Прямой входящий порт сейчас заблокирован firewall, задача нужна, чтобы закрепить loopback bind в коде и не полагаться только на policy.

## Пошаговое выполнение и приёмка

Начать с [правил безопасности](../architecture/SECURITY_AND_AUTH.md). Код уже есть в `apps/backend/cmd/slave/main.go` (`slaveListenAddress`), в `deploy/systemd/avari-slave.service` и в `configureSlaveService` пакета bootstrap. Основной остаток — проверить поставляемый бинарник и совместимость маршрута Master → Caddy → Slave.

1. Запусти `(cd apps/backend && go test -race ./cmd/slave ./internal/slave ./internal/client)` и `(cd deploy/cluster-ctl && go test -race ./internal/bootstrap)`. При регрессии проверяй формирование адреса и effective-конфигурацию systemd. Пустой `SLAVE_HOST` должен давать `127.0.0.1`, порт задаётся отдельно. Для IPv6 используй существующий `net.JoinHostPort`. Настройки премиум-инстансов и reverse proxy проверь до замены общей unit.
2. На тестовой Linux-ноде сохрани прежние бинарник, unit/drop-in и конфиг reverse proxy. Установи проверенный release binary в том же режиме, в каком его установит bootstrap или CI. После `daemon-reload` и restart проверь `sudo ss -ltnp 'sport = :8081'`: только ожидаемый loopback на этом инстансе, без `0.0.0.0`, `[::]` или `*`. Повтори проверку после повторного запуска bootstrap либо рестарта.
3. Проверь локальный `/health`, затем штатный HTTPS-путь через Caddy из окружения Master. Для проверки ключа вызови защищённый `GET /api/v1/stats`: 200 с корректным `X-API-Key`, 401 с неверным. С другой стендовой машины прямое подключение к TCP/8081 должно завершиться неудачей. Подтверди bind выводом `ss`. Передавай ключ из приватного файла и сохраняй только коды ответов.
4. Если Master потерял доступ, сравни адрес upstream Caddy и effective bind, затем при необходимости восстанови сохранённую пару бинарник/конфигурация штатным способом. Не исправляй доступ открытием 8081 наружу.

**Что приложить:** версию и SHA-256 проверенного бинарника, обезличенный вывод `ss`, результаты local/HTTPS health и отрицательной проверки. Без Linux-стенда зафиксируй только локальные тесты.
