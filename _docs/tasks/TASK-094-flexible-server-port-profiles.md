# TASK-094 — Гибкие профили сетевых портов серверов (Stealth QUIC, Classic AWG, Custom) и разделение 4 протоколов

Целевой релиз — **v1.14.0** / **v1.15.0**.

---

## 1. Контекст задачи и аудит кластера

В инфраструктуре Avari Keys задействовано несколько протоколов на разных уровнях:
1. **Транспортный уровень сокетов (4 комбинации)**:
   - IPv4 TCP
   - IPv6 TCP
   - IPv4 UDP
   - IPv6 UDP
   *(с риском конфликтов dual-stack при `bindv6only = 0`)*.
2. **Прикладной уровень туннелирования и шифрования**:
   - **AmneziaWG (AWG)**: UDP-туннель с рандомизированными мусорными заголовками.
   - **Hysteria 2**: высокоскоростной UDP-туннель на базе QUIC / HTTP/3.
   - **Mieru**: скрытный TCP-прокси (`mita` / `:28443` или `:443`).
   - **VLESS+Reality**: TCP-туннель с маскировкой TLS под популярные домены.
   - **Caddy Web Server**: веб-сервер и обратный прокси (`:80/tcp`, `:443/tcp`).

### Проблема конфликта 443/UDP
Протоколы **Hysteria 2** и **AmneziaWG** оба претендуют на порт `443/UDP`:
- **Hysteria 2** идеальна на `443/UDP`, так как полностью имитирует браузерный трафик HTTP/3 (QUIC) и не вызывает подозрений у DPI.
- **AmneziaWG** на `443/UDP` традиционно используется для мобильного интернета в РФ (пробитие ТСПУ на сотовых операторах), но протокол AWG также отлично работает на случайных портах (например, `51820/UDP`) благодаря устойчивой обфускации заголовков (`Jmin`, `Jmax`, `S1`, `S2`, `H1`-`H4`).
- Caddy по умолчанию активирует HTTP/3, что приводит к конкуренции за `443/UDP` с Hysteria 2.

Требовалось разработать гибкую систему профилей портов, поддерживаемую как при начальной установке узлов (`bootstrap_node.sh`), так и на карточке сервера в веб-интерфейсе (Master SPA).

---

## 2. Архитектура профилей портов (Target Rules)

Введены 3 стандартных профиля портов для серверов кластера:

| Профиль | Назначение | Hysteria 2 (UDP) | AmneziaWG (UDP) | Caddy (TCP) | Slave API |
|---|---|---|---|---|---|
| **`stealth_quic`** *(по умолчанию)* | Максимальная маскировка под веб-трафик HTTP/3 | **`443/UDP`** (QUIC) | **`51820/UDP`** | `443/TCP` (`protocols h1 h2`) | `8081/TCP` (Caddy proxy) |
| **`classic_awg`** | Максимальная проходимость мобильных сетей РФ | **`8443/UDP`** | **`443/UDP`** | `443/TCP` (`protocols h1 h2`) | `8081/TCP` (Caddy proxy) |
| **`custom`** | Произвольные порты по выбору администратора | Пользовательский UDP | Пользовательский UDP | `443/TCP` (`protocols h1 h2`) | `8081/TCP` (Caddy proxy) |

### Правила изоляции:
1. **Изоляция Caddy**: В Caddyfile для хоста Slave API принудительно задается `protocols h1 h2`, отключая встроенный HTTP/3 listener на UDP 443 и освобождая его для Hysteria 2.
2. **Изоляция IPv4 / IPv6**: Все сокеты на Linux узлах используют явный биндинг к `0.0.0.0` и `::` с учетом параметров `bindv6only`.

---

## 3. Реализация в утилите установки (Bootstrap CLI)

### 3.1. `scripts/bootstrap_node.sh`
- Добавлена интерактивная и неинтерактивная настройка переменных:
  - `PORT_PROFILE` (`stealth_quic`, `classic_awg`, `custom`).
  - `AWG_PORT` (по умолчанию `51820` для `stealth_quic` или `443` для `classic_awg`).
  - `HYSTERIA_PORT` (по умолчанию `443` для `stealth_quic` или `8443` для `classic_awg`).
  - `SLAVE_HOST` и `SLAVE_PORT` (по умолчанию `8081`).
- Переменные сохраняются в постоянный конфигурационный файл узла `/etc/avari-keys/ports.env`.
- Генерируется systemd drop-in override:
  `/etc/systemd/system/avari-slave.service.d/ports.conf` с автоматическим экспортом портов.
- В шаблон `deploy/caddy/Caddyfile.slave` добавлена директива `protocols h1 h2`.

### 3.2. `scripts/setup_hysteria2.sh`
- Скрипт подтягивает `/etc/avari-keys/ports.env` и использует порт `${HYSTERIA_PORT:-443}`.
- Проверяет отсутствие конфликтов с запущенными демонами перед стартом службы.

---

## 4. Реализация на бэкенде (Master Backend)

### 4.1. Модели данных (`internal/models/models.go`)
- В структуры `Node` и `NodePublic` добавлены поля:
  - `PortProfile string` (`port_profile`)
  - `AWGPort int` (`awg_port`)
  - `HysteriaPort int` (`hysteria_port`)
- В структуры запросов `AddNodeRequest` и `UpdateNodeRequest` добавлены соответствующие поля.

### 4.2. СХД SQLite (`internal/storage/sqlite.go`)
- Добавлены авто-миграции в `ensureColumns`:
  - `port_profile TEXT DEFAULT 'classic_awg'`
  - `awg_port INTEGER DEFAULT 443`
  - `hysteria_port INTEGER DEFAULT 8443`
- Обновлен запрос `CREATE TABLE IF NOT EXISTS nodes`.
- Реализован метод `UpdateNodePorts(ctx, id, portProfile, awgPort, hysteriaPort)`.
- Обновлены сканирующие методы `GetNodeByID`, `ListNodes`, `ListActiveNodesPublic` с безопасными дефолтами.
- Добавлен юнит-тест `TestNodePortProfileStorage` в `sqlite_test.go`.

### 4.3. API Обработчики (`internal/master/handlers_nodes.go`)
- `handleAdminAddNode`: валидация и сохранение профиля и портов узла.
- `handleAdminUpdateNode`: обновление профиля портов и раздельная нормализация значений.
- Добавлен интеграционный тест `TestAdminNodePortProfileFlow` в `server_test.go`.

---

## 5. Реализация на фронтенде (Master SPA)

### 5.1. Типы и API клиенты
- `apps/frontend/src/types/index.ts`: расширены типы `AdminNode` и `NodePublic`.
- `apps/frontend/src/api/client.ts`: методы `addAdminNode` и `updateAdminNode` принимают `portProfile`, `awgPort`, `hysteriaPort`.
- `apps/frontend/src/api/mockClient.ts`: синхронизированы мок-ноды, методы добавления и редактирования с сохранением Инварианта #5 (Синхронный мок-режим).

### 5.2. Карточка сервера и таблица (`AdminNodes.tsx`)
- **Grid View (Карточки)**:
  - Добавлены цветные бейджи профиля портов:
    - ⚡ `QUIC 443 · AWG 51820` (Stealth QUIC, бирюзовый стиль)
    - 🛡️ `AWG 443 · Hy2 8443` (Classic AWG, синий стиль)
    - ⚙️ `AWG {port} · Hy2 {port}` (Custom, янтарный стиль)
- **Table View (Таблица)**:
  - Компактные пилюли профиля портов в колонке «Протоколы и теги».
- **Add Node Modal & Edit Node Modal**:
  - Интерактивный селектор из 3 карточек (Stealth QUIC, Classic AWG, Custom).
  - При выборе Custom автоматически открываются поля прямого ввода портов AWG и Hysteria 2.

### 5.3. Детальная страница сервера (`ServerDetailPage.tsx`)
- В блоке заголовка сервера (Server Hero) отображается бейдж активного профиля портов с тултипом.
- В карточке «Службы и протоколы» отображаются строки:
  - «Профиль портов»: `⚡ Stealth QUIC` / `🛡️ Classic AWG` / `⚙️ Custom`
  - «Порты (AWG / Hy2)»: `51820 / 443` или кастомные.
- В модальном окне редактирования сервера интегрирован селектор профиля портов и полей кастомных портов.

---

## 6. Верификация и тестирование

1. **Backend Unit & Contract Tests**:
   - `sqlite_test.go` (`TestNodePortProfileStorage`): PASS
   - `server_test.go` (`TestAdminNodePortProfileFlow`): PASS
   - `make test` (`go test -v -race ./...`): Все пакеты бэкенда пройдены успешно без race conditions.
2. **Frontend TypeCheck & Production Build**:
   - `tsc && vite build`: собран без ошибок (бандлы оптимизированы через `manualChunks`).
3. **Playwright E2E Tests**:
   - `key-creation.spec.ts`: 2/2 PASS
   - `server-checks.spec.ts`: 4/4 PASS
4. **Безопасность и утечки**:
   - `python3 scripts/check_private_inventory.py`: PASSED (Инвариант #12 соблюден, приватные данные не зафиксированы в коде).
   - Zero-CGo сборка Linux: `CGO_ENABLED=0` проверена для `amd64` и `arm64`.
