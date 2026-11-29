# TASK-098: Golang TUI CLI Orchestrator для настройки кластера, детекции коллизий и управления протоколами

## 1. Метаданные
- **Ветка**: `feature/TASK-098-cluster-tui-orchestrator`
- **Базовая ветка**: `develop`
- **Затрагиваемые компоненты**: `deploy/cluster-ctl/`, `scripts/test_cluster_containers.sh`, `Makefile`, `_docs/CLUSTER_CTL.md`, `_docs/TASKS.md`
- **Статус**: ✅ Завершено (Done)

---

## 2. Реализованный функционал
Разработана автономная, высокопроизводительная терминальная Go TUI / CLI утилита (`avari-cluster-ctl`) на чистом Go (Zero CGo, `CGO_ENABLED=0`), спроектированная в дизайне **Gemini TUI CLI** и **Claude Code** с палитрой **Avari Keys**:

1. **Дизайн и визуальный стиль (Gemini CLI Aesthetic)**:
   - Псевдо-3D блочный ASCII-заголовок `> AVARI KEYS` с тенями (Drop Shadow).
   - Фирменный TrueColor градиент: эльфийский циан (`#6EA8C4`) ➔ изумруд (`#55C878`) ➔ золото Avari (`#F0D48D` / `#D9B96E` / `#A98A48`) на фоне ночного нефрита (`#06141B`).
   - Блок подсказок (Tips for managing your cluster).
   - Округлая командная строка (Command Prompt Bar) со скругленными углами.
   - Трехзонный нижний StatusBar: `[~/avari-keys (m0-moscow)] [Cluster: HEALTHY • 0 conflicts] [v1.17.0 (100% active)]`.

2. **Zero-to-Hero Bootstrap кластера**:
   - Пошаговая настройка Master Node и Slave Node.
   - **Автоматическая регистрация в Master API**: вызов `POST /api/v1/admin/nodes` с автоматической JWT-авторизацией для мгновенного отображения сервера в веб-интерфейсе администратора и доступности для выдачи ключей.

3. **Pre-flight Sanity & Conflict Engine (Детекция коллизий)**:
   - Сканирование сокетов и портов (443 TCP/UDP, 80, 51820, 28443, 8080, 8081).
   - Выявление конфликта QUIC 443/UDP у Caddy и Hysteria 2 с рекомендацией и Auto-Fix.
   - Валидация отсутствия коллизий подсетей VPN (AWG `10.8.0.0/24`, каскад `10.9.0.0/24`) с маршрутами хостинга (`ip route`).
   - Математический расчет пересечения IPv4 CIDR диапазонов.
   - Проверка демонов и служб (systemd).

4. **Двунаправленный интерфейс (Dual-Mode: Человек + ИИ-агент)**:
   - **Для человека**: интерактивное меню Bubble Tea + split-screen аудит с кнопками Auto-Fix и переключением экранов по Tab.
   - **Для ИИ-агентов**: запуск с флагами `--check --json` / `--apply` / `--node-add` с возвратом строго типизированного JSON со списком коллизий и кодами возврата (0 = OK, 1 = Warn, 2 = Clash).

5. **Мониторинг обновлений и топология**:
   - Топология кластера с задержками RTT и ролями каскада (`/nodes`).
   - Отслеживание релизов GitHub Releases для `avari-keys`, `mieru`, `hysteria2`, `xray-core` (`/updates`).

6. **Изолированное тестирование**:
   - Модульные тесты с детектором гонок (`go test -v -race ./...`).
   - Автоматизированный межконтейнерный тест (`scripts/test_cluster_containers.sh` / `make test-cluster-containers`) с подъемом изолированной сети Docker, контейнеров Master и Slave, инъекцией коллизии порта 443, верификацией JSON-отчета и сквозной регистрацией ноды в Master API.

---

## 3. Верификация
- `make check-ci` — PASSED (100%).
- `make test-cluster-containers` — PASSED (100%).
- `npm --prefix apps/frontend run test:e2e` — 8 passed (100%).
