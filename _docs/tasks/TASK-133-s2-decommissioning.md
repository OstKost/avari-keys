# TASK-133 — Пометка S2 Fin как выводимого из эксплуатации

## Цель
Пометить узел `S2 - FIN` (`#2`) как выводимый из эксплуатации, скрыть его из
интерфейса и уведомлений, убрать `awg3` из выходов каскада S0.

## Изменения
- Добавить поле `is_decommissioning` в `nodes`, модели API, mock и админ-интерфейс.
- Запрещать включение узла, пока с него не снята отметка о выводе из эксплуатации.
- Показывать в админке отдельный бейдж «Выводится из эксплуатации».
- Отключить `#2` в production-БД, убрать `awg3` из `/etc/avari-keys/egress.json`
  на S0 и обновить failover-приоритет каскада `#1` на `awg1, awg2`.

## Проверка
- [x] `make check-ci`
- [x] `#2` отсутствует в публичном `/api/v1/nodes` и не участвует в мониторинге.
- [x] Admin API возвращает `#2` с `is_active=false`, `is_decommissioning=true`.
- [x] Egress S0 не содержит `awg3`; резервные копии БД и конфигурации сохранены.
- [x] Production: `#2` — `is_active=false`, `is_decommissioning=true`; публичный список
  содержит только `#1`, `#3`, `#4`; egress S0 — `awg1`, `awg2`.
  Резервные копии: `/opt/avari-keys/data/avari-master.db.bak-20261221-s2-decommission`
  и `/etc/avari-keys/egress.json.bak-20261221-disable-s2`.
