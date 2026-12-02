# Private runtime configuration

Infrastructure addresses must not be committed, including screenshots and generated configuration. Examples use RFC 5737 and example.net/test only. Git history predates this policy and was intentionally not rewritten.

GitHub repository secrets: SSH_HOST, DEPLOY_NODE_INVENTORY, SSH_KNOWN_HOSTS, SSH_PRIVATE_KEY, NETWORK_PROBE_TARGETS (JSON), CASCADE_EGRESS_CONFIG (JSON), TELEGRAM_PROXY_SERVER, TELEGRAM_PROXY_SECRET, TELEGRAM_PROXY_PORT. SSH_USER and SSH_PORT are optional.

Master runtime uses NETWORK_PROBE_TARGETS and TELEGRAM_PROXY_* from systemd environment. The workflow supplies them through SSH stdin, never builds them into the frontend. S0 receives the same probe inventory and /etc/avari-keys/egress.json from deployment secrets; /etc/avari-keys/egress-client-subnet stores its private cascade subnet. These files are root-owned, mode 600. Run scripts/install_egress.sh on S0 after provisioning tunnels; it does not switch the active route.

Each slave requires NODE_DOMAIN or HYSTERIA_SERVER when Hysteria is enabled, with HYSTERIA_PORT as configured. Missing domains never fall back to another production node. Telegram proxies return an empty list until configured.

Before a release, scan tracked text and images against the private inventory. Do not upload production screenshots or runtime databases as GitHub artifacts. Endpoint values necessarily remain visible to authorized VPN clients and administrators.

SSH_JUMP_HOST optionally routes Slave deployments through an operator-configured reachable gateway using ProxyJump. The deployment key is authorized on the gateway and each target. A failed connection or inactive service fails the deployment; targets are never silently skipped.

Master accepts optional `SLAVE_ROUTES_JSON`, keyed by each node's existing API URL. Each entry can specify `interface` for the primary, `backup_url` for a separate HTTPS address of the same Slave, and `backup_interface` to bind that path to a different interface. Keep the actual map in the private Master environment. Interface binding is Linux-only and fails closed. All primary Slave API requests use the configured interface. Health checks try the backup on a network failure or timeout, within the caller's deadline, using the same API key and standard TLS verification. Mutations continue to use the primary and are never replayed to the backup.

Before rollout, verify the direct route for each affected node and provision the S1 backup with a certificate trusted by Master. Confirm the backup can reach the same Slave with the primary path unavailable and that the API key is accepted. Remove or restore the environment setting and restart Master to roll back routing configuration.

## Стабильные ID и проверка выкладки

`DEPLOY_NODE_INVENTORY` заменяет `SLAVE_HOSTS` в GitHub Actions. Это приватный JSON-массив активных логических узлов. Поле `id` совпадает с ID записи Master и `node_id` мониторинга. `ssh_host` задаёт физическую цель, `api_url` — штатный адрес из Master, `cascade` — признак каскадного API. Общий и премиум-инстансы имеют разные ID и могут разделять `ssh_host`. CI выкладывает бинарники один раз на физический хост, используя минимальный ID этой группы. Ручной деплой `slave-api` принимает `target_node_id`.

```json
[
  {"id": 11, "ssh_host": "cascade.example.net", "api_url": "https://standard.example.net", "cascade": true},
  {"id": 12, "ssh_host": "cascade.example.net", "api_url": "https://premium.example.net", "cascade": true},
  {"id": 13, "ssh_host": "exit.example.net", "api_url": "http://127.0.0.1:18083", "cascade": false}
]
```

Заполните `SSH_KNOWN_HOSTS` заранее сверенными записями OpenSSH для Master, Slave и jump host. Для нестандартного порта используйте формат `[хост]:порт`. Получите открытый ключ или SHA-256 отпечаток через консоль доверенного провайдера и сравните с ключом, полученным по сети. CI требует совпадения ключа до записи на целевой узел.

`PANEL_SMOKE_URL` — публичный HTTPS origin панели. `PANEL_SMOKE_USER` и `PANEL_SMOKE_PASSWORD` принадлежат выделенной активной административной учётной записи. Smoke проверяет список активных ID, адреса управления и egress обоих каскадов. На изолированном стенде с отдельной тестовой учётной записью выполните `python3 scripts/deploy_smoke.py staging-panel-write` с теми же переменными для стенда. Проверка меняет имя этой учётной записи и восстанавливает его в блоке завершения. При прерывании процесса или недоступности API во время восстановления верните имя по ID тестовой записи административным способом.

## Замена узла с сохранением ID

1. Сохраните текущие записи Master, карту транспорта, цели деплоя и мониторинга, файлы обоих каскадов, единицы systemd и бинарники затрагиваемых сервисов в приватном хранилище. Отметьте для каждого каскада соответствие стабильного ID выходного узла, интерфейса, ключа AWG peer и endpoint. Сверьте ключ SSH нового узла через доверенную консоль. Проверьте подключения к новому хосту и jump host с `StrictHostKeyChecking=yes` до изменения любой действующей конфигурации.
2. Подготовьте новый узел с loopback bind для каждого его Slave API. Прямой транспорт управления используйте через Caddy HTTPS с проверяемым сертификатом. Когда прямой HTTPS недоступен, закрепите отдельный SSH-forward для каждого API. На Master создайте постоянную unit с `After=network-online.target`, `Wants=network-online.target`, выделенным непривилегированным пользователем, `Restart=on-failure` и `RestartSec=5s`. Команда запуска использует `ssh -NT -o BatchMode=yes -o ExitOnForwardFailure=yes -o ServerAliveInterval=30 -o ServerAliveCountMax=3 -o StrictHostKeyChecking=yes -o UserKnownHostsFile=...` и отдельный `-L 127.0.0.1:локальный_порт:127.0.0.1:порт_Slave`. На сервере ограничьте ключ пересылкой к конкретному loopback API через `restrict,port-forwarding,permitopen="127.0.0.1:порт_Slave"` и запретите выполнение команд для выделенной учётной записи через `MaxSessions 0` в её блоке `Match User`.
3. До обновления Master проверьте из его окружения каждый новый маршрут. Проверьте слушающий адрес через `ss`, локальный и проксируемый `GET /health`, отказы прямого TCP/8081 со второй машины, 200 для `GET /api/v1/stats` с действующим ключом и 401 с неверным. Передавайте ключ через защищённый файл и сохраняйте только статусы. Для ротации SSH добавьте новый ключ, отдельно проверьте новый forward и удалите старый ключ после переключения.
4. В одном окне изменений обновите существующую запись Master по ID, тот же ID в `DEPLOY_NODE_INVENTORY` и `NETWORK_PROBE_TARGETS`, адрес/ключ AWG peer в затронутых каскадных профилях, endpoint соответствующего интерфейса в `CASCADE_EGRESS_CONFIG` и, при необходимости, `CASCADE_GATEWAY_HOST`. Сверьте с фактической конфигурацией обоих каскадов на сервере. Применяйте изменение только к нужным туннелям. Убедитесь в свежем AWG handshake и выполните HTTPS-запрос с тестовых клиентов общего и премиум-каскадов, сверив ожидаемый выход. Повторите проверки после рестарта Slave и запустите smoke публичной панели.
5. Если проверка не проходит, восстановите прежние значения для того же ID и прежнюю конфигурацию только затронутых туннелей и транспорта. Держите прежний маршрут и ключи доступными до успешной приёмки. Повторно проверьте Master, публичную панель и оба каскада после отката.
