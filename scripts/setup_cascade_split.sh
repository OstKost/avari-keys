#!/usr/bin/env bash
# ==============================================================================
# setup_cascade_split.sh — Автоматизированная и повторяемая настройка серверного
# сплит-туннелирования (Server-Side Split Routing) на узле M0 (Ingress / Москва).
#
# НАЗНАЧЕНИЕ:
#   Автоматически направляет трафик клиентов каскада (awg0):
#   1. Российские IP (ipset ru_subnets) -> напрямую через локальный шлюз M0 (eth0 / Москва)
#      с сохранением максимальной скорости и доступа к Госуслугам, банкам и Кинопоиску.
#   2. Все остальные зарубежные ресурсы -> через зашифрованный каскад awg1/awg3 в Европу
#      (Нидерланды / Германия / Финляндия) под контролем avari-egress.
#
# ОСОБЕННОСТИ:
#   - Идемпотентность: безопасен для повторного вызова и включения в автозапуск/CI.
#   - Бесшовность: существующие клиентские ключи AmneziaWG НЕ требуют перевыпуска!
#   - Атомарное обновление ipset через swap без разрыва активных соединений.
#   - Systemd-сервис автозапуска и ежедневный таймер обновления подсетей РФ (04:30).
#
# ИСПОЛЬЗОВАНИЕ:
#   sudo ./scripts/setup_cascade_split.sh               # Установка и запуск сплита
#   sudo ./scripts/setup_cascade_split.sh --status       # Проверка правил, счетчиков и ipset
#   sudo ./scripts/setup_cascade_split.sh --test 1.1.1.1  # Диагностика маршрута для IP / домена
#   sudo ./scripts/setup_cascade_split.sh --update       # Ручное обновление базы подсетей РФ
#   sudo ./scripts/setup_cascade_split.sh --uninstall    # Полное удаление правил и сервисов
#
# ПЕРЕМЕННЫЕ ОКРУЖЕНИЯ:
#   CLIENT_IF   Интерфейс клиентов (по умолчанию awg0)
#   PUBLIC_IF   Публичный интерфейс M0 (по умолчанию авто-детект по default route)
#   MARK_HEX    Метка пакета для таблицы маршрутизации (по умолчанию 0x10)
#   TABLE_ID    Номер таблицы маршрутизации Linux (по умолчанию 100)
# ==============================================================================
set -euo pipefail

CLIENT_IF="${CLIENT_IF:-awg0}"
MARK_HEX="${MARK_HEX:-0x10}"
TABLE_ID="${TABLE_ID:-100}"
TABLE_NAME="ru_direct"
IPSET_NAME="ru_subnets"
SYSCONF_DIR="/etc/avari-keys"
UPDATE_SCRIPT="/usr/local/bin/avari-update-ru-subnets.sh"
SERVICE_NAME="avari-cascade-split"

# ------------------------------------------------------------------------------
# Вспомогательные функции
# ------------------------------------------------------------------------------
log_info() {
  echo -e "\033[1;34m[INFO]\033[0m $*"
}

log_ok() {
  echo -e "\033[1;32m[OK]\033[0m $*"
}

log_warn() {
  echo -e "\033[1;33m[WARN]\033[0m $*"
}

log_err() {
  echo -e "\033[1;31m[ERROR]\033[0m $*" >&2
}

require_root() {
  if [[ "${EUID:-$(id -u)}" -ne 0 ]]; then
    log_err "Этот скрипт должен выполняться с правами root (sudo)."
    exit 1
  fi
}

detect_wan_interface() {
  if [[ -n "${PUBLIC_IF:-}" ]]; then
    echo "$PUBLIC_IF"
    return
  fi
  # Ищем внешний шлюз, исключая wireguard/awg/tun интерфейсы
  local iface
  iface=$(ip route show default 2>/dev/null | grep -Ev "awg|wg|tun" | head -n1 | awk '{print $5}')
  if [[ -z "$iface" ]]; then
    # Fallback на первый физический eth / ens интерфейс
    iface=$(ip -o link show 2>/dev/null | awk -F': ' '{print $2}' | grep -E '^(eth0|ens|enp)' | head -n1)
  fi
  echo "${iface:-eth0}"
}

detect_wan_gateway() {
  local wan_if="$1"
  local gw
  gw=$(ip route show default 2>/dev/null | grep "$wan_if" | awk '{print $3}' | head -n1)
  if [[ -z "$gw" ]]; then
    # Попытка извлечь gateway из таблицы маршрутизации интерфейса
    gw=$(ip route show dev "$wan_if" 2>/dev/null | grep "via" | awk '{print $3}' | head -n1)
  fi
  echo "$gw"
}

# ------------------------------------------------------------------------------
# 1. Диагностика и проверка статуса
# ------------------------------------------------------------------------------
show_status() {
  echo "=================================================================="
  echo "📡 СТАТУС СЕРВЕРНОГО СПЛИТ-ТУННЕЛИРОВАНИЯ (M0 CASCADE SPLIT)"
  echo "=================================================================="

  local wan_if
  wan_if=$(detect_wan_interface)
  local wan_gw
  wan_gw=$(detect_wan_gateway "$wan_if")

  echo "Параметры интерфейсов:"
  echo "  - Клиентский интерфейс (Ingress): $CLIENT_IF"
  echo "  - Публичный WAN-шлюз (Egress РФ): $wan_if (шлюз: ${wan_gw:-не определен})"
  echo "  - Метка пакетов (FWMARK):        $MARK_HEX"
  echo "  - Таблица маршрутизации:         $TABLE_ID ($TABLE_NAME)"
  echo ""

  echo "Статус IPSet ($IPSET_NAME):"
  if ipset list "$IPSET_NAME" >/dev/null 2>&1; then
    local count
    count=$(ipset list "$IPSET_NAME" | grep "Number of entries:" | awk '{print $4}')
    echo -e "  - База подсетей РФ: \033[1;32mАКТИВНА\033[0m ($count подсетей загружено)"
  else
    echo -e "  - База подсетей РФ: \033[1;31mНЕ НАЙДЕНА\033[0m (набор $IPSET_NAME отсутствует)"
  fi
  echo ""

  echo "Правила policy routing (ip rule):"
  ip rule show | grep -E "fwmark $MARK_HEX|lookup $TABLE_ID" || echo "  (правила не найдены)"
  echo ""

  echo "Маршруты в таблице $TABLE_ID:"
  ip route show table "$TABLE_ID" 2>/dev/null || echo "  (маршруты отсутствуют)"
  echo ""

  echo "Правила iptables mangle (PREROUTING) и nat (POSTROUTING):"
  echo "--- Mangle (Маркировка российского трафика) ---"
  iptables -t mangle -L PREROUTING -v -n --line-numbers 2>/dev/null | grep -E "match-set $IPSET_NAME|MARK set $MARK_HEX" || echo "  (правила не найдены)"
  echo "--- NAT (Masquerade на $wan_if) ---"
  iptables -t nat -L POSTROUTING -v -n --line-numbers 2>/dev/null | grep -E "MARK match $MARK_HEX|MASQUERADE" || echo "  (правила не найдены)"
  echo ""

  echo "Статус автообновления systemd:"
  if systemctl is-active --quiet "${SERVICE_NAME}-update.timer" 2>/dev/null; then
    echo -e "  - Таймер ежедневного обновления: \033[1;32mАКТИВЕН\033[0m"
  else
    echo -e "  - Таймер ежедневного обновления: \033[1;33mНЕ АКТИВЕН\033[0m"
  fi
  echo "=================================================================="
}

# ------------------------------------------------------------------------------
# 2. Тестирование маршрута для заданного IP / домена
# ------------------------------------------------------------------------------
test_route() {
  local target="$1"
  if [[ -z "$target" ]]; then
    log_err "Укажите IP-адрес или домен для проверки. Пример: $0 --test yandex.ru"
    exit 1
  fi

  # Резолвим домен в IP при необходимости
  local ip="$target"
  if [[ ! "$target" =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    ip=$(getent ahosts "$target" 2>/dev/null | head -n1 | awk '{print $1}')
    if [[ -z "$ip" ]]; then
      log_err "Не удалось разрешить домен «$target» в IPv4 адрес."
      exit 1
    fi
    log_info "Домен «$target» разрешен в IP: $ip"
  fi

  echo "--------------------------------------------------"
  echo "Тестирование классификации трафика для IP: $ip"
  echo "--------------------------------------------------"

  if ipset test "$IPSET_NAME" "$ip" >/dev/null 2>&1; then
    echo -e "🎯 Результат: \033[1;32mРОССИЙСКИЙ РЕСУРС\033[0m"
    echo "  - IP $ip входит в базу подсетей $IPSET_NAME."
    echo "  - Маршрут: Прямой выход через московский шлюз (eth0 / Ingress M0)."
    echo "  - Эффект: Минимальный пинг (~5-15 мс), полная доступность Госуслуг/банков/Кинопоиска."
  else
    echo -e "🌍 Результат: \033[1;34mЗАРУБЕЖНЫЙ РЕСУРС\033[0m"
    echo "  - IP $ip НЕ входит в базу российских подсетей."
    echo "  - Маршрут: Защищенный европейский Egress через каскад WireGuard (Нидерланды/Германия)."
    echo "  - Эффект: Свободный доступ к YouTube, ChatGPT, Instagram без блокировок РФ."
  fi
  echo "--------------------------------------------------"
}

# ------------------------------------------------------------------------------
# 3. Обновление базы подсетей РФ (ipset ru_subnets)
# ------------------------------------------------------------------------------
update_ru_subnets() {
  log_info "Обновление базы подсетей Российской Федерации..."
  mkdir -p "$SYSCONF_DIR"

  local temp_zone_file="$SYSCONF_DIR/ru_subnets.zone.tmp"
  local cached_zone_file="$SYSCONF_DIR/ru_subnets.zone"
  local download_success=false

  # Основной источник: IPdeny zone
  local url1="https://www.ipdeny.com/ipblocks/data/countries/ru.zone"
  # Зеркало / альтернативный источник (агрегированные RIPE блоки)
  local url2="https://raw.githubusercontent.com/herrbischoff/country-ip-blocks/master/ipv4/ru.cidr"

  if curl -fsSL --connect-timeout 10 --max-time 30 "$url1" -o "$temp_zone_file" 2>/dev/null; then
    local lines
    lines=$(wc -l < "$temp_zone_file" | tr -d ' ')
    if [[ "$lines" -gt 1000 ]]; then
      download_success=true
      log_ok "Загружен актуальный список RU CIDR из IPdeny ($lines подсетей)."
    fi
  fi

  if [[ "$download_success" != "true" ]]; then
    log_warn "Не удалось загрузить из IPdeny, попытка загрузить из зеркала..."
    if curl -fsSL --connect-timeout 10 --max-time 30 "$url2" -o "$temp_zone_file" 2>/dev/null; then
      local lines
      lines=$(wc -l < "$temp_zone_file" | tr -d ' ')
      if [[ "$lines" -gt 1000 ]]; then
        download_success=true
        log_ok "Загружен список RU CIDR из резервного зеркала ($lines подсетей)."
      fi
    fi
  fi

  if [[ "$download_success" == "true" ]]; then
    mv "$temp_zone_file" "$cached_zone_file"
  elif [[ -f "$cached_zone_file" ]]; then
    log_warn "Онлайн загрузка недоступна. Используется локальный кэш подсетей: $cached_zone_file"
  else
    log_warn "Онлайн источники недоступны и кэш отсутствует. Создание базового аварийного набора подсетей РФ..."
    cat > "$cached_zone_file" <<'EOF'
# Аварийный минимальный набор подсетей РФ (Яндекс, VK, Госуслуги, Сбер, Ростелеком)
5.255.255.0/24
77.88.0.0/18
87.250.250.0/24
93.158.134.0/24
95.173.136.0/24
178.248.232.0/21
185.32.187.0/24
194.54.14.0/24
194.67.0.0/18
195.208.0.0/16
212.45.0.0/19
213.180.193.0/24
EOF
  fi

  # Создание временного набора и атомарный swap для исключения просадок и разрывов
  local temp_set="${IPSET_NAME}_tmp"
  ipset create "$temp_set" hash:net family inet hashsize 16384 maxelem 65536 2>/dev/null || ipset flush "$temp_set"

  local added_count=0
  # Пакетная загрузка через ipset restore для максимальной скорости (в 50 раз быстрее цикла)
  local restore_batch="$SYSCONF_DIR/ipset_restore.tmp"
  {
    echo "create $temp_set hash:net family inet hashsize 16384 maxelem 65536 -exist"
    echo "flush $temp_set"
    while IFS= read -r cidr; do
      cidr=$(echo "$cidr" | tr -d '\r\n' | sed -e 's/#.*//' -e 's/[[:space:]]//g')
      if [[ "$cidr" =~ ^[0-9]+\.[0-9]+\.[0-9]+\.[0-9]+/[0-9]+$ ]]; then
        echo "add $temp_set $cidr"
        ((added_count++)) || true
      fi
    done < "$cached_zone_file"
  } > "$restore_batch"

  ipset restore < "$restore_batch"
  rm -f "$restore_batch"

  # Создаем основной ipset если его еще нет
  ipset create "$IPSET_NAME" hash:net family inet hashsize 16384 maxelem 65536 -exist

  # Атомарный swap
  ipset swap "$IPSET_NAME" "$temp_set"
  ipset destroy "$temp_set"

  log_ok "База подсетей РФ успешно обновлена в ipset $IPSET_NAME ($added_count подсетей)."
}

# ------------------------------------------------------------------------------
# 4. Основная установка и настройка сплита
# ------------------------------------------------------------------------------
install_and_configure() {
  require_root
  log_info "Начало настройки повторяемого серверного сплит-туннелирования..."

  # Проверка и установка зависимостей
  local missing_pkgs=()
  for pkg in ipset iptables curl iproute2; do
    if ! command -v "$pkg" >/dev/null 2>&1; then
      missing_pkgs+=("$pkg")
    fi
  done

  if [[ ${#missing_pkgs[@]} -gt 0 ]]; then
    log_info "Установка недостающих пакетов: ${missing_pkgs[*]}..."
    apt-get update -y && apt-get install -y "${missing_pkgs[@]}"
  fi

  local wan_if
  wan_if=$(detect_wan_interface)
  local wan_gw
  wan_gw=$(detect_wan_gateway "$wan_if")

  if [[ -z "$wan_gw" ]]; then
    log_err "Не удалось определить внешний шлюз для интерфейса $wan_if!"
    log_err "Проверьте сетевое подключение: ip route show default"
    exit 1
  fi

  log_info "Определен внешний интерфейс: $wan_if (шлюз: $wan_gw)"

  # 1. Включение IP Forwarding и настройка rp_filter (Loose mode для сплита)
  log_info "Настройка параметров ядра sysctl..."
  mkdir -p /etc/sysctl.d
  cat > /etc/sysctl.d/99-avari-cascade-split.conf <<EOF
# Включение маршрутизации пакетов
net.ipv4.ip_forward = 1
# Loose Reverse Path Filter (необходим для асимметричной маршрутизации сплита)
net.ipv4.conf.all.rp_filter = 2
net.ipv4.conf.default.rp_filter = 2
net.ipv4.conf.${wan_if}.rp_filter = 2
net.ipv4.conf.${CLIENT_IF}.rp_filter = 2
EOF
  sysctl --system >/dev/null 2>&1 || sysctl -p /etc/sysctl.d/99-avari-cascade-split.conf >/dev/null 2>&1

  # 2. Обновление и наполнение ipset
  update_ru_subnets

  # 3. Настройка таблицы маршрутизации table 100
  log_info "Настройка таблицы маршрутизации Linux (table $TABLE_ID)..."
  if ! grep -q "^$TABLE_ID[[:space:]]\+$TABLE_NAME" /etc/iproute2/rt_tables 2>/dev/null; then
    echo "$TABLE_ID $TABLE_NAME" >> /etc/iproute2/rt_tables
  fi

  # Устанавливаем дефолтный маршрут в таблице ru_direct через WAN gateway
  ip route replace default via "$wan_gw" dev "$wan_if" table "$TABLE_ID"

  # 4. Настройка policy routing (ip rule)
  log_info "Настройка правил маршрутизации (ip rule)..."
  if ! ip rule show | grep -q "fwmark $MARK_HEX lookup $TABLE_ID"; then
    ip rule add fwmark "$MARK_HEX" table "$TABLE_ID" priority 10000
    log_ok "Добавлено правило: ip rule add fwmark $MARK_HEX table $TABLE_ID"
  else
    log_ok "Правило ip rule для fwmark $MARK_HEX уже активно."
  fi

  # 5. Настройка правил iptables
  log_info "Настройка Netfilter (iptables)..."

  # Mangle PREROUTING: маркировка пакетов от клиентов в сторону ru_subnets
  if ! iptables -t mangle -C PREROUTING -i "$CLIENT_IF" -m set --match-set "$IPSET_NAME" dst -j MARK --set-mark "$MARK_HEX" 2>/dev/null; then
    iptables -t mangle -A PREROUTING -i "$CLIENT_IF" -m set --match-set "$IPSET_NAME" dst -j MARK --set-mark "$MARK_HEX"
    log_ok "Добавлено iptables mangle правило маркировки для входящего интерфейса $CLIENT_IF."
  else
    log_ok "Mangle правило для $CLIENT_IF уже присутствует."
  fi

  # NAT POSTROUTING: маскарадинг маркированных пакетов на внешнем интерфейсе
  if ! iptables -t nat -C POSTROUTING -o "$wan_if" -m mark --mark "$MARK_HEX" -j MASQUERADE 2>/dev/null; then
    iptables -t nat -A POSTROUTING -o "$wan_if" -m mark --mark "$MARK_HEX" -j MASQUERADE
    log_ok "Добавлено iptables nat masquerade правило для интерфейса $wan_if."
  else
    log_ok "NAT Masquerade правило для $wan_if уже присутствует."
  fi

  # 6. Установка скрипта обновления и systemd юнитов для персистентности
  log_info "Установка скриптов автозапуска и расписания systemd..."
  mkdir -p "$(dirname "$UPDATE_SCRIPT")"

  # Скрипт ежедневного обновления подсетей
  cat > "$UPDATE_SCRIPT" <<EOF
#!/usr/bin/env bash
set -euo pipefail
CLIENT_IF="$CLIENT_IF" PUBLIC_IF="$wan_if" "$ROOT_DIR/scripts/setup_cascade_split.sh" --update
EOF
  chmod 755 "$UPDATE_SCRIPT"

  # Сервис персистентности маршрутизации при перезагрузке ОС
  cat > "/etc/systemd/system/${SERVICE_NAME}.service" <<EOF
[Unit]
Description=Avari Keys Cascade Server-Side Split Routing
After=network-online.target systemd-sysctl.service awg-quick@${CLIENT_IF}.service
Wants=network-online.target

[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=$ROOT_DIR/scripts/setup_cascade_split.sh
ExecReload=$ROOT_DIR/scripts/setup_cascade_split.sh --update
StandardOutput=journal
StandardError=journal

[Install]
WantedBy=multi-user.target
EOF

  # Сервис разового обновления подсетей по таймеру
  cat > "/etc/systemd/system/${SERVICE_NAME}-update.service" <<EOF
[Unit]
Description=Avari Keys Daily Update RU Subnets for Cascade Split
After=network-online.target

[Service]
Type=oneshot
ExecStart=$ROOT_DIR/scripts/setup_cascade_split.sh --update
StandardOutput=journal
StandardError=journal
EOF

  # Таймер ежедневного обновления подсетей (04:30 утра по локальному времени)
  cat > "/etc/systemd/system/${SERVICE_NAME}-update.timer" <<EOF
[Unit]
Description=Avari Keys Daily Timer for RU Subnets Update
Requires=${SERVICE_NAME}-update.service

[Timer]
OnCalendar=*-*-* 04:30:00
RandomizedDelaySec=600
Persistent=true

[Install]
WantedBy=timers.target
EOF

  systemctl daemon-reload
  systemctl enable "${SERVICE_NAME}.service" >/dev/null 2>&1 || true
  systemctl enable --now "${SERVICE_NAME}-update.timer" >/dev/null 2>&1 || true

  log_ok "Серверный сплит-маршрутизатор успешно настроен и активирован!"
  echo ""
  show_status
}

# ------------------------------------------------------------------------------
# 5. Полное удаление сплита
# ------------------------------------------------------------------------------
uninstall_split() {
  require_root
  log_warn "Удаление правил серверного сплит-туннелирования..."

  systemctl stop --now "${SERVICE_NAME}-update.timer" "${SERVICE_NAME}.service" 2>/dev/null || true
  systemctl disable "${SERVICE_NAME}-update.timer" "${SERVICE_NAME}.service" 2>/dev/null || true
  rm -f "/etc/systemd/system/${SERVICE_NAME}*" "$UPDATE_SCRIPT"
  systemctl daemon-reload

  local wan_if
  wan_if=$(detect_wan_interface)

  # Удаление iptables правил
  iptables -t mangle -D PREROUTING -i "$CLIENT_IF" -m set --match-set "$IPSET_NAME" dst -j MARK --set-mark "$MARK_HEX" 2>/dev/null || true
  iptables -t nat -D POSTROUTING -o "$wan_if" -m mark --mark "$MARK_HEX" -j MASQUERADE 2>/dev/null || true

  # Удаление ip rule
  while ip rule show | grep -q "fwmark $MARK_HEX lookup $TABLE_ID"; do
    ip rule del fwmark "$MARK_HEX" table "$TABLE_ID" 2>/dev/null || break
  done

  # Очистка таблицы маршрутизации
  ip route flush table "$TABLE_ID" 2>/dev/null || true

  # Удаление ipset
  ipset destroy "$IPSET_NAME" 2>/dev/null || true

  rm -f /etc/sysctl.d/99-avari-cascade-split.conf
  log_ok "Серверный сплит-туннель полностью деактивирован и удален."
}

# ------------------------------------------------------------------------------
# Точка входа
# ------------------------------------------------------------------------------
ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"

case "${1:-}" in
  --status)
    show_status
    ;;
  --test)
    test_route "${2:-}"
    ;;
  --update)
    require_root
    update_ru_subnets
    ;;
  --uninstall)
    uninstall_split
    ;;
  -h|--help)
    echo "Использование: $0 [ПАРАМЕТР]"
    echo "  (без параметров)   Установить и активировать серверный сплит на M0"
    echo "  --status           Показать текущий статус правил, ipset и счетчиков"
    echo "  --test <IP|домен>  Проверить, пойдет ли ресурс напрямую через РФ или в Европу"
    echo "  --update           Обновить актуальную базу подсетей РФ в ipset"
    echo "  --uninstall        Полностью удалить правила сплита и восстановить стандартную маршрутизацию"
    ;;
  *)
    install_and_configure
    ;;
esac
