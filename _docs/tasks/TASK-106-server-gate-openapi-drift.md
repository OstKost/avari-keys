# TASK-106: Синхронизировать OpenAPI Server Gate v1.0.0 с runtime routes

## Цели и скоуп

Обеспечить один проверяемый API-контракт для автоматизированной установки протоколов через Avari Server Gate. Интеграция bootstrap не должна зависеть от неполной OpenAPI-спецификации.

## Затронутые модули и файлы

- Внешний репозиторий `OstKost/avari-server-gate`: `api/openapi.yaml`, `internal/transport/http/server.go`, HTTP contract tests.
- `deploy/cluster-ctl/internal/bootstrap/`: клиент и конфигурация протокольного provisioning после публикации согласованного контракта.

## Контракты API и структуры данных

- OpenAPI документирует фактические методы, пути, схемы запросов/ответов и ошибки runtime router для Mieru, Hysteria 2, AmneziaWG и VLESS.
- Любой новый или удалённый route проверяется на соответствие OpenAPI автоматическим contract test.
- Bearer token остаётся в `/etc/avari-server-gate/token`, API слушает только `127.0.0.1:9081/v1`.

## Шаги воспроизведения

1. Открыть release `v1.0.0` файл `internal/transport/http/server.go` и перечислить зарегистрированные `/v1/hysteria/*`, `/v1/amneziawg/*`, `/v1/vless/*` routes.
2. Сравнить список с `api/openapi.yaml`.
3. Сгенерировать API client только из OpenAPI и проверить, доступны ли перечисленные runtime операции.

## Ожидаемое и фактическое поведение

- Ожидается: OpenAPI содержит все маршруты протокольной установки, конфигурации, состояния, сервиса и smoke-client операций.
- Фактически: runtime router v1.0.0 регистрирует Hysteria 2, AmneziaWG и VLESS endpoints; OpenAPI описывает только `/status`, `/installation`, Mieru config/users/service/logs и экспорт профиля.

## Критерии готовности

- [ ] OpenAPI описывает полный набор опубликованных runtime routes и их схемы.
- [x] Contract test сравнивает router и OpenAPI operations и падает при drift.
- [x] Из OpenAPI генерируется клиент, успешно вызывающий status/config/service operations без вывода секретов.
- [x] Ограничения client lifecycle для Hysteria 2 и VLESS согласованы с TASK-104 и явно отражены в контракте.
- [x] Smoke-проверка проходит на чистой Ubuntu 24 через Server Gate API.

## Результаты проверки

Сверены `internal/transport/http/server.go`, `internal/transport/http/handlers.go`, `api/openapi.yaml` и `README.md` релиза v1.0.0; несовпадение подтвердилось при настройке S2 через опубликованные runtime routes. Внешний репозиторий не изменялся. Задача остаётся открытой до синхронизации спецификации и contract test.

Локально в Server Gate добавлены отсутствующие маршруты в OpenAPI и тест соответствия method/path router, общей bearer-аутентификации и наличия 401; для VLESS client profile задана схема. Полное уточнение схем остальных операций и кодов ошибок, генерация и проверка клиента и Ubuntu smoke остаются открытыми.

Схемы ответов Hysteria, AWG, VLESS и export bundle уточнены по runtime DTO; status теперь включает все протоколы. Контрактные тесты сравнивают маршруты, bearer/401, связи ответов со схемами, наличие полей и типы Go DTO, проверяют ссылки и ключевые 404. Генерация клиента из OpenAPI и чистый Ubuntu smoke пока не выполнены.

Клиент сгенерирован локально oapi-codegen v2.5.1 из OpenAPI, генерация воспроизводима через go generate; локальный тест вызывает через него status, config и service на тестовом Gate с bearer token. Новая версия Gate не опубликована; полная проверка сгенерированного клиента на развёрнутом Linux и проверка всех комбинаций ошибок остаются открытыми.

Перепроверено 2026-12-13 на исходниках опубликованного тега Gate v1.1.0, commit `808723f58cc93c9ed345919edd47a3ec126bf35a`. В отдельной распакованной копии `go generate ./internal/gateclient` воспроизвёл `client.gen.go` байт в байт. `go test -race ./...` и тесты маршрутов, схем, ссылок, ответов, generated client и закрытого VLESS commit прошли. Сгенерированный клиент получил HTTP 200 для `GET /v1/status`, `GET /v1/config` и `POST /v1/service` на тестовом Gate. Полная матрица схем ошибок для каждой операции отдельно не подтверждалась.

На чистой Ubuntu 24.04.5 amd64 smoke Mieru с выпущенным Gate v1.1.0 подтвердил `POST /v1/installation` и запуск через текущий Python provisioner. Во втором изолированном overlay Linux amd64 программа на сгенерированном Go-клиенте прочитала токен из root-only файла, вызвала `GET /v1/status`, `GET /v1/config` и остановила работавший Mita через `POST /v1/service`. Клиент получил HTTP 200 и разобрал типизированный JSON для всех трёх операций. В отчёт выведены коды и результат декодирования. Listener и Slave health подтвердили остановку. Подробности стенда в [TASK-100](./TASK-100-slave-protocol-health-false-positive.md).
