# Релиз v1.15.0

## Гибкие профили сетевых портов серверов, бесконфликтное разделение 4 протоколов (Stealth QUIC) и универсальный fallback в SlaveClient

Релиз **v1.15.0** включает две ключевые архитектурные задачи ([TASK-094](./tasks/TASK-094-flexible-server-port-profiles.md) и [TASK-095](./tasks/TASK-095-slave-client-universal-fallback-and-s1-routing.md)), направленные на повышение маскировки сетевого трафика от ТСПУ, устранение конфликтов L4-портов на серверах и обеспечение отказоустойчивости связи Master $\leftrightarrow$ Slave.

---

### 1. Гибкие профили портов и 4-протокольное разделение (TASK-094)

- **Профили портов серверов**:
  - `stealth_quic` (рекомендуемый по умолчанию):
    - `443/tcp`: Веб-сервер Caddy (обратный прокси API) в строгом режиме `protocols h1 h2`.
    - `443/udp`: Hysteria 2 (маскировка под легитимный браузерный трафик HTTP/3 / QUIC).
    - `51820/udp`: AmneziaWG (продвинутая WireGuard-обфускация).
    - `9081/tcp`: Mieru (скрытный TCP-прокси).
  - `classic_awg`:
    - `443/udp`: AmneziaWG.
    - `8443/udp`: Hysteria 2.
    - `443/tcp`: Caddy (h1/h2).
  - `custom`:
    - Полная свобода индивидуального назначения портов через веб-интерфейс или конфигурационные переменные.
- **Интерактивный Bootstrap и системная изоляция**:
  - Обновлен скрипт установки узла [`scripts/bootstrap_node.sh`](../scripts/bootstrap_node.sh) с интерактивным выбором профиля.
  - Конфигурация портов фиксируется в `/etc/avari-keys/ports.env` и монтируется в systemd unit-файлы сервисов.
  - Caddy изолирован от захвата `443/udp` через директиву `protocols h1 h2`, что полностью исключает конфликты сокетов с Hysteria 2.
- **UI Mission Control и инспектор проверок**:
  - В карточках серверов ([`AdminNodes.tsx`](../apps/frontend/src/components/AdminNodes.tsx), [`ServerDetailPage.tsx`](../apps/frontend/src/components/ServerDetailPage.tsx)) добавлены селектор профиля и бейджи текущих рабочих портов.
  - Разработан компонент [`ServerChecksViewer.tsx`](../apps/frontend/src/components/ServerChecksViewer.tsx) с детальным списком выполняемых проверок (хосты, порты, протоколы, таймауты).
  - Полная поддержка автономного Mock-режима ([`mockClient.ts`](../apps/frontend/src/api/mockClient.ts)).
  - Добавлены сквозные Playwright E2E-тесты ([`apps/frontend/e2e/server-checks.spec.ts`](../apps/frontend/e2e/server-checks.spec.ts)).

---

### 2. Универсальный Fallback в SlaveClient и маршрутизация S1 (TASK-095)

- **Generic Fallback в Go-клиенте**:
  - Реализован generic-хелпер `executeWithFallback` и `executeVoidWithFallback` в [`slave_client.go`](../apps/backend/internal/client/slave_client.go), автоматически охватывающий все методы API (`CheckHealth`, `CreateClient`, `DeleteClient`, `GetStats`, `RestartInterface` и др.).
  - Строгое разделение сбоев: переключение на резервный узел происходит **только при сетевых/транспортных сбоях** (`net.OpError`, `context.DeadlineExceeded`), исключая ложные переключения при HTTP-ошибках 4xx/5xx (валидация, конфликты и т.д.).
  - Бюджетирование таймаутов: primary-запрос получает половину общего лимита времени, гарантируя выполнение резервного запроса в рамках единого контекста без зависания вызывающего кода.
- **Обход блокировок ТСПУ для ноды S1**:
  - Локализована и устранена проблема недоступности туннеля S1 (порт 51820) с мастер-ноды через резервную маршрутизацию и обратное проксирование на узле S4.
  - Ликвидированы ложноположительные алерты `HealthCheck` при активном резервном канале связи (`ViaBackup = true`).

---

### 🛡️ Верификация и стабильность

- `make test` — 100% PASS (все юнит- и контракт-тесты бэкенда пройдены с флагом `-race`, 0 race conditions).
- `make lint` — `go vet` и фронтенд-линтер без замечаний.
- `make build-linux` — успешная статическая Zero-CGo кросс-компиляция (`amd64`, `arm64`).
- `cd apps/frontend && npm run build` — строгая компиляция TypeScript и сборка Vite SPA без ошибок.
- `python3 scripts/check_private_inventory.py` — проверка на отсутствие утечек приватных адресов пройдена.
