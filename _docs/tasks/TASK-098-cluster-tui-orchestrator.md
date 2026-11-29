# TASK-098: Golang TUI CLI Orchestrator для настройки кластера, детекции коллизий и управления протоколами

## 1. Метаданные
- **Ветка**: `feature/TASK-098-cluster-tui-orchestrator`
- **Базовая ветка**: `develop`
- **Затрагиваемые компоненты**: `deploy/cluster-ctl/`, `Makefile`, `_docs/CLUSTER_CTL.md`, `_docs/TASKS.md`
- **Статус**: ⚙️ В разработке (In Progress)

---

## 2. Цели и скоуп задачи
Разработка автономной, интерактивной терминальной Go TUI / CLI утилиты (`avari-cluster-ctl`), спроектированной в дизайне **Gemini TUI CLI** и **Claude Code** с палитрой **Avari Keys**:

1. **Дизайн и визуальный стиль (Gemini CLI Aesthetic)**:
   - Псевдо-3D блочный ASCII-заголовок `> AVARI KEYS` с тенями (Drop Shadow).
   - Фирменный TrueColor градиент: циан (`#6EA8C4`) ➔ изумруд (`#55C878`) ➔ золото Avari (`#F0D48D` / `#D9B96E` / `#A98A48`) на фоне ночного нефрита (`#06141B`).
   - Блок подсказок (Tips for managing your cluster).
   - Округлая командная строка (Command Prompt Bar) со скругленными углами.
   - Трехзонный нижний StatusBar: `[Нода / Интерфейс] [Статус здоровья / Коллизии] [Версия релиза]`.

2. **Zero-to-Hero Bootstrap кластера**:
   - Пошаговая настройка Master Node (SQLite, JWT, Caddy/Nginx, пароль, системный сервис).
   - Пошаговая настройка Slave Node (генерация `SLAVE_API_KEY`, бинарник, systemd).
   - **Автоматическая регистрация в Master API**: вызов `POST /api/v1/admin/nodes` для мгновенного отображения сервера в веб-интерфейсе администратора и доступности для выдачи ключей.

3. **Pre-flight Sanity & Conflict Engine (Детекция коллизий)**:
   - Сканирование сокетов и портов (443 TCP/UDP, 80, 51820, 28443, 8080, 8081).
   - Выявление конфликта QUIC 443/UDP у Caddy и Hysteria 2.
   - Валидация отсутствия коллизий подсетей VPN (AWG `10.8.0.0/24`, каскад `10.9.0.0/24`) с маршрутами хостинга (`ip route`).
   - Проверка блокирующих демонов (старый WireGuard, StrongSwan, OpenVPN).
   - Проверка правил файрвола (IPTables / NFTables / UFW).

4. **Двунаправленный интерфейс (Dual-Mode: Человек + ИИ-агент)**:
   - **Для человека**: интерактивное меню Bubble Tea + формы Huh со стрелочками и валидацией.
   - **Для ИИ-агентов**: запуск с флагами `--check --json` / `--dry-run` / `--apply` с возвратом строго типизированного JSON со списком коллизий и готовыми рекомендациями по устранению.

5. **Управление протоколами и масштабирование**:
   - Конфигурация AmneziaWG (обфускация Jc, Jmin, Jmax, S1, S2, H1-H4), Hysteria 2 (QUIC BBR), Mieru (`mieru-admin`), VLESS+Reality (Xray core, Reality keys, SNI), серверного сплита M0 (`setup_cascade_split.sh`).
   - Команда `node add` для добавления нового сервера по SSH в кластер за 60 секунд.
   - Отслеживание релизов GitHub Releases для `avari-keys`, `avari-gate`/`mieru`, `hysteria`, `xray`.
   - Поддержка Rolling Update нод без даунтайма.

---

## 3. Архитектура пакетов
```
deploy/cluster-ctl/
├── cmd/
│   └── main.go                  # Точка входа: роутинг TUI vs CLI-флаги
├── internal/
│   ├── ui/
│   │   ├── theme/               # Стили Lip Gloss: цвета Avari, градиенты, рамки
│   │   ├── ascii/               # Блочный 3D-логотип с тенями
│   │   ├── components/          # StatusBar, CommandBar, Card, Spinner, Prompt
│   │   └── views/               # Экраны: HomeView, DiagView, BootstrapView, NodesView
│   ├── probe/                   # Сканер сокетов, процессов, подсетей, iptables
│   ├── conflict/                # Анализатор коллизий и формулировщик рекомендаций
│   ├── bootstrap/               # Оркестратор развертывания (Master, Slave, Caddy, Split)
│   ├── masterclient/            # Клиент Master API (регистрация нод в веб-панели)
│   ├── updates/                 # GitHub Releases API checker & updater
│   └── report/                  # Рендерер: терминальный Lip Gloss vs чистый JSON
└── Makefile                     # Сборка CGO_ENABLED=0 статического бинарника
```
