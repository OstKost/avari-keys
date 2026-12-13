# TASK-116 — Совместимость REALITY: версия Xray и target/SNI

Приоритет P1. Статус In Progress.

2026-12-07 ключ VLESS создавался через Master успешно, но ни один клиент не
подключался: Avari Gate (sing-box 1.14.3), Avari Gate Android и Shadowrocket
показывали ошибку проверки/подключения, а `xray`-клиент той же версии, что и
сервер, работал. Причина оказалась в двух независимых слоях.

1. **Версия Xray на сервере.** Официальный installer поставил Xray 26.11.9.
   Начиная с 26.9.8 REALITY-сервер требует в ClientHello key share
   `X25519MLKEM768`. sing-box (и mihomo/Shadowrocket на старых сборках) удаляет
   этот key share, поэтому сервер молча уходит в fallback на `dest`, а клиент
   получает `reality verification failed`. Xray-клиент 26.11.9 работает, чем и
   маскировал проблему при серверной проверке.
2. **Target/SNI REALITY.** После отката на Xray 26.6.27 цель
   `www.microsoft.com:443` перестала проходить аутентификацию
   (`authentication failed or validation criteria not met`) даже с Xray-клиентом.
   С целью `www.apple.com:443` тот же сервер и тот же ключ работают с sing-box
   1.14.3 и Xray 26.6.27.

Ручное исправление на узле: Xray откатан на 26.6.27 (бэкап
`/root/xray.v26.11.9.*.bak`), в `/etc/xray/config.json` и `_vless_meta`
заменены `dest`/`serverNames`/`sni` на `www.apple.com`, Xray перезапущен.
Проверено: sing-box 1.14.3 с ключом пользователя выходит через узел, Slave
`/health` сообщает `vless_available: true`. Поскольку SNI входит в профиль,
ранее импортированные ключи нужно добавить в клиент заново (UUID и ключи
Reality не меняются).

## Скоуп и контракты

- Server Gate (внешний `OstKost/avari-server-gate`): не устанавливать
  «последний» Xray вслепую. Хранить проверенную совместимую версию (сейчас
  ориентир — 26.6.27; верхняя граница ниже 26.9.8) и target/SNI, проверенный
  против bundled-клиента. После установки/применения конфигурации выполнять
  реальный handshake-пробник встроенным ядром клиента, а не только
  `xray run -test`.
- `cluster-ctl`: doctor/`--check` сверяет версию Xray с разрешённым диапазоном,
  фактический `dest`/`serverNames` и результат handshake; при несовместимости
  завершается ненулевым кодом и печатает этап без секретов. Обновление Xray —
  отдельная идемпотентная процедура с бэкапом бинарника и конфига.
- Master/Slave: причина `503`/недоступности VLESS различает
  `xray_version_incompatible`, `reality_target_incompatible` и сетевые причины.
- Avari Gate (внешний `OstKost/avari-gate-core`): обновить bundled sing-box до
  версии с `X25519MLKEM768` (1.14.5+; проверить 1.14.6 из-за регрессии с DPI в
  РФ) и добавить понятную ошибку вместо `reality verification failed`: сервер
  слишком новый, профиль устарел или target/SNI не совпадает. Android и desktop
  должны вести себя одинаково.
- Frontend и `mockClient.ts`: при смене SNI показывать, что профиль нужно
  добавить заново; не обещать «подключение в 1 клик» для устаревшего профиля.
  Автономный режим `make dev-ui-mock` сохраняется.
- Документация: матрица «сервер Xray × клиентское ядро», проверенные target
  (минимум `www.apple.com`, `www.sonic.com`), порядок отката, ротации target/SNI
  и повторного импорта ключей.

## Приёмка

- [ ] Чистая Ubuntu: Gate ставит Xray 26.6.27 (не latest) и target
  `www.apple.com`; создание/отзыв ключа VLESS через Master, затем реальное
  подключение sing-box 1.14.3, Xray-клиента и Shadowrocket/mihomo.
- [ ] Автоматическое обновление Xray до 26.9.8+ обнаруживается до выдачи ключа
  и не ломает рабочие профили.
- [ ] Несовместимый target/SNI обнаруживается handshake-пробником; Gate не
  сообщает `configured: true` при нерабочем handshake.
- [ ] Смена SNI не меняет UUID/Reality-ключи; старые профили явно помечаются
  как требующие повторного импорта.
- [ ] Avari Gate desktop и Android с обновлённым ядром подключаются к серверу
  Xray 26.9.8+; на старом ядре показывается действие «обновите приложение /
  переимпортируйте профиль», а не только `reality verification failed`.
- [ ] `go test -race` затронутых пакетов, `make check-ci`; секреты, UUID и
  приватные адреса не попадают в ответы, журналы и отчёты.

## Риски и долгосрочное решение

- Xray 26.6.27 не содержит исправлений REALITY из 26.9.x (включая утечку
  памяти). Это временный компромисс ради совместимости.
- Долгосрочно: обновить клиентские ядра Avari Gate до sing-box с поддержкой
  `X25519MLKEM768` (1.14.5+; учитывать регрессию с DPI в РФ, проверять 1.14.6)
  и только после этого возвращать сервер на Xray 26.9.8+.
- При смене target/SNI профили в клиентах нужно переимпортировать; это должно
  быть отражено в UI и поддержке.

## Затронутые модули

- Внешний `OstKost/avari-server-gate`: `internal/service/vless.go`,
  `internal/service/vless_clients.go`, installer/version pinning, OpenAPI.
- Внешний `OstKost/avari-gate-core`: `core/`/bundled sing-box, Android и
  desktop-диагностика, тексты ошибок импорта.
- `deploy/cluster-ctl/internal/bootstrap/`, `internal/probe/` (doctor).
- `apps/backend/internal/master/handlers_keys.go`,
  `apps/backend/internal/slave/server.go`, `apps/backend/internal/vless/`.
- `apps/frontend/src/api/client.ts`, `mockClient.ts`, страница ключа/узла.
- `_docs/operations/server-gate-client-contract.md`, `_docs/TASKS.md`.

## Результат локальной реализации

`cluster-ctl --doctor` проверяет интервал Xray из этой задачи по версии
запущенного процесса и сверяет VLESS REALITY target и SNI с конфигурацией
Gate. Прогоны Go проверяют граничную несовместимую версию и отсутствие
необходимого правила UFW. В интерфейсе актуального VLESS-профиля есть
инструкция повторного импорта при смене SNI. Ожидаемые значения и схема
проверки описаны в [runbook](../operations/vless-and-ssh-diagnostics.md).

Остаются настоящий REALITY handshake с матрицей клиентских ядер, источник
проверенного результата для Master/Slave и изменение политики версий и
target в Server Gate. Распознавание уже импортированных устаревших
профилей требует сигнала от клиентских приложений. Внешние репозитории
Gate и Avari Gate остаются отдельными задачами реализации.
