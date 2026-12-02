# Проверка обновлений Slave

Slave сохраняет режим в `/etc/avari-keys/update-mode.json`; при отсутствии
файла режим `off`. Для `notify` необходимо передать процессу Slave
`UPDATE_MASTER_URL` (HTTPS с доверенным сертификатом) и `UPDATE_NODE_ID`
(числовой ID этой ноды в Master), а также стабильный `SLAVE_API_KEY`, который
совпадает с ключом этой ноды в Master. TLS должен завершаться на доверенном
Master или его reverse proxy; токен и служебные адреса хранятся только в
приватной конфигурации. Не настроенный канал уведомлений приводит к ошибке
установки `notify` на Slave и отображается в результате рассылки Master.

Slave вызывает `POST /api/v1/update/notify` с `X-API-Key` и JSON-полями
`node_id`, `current_version`, `latest_version`. Master проверяет активную ноду
и её ключ, корректность версий и отправляет сообщение подписанным Telegram
администраторам. Если доставка невозможна, ответ содержит ошибку без секретов.

Режим `auto` доступен только на Linux amd64/arm64 и ставит asset той же
архитектуры; до атомарной замены проверяются адрес, размер и ELF-архитектура.
Release workflow внедряет версию из Git-тега; сборка без версии сообщает `dev`
и безопасно отказывает в сравнении версий до публикации настоящего релиза.
Существующий формат релиза не предоставляет проверку подписи или checksum,
поэтому подлинность содержимого зависит от безопасности GitHub Releases и TLS.
При ошибке запуска команды перезапуска прежний бинарник восстанавливается;
до замены записывается статус `pending` с целевой версией. После перезапуска
новый процесс переводит его в `confirmed`, только если его собственный
локальный `/health` отвечает ожидаемой версией; статус доступен в защищённом
`GET /api/v1/update/mode` и сохраняется в файле `update-mode.json.status`.
Если процесс не запустился, ошибся при подтверждении или запустилась старая
версия, статус остаётся `pending`: независимого watchdog с автоматическим
откатом и проверки последующей стабильности службы пока нет.
Старая версия с нерешённым `pending` не начинает повторную автоустановку;
после диагностики и восстановления оператор должен вручную разобраться с
состоянием до его сброса. Статус подтверждает ответ API в момент старта,
а не работоспособность VPN или последующую стабильность процесса.
Режим `auto` следует включать только после проверки release
pipeline и резервного восстановления. Рассылка режима выполняется при его
изменении на Master; повторное автоматическое согласование недоступных нод
после восстановления связи пока не реализовано.

Recovery запускается отдельной root-owned копией Slave из
`/usr/local/libexec/avari-update-recovery update-recover`; helper не совпадает с
бинарником `/usr/local/bin/avari-slave`, который заменяет updater. Unit задаёт
`AVARI_UPDATE_STATE_PATH=/etc/avari-keys/update-mode.json` и health URL
`http://127.0.0.1:8081/health`, что соответствует штатному `SLAVE_PORT=8081`.
Deploy отказывает при `pending`, включает recovery timer, проверяет его active,
проверяет executable helper и выполняет функциональный `update-recover`
preflight до создания readiness marker. Ошибка любого шага оставляет auto
закрытым; marker удаляется до подготовки. Проверка не выполняет ручную замену
бинарника при незавершённом update.

Для полной проверки systemd запускайте только внутри одноразовой Ubuntu 24.04
VM с systemd как PID 1 и root: `scripts/test_update_recovery_systemd_vm.sh`.
Для ARM64 VM без Go source/toolchain передайте локально собранные файлы:
`scripts/test_update_recovery_systemd_vm.sh --preflight OLD_ELF NEW_ELF`, затем
в VM после копирования: `scripts/test_update_recovery_systemd_vm.sh --binaries OLD_ELF NEW_ELF`.
Preflight проверяет исполняемый Linux ELF64/AArch64 и печатает SHA-256. В
`apps/backend` на Darwin соберите OLD и NEW разными output:

```sh
version_pkg=github.com/OstKost/avari-keys-mvp/apps/backend/internal/version
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -ldflags="-X ${version_pkg}.Version=v99.0.1" -o avari-slave-old ./cmd/slave
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -ldflags="-X ${version_pkg}.Version=v99.0.2" -o avari-slave-new ./cmd/slave
```
Runner создаёт уникальные временные unit names и порт, проверяет успешное
подтверждение новой сборки и сценарий с намеренно сломанным бинарником; recovery
helper запускается из отдельного пути, возвращает backup и должен получить
ожидаемую старую версию через loopback `/health`. Аварийный сценарий запускает
одноразовый короткий timer (без ручного `systemctl start` helper), ждёт его
`LastTriggerUSec`, persisted `failed` и точный `/health` с лимитом 75 секунд.
Сам helper повторяет loopback health-запросы до 45 секунд, пока не увидит точную
версию восстановленного Slave. `--help` безопасен вне VM.

Проверено 2026-12-02 в собственной disposable Ubuntu 24.04.5 ARM64 VM от
read-only base `ubuntu-noble-arm64.qcow2` (SHA-256
`50e24e1fb79e89116e939d90aa7738f7af48c442fa1bc2510131e0b39c50348e`). Команда
запуска smoke: `scripts/test_update_recovery_systemd_vm.sh --binaries OLD_ELF NEW_ELF`.
Результат: `PASS: new binary started and confirmed`; затем временный recovery
timer реально сработал, helper восстановил backup, persisted `failed` и
loopback health вернул старую версию `v99.0.2`. Во время прогона выявлен и
исправлен start-limit отказ systemd: recovery теперь делает `reset-failed`
перед restart восстановленной службы. Runner/build hashes и собственный overlay
сохранены в `/tmp/avari-update-ownvm.wFoSZQ/`; base не изменялся.
