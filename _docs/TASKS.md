# TASKS.md — Kanban Board (Avari Keys MVP)

## 📋 Kanban Board

- Done — [TASK-133](./tasks/TASK-133-s2-decommissioning.md)
- Done — [TASK-132](./tasks/TASK-132-disable-nodes-interface-notifications.md)
- Done — [TASK-131](./tasks/TASK-131-community-billing.md)
- Done — [TASK-130](./tasks/TASK-130-monitoring-cascades.md)

- Done — [TASK-129](./tasks/TASK-129-admin-key-activity-filters.md)

- Done — [TASK-128](./tasks/TASK-128-remove-telegram-proxy.md)

- Done — [TASK-127](./tasks/TASK-127-mobile-interface-audit.md)
- Done — [TASK-126](./tasks/TASK-126-node-telegram-recipients.md)

Порядок завершения и пошаговые инструкции:

- **P0.** [TASK-108](./tasks/TASK-108-slave-loopback-bind.md#пошаговое-выполнение-и-приёмка), [TASK-107](./tasks/TASK-107-hysteria-caddy-certificate-renewal.md#пошаговое-выполнение-и-приёмка), [TASK-104](./tasks/TASK-104-server-gate-protocol-client-compatibility.md#пошаговое-выполнение-и-приёмка), [TASK-085](./tasks/TASK-085-auto-update-release-monitoring.md#пошаговое-выполнение-и-приёмка).
- **P1.** [TASK-099](./tasks/TASK-099-cluster-ctl-clean-node-bootstrap.md#пошаговое-выполнение-и-приёмка), [TASK-105](./tasks/TASK-105-secure-idempotent-cluster-bootstrap.md#пошаговое-выполнение-и-приёмка), [TASK-100](./tasks/TASK-100-slave-protocol-health-false-positive.md#пошаговое-выполнение-и-приёмка), [TASK-102](./tasks/TASK-102-network-probe-target-drift.md#пошаговое-выполнение-и-приёмка), [TASK-091](./tasks/TASK-091-independent-slave-health.md#пошаговое-выполнение-и-приёмка), [TASK-115](./tasks/TASK-115-vless-gate-xray-drift-diagnostics.md#приёмка), [TASK-116](./tasks/TASK-116-reality-xray-client-compatibility.md#приёмка), [TASK-123](./tasks/TASK-123-management-transport-resilience.md#приёмка).

Для общей стендовой приёмки начни с совместимых сборок Gate, Master и Slave и окружения TASK-099. Приоритет TASK-099 не меняется: его стенд нужен для проверки нескольких P0. Перед коммитом или релизом выполни [проверки проекта](./agent-guides/verification.md), а после push подтверди успех CI для проверяемой ревизии.

Контейнерный прогон `scripts/test_cluster_containers.sh` подтвердил bind Slave на loopback, HTTP через тестовый Caddy и сохранение ID при повторной регистрации. Для TASK-099 на чистой Ubuntu amd64 с локальным совместимым Gate общий `--node-add` Hysteria + VLESS прошёл с первого вызова. Повтор сохранил Master ID и работающие профили, отзыв VLESS заблокировал новое соединение. Mieru запустился с тестовым пользователем, заранее созданным через Slave API. Пустая конфигурация приводила к отказу без создания ключей. Сквозной Mieru с Master подтверждён на опубликованных Master/Slave `v1.20.0`; приёмка AWG опубликованными артефактами и полный bootstrap всех протоколов на чистой ноде остаются открытыми. Опубликованный Gate v1.0.0 не поддерживает необходимые capabilities.

Для TASK-100 подлинные Mita и Hysteria дали ожидаемые флаги в локальных Linux-прогонах. Hysteria проверена в Ubuntu с настоящим systemd и зарегистрированным Master. Для TASK-105 loopback SSH-тест подтвердил отказ при неизвестном и изменённом host key до выполнения команд. В обоих случаях приёмка опубликованных артефактов остаётся открытой.

Для TASK-104 оба сквозных прогона через Master, Slave и реальный Gate API прошли с `-race`. Два клиента и независимый отзыв подтверждены реальным трафиком VLESS/Xray и Hysteria QUIC. В Ubuntu ARM64 четыре сценария `SIGKILL` подтвердили восстановление VLESS-конфигурации и старого listener. На стенде управляемый legacy writer остановлен, а старый writer без поддержки fence заблокировал переключение до изменений. Применение миграции отключено до подтверждения контроля всех писателей на целевом развёртывании. Выпуск совместимых компонентов остаётся открытым.

Для TASK-085 `scripts/test_update_recovery_systemd_vm.sh` прошёл в Ubuntu 24.04 ARM64. Рабочая версия подтвердила запуск, а после установки неработающей версии systemd timer вызвал независимый helper, который восстановил предыдущий бинарник и подтвердил его версию через loopback. Проверки опубликованного артефакта, удалённого CI и уведомления через тестового Telegram-бота остаются открытыми.

Для TASK-107 в Ubuntu 24.04 ARM64 прошли systemd smoke, ротация синтетической пары и автоматическое продление сертификата внутренней CA Caddy. Независимый повтор `deploy/systemd/test_caddy_hysteria_renewal_vm.sh` подтвердил смену публичного serial, один перезапуск Hysteria и реальный QUIC-трафик с проверкой доверия до и после. Изменение постороннего файла и несовпадающая пара не вызывают перезапуск. Проверка публичной CA на целевом развёртывании остаётся открытой.

Для TASK-091 тест `TestLinuxScheduledBackupAndIsolation` прошёл в Ubuntu ARM64 VM. При отказах тестовая нода перешла `available → backup → unavailable`, соседняя нода опубликовала две последовательные свежие проверки. HTTPS использовал временный доверенный сертификат. Проверка действующих маршрутов остаётся открытой.

Для TASK-102 контрактный тест подтвердил получение Master свежих результатов кэша S0. Независимый прогон `scripts/test_network_probe_drift_vm.sh` в Ubuntu ARM64 подтвердил свежие DNS, ICMP и TCP-результаты M0 и S0 до и после смены тестового адреса. Старая цель исчезла из результатов. Проверка действующего инвентаря остаётся открытой.

| 📥 Backlog | 📝 To Do | ⚙️ In Progress | 🔍 In Review / Testing | ✅ Done |
|---|---|---|---|---|
| | | [TASK-085](./tasks/TASK-085-auto-update-release-monitoring.md), [TASK-091](./tasks/TASK-091-independent-slave-health.md) | [TASK-084](./tasks/TASK-084-torrent-traffic-policy.md), [TASK-076](./tasks/TASK-076-mini-app-hosting.md) | [TASK-098](./tasks/TASK-098-cluster-tui-orchestrator.md), [TASK-097](./tasks/TASK-097-create-key-page-and-cluster-split.md), [TASK-096](./tasks/TASK-096-casual-wizard-and-deep-links.md), [TASK-094](./tasks/TASK-094-flexible-server-port-profiles.md), [TASK-095](./tasks/TASK-095-slave-client-universal-fallback-and-s1-routing.md), [TASK-093](./tasks/TASK-093-tma-reigns-swipe-keys.md), [TASK-092](./tasks/TASK-092-mobile-first-key-creation-redesign.md), [TASK-090](./tasks/TASK-090-tunnel-control-plane-flapping-fix.md), [TASK-089](./tasks/TASK-089-blocked-servers-detection-and-concise-alerts.md), [TASK-088](./tasks/TASK-088-cascade-egress-recovery-and-concise-alerts.md), [TASK-087](./tasks/TASK-087-tma-cascade-check-auth-fix.md), [TASK-086](./tasks/TASK-086-cascade-egress-fast-probe-and-switcher-resilience.md), [TASK-083](./tasks/TASK-083-modular-architecture-documentation.md), [TASK-081](./tasks/TASK-081-structured-slog-and-audit-retention.md), [TASK-078](./tasks/TASK-078-master-backend-decomposition.md), [TASK-080](./tasks/TASK-080-cascade-egress-stall-watchdog.md), [TASK-079](./tasks/TASK-079-frontend-code-splitting.md), [TASK-077](./tasks/TASK-077-security-hardening.md), [TASK-082](./tasks/TASK-082-monthly-traffic-accounting.md) |
| | | [TASK-099](./tasks/TASK-099-cluster-ctl-clean-node-bootstrap.md), [TASK-102](./tasks/TASK-102-network-probe-target-drift.md) | | [TASK-101](./tasks/TASK-101-mieru-user-sync.md) |
| | | | | [TASK-103](./tasks/TASK-103-reconcile-s2-keys-after-rebuild.md) |
| | | [TASK-104](./tasks/TASK-104-server-gate-protocol-client-compatibility.md) | | |
| | | | | [TASK-105](./tasks/TASK-105-secure-idempotent-cluster-bootstrap.md), [TASK-100](./tasks/TASK-100-slave-protocol-health-false-positive.md) |
| | | [TASK-125](./tasks/TASK-125-awg-client-route-presets.md) | | [TASK-124](./tasks/TASK-124-integration-release.md) |
| | | [TASK-106](./tasks/TASK-106-server-gate-openapi-drift.md) | | |
| | | [TASK-107](./tasks/TASK-107-hysteria-caddy-certificate-renewal.md) | | |
| | | [TASK-108](./tasks/TASK-108-slave-loopback-bind.md) | | |
| | | | | [TASK-118](./tasks/TASK-118-intermittent-key-creation.md) |
| | [TASK-122](./tasks/TASK-122-premium-cascade-egress-monitoring.md) | [TASK-123](./tasks/TASK-123-management-transport-resilience.md) | | [TASK-119](./tasks/TASK-119-admin-ui-polling-toast-loop.md), [TASK-120](./tasks/TASK-120-fail-closed-key-revoke-and-health-gate.md), [TASK-121](./tasks/TASK-121-casual-mode-country-choice-and-live-status.md) |
| | | | | [TASK-113](./tasks/TASK-113-release-skill.md) |
| | | | | [TASK-114](./tasks/TASK-114-agent-onboarding.md) |
| | | [TASK-112](./tasks/TASK-112-release-v1.18.2.md) | | |
| | | [TASK-110](./tasks/TASK-110-private-inventory-node-replacement.md) | | [TASK-111](./tasks/TASK-111-post-deploy-panel-smoke.md) |
| | | [TASK-115](./tasks/TASK-115-vless-gate-xray-drift-diagnostics.md), [TASK-116](./tasks/TASK-116-reality-xray-client-compatibility.md) | | [TASK-117](./tasks/TASK-117-fail2ban-all-ports-vpn.md) |
| | | | | [TASK-109](./tasks/TASK-109-egress-frozen-detection.md) |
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

- **[TASK-133](./tasks/TASK-133-s2-decommissioning.md)**: ✅ S2 - FIN помечен как выводимый из эксплуатации (`is_decommissioning`), отключён в production, скрыт из выдачи и уведомлений; `awg3` убран из egress S0.
- **[TASK-132](./tasks/TASK-132-disable-nodes-interface-notifications.md)**: ✅ Узлы S4 — VDSina и S5P VDSina отключены через `is_active`, исключены из интерфейса, дашборда, Egress-панели и Telegram-уведомлений; `awg4` убран из egress S0, резервные копии БД и конфигурации сохранены.
- **[TASK-098](./tasks/TASK-098-cluster-tui-orchestrator.md)**: ✅ Автономный Go TUI/CLI оркестратор кластера Avari Keys (`avari-cluster-ctl`) в стилистике Gemini CLI и Claude Code: блочный псевдо-3D заголовок с TrueColor Avari-градиентом, Zero-to-hero bootstrap (Master, Slave, авто-регистрация в Master API), pre-flight conflict engine (сканирование коллизий портов 443 UDP/TCP, подсетей и процессов), двухпанельный аудит-дашборд и машиночитаемый JSON-отчет (`--check --json`) для ИИ-агентов. Пройдено изолированное тестирование между Docker-контейнерами (`scripts/test_cluster_containers.sh`).
- **[TASK-099](./tasks/TASK-099-cluster-ctl-clean-node-bootstrap.md)**: ⚙️ Реализованы bootstrap AWG и Mieru, provisioning Hysteria/VLESS через совместимый Gate, проверка SHA и атомарная регистрация. Двухэтапная выдача первого Mieru-ключа, отзыв и повторный bootstrap подтверждены на опубликованных Master/Slave `v1.20.0` в disposable Ubuntu VM; остаётся полный bootstrap всех протоколов опубликованными артефактами на чистой ноде.
- **[TASK-100](./tasks/TASK-100-slave-protocol-health-false-positive.md)**: ✅ Реальный Mieru health подтверждён на опубликованном Slave v1.18.3 при остановленном и работающем Mita.
- **[TASK-101](./tasks/TASK-101-mieru-user-sync.md)**: ✅ Mieru создание/отзыв подтверждаются Avari Server Gate API; на чистой S2 служба установлена через Gate и проверен Slave API create/revoke (`201/200`) без оставшегося тестового пользователя.
- **[TASK-102](./tasks/TASK-102-network-probe-target-drift.md)**: ⚙️ Добавлен режим DNS-tracked targets без статического IP; приватные runtime inventories M0/S0 нужно обновить и проверить после переустановки.
- **[TASK-103](./tasks/TASK-103-reconcile-s2-keys-after-rebuild.md)**: ✅ Потеря данных S2 осознанно принята; восстановление и перевыпуск прежних ключей не требуются.
- **[TASK-104](./tasks/TASK-104-server-gate-protocol-client-compatibility.md)**: ⚙️ Реализованы Gate API и интеграция Slave для Hysteria/VLESS; подготовка миграции legacy доступна только для чтения, commit отключён до реализации блокировки и восстановления.
- **[TASK-105](./tasks/TASK-105-secure-idempotent-cluster-bootstrap.md)**: ✅ Строгий SSH, передача секретов через дескрипторы и атомарная регистрация с сохранением ID подтверждены тестами и прогоном Ubuntu.
- **[TASK-106](./tasks/TASK-106-server-gate-openapi-drift.md)**: ⚙️ Локально в ветке Gate описаны все 37 операций с фактической матрицей ошибок и контрактным тестом на drift; требуется выпуск совместимого Gate и проверка на развёрнутом Linux.
- **[TASK-107](./tasks/TASK-107-hysteria-caddy-certificate-renewal.md)**: ⚙️ Реализованы hook ротации сертификата и установка через cluster-ctl; остаётся проверка Caddy, systemd и QUIC на стенде.
- **[TASK-108](./tasks/TASK-108-slave-loopback-bind.md)**: ⚙️ Slave учитывает SLAVE_HOST и по умолчанию слушает loopback; bootstrap проверяет конфигурацию, требуется проверка совместимого release binary на ноде.
- **[TASK-115](./tasks/TASK-115-vless-gate-xray-drift-diagnostics.md)**: ⚙️ Диагностика drift Gate/Xray/UFW для VLESS: машиночитаемая причина `503`, проверка версии/capabilities, фактического `ExecStart`, listener и внешней достижимости порта; Gate должен подтверждать активный unit/listener.
- **[TASK-116](./tasks/TASK-116-reality-xray-client-compatibility.md)**: ⚙️ REALITY проверен с Xray 26.6.27 и target/SNI `www.apple.com`; нужны pin версии/target в Gate, handshake-пробник и doctor-проверка совместимости.
- **[TASK-117](./tasks/TASK-117-fail2ban-all-ports-vpn.md)**: ✅ SSH-баны fail2ban ограничены SSH-портом, all-port блокировки обнаруживаются диагностикой; добавлены VM-тесты и bootstrapping.
- **[TASK-118](./tasks/TASK-118-intermittent-key-creation.md)**: ✅ Исправлены длина и уникальность имён ключей в Master, транслитерация и параллельные коллизии. Отказы на S2 из-за недоступности узла вынесены в TASK-120 и TASK-123.
- **[TASK-119](./tasks/TASK-119-admin-ui-polling-toast-loop.md)**: ✅ Устранён цикл запросов и тостов: `toast` и контекст мемоизированы, добавлена глобальная обработка `401` с выходом на экран входа. Playwright-тест проверяет отсутствие повторного polling.
- **[TASK-120](./tasks/TASK-120-fail-closed-key-revoke-and-health-gate.md)**: ✅ Отзыв ключей fail-closed для всех протоколов, `404` идемпотентен, добавлен admin-only force delete с аудитом. Создание проверяет blocked/offline статус и делает быстрый preflight `/health`.
- **[TASK-121](./tasks/TASK-121-casual-mode-country-choice-and-live-status.md)**: ✅ В удобном режиме добавлен выбор «Авто»/страны/сервера, реальный статус и задержка вместо синтетического ping, offline-ноды отключены. Public nodes DTO, mock и TMA синхронизированы.
- **[TASK-122](./tasks/TASK-122-premium-cascade-egress-monitoring.md)**: 📝 Мониторинг премиум-каскада S0 → S5P: алерт при `available=false` без auto-failover, причина и проверки в egress, диагностика UDP-порта и doctor.
- **[TASK-123](./tasks/TASK-123-management-transport-resilience.md)**: ⚙️ Traffic fanout пропускает недоступные узлы и ограничен 12 секундами; `cluster-ctl` предупреждает о неактивных `avari-s0-transport`/`avari-s1-transport`; добавлен runbook. Живые S2/S1 проверены, `post-deploy-smoke` прошёл; остаётся отдельный `expected_ip` для `awg3`.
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
- **[TASK-073](./tasks/TASK-073-mieru-protocol-integration-and-key-transliteration.md)**: ✅ Поддержка протокола Mieru (скрытный TCP-прокси на базе `mita` и Avari Server Gate API `127.0.0.1:9081/v1`, Bearer token, AvariGate JSON + `mierus://` QR-код, мониторинг `mieru_available`), а также транслитерация кириллических названий устройств в чистую латиницу при сохранении ключей.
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
- **[TASK-026](./tasks/TASK-026-onboarding-tour-layout-fix.md)**: ✅ Исправление разметки и мобильной адаптивности окна обучения (OnboardingTour).
- **[TASK-027](./tasks/TASK-027-news-and-announcements-system.md)**: ✅ Страница «Новости» с публикацией, категориями, рассылкой в Telegram-бота и баннером.
- **[TASK-028](./tasks/TASK-028-backup-servers-and-pro-tier.md)**: ✅ Запасные серверы (`is_backup`), тариф PRO (`is_pro`), разграничение доступа к ключам и формула взноса 300+50 ₽.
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

