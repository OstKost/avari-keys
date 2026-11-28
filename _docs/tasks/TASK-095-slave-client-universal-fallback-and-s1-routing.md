# TASK-095 — Баг-репорт: Универсальный fallback в SlaveClient, ликвидация ложноположительного HealthCheck и аварийная маршрутизация нод (S1/S4) при блокировках ТСПУ

Целевой релиз — **v1.14.0** / **v1.15.0**.

## 1. Описание инцидента и симптомы

### Симптомы
1. **Сбой создания ключей**: При попытке выпустить конфигурацию AmneziaWG (AWG) на прямом сервере `S1` (`Прямой S1 - DEU`) процесс завершался ошибкой:
   ```
   failed to create client on slave node: request failed: context deadline exceeded
   ```
2. **Ложноположительный статус доступности**: В панели администратора и на пользовательских экранах сервер `S1` отображался как полностью исправный (зелёный индикатор «В сети», актуальное время опроса, RTT ~35 мс). Это вводило в заблуждение пользователей и администраторов, маскируя полную неработоспособность создания и управления ключами.
3. **Застревание очереди алертов**: На основном узле `M0` зависшие HTTP-соединения и блокировки UDP-пакетов приводили к задержкам отправки сервисных уведомлений.

---

## 2. Корневой анализ причин (Root Cause Analysis)

Сбой произошел в результате наложения 4 независимых архитектурных и сетевых факторов:

1. **Блокировка транспортного порта ТСПУ / ISP**:
   - Основной оверлейный AmneziaWG-туннель `awg0` между сервером Master (`M0`, хостинг в РФ) и Slave (`S1`, зарубежная нода) работал через стандартный UDP-порт 443.
   - Провайдер / ТСПУ заблокировал исходящий UDP 443 (а также прямой TCP 80/443) между IP-адресами узлов. В результате сессия `awg0` зависла (последний handshake > 29 часов назад), пакеты в туннель уходили с нулевым приемом (`TX > 0, RX = 0`).
2. **Изолированный fallback в HealthCheck (TASK-091)**:
   - В рамках предыдущей задачи TASK-091 для ноды `S1` был настроен резервный HTTP-клиент (`c.backup`) через прокси-ноду `S4` с привязкой к внешнему сетевому интерфейсу Master.
   - Однако логика переключения на `c.backup` была реализована **исключительно** внутри метода `CheckHealth(ctx)`. Все остальные методы `SlaveClient` (`CreateClient`, `GetClient`, `DeleteClient`, `GetStats`, `Restart`, `ApplyFirewall` и др.) продолжали слать запросы строго по первичному адресу `http://172.16.x.x:8081` через мертвый интерфейс `awg0`.
   - В результате `CheckHealth` успешно отвечал через резерв (`ViaBackup = true`), но `CreateClient` падал по таймауту.
3. **Неполный маршрут в Caddyfile резервного узла (S4)**:
   - На проксирующем узле `S4` в конфигурации Caddy присутствовало точечное правило:
     ```caddyfile
     route /_avari_s1/health {
         reverse_proxy https://s1.example.com
     }
     ```
   - Запросы к `/api/v1/clients`, `/api/v1/clients/*`, `/api/v1/restart` и остальным эндпоинтам возвращали HTTP 404, делая резервный маршрут принципиально непригодным для создания ключей.
4. **Маршрутизация резервного пути на Master (M0)**:
   - Поскольку IP-адрес узла `S4` входил в диапазон `AllowedIPs` оверлейного интерфейса `awg0`, запросы к `https://s4.example.com` без явной привязки к интерфейсу локальной сети (`enp1s0`) захватывались зависшим туннелем `awg0`, что также приводило к таймаутам.

---

## 3. Инфраструктурное устранение (Hotfix & Routing)

### 3.1. Восстановление туннеля M0 <-> S1 на альтернативном порту
- На ноде `S1` в фаерволе и таблице NAT настроен редирект с нефильтруемого UDP-порта 51820 на порт 443 сервиса AmneziaWG:
  ```bash
  iptables -t nat -A PREROUTING -p udp --dport 51820 -j REDIRECT --to-ports 443
  ```
  Правило сохранено в хуках `PostUp` / `PostDown` конфигурации `/etc/amnezia/amneziawg/awg0.conf`.
- На узле `M0` в файле `/etc/amnezia/amneziawg/awg0.conf` для пира `S1` изменен эндпоинт на порт 51820.
- После перезапуска службы `awg-quick@awg0` handshake восстановился немедленно (задержка 37 мс, 0% потерь). Прямой вызов `http://172.16.x.x:8081/api/v1/clients` стал возвращать HTTP 200.

### 3.2. Универсальное обратное проксирование на резервном узле S4
- На узле `S4` точечный `route /_avari_s1/health` заменен на универсальный префиксный маршрутизатор:
  ```caddyfile
  @master_ip {
      remote_ip 192.0.2.10 # IP узла Master M0
  }
  handle_path /_avari_s1/* {
      reverse_proxy @master_ip https://s1.example.com {
          header_up Host s1.example.com
      }
  }
  ```
- Использование директивы `handle_path` автоматически отсекает префикс `/_avari_s1/`, перенаправляя путь запроса (например, `/api/v1/clients`) на защищенный публичный порт Slave API `S1`.
- Проверена сквозная работоспособность с Master через команду `curl --interface enp1s0 https://s4.example.com/_avari_s1/health` и `POST /api/v1/clients` — оба запроса успешно отрабатывают через резерв.

---

## 4. Программное решение (SlaveClient Universal Fallback)

### 4.1. Generic-хелперы в `internal/client/slave_client.go`
Вместо точечных правок отдельных методов реализованы типобезопасные функции высшего порядка `executeWithFallback[T any]` и `executeVoidWithFallback`:

```go
func executeWithFallback[T any](c *SlaveClient, ctx context.Context, customTimeout time.Duration, op func(target *SlaveClient, reqCtx context.Context) (T, error)) (T, error) {
	if c.backup == nil {
		return op(c, ctx)
	}

	timeout := customTimeout
	if timeout <= 0 {
		timeout = sharedHTTPClient.Timeout
	}
	if d, ok := ctx.Deadline(); ok {
		if remaining := time.Until(d); remaining < timeout {
			timeout = remaining
		}
	}
	ctxWithTimeout, finish := context.WithTimeout(ctx, timeout)
	defer finish()

	deadline, _ := ctxWithTimeout.Deadline()
	budget := time.Until(deadline)
	primaryCtx, cancel := context.WithTimeout(ctxWithTimeout, budget/2)
	result, err := op(c, primaryCtx)
	cancel()

	var networkErr *net.OpError
	if ctxWithTimeout.Err() == nil && (errors.Is(err, context.DeadlineExceeded) || errors.As(err, &networkErr)) {
		return op(c.backup, ctxWithTimeout)
	}
	return result, err
}
```

### 4.2. Ключевые архитектурные свойства хелпера
1. **Справедливое разделение бюджета времени**: При наличии резерва половина тайм-аута (`budget / 2`) выделяется на основной путь. Если основной путь недоступен из-за транспортного сбоя, оставшееся время передается на резервный канал.
2. **Строгая селекция ошибок (Защита от дублирования)**:
   - Fallback инициируется **только** при транспортных сбоях (`*net.OpError`, `context.DeadlineExceeded`, разрыв соединения, отказ DNS/маршрутизации).
   - При получении HTTP-статусов ответа сервера (например, 400 Bad Request, 401 Unauthorized, 403 Forbidden, 404 Not Found, 409 Conflict, 500 Internal Error) повторный запрос на резерв **НЕ отправляется**, так как целевой сервер уже обработал запрос. Это исключает дублирование создания ключей и гонки состояний.
3. **Полный охват контракта Slave API**:
   Все методы переведены на вызов через fallback:
   - `CheckHealth` (с выставлением флага `ViaBackup = true`)
   - `CreateClient`
   - `GetClient`
   - `DeleteClient`
   - `GetStats`
   - `Restart`
   - `Backup` / `Restore`
   - `GetCascadeEgress` / `SwitchCascadeEgress` / `RestartCascadeEgress`
   - `NetworkProbes`
   - `ApplyFirewall` / `ApplyFirewallBlocklist` / `GetFirewallStatus`

---

## 5. Тестирование и верификация

1. **Модульные тесты (`apps/backend/internal/client/routes_test.go`)**:
   - `TestHealthUsesBackupOnlyOnTransportFailure`: проверка резервного опроса здоровья и блокировки fallback при HTTP 403.
   - `TestCreateClientUsesBackupOnlyOnTransportFailure`: проверка создания клиента через резерв при отказе первичного транспорта и отсутствие повтора при HTTP 400.
   - `TestOperationsUseBackupOnTransportFailure`: проверка методов `GetClient`, `DeleteClient` и `Restart` через резервный канал.
   - Результат: `PASS` с детектором гонок (`-race`).
2. **Сквозное тестирование бэкенда**:
   - `cd apps/backend && go test -v -race ./...` — все тесты пройдены успешно.
3. **Zero-CGo кросс-компиляция**:
   - `make build-linux` — успешная сборка статических бинарников для `amd64` и `arm64`.
4. **Сборка фронтенда**:
   - `cd apps/frontend && npm run build` — `vite v5.4.21` завершена без ошибок, размер чанков оптимизирован.
5. **Zero-Leakage Invariant**:
   - Запуск `python3 scripts/check_private_inventory.py` подтвердил отсутствие приватных IP-адресов инфраструктуры в репозитории.
