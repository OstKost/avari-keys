# TASK-104: Совместимость Hysteria 2 и VLESS между Avari Server Gate и Avari Keys

**Приоритет: P0.** [Пошаговое выполнение и приёмка](#пошаговое-выполнение-и-приёмка).

## Цели и скоуп

Установленные `avari-server-gate` демоны должны оставаться совместимы с жизненным циклом клиентских ключей в Avari Keys Slave API. Проверка нового серверного репозитория показала, что установка протокола не гарантирует управление несколькими клиентами через существующие stores.

## Затронутые модули и файлы

- Репозиторий `OstKost/avari-server-gate`: `internal/service/hysteria.go` и HTTP API — поддержать динамическую авторизацию через нейтральный Hysteria HTTP auth hook либо предоставить per-user CRUD API.
- Репозиторий `OstKost/avari-server-gate`: `internal/service/vless.go` и HTTP API — поддержать список клиентов с per-user UUID и CRUD; сохранять существующие конфигурацию и пользователей.
- `apps/backend/internal/hysteria/` и `apps/backend/internal/vless/`: интегрировать с выбранным API/путями Server Gate вместо параллельных несовместимых конфигов.
- `apps/backend/internal/slave/server.go`: health и протокольный client lifecycle.

## Контракты API и структуры данных

- Hysteria должна сохранять per-user credential и проверять их через `POST /api/v1/hysteria/auth` loopback hook, либо предоставить эквивалентный безопасный per-user API.
- VLESS должен создавать и отзывать индивидуальных пользователей, не перезаписывая единственный UUID при выдаче следующего ключа.
- Конфиги и секреты не должны попадать в публичные ответы, журналы или process arguments.
- Существующие ключи должны переживать обновление/перезапуск службы.

## Чек-лист верификации

- [x] Создать два Hysteria ключа через Master и проверить, что оба проходят auth hook.
- [x] Отозвать один Hysteria ключ; второй должен продолжить работать.
- [x] Создать два VLESS Reality ключа через Master; проверить разные UUID и успешную валидацию Xray конфигурации.
- [x] Отозвать один VLESS ключ; второй должен продолжить работать.
- [ ] Проверить миграцию/сохранение существующей серверной конфигурации и пользователей.
- [x] Запустить race-тесты Server Gate и Avari Keys backend.

## Результаты проверки

В локальном checkout `avari-server-gate` Hysteria `SaveConfig` пишет единый парольный auth, а Avari Keys использует индивидуальные пароли и Slave HTTP auth hook. VLESS `SaveConfig` создаёт inbound с одним UUID, тогда как Avari Keys ожидает собственную dedicated Xray-конфигурацию и выдаёт индивидуальные UUID. Эти контракты несовместимы для нескольких пользователей. Установка через Server Gate может быть интегрирована после добавления per-user контрактов; пока задачу оставляем открытой.

Повторная проверка на S2 от 2026-11-30 подтвердила ограничение: Hysteria create/revoke через Slave API вернул `201/200`, но Server Gate v1.0.0 продолжает использовать собственный единый пароль, поэтому это не end-to-end проверка индивидуальной авторизации. VLESS Reality настроен и запущен через Gate API, однако создание клиента через Slave API вернуло `503`: ожидаемые Slave dedicated config/unit (`/etc/avari-vless/config.json`, `avari-vless.service`) не создаются Gate. Оба ограничения остаются открытыми; временных клиентов после smoke-проверки не осталось.

Исправление на S2 от 2026-12-07: установлен опубликованный Server Gate v1.1.0
(архив `sha256:5fac69e2…`, закреплён в `cluster-ctl`), у которого есть
`/v1/capabilities` и per-user VLESS CRUD. Причина `503` была двойной. Сначала
Slave получал `404` на `/v1/vless/clients` от Gate v1.0.0 и сообщал
`vless_available=false`. После обновления Gate выяснилось, что
`xray.service` через drop-in `10-donot_touch_single_conf.conf` загружал пустой
`/usr/local/etc/xray/config.json` вместо Gate-конфигурации
`/etc/xray/config.json`, поэтому порт 8443 не слушался. Добавлен drop-in
`/etc/systemd/system/xray.service.d/20-avari-gate.conf`, возвращающий
`ExecStart` на `/etc/xray/config.json`; Xray перезапущен, слушает 8443,
`/health` возвращает `vless_available: true`. Проверка через Master API:
создание VLESS-ключа вернуло `201` с `vless://` профилем, удаление — `200`;
после удаления Gate `/v1/vless/clients` пуст, существующий безымянный клиент
v1.0.0 сохранён. В Gate остаётся доработка: после применения конфигурации и в
`status` проверять фактический `ExecStart`/listener, а не только
`systemd_active`; автоматическая диагностика и защита от такого drift вынесены
в [TASK-115](./TASK-115-vless-gate-xray-drift-diagnostics.md). Отдельно
обнаружена несовместимость REALITY: Xray 26.11.9 (≥26.9.8) требует
`X25519MLKEM768` в ClientHello, из-за чего sing-box 1.14.3/Shadowrocket не
подключаются, а target `www.microsoft.com` не проходит аутентификацию на
Xray 26.6.27. На S2 Xray откатан на 26.6.27, `dest`/`sni` переключены на
`www.apple.com`; ключ пользователя проверен sing-box 1.14.3. Системная
доработка вынесена в
[TASK-116](./TASK-116-reality-xray-client-compatibility.md). Hysteria с
индивидуальной авторизацией и миграция legacy VLESS по-прежнему не проверялись;
публичный `commit` остаётся отключён.

### Изолированная приёмка Hysteria и VLESS на новой ноде (2026-12-13)

На Ubuntu 24.04.5 amd64 с выпущенными Gate v1.1.0 и Slave v1.18.3 Master выдал по два одноразовых ключа для Hysteria v2.14.0 и Xray v26.11.9. Проверены разные VLESS UUID, доверенный TLS Hysteria, `xray run -test` для обоих профилей и HTTP 200 через каждый профиль по реальным loopback-туннелям. Повторный bootstrap сохранил оба набора пользователей, и четыре прежних профиля снова вернули 200. После отзыва одного ключа каждого протокола новая сессия Hysteria получила ошибку авторизации, VLESS перестал передавать HTTP, а оба оставшихся профиля снова вернули 200. В конце отозваны оставшиеся ключи, `RUNNER_EXIT=0`.

Bootstrap отклоняет неоднозначный legacy path, в том числе висячую символическую ссылку, до обращения к VLESS API Gate. Отдельно прошли тесты выбора legacy backend и запрета явного `gate` при существующем legacy path. Тесты опубликованного тега Gate подтвердили HTTP 503 для публичного commit при повторных и параллельных вызовах и после рестарта. Перенос действующей legacy-конфигурации требует полной проверки контроля писателей и восстановления, описанной ниже.

В одиночном VLESS smoke дополнительные рестарты тестовой настройки Xray исчерпали systemd start limit. Первый отзыв вернул HTTP 502, Gate сохранил клиента, а Slave health корректно показал VLESS недоступным после остановки listener. Runner теперь применяет loopback fixture и включает диагностику за один рестарт Xray. Счётчик systemd сбрасывается один раз между подготовкой fixture и проверкой реального CRUD. Повтор одиночного прогона подтвердил выдачу двух рабочих профилей, отказ отозванному профилю, продолжение трафика по второму профилю и `RUNNER_EXIT=0`.

## Локальные изменения Server Gate

Добавлен HTTP auth hook с фиксированным loopback URL и сохранением неизвестных полей Hysteria YAML; повторное применение не заменяет hook паролем. В Gate добавлены VLESS client CRUD, отдельные UUID, сохранение существующих клиентов и полей, проверка кандидата командой Xray до атомарной замены и восстановление прежнего файла при ошибке restart; старые клиенты без имени сохраняются, но не доступны по имени. Локальные race-тесты и HTTP contract тесты прошли с заглушками Xray/systemctl; проверка реальным Xray и полностью сквозной lifecycle остаются открытыми.

До переключения bootstrap нужны релиз совместимого Gate, миграция Slave VLESS store на Gate API с безопасным импортом старой dedicated конфигурации и верифицируемые установочные артефакты: существующие Gate installers скачивают исполняемый код без закреплённого digest.

Локально Gate предоставляет read-only оценку legacy VLESS: фиксированный источник, хеши, число клиентов и обезличенные причины конфликтов, проверка кандидата Xray и обнаружение изменения исходника. Существующая конфигурация Gate и неподдерживаемые поля консервативно блокируют оценку; commit возвращает 503 и ничего не меняет, поскольку отсутствуют надёжное исключение legacy writer и журнал восстановления после прерывания. Идентификатор оценки не является исполняемым планом, срок хранения и повторный commit не реализованы.

Повторный аудит commit (до реализации общего sidecar lock): legacy Slave и Gate использовали независимые process-local mutex, устойчивый журнал и startup recovery отсутствовали; остановка Xray не исключала записи Slave. Commit оставлен fail-closed. Добавлены проверки отказа и отмены Xray, создания Gate-конфигурации во время оценки, конкурентных commit и повторного запуска HTTP-сервера; миграция и системные службы в тестах не переключаются.

Обновление этапа fencing: новый legacy Slave сериализует CRUD, fence и отмену
через общий с Gate sidecar `flock`; Gate prepare требует matching durable
marker. `POST /api/v1/vless/legacy/fence/cancel` с ожидаемым SHA-256 снимает
только matching marker под тем же lock, после проверки исходной конфигурации и
отсутствия `<config>.migration-journal`, синхронизируя каталог после удаления.
Проверены временные файлы, конфликт digest/journal/активного writer, повтор
после рестарта и возобновление CRUD. У старых бинарников общего lock нет;
валидный marker не доказывает остановку неизвестных writers. Gate commit всё
ещё 503 и выключен; эта реализация не выполняет и не разрешает живую миграцию.

## Пошаговое выполнение и приёмка

Используй [контракт Gate](../operations/server-gate-client-contract.md). Код Avari Keys находится в `apps/backend/internal/{hysteria,vless,slave}/`, внешний API и конфигурация — в соседнем репозитории Server Gate, прежде всего в `internal/service/`, `internal/transport/http/` и `api/openapi.yaml`. Выполняй два этапа отдельными изменениями: приёмку новых нод и перенос существующих клиентов.

1. Подготовь стенд с совместимыми Gate и Slave через TASK-099. Проверь Gate capabilities и контракт из TASK-106. Для Hysteria через Master создай два ключа, сними только результаты подключений к Hysteria по TLS, отзови один ключ штатным API и установи новые сессии обоих клиентов. Отозванный ключ должен перестать проходить auth hook, второй должен продолжить работать. Проверь, что повторное применение Gate-конфигурации сохраняет hook и параметры TLS.
2. На чистой VLESS-ноде создай через Master два ключа, проверь разные UUID без вывода их значений, валидацию и запуск реального Xray и успешное соединение каждого клиента. Повтори проверку после рестарта, отзови один ключ и проверь новые соединения обоих. На старой ноде только проверь выбор `legacy`; явный `gate` при существующем legacy-файле должен завершаться отказом. Наличие слушающего порта и ответы CRUD не заменяют подключения клиентов.
3. Для миграции сначала реализуй и проверь отдельный механизм остановки записей: legacy Slave прекращает изменяющие операции и дожидается уже запущенных, Gate блокирует CRUD и повторное применение конфигурации. Сделай режим остановки записей устойчивым к рестарту либо используй проверяемый операторский механизм изоляции всех писателей. Старые бинарники, неподконтрольные писатели и неоднозначное состояние блокируют миграцию. Повтори проверку хешей источника и назначения уже под этой защитой.
4. До включения `commit` добавь долговечные root-only резервные копии обеих конфигураций и журнал этапов. Запиши исходное состояние до изменений, синхронизируй файлы и каталоги на диске, сохраняй переходы между этапами. При старте Gate восстановление должно завершаться до разрешения CRUD. Проверяй Xray до переключения; после переключения подтверждай фактический listener и успешный запуск. При ошибке восстанови обе конфигурации и прежнюю службу. Повтор с тем же `plan_id` возвращает сохранённый результат либо безопасно продолжает восстановление. Устаревший план даёт 409 без изменений.
5. Проверь на синтетической конфигурации сохранение UUID, flow, пользователей без имени, публичного Reality-ключа, short ID, SNI и порта. Покрой конфликт и изменение конфигурации после `prepare`, конкурентный CRUD, отказ записи, прерывание процесса на каждом этапе, повторный запуск и отказ восстановления службы. Повтори на изолированном Linux с реальным Xray. Пока отсутствует подтверждение этих сценариев, оставь `commit_available: false`, HTTP 503 для commit и старый backend. Само переключение действующих нод выполняется после отдельной стендовой приёмки.

Дополнительный внутренний этап будущего recovery (не часть публичного `prepare`
или `commit`): под shared `flock` снова сверить SHA-256 legacy и Gate файлов,
создать durable `<legacy-config>.migration-journal` со стадией `intent` до
записи backups/любых конфигурационных изменений, затем создать root-only копии
обоих синтетических файлов, сверить копии и fsync-ить файлы и каталоги; лишь
после этого отметить journal как `prepared`. При частичной записи сохранять
intent и доступную копию для fail-closed анализа. Это внутренний тестируемый
этап: он не подключён к публичной миграции и ничего не переключает.

Gate проверяет startup recovery до запуска HTTP и повторяет проверку под тем же
lock перед каждым VLESS mutating operation; при ошибке оставляет API доступным
для read-only диагностики, но блокирует VLESS изменения. Отсутствие journal без orphan artifacts
разрешает CRUD; полностью проверенные `intent`/`prepared` без побочных эффектов
переходят в `recovered_noop` с сохранением journal и backups и разрешают CRUD.
Повреждённые/неизвестные фазы, частичные копии, неожиданные временные файлы,
несовпадающие hash/ownership и занятый lock блокируют запись, но оставляют
read-only диагностику. `recovered_noop` при рестарте повторно проверяет legacy
source и обе копии; hash Gate config может измениться после разрешённого CRUD.
Изменения живых файлов и сервисов в проверках не выполняются.

Проверенный terminal `recovered_noop` можно снять с активного journal локальной
root-командой Gate `vless-recovery-archive`, указав plan ID и ожидаемые SHA-256
legacy/Gate. Под общим lock она сохраняет archive receipt через durable hard-link,
удаляет только активное имя journal и сохраняет обе резервные копии; повтор
идемпотентен с теми же identity/digest, а конфликт/частичная операция остаются
fail-closed. После этого Slave fence можно отдельно отменить штатным endpoint.
Receipt и marker не доказывают остановку старых writers: перед отменой fence
оператор независимо подтверждает quiesce/обновление всех писателей. Публичный
commit и переключение служб по-прежнему отключены.

Дополнительно тестируется только внутренний переход уже подготовленного
synthetic journal через injected fake service runner. Он повторно проверяет
fence, digest обеих конфигураций и обе копии; до остановки прежней службы
проверяет candidate Xray и сохранение UUID/flow, Reality key, SNI/dest/short IDs.
Журнал фиксирует состояния до/после каждого действия. При ошибке запуска или
listener он восстанавливает Gate backup, запускает прежнюю службу и проверяет
её listener; `switch_complete`/`rolled_back` не трактуются как `recovered_noop`
и остаются fail-closed для startup CRUD. Production runner не подключён,
публичный commit остаётся 503.

Тестовый recovery под fd-lock подтверждает terminal `switch_complete` по итоговому
hash, плану, профилям и snapshot активного Gate listener/неактивного legacy;
`rolled_back` проверяет исходные digest и старый listener. In-flight rollback
допустим только при дополнительном подтверждении контроля writers через injected
runner, проверенных source/fence/backups и точном hash исходного либо candidate
Gate файла. Один валидный marker не служит доказательством контроля. Настоящий
Linux acceptance остаётся заблокирован до production-независимого quiesce всех
legacy writers, безопасной проверки двух units/listeners и SIGKILL fault tests;
текущий внутренний fake не запускает real unit и не является миграционным API.

Opt-in disposable VM runner: `deploy/systemd/check_vless_migration_recovery_vm.sh`
and `deploy/systemd/run_vless_migration_recovery_vm.sh`. It uses read-only
`/tmp/avari-ubuntu-base.Hkb98H/ubuntu-noble-arm64.qcow2`
(SHA-256 `50e24e1fb79e89116e939d90aa7738f7af48c442fa1bc2510131e0b39c50348e`)
and the official Xray-core `v26.10.31` release asset
`Xray-linux-arm64-v8a.zip` (SHA-256
`1811c8f1da0c3b6dc707ebaf1c8390e987ba39859a8f0a7aadd8526157f2ec8d`). The
disposable Ubuntu ARM64 runner now covers SIGKILL after `after_gate_install`,
after stopping old Xray and before config write, after starting new Xray and
before listener confirmation, and after stopping new Xray during interrupted
rollback. Each case checks journal phase, expected source/Gate SHA-256, both
transient unit states, listener ownership, durable rollback to both original
digests and the old listener, and fail-closed public mutations. It uses only
temporary configs, a temporary qcow2 overlay and ISOs; no host systemd or
working node is accessed. This proves the exercised adapter/fixture only:
production writer-control evidence proving every legacy production writer is
quiesced is still absent, as is the start/listener failure matrix; public commit
stays disabled.

Disposable VM writer-control proof is deliberately narrower than a production
quiesce claim. Its trust boundary is the fresh test VM and the exact declared
transient-unit inventory created by that fixture: the cooperative writer
publishes a mode-0600 capability tied to protocol, unit, plan ID and source
SHA-256, exercises the shared lock, honors the durable fence, and is stopped
under `KillMode=control-group`, runtime-masked, verified inactive, and denied a
restart attempt. A separate legacy-v0 fixture has no capability and continues
writing its synthetic activity file past the fence; including it in the writer
inventory rejects the control proof before any service/config transition. Unit
absence snapshots are refusal checks for a small known list only and never
establish that every root writer has been found. This VM result does not prove
production writer inventory completeness or old-binary fencing; absent that
independent proof, public migration remains disabled (HTTP 503).

**Проверки:** `(cd apps/backend && go test -race ./internal/hysteria ./internal/vless ./internal/slave ./internal/master)`, `go test -race ./...` в Server Gate. Если изменились маршруты или схемы, проверь OpenAPI и перегенерируй клиент по инструкции Gate. В отчёте укажи версии компонентов, исходы подключений, исходы восстановления и какие этапы миграции ещё блокируют commit. Конфигурации с ключами, UUID и токенами храни только на стенде.
