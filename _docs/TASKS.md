# TASKS.md — Kanban Board (Avari Keys MVP)

## 📋 Kanban Board

| 📥 Backlog | 📝 To Do | ⚙️ In Progress | 🔍 In Review / Testing | ✅ Done |
|---|---|---|---|---|
| [TASK-085](./tasks/TASK-085-auto-update-release-monitoring.md) | | [TASK-091](./tasks/TASK-091-independent-slave-health.md) | [TASK-084](./tasks/TASK-084-torrent-traffic-policy.md), [TASK-076](./tasks/TASK-076-mini-app-hosting.md) | [TASK-098](./tasks/TASK-098-cluster-tui-orchestrator.md), [TASK-097](./tasks/TASK-097-create-key-page-and-cluster-split.md), [TASK-096](./tasks/TASK-096-casual-wizard-and-deep-links.md), [TASK-094](./tasks/TASK-094-flexible-server-port-profiles.md), [TASK-095](./tasks/TASK-095-slave-client-universal-fallback-and-s1-routing.md), [TASK-093](./tasks/TASK-093-tma-reigns-swipe-keys.md), [TASK-092](./tasks/TASK-092-mobile-first-key-creation-redesign.md), [TASK-090](./tasks/TASK-090-tunnel-control-plane-flapping-fix.md), [TASK-089](./tasks/TASK-089-blocked-servers-detection-and-concise-alerts.md), [TASK-088](./tasks/TASK-088-cascade-egress-recovery-and-concise-alerts.md), [TASK-087](./tasks/TASK-087-tma-cascade-check-auth-fix.md), [TASK-086](./tasks/TASK-086-cascade-egress-fast-probe-and-switcher-resilience.md), [TASK-083](./tasks/TASK-083-modular-architecture-documentation.md), [TASK-081](./tasks/TASK-081-structured-slog-and-audit-retention.md), [TASK-078](./tasks/TASK-078-master-backend-decomposition.md), [TASK-080](./tasks/TASK-080-cascade-egress-stall-watchdog.md), [TASK-079](./tasks/TASK-079-frontend-code-splitting.md), [TASK-077](./tasks/TASK-077-security-hardening.md), [TASK-082](./tasks/TASK-082-monthly-traffic-accounting.md) |
| | | | | |
| | | | | [TASK-075](./tasks/TASK-075-vless-reality.md) |
| | | | | [TASK-074](./tasks/TASK-074-cascade-egress-robust-multi-ip-probes-and-ui.md), [TASK-073](./tasks/TASK-073-mieru-protocol-integration-and-key-transliteration.md), [TASK-072](./tasks/TASK-072-ui-ux-polish.md), [TASK-071](./tasks/TASK-071-admin-mission-control-and-ux-overhaul.md), [TASK-070](./tasks/TASK-070-mobile-first-key-setup.md), [TASK-069](./tasks/TASK-069-tcp-udp-monitoring-split.md) |
| | | | | [TASK-068](./tasks/TASK-068-cascade-egress-hardening-fast-retry-safety-gate-and-ui.md) |
| | | | | [TASK-067](./tasks/TASK-067-cascade-egress-quorum-5-targets-grok-meta.md) |
| | | | | [TASK-066](./tasks/TASK-066-go-native-cascade-egress-and-healthcheck-interval.md) |
| | | | | [TASK-065](./tasks/TASK-065-server-list-redesign.md) |
| | | | | [TASK-064](./tasks/TASK-064-telegram-mini-app.md) |
| | | | | [TASK-063](./tasks/TASK-063-cascade-auto-failover.md) |
| | | | | [TASK-062](./tasks/TASK-062-server-diagnostics-detail-page.md) |
| | | | | [TASK-061](./tasks/TASK-061-cicd-slave-deploy-resilience.md) |
| | | | | [TASK-060](./tasks/TASK-060-keys-compact-list-view.md) |
| | | | | [TASK-001](./tasks/TASK-001-project-scaffolding.md) |
| | | | | [TASK-002](./tasks/TASK-002-slave-api-core.md) |
| | | | | [TASK-003](./tasks/TASK-003-master-backend-auth-db.md) |
| | | | | [TASK-004](./tasks/TASK-004-master-backend-node-client-manager.md) |
| | | | | [TASK-005](./tasks/TASK-005-master-frontend-ui.md) |
| | | | | [TASK-006](./tasks/TASK-006-contract-integration-tests.md) |
| | | | | [TASK-007](./tasks/TASK-007-deployment-and-docs.md) |
| | | | | [TASK-008](./tasks/TASK-008-cicd-github-actions.md) |
| | | | | [TASK-009](./tasks/TASK-009-billing-system.md) |
| | | | | [TASK-010](./tasks/TASK-010-mascot-assistant.md) |
| | | | | [TASK-018](./tasks/TASK-018-mobile-tablet-responsive.md) |
| | | | | [TASK-019](./tasks/TASK-019-stats-tg-billing-settings-fixes.md) |
| | | | | [TASK-020](./tasks/TASK-020-telegram-user-banner-and-linking.md) |
| | | | | [TASK-021](./tasks/TASK-021-secure-telegram-linking-and-decoy.md) |
| | | | | [TASK-022](./tasks/TASK-022-stats-telemetry-redesign.md) |
| | | | | [TASK-023](./tasks/TASK-023-telegram-user-approval-inline-buttons.md) |
| | | | | [TASK-024](./tasks/TASK-024-healthcheck-resilience-and-lightweight-probe.md) |
| | | | | [TASK-026](./tasks/TASK-026-onboarding-tour-layout-fix.md) |
| | | | | [TASK-025](./tasks/TASK-025-cicd-server-migration.md) |
| | | | | [TASK-027](./tasks/TASK-027-news-and-announcements-system.md) |
| | | | | [TASK-028](./tasks/TASK-028-backup-servers-and-pro-tier.md) |
| | | | | [TASK-058](./tasks/TASK-058-s5p-premium-dashboard.md) |
| | | | | [TASK-059](./tasks/TASK-059-route-preservation-and-chibi-mascot.md) |

---

## 📌 Список задач с кратким статусом

- **[TASK-098](./tasks/TASK-098-cluster-tui-orchestrator.md)**: ✅ Автономный Go TUI/CLI оркестратор кластера Avari Keys (`avari-cluster-ctl`) в стилистике Gemini CLI и Claude Code: блочный псевдо-3D заголовок с TrueColor Avari-градиентом, Zero-to-hero bootstrap (Master, Slave, авто-регистрация в Master API), pre-flight conflict engine (сканирование коллизий портов 443 UDP/TCP, подсетей и процессов), двухпанельный аудит-дашборд и машиночитаемый JSON-отчет (`--check --json`) для ИИ-агентов. Пройдено изолированное тестирование между Docker-контейнерами (`scripts/test_cluster_containers.sh`).
- **[TASK-097](./tasks/TASK-097-create-key-page-and-cluster-split.md)**: ✅ Выделенная страница создания ключа (`/keys/new` / `/create-key`), 4 продуктовых режима («Умный режим» со сплитом РФ/Европа, «Скорость», «Надежность», «Скрытность»), свайп-карусель Peek для мобильных устройств, предупреждающий алерт при отключении сплита, плавающий классификатор категории в Expert Mode (`Smart Classifier`), повторяемый скрипт настройки серверного сплит-туннеля на M0 (`scripts/setup_cascade_split.sh`) с атомарным ipset swap и таймером systemd, регламент сохранения ключей AmneziaWG без перевыпуска.
- **[TASK-096](./tasks/TASK-096-casual-wizard-and-deep-links.md)**: ✅ Разделение создания ключей на Casual User Mode (пошаговый мастер подбора по целям: «Умный режим», «Ультра-скорость», «Надежность», «Макс. скрытность», автоподбор протокола и сервера, раздельное туннелирование Split Tunneling) и Expert User Mode (ручной контроль). Решение проблемы сканирования QR на смартфонах через One-Tap Deep Links (`hysteria2://`, `vless://`, `mierus://`), нативный Web Share API (`navigator.share`) для AmneziaWG `.conf`, автоопределение ОС пользователя и карточки рекомендуемых приложений (Happ Proxy, Shadowrocket, AmneziaWG, v2rayNG).
- **[TASK-094](./tasks/TASK-094-flexible-server-port-profiles.md)**: ✅ Гибкие профили сетевых портов серверов (`stealth_quic`, `classic_awg`, `custom`) и бесконфликтное разделение 4 протоколов: маскировка Hysteria 2 на 443/UDP под браузерный HTTP/3 (QUIC), AmneziaWG на 51820/UDP или 443/UDP, изоляция Caddy `protocols h1 h2`, интерактивный bootstrap узлов (`scripts/bootstrap_node.sh`, `/etc/avari-keys/ports.env`), бейджи и селекторы профиля портов на карточке сервера (`AdminNodes.tsx`, `ServerDetailPage.tsx`), полная поддержка в Master Backend SQLite и mock-клиенте.
- **[TASK-095](./tasks/TASK-095-slave-client-universal-fallback-and-s1-routing.md)**: ✅ Баг-репорт и универсальный fallback в SlaveClient: ликвидация ложноположительного HealthCheck, generic-хелпер `executeWithFallback` для всех методов API с разделением таймаутов и изоляцией транспортных сбоев от HTTP-ошибок, обход блокировок ТСПУ туннеля S1 (порт 51820) и универсальное обратное проксирование на узле S4.
- **[TASK-093](./tasks/TASK-093-tma-reigns-swipe-keys.md)**: ✅ Reigns-style свайп карточек ключей в Telegram Mini App (TMA): физическая 3D колода карточек, drag & swipe с характерным Reigns-наклоном, бейджи направления, пружинный snap-back, Haptic feedback, альтернативные кнопки и быстрый кэш QR/конфигов.
- **[TASK-092](./tasks/TASK-092-mobile-first-key-creation-redesign.md)**: ✅ Mobile-First редизайн мастера создания VPN-ключей: инверсия порядка (протокол перед сервером), отключение и серый стиль несовместимых серверов, устранение наложения элементов на смартфонах, изоляция опции Shadowrocket (PSK) только для AmneziaWG.
- **[TASK-089](./tasks/TASK-089-blocked-servers-detection-and-concise-alerts.md)**: ✅ Детекция блокировок серверов по IP, статус «Заблокирован» (без слова ТСПУ в лейбле, с тултипом), 15-минутный Unblock Prober с авто-восстановлением, автоматическая публикация и снятие новостей-инцидентов без спама, блокировка выбора в мастере создания ключей и ультра-лаконичные уведомления Telegram-бота (2-3 строки без шаблонного мусора).
- **[TASK-088](./tasks/TASK-088-cascade-egress-recovery-and-concise-alerts.md)**: ✅ Уведомления о восстановлении сессий Egress-шлюзов (`NotifyCascadeEgressRecovered`), лаконичный формат алертов (сокращение до 3-4 строк без шаблонного мусора), явная маркировка роли шлюза `[АКТИВНЫЙ]` vs `[РЕЗЕРВ]`, защита от дребезга (15m anti-flapping debounce) и аудит-логирование.
- **[TASK-087](./tasks/TASK-087-tma-cascade-check-auth-fix.md)**: ✅ Устранение ошибки авторизации при проверке каскада в Telegram Mini App (`Unauthorized: authentication required`), изоляция гонки сессий в `App.tsx`, внедрение in-memory кэша токенов в `client.ts` и авто-реавторизация в TMA.
- **[TASK-086](./tasks/TASK-086-cascade-egress-fast-probe-and-switcher-resilience.md)**: ✅ Устранение таймаутов опроса Egress (ускорение проверок с 17с до 6с через group timeout), исправление парсинга 27-колоночного дампа AmneziaWG (ликвидация ложного возраста handshake в 56 лет), увеличение HTTP-таймаута SlaveClient до 35с и кнопка перезапуска туннелей в модалке выбора выходов.
- **[TASK-083](./tasks/TASK-083-modular-architecture-documentation.md)**: ✅ Модульная архитектурная документация и навигатор подсистем для AI-агентов: каталог `_docs/architecture/` (8 руководств: бэкенд, СХД/миграции, каскад/Watchdog, телеметрия/биллинг, безопасность, Telegram/TMA, React SPA), Быстрый навигатор в `AGENTS.md` и актуализация скиллов разработчика/оркестратора.
- **[TASK-081](./tasks/TASK-081-structured-slog-and-audit-retention.md)**: ✅ Структурированное логирование `log/slog` (JSON/Text, уровни DEBUG/INFO/WARN/ERROR, bridge стандартного `log.Print`) и фоновый воркер ротации логов/телеметрии `RetentionWorker` (периодическая очистка `audit_logs`, `peer_traffic_daily`, `node_traffic_daily`, сбросов паролей и просроченных токенов).
- **[TASK-078](./tasks/TASK-078-master-backend-decomposition.md)**: ✅ Модульная декомпозиция Master Backend (2300 строк `server.go` разбиты на доменные обработчики `handlers_auth.go`, `handlers_keys.go`, `handlers_nodes.go`, `handlers_admin.go`, `handlers_billing.go`, `handlers_news.go`), версионированные миграции SQLite (`schema_migrations`) и ликвидация full scan анти-паттернов.
- **[TASK-080](./tasks/TASK-080-cascade-egress-stall-watchdog.md)**: ✅ Сторожевой таймер (Watchdog) и перезапуск туннелей каскада в 1 клик: авто-восстановление зависших сессий WireGuard (TX>50KB, RX==0), вызовы `POST /api/v1/cascade/egress/restart` и интеграция в `HealthChecker`.
- **[TASK-079](./tasks/TASK-079-frontend-code-splitting.md)**: ✅ Оптимизация сборки фронтенда и TMA: разделение монолитного бандла (с 745 КБ до 160 КБ) через Rollup `manualChunks` (`vendor-react`, `vendor-icons`, `vendor-qr`) и `React.lazy()` для админ-панели и TMA.
- **[TASK-077](./tasks/TASK-077-security-hardening.md)**: ✅ Комплексное усиление безопасности: In-memory Rate Limiting (5 req/min login/register), CSP и защитные HTTP заголовки, MaxBytesReader (1MB), ConstantTimeCompare для Slave API Key, изоляция Hysteria loopback auth.
- **[TASK-082](./tasks/TASK-082-monthly-traffic-accounting.md)**: ✅ Учет трафика по ключам и суммарного потребления пользователя за календарный месяц (контроль стабильности сети и Fair Use).
- **[TASK-075](./tasks/TASK-075-vless-reality.md)**: ✅ VLESS+Reality для прямых нод: независимые ключи, QR и JSON.
- **[TASK-074](./tasks/TASK-074-cascade-egress-robust-multi-ip-probes-and-ui.md)**: ✅ Надежный пул IP-проверок (4 провайдера: ipify, icanhazip, ipinfo, myip), DoH-резолвинг в обход DNS РФ, детектирование зависаний WireGuard и UI ручной проверки Egress.
- **[TASK-073](./tasks/TASK-073-mieru-protocol-integration-and-key-transliteration.md)**: ✅ Поддержка протокола Mieru (скрытный TCP-прокси на базе `mita` и `mieru-admin` API `:9081/v1`, AvariGate JSON + `mierus://` QR-код, мониторинг `mieru_available`), а также транслитерация кириллических названий устройств в чистую латиницу при сохранении ключей.
- **[TASK-072](./tasks/TASK-072-ui-ux-polish.md)**: ✅ Выравнивание по горизонтали меню для пользователей и админов, фиксация лейблов пинга/онлайна/типа подключения от переноса, пульсирующие круглые индикаторы серверов (аварийный красный маячок при сбое) и редизайн страницы «Статус сети» (топология в верхнем ряду, список серверов на всю ширину).
- **[TASK-071](./tasks/TASK-071-admin-mission-control-and-ux-overhaul.md)**: ✅ Двухрежимный интерфейс (Client / Admin Mission Control), Panic Bar Egress, топология каскада, User Drawer CRM и гигиена зомби-ключей.
- **[TASK-001](./tasks/TASK-001-project-scaffolding.md)**: ✅ Базовый каркас проекта, Go-модули, Makefile, Frontend React/Vite scaffold.
- **[TASK-002](./tasks/TASK-002-slave-api-core.md)**: ✅ Slave API демон с оберткой над `manage_amneziawg.sh`, токен-авторизацией и Decoy страницей.
- **[TASK-003](./tasks/TASK-003-master-backend-auth-db.md)**: ✅ Master Backend — SQLite хранилище, регистрация, модерация админом `Forve`, JWT сессии.
- **[TASK-004](./tasks/TASK-004-master-backend-node-client-manager.md)**: ✅ Управление нодами (Cascade M0/S1 & Direct S2), Slave HTTP-клиент, создание и отзыв ключей.
- **[TASK-005](./tasks/TASK-005-master-frontend-ui.md)**: ✅ React Web UI — Дашборд пользователя (QR, .conf, выбор ноды) и Админ-панель (пользователи, ноды, аудит).
- **[TASK-006](./tasks/TASK-006-contract-integration-tests.md)**: ✅ Контрактные тесты Master $\leftrightarrow$ Slave API, тесты модерации и прав доступа.
- **[TASK-007](./tasks/TASK-007-deployment-and-docs.md)**: ✅ Документация развертывания, Caddy auto-HTTPS конфиги, systemd unit-файлы.
- **[TASK-008](./tasks/TASK-008-cicd-github-actions.md)**: ✅ Безопасный CI/CD пайплайн в GitHub Actions с атомарным деплоем на VPS 192.0.2.20.
- **[TASK-009](./tasks/TASK-009-billing-system.md)**: ✅ Кооперативные взносы (каждые 30 дней) и страница «Биллинг».
- **[TASK-010](./tasks/TASK-010-mascot-assistant.md)**: ✅ Интерактивный UI-помощник (Маскот), онбординг первого ключа и база знаний FAQ.
- **[TASK-018](./tasks/TASK-018-mobile-tablet-responsive.md)**: ✅ Адаптация интерфейса под мобильные устройства (320px–640px) и планшеты (640px–1024px).
- **[TASK-019](./tasks/TASK-019-stats-tg-billing-settings-fixes.md)**: ✅ Метрики трафика через Curve25519 деривацию, Telegram бот фиксы и напоминания, расчет взносов, страница Настройки.
- **[TASK-020](./tasks/TASK-020-telegram-user-banner-and-linking.md)**: ✅ Баннер-приглашение в Telegram-бота над ключами, персональная привязка deep link и оповещения.
- **[TASK-021](./tasks/TASK-021-secure-telegram-linking-and-decoy.md)**: ✅ Безопасная привязка Telegram-бота по токену и Decoy-заглушка для неизвестных пользователей.
- **[TASK-022](./tasks/TASK-022-stats-telemetry-redesign.md)**: ✅ Полный редизайн сбора статистики и телеметрии AmneziaWG (PublicKey, Delta Engine, SQLite, Worker).
- **[TASK-023](./tasks/TASK-023-telegram-user-approval-inline-buttons.md)**: ✅ Модерация и одобрение новых пользователей через Inline-кнопки в Telegram-боте.
- **[TASK-024](./tasks/TASK-024-healthcheck-resilience-and-lightweight-probe.md)**: ✅ Устойчивость HealthChecker к сетевым задержкам и легковесный опрос Slave API.
- **[TASK-025](./tasks/TASK-025-cicd-server-migration.md)**: ✅ Перенастройка CI/CD пайплайна на VPS 192.0.2.10 (keys.example.net / OpenResty Manager).
- **[TASK-026](./tasks/TASK-026-onboarding-tour-layout-fix.md)**: ⚙️ Исправление разметки и мобильной адаптивности окна обучения (OnboardingTour).
- **[TASK-027](./tasks/TASK-027-news-and-announcements-system.md)**: ✅ Страница «Новости» с публикацией, категориями, рассылкой в Telegram-бота и баннером.
- **[TASK-028](./tasks/TASK-028-backup-servers-and-pro-tier.md)**: ⚙️ Запасные серверы (`is_backup`), тариф PRO (`is_pro`), разграничение доступа к ключам и формула взноса 300+50 ₽.
- **[TASK-053](./tasks/TASK-053-password-reset-flow.md)**: ✅ Функционал запроса сброса пароля и модерации администратором через Telegram-бота и веб-панель.







- **TASK-055**: ✅ Independent public network/server monitoring, S4 onboarding, persistent cascade selection, private runtime inventory and v0.9.0 release.

- **TASK-057**: ✅ v1.0.0: current cascade labels, switch feedback, expandable server diagnostics and portal modal animations.

- **[TASK-058](./tasks/TASK-058-s5p-premium-dashboard.md)**: ✅ S5P PRO-only direct/cascade ingress, isolated telemetry and current dashboard egress.
- **[TASK-059](./tasks/TASK-059-route-preservation-and-chibi-mascot.md)**: ✅ HTML5 History API навигация и сохранение роутов/вкладок при перезагрузке, милый чиби-маскот Ари.
- **[TASK-060](./tasks/TASK-060-keys-compact-list-view.md)**: ✅ Второй вариант отображения конфигураций — минималистичный список с плавным аккордеоном деталей и действий.
- **[TASK-061](./tasks/TASK-061-cicd-slave-deploy-resilience.md)**: ✅ Оптимизация и повышение отказоустойчивости автоматического деплоя Slave-нод в CI/CD (таймауты, ретраи, устранение конфликта ControlMaster и Keyscan rate-limit).
- **[TASK-062](./tasks/TASK-062-server-diagnostics-detail-page.md)**: ✅ Страница конкретного сервера (ноды кластера) с подробными результатами диагностики доступности, статусами сетевых проверок M0/S0, Egress-шлюзом, телеметрией пиров и быстрыми сервисными действиями.
- **[TASK-063](./tasks/TASK-063-cascade-auto-failover.md)**: ✅ Отключаемое автоматическое переключение Egress-шлюзов каскада (Auto-Failover) при сбоях и блокировках (порог ошибок, Cooldown, список приоритетов и Telegram-алерты).
- **[TASK-064](./tasks/TASK-064-telegram-mini-app.md)**: ✅ Telegram Mini App (TMA) для пользователей (статус, создание/просмотр ключей, QR, биллинг) и администраторов (статусы кластера, ноды, быстрое переключение Egress каскада).
- **[TASK-065](./tasks/TASK-065-server-list-redesign.md)**: ✅ Комплексный редизайн списка серверов (нод) кластера — сводные метрики, быстрый поиск и фильтрация, переключатель Grid/Table, стильные Cyber-Fantasy карточки и удобная панель управления.
- **[TASK-066](./tasks/TASK-066-go-native-cascade-egress-and-healthcheck-interval.md)**: ✅ Нативный Go-контроллер Egress каскада, мультипроверка (IP, Telegram, ChatGPT) и интервал HealthCheck 3 мин.
- **[TASK-067](./tasks/TASK-067-cascade-egress-quorum-5-targets-grok-meta.md)**: ✅ Расширение мультипроверки Egress каскада (Grok, Meta) и кворум успешности 3 из 5.
- **[TASK-068](./tasks/TASK-068-cascade-egress-hardening-fast-retry-safety-gate-and-ui.md)**: ✅ Усиление Egress каскада: Fast Retry сбоев (30с), Safety Gate по IP, UI-детализация проверок и CI/CD автоматизация.
- **[TASK-069](./tasks/TASK-069-tcp-udp-monitoring-split.md)**: ✅ Разделение проверок TCP / UDP в сетевом мониторинге, аудит протоколов VPN и устойчивость маршрутизации Master.
- **[TASK-070](./tasks/TASK-070-mobile-first-key-setup.md)**: ✅ Упрощенный мобильный сценарий создания профиля и пошаговый импорт в AmneziaWG для iPhone/Android.

