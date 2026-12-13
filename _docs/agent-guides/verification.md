# Разработка и проверки

## Локальные проверки

Обязательные условия и момент полного прогона описаны в [AGENTS.md](../../AGENTS.md). Запускай `make check-ci` из корня. Цель в [Makefile](../../Makefile) объединяет проверки ниже. Для локализации сбоя их можно запустить по отдельности.

- `make test` — Go-тесты бэкенда и `cluster-ctl` с `-race`.
- `make lint` — статический анализ по правилам Makefile.
- `make build-linux` — сборка Master и Slave с `CGO_ENABLED=0` под Linux `amd64` и `arm64`.
- `make build-frontend` — проверка TypeScript и production-сборка SPA.
- `python3 scripts/check_private_inventory.py` — проверка на утечки приватного инвентаря. Сканирование содержимого требует переданного инвентаря. Укажи в результате, если оно было пропущено.

## GitHub Actions

1. Сверь событие и ветку или тег с триггерами [CI/CD Pipeline](../../.github/workflows/ci-cd.yml). Для push найди запуск через `gh run list --workflow ci-cd.yml --event push --commit SHA` и сверь ref. Для PR проверь его текущий head SHA и запуски через `gh pr checks`.
2. Дождись завершения нужного запуска командой `gh run watch RUN_ID --exit-status`. Если ожидаемый запуск пока отсутствует, дождись появления. Для ветки без push-триггера проверь CI связанного PR, если он открыт, и явно укажи отсутствие запуска, если CI не был запланирован.
3. При сбое изучи `gh run view RUN_ID --log-failed`. Устрани причину в рамках задачи и проверь новую ревизию. При временной ошибке допустим повтор запуска. Для выпуска следуй процедуре [release](../../.agents/skills/release/SKILL.md).

## Локальная разработка

- `make dev-ui-mock` запускает автономный UI на `localhost:3000`.
- `make dev-ui` запускает UI с прокси к Master API на порту `8080`.
- `make dev-master` запускает Master API на порту `8080` с локальным входом `Forve` / `admin`.
- `make dev-slave-mock` запускает Slave на порту `8081` с Mock Runner.
