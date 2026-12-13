# TASK-100: Точная проверка доступности Hysteria 2 и Mieru

**Приоритет: P1.** [Пошаговое выполнение и приёмка](#пошаговое-выполнение-и-приёмка).

## Цели и скоуп

Slave API должен отмечать Hysteria 2 и Mieru доступными только при реально работающих демонах. Сейчас `CheckServiceRunning` может вернуть `true` только потому, что найдён конфиг (или тестовый fallback), даже если соответствующая служба остановлена либо не установлена. Это способно показывать ложный статус протокола в Master.

## Затронутые модули и файлы

- `apps/backend/internal/hysteria/store.go`
- `apps/backend/internal/mieru/store.go`
- `apps/backend/internal/slave/server.go`
- Тесты `apps/backend/internal/hysteria/`, `apps/backend/internal/mieru/` и `apps/backend/internal/slave/`.

## Контракты API и структуры данных

- Формат `/health` не меняется.
- `hysteria_available` и `mieru_available` отражают состояние демона, а не только наличие конфигурационного файла.
- В тестовой среде статус задаётся моками/инъекцией проверки, не безусловным `true`.

## Чек-лист верификации

- [x] Добавить тесты для отсутствующего, остановленного и активного демона.
- [x] Проверить Hysteria через точный статус systemd unit `hysteria-server`.
- [x] Проверить Mieru через `mita` admin health без позитивного fallback при false/недоступности.
- [x] `cd apps/backend && go test -race ./internal/hysteria ./internal/mieru ./internal/netprobe ./internal/slave ./internal/master`.
- [x] Повторить проверку на опубликованном Slave release binary: `mieru_available` должен быть false при Gate `proxy_running=false` и true только при фактически работающем proxy.

## Результаты

В чистом deployment S2 от 2026-11-30 ложноположительный статус повторился на установленном Slave v1.17.1: Gate `/v1/status` показывал `proxy_running=false`, Slave `/health` — `mieru_available=true`. В текущем исходном дереве проверка использует `proxy_running`, но release binary не подтвердил это поведение. Через Server Gate API применена Mieru config; после создания временного тестового пользователя `POST /v1/service` вернул `200`, `mita status` стал `RUNNING`, TCP/28443 слушался. Тестовый пользователь отозван (`200`), Gate показывает 0 пользователей, proxy остаётся запущен. Задача открыта до публикации обновлённого binary и повторной проверки release binary в состоянии остановленного proxy.

Локальный smoke `scripts/test_slave_health_linux_smoke.sh` собрал Slave локально как Linux ARM64 ELF (`CGO_ENABLED=0`, SHA-256 `936ac52441e74079f98839c8f6cbc719add370e29753adb5c3db0301d664f69d`) и выполнил его в новом Docker ARM64 container с `--network none`. Gate/Mita здесь были явно обозначенным loopback HTTP status fixture, не daemon: fixture `HTTP 200 proxy_running=false` → `/health` flags `awg_available=true, hysteria_available=false, mieru_available=false, vless_available=false`; fixture `HTTP 200 proxy_running=true` → `true, false, true, false`; fixture `HTTP 503 unavailable` → `true, false, false, false`. Источник `awg_available=true` — `MockRunner`, Hysteria был явно отключён через env, а не проверен systemd; это подтверждает связь Slave health с ответом Gate fixture, но не заменяет проверку опубликованного release binary или реально запущенного Mita.

Дополнительно `scripts/test_slave_health_real_mieru_linux.sh` проверил установленный в изолированный контейнер Gate v1.0.0 (SHA-256 `e37dce552a171b7f62e9f9a809931fee7f9bcfe771869021e8bd81ace02e230e`) и Mita 3.38.0 (amd64 deb SHA-256 `5170555aace38f76862541587b632d61848bba12f2e845b057977c9f9257e59a`) с локально собранным Slave Linux amd64 ELF (SHA-256 `9df93e8989f319eef1227d91e52c5fb384666362b3ab8bd4d2097dbd5370a9e8`, не release). В состоянии Mita stopped Gate `/v1/status` дал `systemd_active=false, daemon_running=false, proxy_running=false`, listener отсутствовал и Slave `/health` вернул `mieru_available=false`; при запущенном foreground Mita listener loopback TCP/28443 присутствовал, Gate сообщил `daemon_running=true, proxy_running=true`, а Slave вернул `mieru_available=true`; после остановки процесса Gate и Slave снова показали false. Контейнер работал с `--network none`, использовал только случайный одноразовый тестовый пароль; systemd unit не проверялся, Hysteria явно отключена, AWG флаг пришёл от MockRunner, VLESS выключен. Проверка опубликованного Slave release остаётся открытой.

Проверка Hysteria на настоящем systemd выполнена командой `scripts/test_slave_hysteria_health_vm.sh` в отдельной disposable Ubuntu 24.04 ARM64 VM; исходный QCOW2 был только read-only backing для временного overlay, VM получила локальные Slave/Master builds и hash-проверенный Hysteria v2.14.0, сеть QEMU — `user,restrict=on` без forwarding. Локальный Slave ARM64 ELF SHA-256 `936ac52441e74079f98839c8f6cbc719add370e29753adb5c3db0301d664f69d`, Master ARM64 ELF SHA-256 `49eb808d8cf7b17423d7db09de24520434773b34fb84326fbf5b60c469e36380`, Hysteria SHA-256 `e7c52241299fe85aba11e9d36e85d8d88ddbb5799ac0e33d272219d20e313bab`. При существующих YAML, synthetic cert/key и users config `[]`, точный unit `hysteria-server.service` отсутствовал (`LoadState=not-found`, UDP listener отсутствовал) и Slave `/health` вернул `hysteria_available=false`; после установки тестового unit он был `LoadState=loaded, ActiveState=inactive`, listener отсутствовал и флаг остался `false`; в активном состоянии unit был `active`, PID 1193 слушал `127.0.0.1:30443/UDP`, Slave `/health` вернул `hysteria_available=true`. Все три ответа также содержали `awg_available=true` от явно включённого `AWG_USE_MOCK=1`, `mieru_available=false` и `vless_available=false`; источник Hysteria status — настоящий `systemctl is-active hysteria-server`, не fixture. После теста все три созданных unit остановлены.

В той же VM Master создал свежую SQLite (`/run/task100-hysteria-smoke/master.sqlite`), admin-вход и `PUT /api/v1/admin/nodes/bootstrap` с одноразовым API key зарегистрировали Slave ID `1` на loopback `127.0.0.1:18081`. Проверка `GET /api/v1/admin/nodes/1` подтвердила при unit absent/stopped: `api_status=available`, `server_status=yellow`, nested `health` присутствует, но `hysteria_available` отсутствует; при unit active: `api_status=available`, `server_status=green`, `health.hysteria_available=true`. Это соответствует `HealthResponse` (`hysteria_available` помечен `omitempty`) и описанному в `_docs/operations/network-monitoring.md` агрегату `server_status` (настроенная, но недоступная служба даёт yellow); API DTO не менялся. Проверка только локальных исходников/сборок: опубликованный Slave release и дальнейшее отображение через внешний Master остаются открытыми.

### Проверка опубликованного Slave v1.18.3 от 2026-12-13

`scripts/test_cluster_mieru_bootstrap_ubuntu_amd64_vm.sh --run` прошёл в отдельном overlay Ubuntu 24.04.5 amd64 с ограниченной сетью QEMU без проброса портов. Проверены опубликованный Slave v1.18.3 (Linux amd64 SHA-256 `ffe52c9ef66d02103679d6747be1af4e8f19edc31ae19da789ad5b151709b04d`, установлен как `/usr/local/bin/avari-slave`), Gate v1.1.0 и Mita 3.38.0. Gate, фактический TCP listener на 28443 и Slave `/health` согласовались. Остановленный Mita дал false, запущенный — true, повторно остановленный — false. HTTP-поле при false отсутствует по действующему `omitempty`. После отзыва пользователя список Gate опустел, Mita оставался доступным до штатной остановки. При отдельно остановленном Gate loopback API был недоступен и Slave не рекламировал Mieru. Итог `RUNNER_EXIT=0`. Результаты Hysteria и агрегации в Master приведены выше.

Повторный `scripts/test_cluster_node_add_ubuntu_amd64_vm.sh --run --protocol hysteria2+vless` проверил Hysteria v2.14.0 на том же опубликованном Slave. Активная служба и UDP/8443 дали `hysteria_available=true`. После остановки unit (`LoadState=loaded`) и затем его удаления из systemd (`LoadState=not-found`) оставшийся YAML не поддерживал положительный статус, listener отсутствовал и оба запроса дали false. Оба прогона завершились `RUNNER_EXIT=0`.

## Пошаговое выполнение и приёмка

Основная логика уже изменена в `apps/backend/internal/hysteria/store.go` и `apps/backend/internal/mieru/store.go`; те же поля агрегирует Slave `/health`. Сначала запусти `(cd apps/backend && go test -race ./internal/hysteria ./internal/mieru ./internal/slave ./internal/master)`. Дальше проверяй установленный артефакт: локальный запуск исходного кода не воспроизводит несовпадение старой поставки и исходников.

1. Установи опубликованный Slave на тестовую Ubuntu с Gate/Mita и Hysteria. Зафиксируй версию, SHA-256 и путь бинарника процесса. Узнай исходное состояние обеих тестовых служб, чтобы вернуть его после прогона.
2. Проверь Hysteria в трёх состояниях: unit отсутствует, остановлен и активен. При наличии конфигурационного файла первые два состояния всё равно должны вернуть `hysteria_available=false`. Активный корректно настроенный daemon должен вернуть `true`. Проверь фактический статус unit отдельно от ответа Slave.
3. Сравни `proxy_running` из авторизованного loopback Gate status с `mieru_available` в одном цикле для остановленного и рабочего Mita. Отдельно проверь недоступный Gate. Для рабочего случая подтверди listener и используй только одноразового клиента, если он нужен для старта. После теста отзови клиента и верни службы в исходное состояние.
4. При расхождении сначала сверь фактический бинарник, unit и выбранный режим Mieru. Затем добавь адресный тест к существующему store: подставь точный ожидаемый ответ и проверь, что отсутствие или ошибка статуса приводит к `false`. Сохраняй текущий JSON-контракт и state вне работы VPN служб.

**Что приложить:** версия и SHA-256 release binary, пары «фактический статус службы → флаг /health» для обоих протоколов и исход проверки Master. Без опубликованного артефакта отметь результат как локальный.
