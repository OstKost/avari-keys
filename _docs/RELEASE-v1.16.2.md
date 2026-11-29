# Релиз v1.16.2

## Патч-релиз: Повышение устойчивости SlaveClient к транспортным сбоям (io.EOF, net.Error)

Релиз **v1.16.2** устраняет пограничное поведение в механизме автоматического переключения SlaveClient на резервный узел ([TASK-095](./tasks/TASK-095-slave-client-universal-fallback-and-s1-routing.md)):

- **Расширение критериев сетевого сбоя (`isTransportFailure`)**:
  - Ранее fallback срабатывал только на `*net.OpError` и `context.DeadlineExceeded`. При разрыве keep-alive соединений закрывшимся сервером HTTP-клиент Go возвращал `*url.Error` с внутренней ошибкой `io.EOF` или `net.Error`, что могло не распознаваться как транспортный сбой.
  - В хелпер `isTransportFailure` добавлена строгая обработка `io.EOF`, `io.ErrUnexpectedEOF`, а также интерфейса `net.Error` (включая таймауты и сетевые сбросы).
  - Прикладные ошибки Slave API (HTTP 4xx / 5xx) по-прежнему изолированы и не вызывают ошибочных переключений на резерв.

---

### 🛡️ Верификация

- `apps/backend` — 100% PASS (все тесты `internal/client`, юнит- и контракт-тесты с флагом `-race`, 20 стресс-прогонов без ошибок).
- `apps/frontend` — сборка и линтинг без замечаний.
- `scripts/check_private_inventory.py` — проверка Zero-Leakage пройдена.
