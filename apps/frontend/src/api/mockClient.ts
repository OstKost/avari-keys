import { VlessUnavailableError } from '../utils/vlessDiagnostics';
import { KeyNameConflictError, MAX_KEY_NAME_LENGTH, normalizeKeyName } from '../utils/keyNames';
import {
  User,
  NodePublic,
  AdminNode,
  NodeDetailResponse,
  ClientConfigSummary,
  ClientConfigDetail,
  PaginatedKeysResponse,
  AuditLog,
  PaginatedAuditLogsResponse,
  AuditLogFilterParams,
  CleanupLogsResponse,
  DashboardStats,
  BillingRecord,
  BillingStatus,
  AdminBillingSummary,
  BillingRequisites,
  TelegramStatusResponse,
  TelegramSettings,
  TelegramChat,
  UserTelegramStatus,
  NewsItem,
  CreateNewsPayload,
  UpdateNewsPayload,
  ProtocolType,
  TelegramMiniAppAuthResponse,
  UpdateMode,
  UpdateModeResponse,
  TrafficPolicyMode,
  TrafficPolicyView,
  TrafficPolicyFanoutResponse,
  TorrentBlocklistEntry,
  CheckUnblockResponse,
} from '../types';

const cyrillicToLatinMap: Record<string, string> = {
  'а': 'a', 'б': 'b', 'в': 'v', 'г': 'g', 'д': 'd', 'е': 'e', 'ё': 'yo',
  'ж': 'zh', 'з': 'z', 'и': 'i', 'й': 'y', 'к': 'k', 'л': 'l', 'м': 'm',
  'н': 'n', 'о': 'o', 'п': 'p', 'р': 'r', 'с': 's', 'т': 't', 'у': 'u',
  'ф': 'f', 'х': 'kh', 'ц': 'ts', 'ч': 'ch', 'ш': 'sh', 'щ': 'shch',
  'ъ': '', 'ы': 'y', 'ь': '', 'э': 'e', 'ю': 'yu', 'я': 'ya',

  'А': 'A', 'Б': 'B', 'В': 'V', 'Г': 'G', 'Д': 'D', 'Е': 'E', 'Ё': 'Yo',
  'Ж': 'Zh', 'З': 'Z', 'И': 'I', 'Й': 'Y', 'К': 'K', 'Л': 'L', 'М': 'M',
  'Н': 'N', 'О': 'O', 'П': 'P', 'Р': 'R', 'С': 'S', 'Т': 'T', 'У': 'U',
  'Ф': 'F', 'Х': 'Kh', 'Ц': 'Ts', 'Ч': 'Ch', 'Ш': 'Sh', 'Щ': 'Shch',
  'Ъ': '', 'Ы': 'Y', 'Ь': '', 'Э': 'E', 'Ю': 'Yu', 'Я': 'Ya',
};

function transliterate(str: string): string {
  return str.split('').map((char) => cyrillicToLatinMap[char] ?? char).join('');
}

function sanitizeDeviceName(str: string): string {
  const translit = transliterate(str);
  let clean = translit.replace(/[^a-zA-Z0-9_-]/g, '_');
  clean = clean.replace(/_+/g, '_').replace(/^[-_]+|[-_]+$/g, '');
  return clean || 'device';
}

// In-memory mock storage for standalone FE development
let mockUsers: User[] = [
  {
    id: 1,
    username: 'Forve',
    role: 'admin',
    is_active: true,
    is_pro: true,
    month_traffic: {
      month: '2026-11',
      rx_bytes: 42500000000,
      tx_bytes: 6200000000,
      total_bytes: 48700000000,
      formatted: '45.4 GB',
      rx_formatted: '39.6 GB',
      tx_formatted: '5.8 GB',
    },
    month_traffic_bytes: 48700000000,
    month_traffic_formatted: '45.4 GB',
    created_at: new Date(Date.now() - 86400000 * 5).toISOString(),
  },
  {
    id: 2,
    username: 'alice',
    role: 'user',
    is_active: true,
    is_pro: true,
    month_traffic: {
      month: '2026-11',
      rx_bytes: 14200000000,
      tx_bytes: 2100000000,
      total_bytes: 16300000000,
      formatted: '15.2 GB',
      rx_formatted: '13.2 GB',
      tx_formatted: '2.0 GB',
    },
    month_traffic_bytes: 16300000000,
    month_traffic_formatted: '15.2 GB',
    created_at: new Date(Date.now() - 86400000 * 2).toISOString(),
  },
  {
    id: 3,
    username: 'bob_new',
    role: 'user',
    is_active: false,
    is_pro: false,
    month_traffic: {
      month: '2026-11',
      rx_bytes: 0,
      tx_bytes: 0,
      total_bytes: 0,
      formatted: '0 B',
      rx_formatted: '0 B',
      tx_formatted: '0 B',
    },
    month_traffic_bytes: 0,
    month_traffic_formatted: '0 B',
    created_at: new Date(Date.now() - 3600000 * 3).toISOString(),
  },
  {
    id: 4,
    username: 'charlie_vpn',
    role: 'user',
    is_active: true,
    is_pro: false,
    has_pending_password_reset: true,
    month_traffic: {
      month: '2026-11',
      rx_bytes: 125000000000,
      tx_bytes: 18000000000,
      total_bytes: 143000000000,
      formatted: '133.2 GB',
      rx_formatted: '116.4 GB',
      tx_formatted: '16.8 GB',
    },
    month_traffic_bytes: 143000000000,
    month_traffic_formatted: '133.2 GB',
    created_at: new Date(Date.now() - 86400000 * 10).toISOString(),
  },
];

let mockLogs: AuditLog[] = [
  {
    id: 1,
    user_id: 1,
    username: 'Forve',
    action: 'auth_login',
    category: 'auth',
    ip_address: '192.168.1.10',
    details: 'Успешная авторизация в системе',
    created_at: new Date(Date.now() - 1000 * 60 * 15).toISOString(),
  },
  {
    id: 2,
    user_id: 1,
    username: 'Forve',
    action: 'admin_user_activate',
    category: 'admin',
    ip_address: '192.168.1.10',
    details: 'Активирован доступ для пользователя «alice» (ID #2)',
    created_at: new Date(Date.now() - 1000 * 60 * 45).toISOString(),
  },
  {
    id: 3,
    user_id: 2,
    username: 'alice',
    action: 'auth_login',
    category: 'auth',
    ip_address: '192.0.2.40',
    details: 'Успешная авторизация в системе',
    created_at: new Date(Date.now() - 1000 * 60 * 60 * 2).toISOString(),
  },
  {
    id: 4,
    user_id: 2,
    username: 'alice',
    action: 'key_create',
    category: 'keys',
    ip_address: '192.0.2.40',
    details: 'Создан VPN-ключ «iPhone 15» (u2_iphone15) на сервере «Каскад M0 -> S1»',
    created_at: new Date(Date.now() - 1000 * 60 * 60 * 3).toISOString(),
  },
  {
    id: 5,
    user_id: 2,
    username: 'alice',
    action: 'key_view',
    category: 'keys',
    ip_address: '192.0.2.40',
    details: 'Просмотр конфигурации / QR-кода ключа «iPhone 15» (u2_iphone15)',
    created_at: new Date(Date.now() - 1000 * 60 * 60 * 3 + 1000 * 30).toISOString(),
  },
  {
    id: 6,
    user_id: 3,
    username: 'bob_new',
    action: 'auth_register',
    category: 'auth',
    ip_address: '192.0.2.50',
    details: 'Регистрация нового аккаунта (ожидает подтверждения администратора)',
    created_at: new Date(Date.now() - 1000 * 60 * 60 * 12).toISOString(),
  },
  {
    id: 7,
    user_id: 3,
    username: 'bob_new',
    action: 'auth_login_blocked',
    category: 'auth',
    ip_address: '192.0.2.50',
    details: 'Попытка входа в неактивированный аккаунт',
    created_at: new Date(Date.now() - 1000 * 60 * 60 * 11).toISOString(),
  },
  {
    id: 8,
    user_id: 1,
    username: 'Forve',
    action: 'admin_node_restart',
    category: 'admin',
    ip_address: '192.168.1.10',
    details: 'Перезапущен сервис AmneziaWG на узле «Каскад M0 -> S1»',
    created_at: new Date(Date.now() - 1000 * 60 * 60 * 24).toISOString(),
  },
  {
    id: 9,
    user_id: 1,
    username: 'Forve',
    action: 'admin_node_backup',
    category: 'admin',
    ip_address: '192.168.1.10',
    details: 'Выгружена резервная копия конфигурации узла «Прямой S2»',
    created_at: new Date(Date.now() - 1000 * 60 * 60 * 48).toISOString(),
  },
  {
    id: 10,
    user_id: 1,
    username: 'Forve',
    action: 'profile_update',
    category: 'profile',
    ip_address: '192.168.1.10',
    details: 'Обновлены учетные данные профиля',
    created_at: new Date(Date.now() - 1000 * 60 * 60 * 72).toISOString(),
  },
];

let mockCurrentUser: User = mockUsers[0];

let mockEgressActive: Record<number, string> = {
  1: 'awg1',
  2: 'awg1',
};

let mockNodes: AdminNode[] = [
  {
    id: 1,
    name: 'Каскад M0 (Москва) -> S1 (Амстердам)',
    type: 'cascade',
    country_code: 'NLD',
    provider_url: 'https://aeza.net',
    api_url: 'http://127.0.0.1:8081',
    is_mobile_optimized: true,
    is_backup: false,
    has_hysteria: false,
    has_mieru: false,
    port_profile: 'classic_awg',
    awg_port: 443,
    hysteria_port: 8443,
    auto_failover_enabled: true,
    failover_priority: ['awg1', 'awg4', 'awg3', 'awg5'],
    is_active: true,
    online: true,
    latency_ms: 24,
    created_at: new Date(Date.now() - 86400000 * 10).toISOString(),
  },
  {
    id: 2,
    name: 'Каскад M0 (Москва) -> S2 (Франкфурт)',
    type: 'cascade',
    country_code: 'DEU',
    provider_url: 'https://hetzner.com',
    api_url: 'http://127.0.0.1:8081',
    is_mobile_optimized: true,
    is_backup: true,
    has_hysteria: false,
    has_mieru: true,
    port_profile: 'classic_awg',
    awg_port: 443,
    hysteria_port: 8443,
    auto_failover_enabled: false,
    failover_priority: ['awg1', 'awg3', 'awg4', 'awg5'],
    is_active: true,
    online: true,
    latency_ms: 31,
    api_status: { state: 'backup', checked_at: new Date().toISOString() },
    created_at: new Date(Date.now() - 86400000 * 8).toISOString(),
  },
  {
    id: 3,
    name: 'Прямой туннель S2 (Франкфурт)',
    type: 'direct',
    country_code: 'DEU',
    provider_url: 'https://hetzner.com',
    api_url: 'http://127.0.0.1:8082',
    is_mobile_optimized: false,
    is_backup: false,
    has_hysteria: true,
    has_mieru: true,
    has_vless: true,
    port_profile: 'stealth_quic',
    awg_port: 51820,
    hysteria_port: 443,
    is_active: true,
    online: false,
    latency_ms: undefined,
    is_blocked: true,
    blocked_reason: 'Прямой доступ к узлу заблокирован из РФ',
    blocked_at: new Date(Date.now() - 3600000 * 2).toISOString(),
    unblock_check_at: new Date(Date.now() - 60000 * 5).toISOString(),
    server_status: {
      state: 'blocked',
      checked_at: new Date().toISOString(),
      reason: 'Прямой доступ к узлу заблокирован из РФ',
    },
    created_at: new Date(Date.now() - 86400000 * 7).toISOString(),
  },
  {
    id: 4,
    name: 'Каскад M0 (Москва) -> S4 (Нидерланды / VDSina)',
    type: 'cascade',
    country_code: 'NLD',
    provider_url: 'https://vdsina.ru',
    api_url: 'http://127.0.0.1:8081',
    is_mobile_optimized: true,
    is_backup: false,
    has_hysteria: true,
    has_mieru: false,
    port_profile: 'stealth_quic',
    awg_port: 51820,
    hysteria_port: 443,
    is_active: true,
    online: true,
    latency_ms: 28,
    api_status: { state: 'unavailable', category: 'tls', checked_at: new Date().toISOString() },
    created_at: new Date(Date.now() - 86400000 * 2).toISOString(),
  },
  {
    id: 5,
    name: 'Прямой туннель S5P PRO (Амстердам)',
    type: 'direct',
    country_code: 'NLD',
    provider_url: 'https://aeza.net',
    api_url: 'http://127.0.0.1:8085',
    is_mobile_optimized: true,
    is_backup: false,
    has_hysteria: true,
    has_mieru: true,
    has_vless: true,
    port_profile: 'stealth_quic',
    awg_port: 51820,
    hysteria_port: 443,
    is_active: true,
    online: true,
    latency_ms: 22,
    api_status: { state: 'unknown', checked_at: new Date(Date.now() - 15 * 60_000).toISOString() },
    created_at: new Date(Date.now() - 86400000 * 1).toISOString(),
  },
];

function mockNodeAPIStatus(node: AdminNode): NonNullable<AdminNode['api_status']> {
  if (node.is_blocked) {
    return { state: 'blocked', checked_at: node.blocked_at };
  }
  return node.api_status ?? { state: node.online ? 'available' : 'unavailable', checked_at: new Date().toISOString() };
}

let mockKeys: (ClientConfigDetail & {
  user_id: number;
  last_handshake?: string;
  last_handshake_epoch?: number;
  total_traffic_bytes?: number;
  month_traffic_bytes?: number;
  total_traffic_formatted?: string;
  month_traffic_formatted?: string;
})[] = [
  {
    id: 1,
    user_id: 1, // Forve Admin
    client_name: 'u1_iphone15',
    device_name: 'iphone_15_pro',
    node_id: 1,
    node_name: 'Каскад M0 (Москва) -> S1 (Амстердам)',
    node_type: 'cascade',
    last_handshake: '3 минуты назад',
    last_handshake_epoch: Math.floor(Date.now() / 1000) - 180,
    total_traffic_bytes: 1520435200,
    month_traffic_bytes: 1520435200,
    total_traffic_formatted: '1.42 GB',
    month_traffic_formatted: '1.42 GB',
    config: `[Interface]
Address = 10.7.0.3/32
PrivateKey = aMockPrivateKeyForDemoPurposesOnly1234567=
Jc = 4
Jmin = 40
Jmax = 70
S1 = 15
S2 = 25
H1 = 1
H2 = 2
H3 = 3
H4 = 4

[Peer]
PublicKey = aMockServerPublicKeyForDemoPurposes8901234=
Endpoint = 198.51.100.1:51820
AllowedIPs = 0.0.0.0/0, ::/0
PersistentKeepalive = 25`,
    vpn_uri: 'vpn://eyJob3N0TmFtZSI6IjE5OC41MS4xMDAuMSIsImRlc2NyaXB0aW9uIjoiQXZhcmkgS2V5cyBDYXNjYWRlIE0wLT5TMSIsImNvbmZpZyI6IntcImRuczFcIjpcIjEuMS4xLjFcIixcInBvcnRcIjo1MTgyMCxcInByb3RvY29sXCI6XCJhd2dcIn0ifQ==',
    created_at: new Date(Date.now() - 86400000 * 3).toISOString(),
  },
  {
    id: 2,
    user_id: 1, // Forve Admin
    client_name: 'u1_macbook',
    device_name: 'macbook_m3_max',
    node_id: 2,
    node_name: 'Прямой туннель S2 (Франкфурт)',
    node_type: 'direct',
    protocol: 'hysteria2',
    last_handshake: '42 минуты назад',
    last_handshake_epoch: Math.floor(Date.now() / 1000) - 2520,
    total_traffic_bytes: 471859200,
    month_traffic_bytes: 471859200,
    total_traffic_formatted: '450.00 MB',
    month_traffic_formatted: '450.00 MB',
    config: `server: s2.example.net:443
auth: demo_hysteria_secret_token_123
tls:
  sni: s2.example.net
  insecure: false
bandwidth:
  up: 50 mbps
  down: 200 mbps
fastOpen: true`,
    vpn_uri: 'hysteria2://demo_hysteria_secret_token_123@s2.example.net:443/?sni=s2.example.net&insecure=0#u1_macbook',
    created_at: new Date(Date.now() - 86400000 * 1).toISOString(),
  },
  {
    id: 3,
    user_id: 2, // Alice User
    client_name: 'u2_alice_phone',
    device_name: 'alice_iphone14',
    node_id: 1,
    node_name: 'Каскад M0 (Москва) -> S1 (Амстердам)',
    node_type: 'cascade',
    last_handshake: '2 часа назад',
    last_handshake_epoch: Math.floor(Date.now() / 1000) - 7200,
    total_traffic_bytes: 93323264,
    month_traffic_bytes: 93323264,
    total_traffic_formatted: '89.00 MB',
    month_traffic_formatted: '89.00 MB',
    config: `[Interface]
Address = 10.7.0.5/32
PrivateKey = aMockAlicePrivateKeyCascade99887766=
Jc = 4
Jmin = 40
Jmax = 70
S1 = 15
S2 = 25
H1 = 1
H2 = 2
H3 = 3
H4 = 4

[Peer]
PublicKey = aMockServerPublicKeyForDemoPurposes8901234=
Endpoint = 198.51.100.1:51820
AllowedIPs = 0.0.0.0/0, ::/0
PersistentKeepalive = 25`,
    vpn_uri: 'vpn://eyJob3N0TmFtZSI6IjE5OC41MS4xMDAuMSIsImRlc2NyaXB0aW9uIjoiQXZhcmkgS2V5cyBBbGljZSBQaG9uZSIsImNvbmZpZyI6IntcImRuczFcIjpcIjEuMS4xLjFcIixcInBvcnRcIjo1MTgyMCxcInByb3RvY29sXCI6XCJhd2dcIn0ifQ==',
    created_at: new Date(Date.now() - 86400000 * 2).toISOString(),
  },
  {
    id: 4,
    user_id: 1, // Forve Admin
    client_name: 'u1_ipad_pro',
    device_name: 'ipad_pro_13',
    node_id: 2,
    node_name: 'Каскад M0 (Москва) -> S2 (Франкфурт)',
    node_type: 'cascade',
    last_handshake: '15 минут назад',
    last_handshake_epoch: Math.floor(Date.now() / 1000) - 900,
    total_traffic_bytes: 754974720,
    month_traffic_bytes: 754974720,
    total_traffic_formatted: '720.00 MB',
    month_traffic_formatted: '720.00 MB',
    config: `[Interface]
Address = 10.7.0.8/32
PrivateKey = aMockPrivateKeyForDemoIPadProCascade123=
Jc = 4
Jmin = 40
Jmax = 70
S1 = 15
S2 = 25
H1 = 1
H2 = 2
H3 = 3
H4 = 4

[Peer]
PublicKey = aMockServerPublicKeyForDemoPurposes8901234=
Endpoint = 198.51.100.1:51820
AllowedIPs = 0.0.0.0/0, ::/0
PersistentKeepalive = 25`,
    vpn_uri: 'vpn://eyJob3N0TmFtZSI6IjE5OC41MS4xMDAuMSIsImRlc2NyaXB0aW9uIjoiQXZhcmkgS2V5cyBDYXNjYWRlIE0wLT5TMiIsImNvbmZpZyI6IntcImRuczFcIjpcIjEuMS4xLjFcIixcInBvcnRcIjo1MTgyMCxcInByb3RvY29sXCI6XCJhd2dcIn0ifQ==',
    created_at: new Date(Date.now() - 86400000 * 2).toISOString(),
  },
  {
    id: 5,
    user_id: 2, // alice
    client_name: 'u2_macbook_air',
    device_name: 'macbook_air_m2',
    node_id: 1,
    node_name: 'Каскад M0 (Москва) -> S1 (Амстердам)',
    node_type: 'cascade',
    last_handshake: '10 минут назад',
    last_handshake_epoch: Math.floor(Date.now() / 1000) - 600,
    total_traffic_bytes: 3221225472,
    month_traffic_bytes: 1073741824,
    total_traffic_formatted: '3.00 GB',
    month_traffic_formatted: '1.00 GB',
    config: `[Interface]\nAddress = 10.7.0.9/32\nPrivateKey = aMockKey5=`,
    vpn_uri: 'vpn://mock5',
    created_at: new Date(Date.now() - 86400000 * 4).toISOString(),
  },
  {
    id: 6,
    user_id: 1, // Forve Admin
    client_name: 'u1_home_pc',
    device_name: 'windows_workstation',
    node_id: 3,
    node_name: 'Прямой туннель S2 (Франкфурт)',
    node_type: 'direct',
    last_handshake: '1 час назад',
    last_handshake_epoch: Math.floor(Date.now() / 1000) - 3600,
    total_traffic_bytes: 5368709120,
    month_traffic_bytes: 2147483648,
    total_traffic_formatted: '5.00 GB',
    month_traffic_formatted: '2.00 GB',
    config: `[Interface]\nAddress = 10.8.0.7/32\nPrivateKey = aMockKey6=`,
    vpn_uri: 'vpn://mock6',
    created_at: new Date(Date.now() - 86400000 * 5).toISOString(),
  },
  {
    id: 7,
    user_id: 2, // alice
    client_name: 'u2_ipad_mini',
    device_name: 'ipad_mini_6',
    node_id: 2,
    node_name: 'Каскад M0 (Москва) -> S2 (Франкфурт)',
    node_type: 'cascade',
    last_handshake: '4 часа назад',
    last_handshake_epoch: Math.floor(Date.now() / 1000) - 14400,
    total_traffic_bytes: 419430400,
    month_traffic_bytes: 419430400,
    total_traffic_formatted: '400.00 MB',
    month_traffic_formatted: '400.00 MB',
    config: `[Interface]\nAddress = 10.7.0.12/32\nPrivateKey = aMockKey7=`,
    vpn_uri: 'vpn://mock7',
    created_at: new Date(Date.now() - 86400000 * 6).toISOString(),
  },
  {
    id: 8,
    user_id: 1, // Forve
    client_name: 'u1_travel_laptop',
    device_name: 'thinkpad_x1',
    node_id: 1,
    node_name: 'Каскад M0 (Москва) -> S1 (Амстердам)',
    node_type: 'cascade',
    last_handshake: 'Вчера',
    last_handshake_epoch: Math.floor(Date.now() / 1000) - 86400,
    total_traffic_bytes: 891289600,
    month_traffic_bytes: 891289600,
    total_traffic_formatted: '850.00 MB',
    month_traffic_formatted: '850.00 MB',
    config: `[Interface]\nAddress = 10.7.0.15/32\nPrivateKey = aMockKey8=`,
    vpn_uri: 'vpn://mock8',
    created_at: new Date(Date.now() - 86400000 * 7).toISOString(),
  },
  {
    id: 9,
    user_id: 3, // bob_new
    client_name: 'u3_pixel_8',
    device_name: 'google_pixel_8',
    node_id: 1,
    node_name: 'Каскад M0 (Москва) -> S1 (Амстердам)',
    node_type: 'cascade',
    last_handshake: 'Никогда',
    total_traffic_bytes: 0,
    month_traffic_bytes: 0,
    total_traffic_formatted: '0 B',
    month_traffic_formatted: '0 B',
    config: `[Interface]\nAddress = 10.7.0.18/32\nPrivateKey = aMockKey9=`,
    vpn_uri: 'vpn://mock9',
    created_at: new Date(Date.now() - 86400000 * 1).toISOString(),
  },
  {
    id: 10,
    user_id: 1, // Forve
    client_name: 'u1_backup_phone',
    device_name: 'iphone_se_2022',
    node_id: 3,
    node_name: 'Прямой туннель S2 (Франкфурт)',
    node_type: 'direct',
    last_handshake: '3 дня назад',
    last_handshake_epoch: Math.floor(Date.now() / 1000) - 259200,
    total_traffic_bytes: 209715200,
    month_traffic_bytes: 209715200,
    total_traffic_formatted: '200.00 MB',
    month_traffic_formatted: '200.00 MB',
    config: `[Interface]\nAddress = 10.8.0.10/32\nPrivateKey = aMockKey10=`,
    vpn_uri: 'vpn://mock10',
    created_at: new Date(Date.now() - 86400000 * 8).toISOString(),
  },
  {
    id: 11,
    user_id: 2, // alice
    client_name: 'u2_linux_desk',
    device_name: 'arch_linux_box',
    node_id: 3,
    node_name: 'Прямой туннель S2 (Франкфурт)',
    node_type: 'direct',
    last_handshake: '18 минут назад',
    last_handshake_epoch: Math.floor(Date.now() / 1000) - 1080,
    total_traffic_bytes: 12884901888,
    month_traffic_bytes: 4294967296,
    total_traffic_formatted: '12.00 GB',
    month_traffic_formatted: '4.00 GB',
    config: `[Interface]\nAddress = 10.8.0.14/32\nPrivateKey = aMockKey11=`,
    vpn_uri: 'vpn://mock11',
    created_at: new Date(Date.now() - 86400000 * 9).toISOString(),
  },
  {
    id: 12,
    user_id: 1, // Forve
    client_name: 'u1_tv_box',
    device_name: 'apple_tv_4k',
    node_id: 1,
    node_name: 'Каскад M0 (Москва) -> S1 (Амстердам)',
    node_type: 'cascade',
    last_handshake: '5 минут назад',
    last_handshake_epoch: Math.floor(Date.now() / 1000) - 300,
    total_traffic_bytes: 26843545600,
    month_traffic_bytes: 8589934592,
    total_traffic_formatted: '25.00 GB',
    month_traffic_formatted: '8.00 GB',
    config: `[Interface]\nAddress = 10.7.0.22/32\nPrivateKey = aMockKey12=`,
    vpn_uri: 'vpn://mock12',
    created_at: new Date(Date.now() - 86400000 * 10).toISOString(),
  },
  {
    id: 13,
    user_id: 2, // alice
    client_name: 'u2_office_mac',
    device_name: 'imac_m1',
    node_id: 2,
    node_name: 'Каскад M0 (Москва) -> S2 (Франкфурт)',
    node_type: 'cascade',
    last_handshake: '6 часов назад',
    last_handshake_epoch: Math.floor(Date.now() / 1000) - 21600,
    total_traffic_bytes: 1610612736,
    month_traffic_bytes: 1610612736,
    total_traffic_formatted: '1.50 GB',
    month_traffic_formatted: '1.50 GB',
    config: `[Interface]\nAddress = 10.7.0.25/32\nPrivateKey = aMockKey13=`,
    vpn_uri: 'vpn://mock13',
    created_at: new Date(Date.now() - 86400000 * 11).toISOString(),
  },
  {
    id: 14,
    user_id: 1, // Forve
    client_name: 'u1_router_branch',
    device_name: 'keenetic_giga_router',
    node_id: 1,
    node_name: 'Каскад M0 (Москва) -> S1 (Амстердам)',
    node_type: 'cascade',
    last_handshake: '1 минуту назад',
    last_handshake_epoch: Math.floor(Date.now() / 1000) - 60,
    total_traffic_bytes: 53687091200,
    month_traffic_bytes: 18253611008,
    total_traffic_formatted: '50.00 GB',
    month_traffic_formatted: '17.00 GB',
    config: `[Interface]\nAddress = 10.7.0.28/32\nPrivateKey = aMockKey14=`,
    vpn_uri: 'vpn://mock14',
    created_at: new Date(Date.now() - 86400000 * 12).toISOString(),
  },
  {
    id: 15,
    user_id: 3, // bob_new
    client_name: 'u3_mac_work',
    device_name: 'macbook_pro_14',
    node_id: 3,
    node_name: 'Прямой туннель S2 (Франкфурт)',
    node_type: 'direct',
    last_handshake: 'Никогда',
    total_traffic_bytes: 0,
    month_traffic_bytes: 0,
    total_traffic_formatted: '0 B',
    month_traffic_formatted: '0 B',
    config: `[Interface]\nAddress = 10.8.0.20/32\nPrivateKey = aMockKey15=`,
    vpn_uri: 'vpn://mock15',
    created_at: new Date(Date.now() - 86400000 * 3).toISOString(),
  },
  {
    id: 16,
    user_id: 1, // Forve
    client_name: 'u1_tablet_s9',
    device_name: 'galaxy_tab_s9',
    node_id: 2,
    node_name: 'Каскад M0 (Москва) -> S2 (Франкфурт)',
    node_type: 'cascade',
    last_handshake: '35 минут назад',
    last_handshake_epoch: Math.floor(Date.now() / 1000) - 2100,
    total_traffic_bytes: 1258291200,
    month_traffic_bytes: 1258291200,
    total_traffic_formatted: '1.17 GB',
    month_traffic_formatted: '1.17 GB',
    config: `[Interface]\nAddress = 10.7.0.32/32\nPrivateKey = aMockKey16=`,
    vpn_uri: 'vpn://mock16',
    created_at: new Date(Date.now() - 86400000 * 4).toISOString(),
  },
  {
    id: 17,
    user_id: 1, // Forve
    client_name: 'u1_work_laptop',
    device_name: 'Rabochiy Noutbuk',
    node_id: 3,
    node_name: 'Прямой туннель S2 (Франкфурт)',
    node_type: 'direct',
    protocol: 'mieru',
    last_handshake: '5 минут назад',
    last_handshake_epoch: Math.floor(Date.now() / 1000) - 300,
    total_traffic_bytes: 314572800,
    month_traffic_bytes: 314572800,
    total_traffic_formatted: '300.00 MB',
    month_traffic_formatted: '300.00 MB',
    config: JSON.stringify({
      protocol_type: 'mieru',
      server: 's2.example.net',
      server_port: 28443,
      transport: 'TCP',
      username: 'u1_work_laptop',
      password: 'demo_mieru_secret_password_456',
    }, null, 2),
    vpn_uri: 'mierus://u1_work_laptop:demo_mieru_secret_password_456@s2.example.net:28443?profile=u1_work_laptop&port=28443&protocol=TCP#u1_work_laptop',
    created_at: new Date(Date.now() - 86400000 * 1).toISOString(),
  },
];

export const mockApi = {
  async login(username: string, _password: string): Promise<{ token: string; user: User }> {
    const user = mockUsers.find((u) => u.username.toLowerCase() === username.toLowerCase());
    if (!user) {
      throw new Error('Пользователь не найден (в Mock режиме)');
    }
    if (!user.is_active) {
      throw new Error('Учетная запись ожидает подтверждения администратором.');
    }
    mockCurrentUser = user;
    localStorage.setItem('token', 'mock-jwt-token-' + user.username);
    return { token: 'mock-jwt-token-' + user.username, user };
  },

  async authenticateTelegramMiniApp(initData: string): Promise<TelegramMiniAppAuthResponse> {
    const forcedRole = localStorage.getItem('mock_tma_role');
    if (initData === 'mock_unlinked' || forcedRole === 'unlinked') {
      const err: any = new Error('Ваш Telegram-аккаунт еще не подключен к Avari Keys. Подключите аккаунт через команду /link в боте.');
      err.error = 'unlinked_chat';
      err.is_linked = false;
      throw err;
    }

    const role = forcedRole || (initData.includes('admin') ? 'admin' : 'user');
    let user: User;
    if (role === 'admin') {
      user = mockUsers.find((u) => u.role === 'admin') || mockUsers[0];
    } else {
      user = mockUsers.find((u) => u.username === 'alice') || mockUsers[1];
    }

    mockCurrentUser = user;
    const token = 'mock-jwt-token-' + user.username;
    localStorage.setItem('token', token);
    return {
      token,
      user,
      is_admin: user.role === 'admin',
      is_linked: true,
    };
  },

  async setDemoUser(username: string): Promise<User> {
    const user = mockUsers.find((u) => u.username.toLowerCase() === username.toLowerCase());
    if (user) {
      mockCurrentUser = user;
      localStorage.setItem('token', 'mock-jwt-token-' + user.username);
      return user;
    }
    return mockCurrentUser;
  },

  async register(username: string, _password: string): Promise<{ message: string; user: User }> {
    const newUser: User = {
      id: mockUsers.length + 1,
      username,
      role: 'user',
      is_active: false,
      is_pro: false,
      created_at: new Date().toISOString(),
    };
    mockUsers.push(newUser);
    return { message: 'Регистрация успешна, ожидайте модерации', user: newUser };
  },

  async requestPasswordReset(username: string, _newPassword: string): Promise<{ message: string }> {
    const user = mockUsers.find((u) => u.username.toLowerCase() === username.trim().toLowerCase());
    if (!user) {
      throw new Error('Пользователь не найден');
    }
    user.has_pending_password_reset = true;
    return { message: 'Запрос на сброс пароля отправлен администратору' };
  },

  async getMe(): Promise<User> {
    return mockCurrentUser;
  },

  async updateProfile(data: { username?: string; password?: string }): Promise<{ token: string; user: User }> {
    if (data.username) {
      mockCurrentUser.username = data.username;
      const found = mockUsers.find((u) => u.id === mockCurrentUser.id);
      if (found) found.username = data.username;
    }
    return {
      token: 'mock-jwt-token-' + mockCurrentUser.username,
      user: { ...mockCurrentUser },
    };
  },

  logout() {
    localStorage.removeItem('token');
  },

  async getNodes(): Promise<NodePublic[]> {
    return mockNodes.filter((n) => n.is_active).map((n) => ({
      id: n.id,
      name: n.name,
      type: n.type,
      country_code: n.country_code,
      is_mobile_optimized: n.is_mobile_optimized,
      is_backup: n.is_backup,
      has_hysteria: n.has_hysteria,
      has_mieru: n.has_mieru,
      has_vless: n.has_vless,
      is_active: n.is_active,
      is_blocked: n.is_blocked,
      blocked_reason: n.blocked_reason,
      online: Boolean(n.online && !n.is_blocked),
      latency_ms: n.latency_ms,
      server_status: {
        state: n.is_blocked ? 'blocked' : n.online ? 'online' : 'offline',
        reason: n.is_blocked ? n.blocked_reason : n.online ? undefined : 'Сервер не отвечает',
        checked_at: n.server_status?.checked_at || new Date().toISOString(),
      },
      created_at: n.created_at,
    }));
  },

  async getKeys(): Promise<ClientConfigSummary[]> {
    return mockKeys
      .filter((k) => k.user_id === mockCurrentUser.id)
      .map((k) => {
        const matchedNode = mockNodes.find((n) => n.id === k.node_id);
        return {
          id: k.id,
          user_id: k.user_id,
          node_id: k.node_id,
          client_name: k.client_name,
          device_name: k.device_name,
          node_name: k.node_name,
          node_type: k.node_type,
          node_country_code: matchedNode?.country_code,
          protocol: k.protocol || 'awg',
          route_blocked_resources: k.route_blocked_resources,
          last_handshake: k.last_handshake || '10 минут назад',
          total_traffic_bytes: k.total_traffic_bytes || 524288000,
          month_traffic_bytes: k.month_traffic_bytes || 524288000,
          total_traffic_formatted: k.total_traffic_formatted || '500.00 MB',
          month_traffic_formatted: k.month_traffic_formatted || '500.00 MB',
          created_at: k.created_at,
        };
      });
  },

  async createKey(nodeId: number, deviceName: string, psk?: boolean, protocol?: ProtocolType, routeBlockedResources = false): Promise<ClientConfigDetail> {
    if (!mockCurrentUser.is_active) throw new Error('Учётная запись не активирована');
    deviceName = deviceName.trim() || 'device';
    if (Array.from(deviceName).length > MAX_KEY_NAME_LENGTH) {
      throw new Error('Название устройства должно быть не длиннее 64 символов');
    }
    if (mockKeys.some((key) => key.user_id === mockCurrentUser.id && normalizeKeyName(key.device_name) === normalizeKeyName(deviceName))) {
      throw new KeyNameConflictError();
    }
    const node = mockNodes.find((n) => n.id === nodeId);
    if (protocol === 'vless' && node?.has_vless && !node.online) {
      throw new VlessUnavailableError('slave_health');
    }
    const nodeName = node ? node.name : 'Unknown Node';
    const nodeType = node ? node.type : 'direct';
    const id = Math.max(0, ...mockKeys.map(key => key.id)) + 1;
    const cleanDevice = sanitizeDeviceName(deviceName);
    const suffix = `_demo${id}`;
    const clientName = `u${mockCurrentUser.id}_${cleanDevice}`.slice(0, MAX_KEY_NAME_LENGTH - suffix.length) + suffix;
    const pskLine = psk ? '\nPresharedKey = aMockPresharedKeyForShadowrocket12345=' : '';

    let config = `[Interface]
Address = 10.${nodeType === 'cascade' ? '7' : '8'}.0.${id + 4}/32
PrivateKey = aMockGeneratedPrivateKeyForDemo_${clientName}=
Jc = 4
Jmin = 40
Jmax = 70
S1 = 15
S2 = 25
H1 = 1
H2 = 2
H3 = 3
H4 = 4

[Peer]
PublicKey = aMockServerPublicKeyForNode_${nodeId}=${pskLine}
Endpoint = 198.51.100.${nodeId}:51820
AllowedIPs = 0.0.0.0/0, ::/0
PersistentKeepalive = 25`;

    let vpnUri = `vpn://eyJob3N0TmFtZSI6IjE5OC41MS4xMDAuJHtub2RlSWR9IiwiZGVzY3JpcHRpb24iOiJBdmFyaSBLZXlzICR7dHJhbnNsaXREZXZpY2V9IiwiY29uZmlnIjoie1wiZG5zMVwiOlwiMS4xLjEuMVwiLFwicG9ydFwiOjUxODIwLFwicHJvdG9jb2xcIjpcImF3Z1wifSJ9`;

    if (protocol === 'hysteria2') {
      vpnUri = `hysteria2://demo_password_123@s2.example.net:443/?sni=s2.example.net&insecure=0#${clientName}`;
      config = `server: s2.example.net:443
auth: demo_password_123
tls:
  sni: s2.example.net
  insecure: false
bandwidth:
  up: 50 mbps
  down: 200 mbps`;
    } else if (protocol === 'vless') {
      if (!node?.has_vless || node.type !== 'direct' || !node.online || !node.is_active || !mockCurrentUser.is_active || (node.is_backup && !mockCurrentUser.is_pro && mockCurrentUser.role !== "admin")) throw new Error('VLESS недоступен');
      const uuid = crypto.randomUUID();
      const profile = { protocol_type: 'vless', server: 'direct.example.net', server_port: 443, uuid, flow: 'xtls-rprx-vision', fingerprint: 'chrome', sni: 'example.net', reality_short_id: '12345678', reality_public_key: 'jNXHt1yRo0vDuchQlIP6Z0ZvjT3KtzVI-T4E7RoLJS0' };
      config = JSON.stringify(profile, null, 2);
      vpnUri = 'vless://' + uuid + '@direct.example.net:443?security=reality&type=tcp&encryption=none&flow=xtls-rprx-vision&fp=chrome&sni=example.net&sid=12345678&pbk=' + profile.reality_public_key + '#' + clientName;
    } else if (protocol === 'mieru') {
      const port = 28443;
      const server = '192.0.2.20';
      const pass = 'demo_mieru_pass_' + Math.random().toString(36).substring(2, 10);
      config = JSON.stringify(
        {
          protocol_type: 'mieru',
          server,
          server_port: port,
          transport: 'TCP',
          username: clientName,
          password: pass,
        },
        null,
        2
      );
      vpnUri = `mierus://${clientName}:${pass}@${server}:${port}?profile=${clientName}&port=${port}&protocol=TCP#${clientName}`;
    }

    if ((!protocol || protocol === 'awg') && routeBlockedResources) {
      const routes = ['31.13.64.0/18', '142.250.0.0/15', '149.154.160.0/20', '104.18.0.0/15'];
      config = config.replace(/AllowedIPs\s*=\s*([^\n]+)/, `AllowedIPs = ${routes.join(', ')}`);
    }

    const newKeyDetail: ClientConfigDetail & { user_id: number } = {
      id,
      user_id: mockCurrentUser.id,
      client_name: clientName,
      device_name: deviceName,
      node_id: nodeId,
      node_name: nodeName,
      node_type: nodeType,
      protocol: protocol || 'awg',
      route_blocked_resources: routeBlockedResources,
      config,
      vpn_uri: vpnUri,
      created_at: new Date().toISOString(),
    };

    mockKeys.unshift(newKeyDetail);
    return newKeyDetail;
  },

  async getKey(id: number): Promise<ClientConfigDetail> {
    const key = mockKeys.find((k) => k.id === id);
    if (!key) throw new Error('Ключ не найден');
    return key;
  },

  async updateKeyRoutes(id: number, enabled: boolean): Promise<boolean> {
    const key = mockKeys.find((k) => k.id === id);
    if (!key) throw new Error('Ключ не найден');
    if (key.protocol && key.protocol !== 'awg') throw new Error('Маршруты доступны только для AWG');
    key.route_blocked_resources = enabled;
    const lines = key.config.split(/\r?\n/);
    const i = lines.findIndex((line) => /^AllowedIPs\s*=/i.test(line));
    if (i >= 0) lines[i] = enabled ? 'AllowedIPs = 31.13.64.0/18, 142.250.0.0/15, 149.154.160.0/20, 104.18.0.0/15' : 'AllowedIPs = 0.0.0.0/0, ::/0';
    key.config = lines.join('\n');
    key.qr_code = undefined;
    key.vpn_qr_code = undefined;
    key.vpn_uri = undefined;
    return enabled;
  },

  async deleteKey(id: number): Promise<{ success: boolean; message: string }> {
    mockKeys = mockKeys.filter((k) => k.id !== id);
    return { success: true, message: 'Ключ успешно удален' };
  },

  // Admin
  async getAdminUsers(): Promise<User[]> {
    return [...mockUsers];
  },

  async activateUser(id: number): Promise<{ success: boolean }> {
    const user = mockUsers.find((u) => u.id === id);
    if (user) user.is_active = true;
    return { success: true };
  },

  async deactivateUser(id: number): Promise<{ success: boolean }> {
    const user = mockUsers.find((u) => u.id === id);
    if (user) user.is_active = false;
    return { success: true };
  },

  async setUserRole(id: number, role: 'admin' | 'user'): Promise<{ success: boolean; message: string }> {
    const user = mockUsers.find((u) => u.id === id);
    if (user) {
      user.role = role;
      if (mockCurrentUser.id === id) {
        mockCurrentUser.role = role;
      }
    }
    return { success: true, message: `Роль изменена на ${role}` };
  },

  async setUserPro(id: number, isPro: boolean): Promise<{ success: boolean; message: string }> {
    const user = mockUsers.find((u) => u.id === id);
    if (user) {
      user.is_pro = isPro;
      if (mockCurrentUser.id === id) {
        mockCurrentUser.is_pro = isPro;
      }
    }
    return { success: true, message: `Статус PRO ${isPro ? 'активирован' : 'деактивирован'}` };
  },

  async deleteUser(id: number): Promise<{ success: boolean }> {
    if (mockKeys.some(key => key.protocol === "vless" && key.user_id === id)) throw new Error("Сначала отзовите VLESS-ключи");
    mockUsers = mockUsers.filter((u) => u.id !== id);
    return { success: true };
  },

  async approvePasswordReset(id: number): Promise<{ success: boolean; message: string }> {
    const user = mockUsers.find((u) => u.id === id);
    if (user) {
      user.has_pending_password_reset = false;
    }
    return { success: true, message: 'Сброс пароля успешно одобрен' };
  },

  async rejectPasswordReset(id: number): Promise<{ success: boolean; message: string }> {
    const user = mockUsers.find((u) => u.id === id);
    if (user) {
      user.has_pending_password_reset = false;
    }
    return { success: true, message: 'Запрос на сброс пароля отклонен' };
  },

  async getAdminNodes(): Promise<AdminNode[]> {
    // Simulate minor ping variance
    return mockNodes.map((n) => ({
      ...n,
      latency_ms: n.online ? Math.floor(20 + Math.random() * 25) : undefined,
      api_status: mockNodeAPIStatus(n),
      server_status: n.server_status || {
        state: n.is_blocked ? 'blocked' : n.online ? 'green' : 'red',
        checked_at: new Date().toISOString(),
        reason: n.is_blocked ? 'Прямой доступ к узлу заблокирован из РФ' : n.online ? 'Служба AWG активна, отклик в норме' : 'Узел не отвечает на запросы Slave API',
      },
      network_status: n.network_status || {
        state: n.id === 3 ? 'yellow' : 'green',
        checked_at: new Date().toISOString(),
        reason: n.id === 3 ? 'TCP-порт заблокирован ТСПУ, UDP VPN работает' : 'Все контрольные точки M0/S0 доступны',
      },
      network_probes: n.network_probes || (n.id === 3 ? [
        {
          node_id: n.id,
          source: 'M0 (Москва)',
          interface: 'enp1s0',
          state: 'yellow',
          reason: 'TCP-порт (HTTP/S) заблокирован ТСПУ/провайдером. Замаскированный UDP-трафик VPN (AmneziaWG/Hysteria2) работает независимо',
          checked_at: new Date().toISOString(),
          checks: [
            { kind: 'dns', target: `s${n.id}.avari.dev`, ok: true, latency_ms: 12 },
            { kind: 'ip_icmp', target: `192.0.2.${20 + n.id}`, ok: true, latency_ms: n.latency_ms || 190 },
            { kind: 'domain_icmp', target: `s${n.id}.avari.dev`, ok: true, latency_ms: (n.latency_ms || 190) + 1 },
            { kind: 'domain_tcp', target: `s${n.id}.avari.dev:443`, ok: false, latency_ms: 0, error: 'dial tcp: i/o timeout (ТСПУ)' },
            { kind: 'udp_awg', target: `192.0.2.${20 + n.id}:443`, ok: true, latency_ms: 45 },
          ],
        },
        {
          node_id: n.id,
          source: 'S0 (Зарубеж)',
          interface: 'awg0',
          state: 'green',
          reason: 'Контрольная точка за рубежом доступна',
          checked_at: new Date().toISOString(),
          checks: [
            { kind: 'ip_icmp', target: `192.0.2.${20 + n.id}`, ok: true, latency_ms: 28 },
            { kind: 'domain_tcp', target: `s${n.id}.avari.dev:443`, ok: true, latency_ms: 32 },
            { kind: 'udp_awg', target: `192.0.2.${20 + n.id}:443`, ok: true, latency_ms: 30 },
          ],
        },
      ] : [
        {
          node_id: n.id,
          source: 'M0 (Москва)',
          interface: 'eth0',
          state: 'green',
          checked_at: new Date().toISOString(),
          checks: [
            { kind: 'dns', target: `s${n.id}.vpn.test`, ok: true, latency_ms: 6 },
            { kind: 'ip_icmp', target: `192.0.2.${20 + n.id}`, ok: true, latency_ms: n.latency_ms || 25 },
            { kind: 'domain_tcp', target: `192.0.2.${20 + n.id}:8081`, ok: true, latency_ms: (n.latency_ms || 25) + 2 },
            { kind: 'udp_awg', target: `192.0.2.${20 + n.id}:51820`, ok: true, latency_ms: n.latency_ms || 25 },
          ],
        },
        {
          node_id: n.id,
          source: 'S0 (Зарубеж)',
          interface: 'awg0',
          state: 'green',
          checked_at: new Date().toISOString(),
          checks: [
            { kind: 'ip_icmp', target: `192.0.2.${20 + n.id}`, ok: true, latency_ms: 12 },
            { kind: 'domain_tcp', target: `192.0.2.${20 + n.id}:8081`, ok: true, latency_ms: 14 },
          ],
        },
      ]),
    }));
  },

  async getAdminNode(id: number): Promise<NodeDetailResponse> {
    // Test-only failure hook for the admin session/polling regression.
    if (typeof localStorage !== 'undefined' && localStorage.getItem('avari_mock_fail_node') === String(id)) {
      const calls = Number(localStorage.getItem('avari_mock_node_calls') || '0') + 1;
      localStorage.setItem('avari_mock_node_calls', String(calls));
      throw new Error('Unauthorized');
    }
    const node = mockNodes.find((n) => n.id === id);
    if (!node) {
      throw new Error(`Node #${id} not found`);
    }

    const matchedKeys = mockKeys
      .filter((k) => k.node_id === id)
      .map((k) => ({
        id: k.id,
        user_id: k.user_id,
        username: mockUsers.find((u) => u.id === k.user_id)?.username || 'user',
        node_id: k.node_id,
        client_name: k.client_name,
        device_name: k.device_name,
        node_name: k.node_name,
        node_type: k.node_type,
        node_country_code: node.country_code,
        protocol: k.protocol,
        last_handshake: k.last_handshake || '5 минут назад',
        total_traffic_bytes: k.total_traffic_bytes,
        month_traffic_bytes: k.month_traffic_bytes,
        total_traffic_formatted: k.total_traffic_formatted,
        month_traffic_formatted: k.month_traffic_formatted,
        created_at: k.created_at,
      }));

    return {
      ...node,
      latency_ms: node.online ? Math.floor(22 + Math.random() * 15) : undefined,
      api_status: mockNodeAPIStatus(node),
      server_status: node.server_status || {
        state: node.online ? 'green' : 'red',
        checked_at: new Date().toISOString(),
        reason: node.online ? 'Служба AWG активна, отклик в норме' : 'Узел не отвечает на запросы Slave API',
      },
      network_status: node.network_status || {
        state: 'green',
        checked_at: new Date().toISOString(),
        reason: 'Все контрольные точки M0/S0 доступны',
      },
      network_probes: node.network_probes || (node.id === 3 ? [
        {
          node_id: node.id,
          source: 'M0 (Москва)',
          interface: 'enp1s0',
          state: 'yellow',
          reason: 'TCP-порт (HTTP/S) заблокирован ТСПУ/провайдером. Замаскированный UDP-трафик VPN (AmneziaWG/Hysteria2) работает независимо',
          checked_at: new Date().toISOString(),
          checks: [
            { kind: 'dns', target: `s${node.id}.avari.dev`, ok: true, latency_ms: 12 },
            { kind: 'ip_icmp', target: `192.0.2.${20 + node.id}`, ok: true, latency_ms: node.latency_ms || 190 },
            { kind: 'domain_icmp', target: `s${node.id}.avari.dev`, ok: true, latency_ms: (node.latency_ms || 190) + 1 },
            { kind: 'domain_tcp', target: `s${node.id}.avari.dev:443`, ok: false, latency_ms: 0, error: 'dial tcp: i/o timeout (ТСПУ)' },
            { kind: 'udp_awg', target: `192.0.2.${20 + node.id}:443`, ok: true, latency_ms: 45 },
          ],
        },
        {
          node_id: node.id,
          source: 'S0 (Зарубеж)',
          interface: 'awg0',
          state: 'green',
          reason: 'Контрольная точка за рубежом доступна',
          checked_at: new Date().toISOString(),
          checks: [
            { kind: 'ip_icmp', target: `192.0.2.${20 + node.id}`, ok: true, latency_ms: 28 },
            { kind: 'domain_tcp', target: `s${node.id}.avari.dev:443`, ok: true, latency_ms: 32 },
            { kind: 'udp_awg', target: `192.0.2.${20 + node.id}:443`, ok: true, latency_ms: 30 },
          ],
        },
      ] : [
        {
          node_id: node.id,
          source: 'M0 (Москва)',
          interface: 'eth0',
          state: 'green',
          checked_at: new Date().toISOString(),
          checks: [
            { kind: 'dns', target: `s${node.id}.vpn.test`, ok: true, latency_ms: 6 },
            { kind: 'ip_icmp', target: `192.0.2.${20 + node.id}`, ok: true, latency_ms: node.latency_ms || 25 },
            { kind: 'domain_tcp', target: `192.0.2.${20 + node.id}:8081`, ok: true, latency_ms: (node.latency_ms || 25) + 2 },
            { kind: 'udp_awg', target: `192.0.2.${20 + node.id}:51820`, ok: true, latency_ms: node.latency_ms || 25 },
          ],
        },
        {
          node_id: node.id,
          source: 'S0 (Зарубеж)',
          interface: 'awg0',
          state: 'green',
          checked_at: new Date().toISOString(),
          checks: [
            { kind: 'ip_icmp', target: `192.0.2.${20 + node.id}`, ok: true, latency_ms: 12 },
            { kind: 'domain_tcp', target: `192.0.2.${20 + node.id}:8081`, ok: true, latency_ms: 14 },
          ],
        },
      ]),
      health: {
        status: node.online ? 'ok' : 'degraded',
        service: 'amneziawg-slave',
        awg_available: node.online,
        hysteria_available: Boolean(node.has_hysteria),
        mieru_available: Boolean(node.has_mieru),
        vless_available: Boolean(node.online && node.has_vless),
        vless_reason: node.has_vless && !node.online ? 'slave_health' : undefined,
        version: '1.10.7',
      },
      stats: {
        active_peers: matchedKeys.length,
        uptime: '18 дней, 4 часа',
        total_rx: 18450124000,
        total_tx: 29810450000,
      },
      egress: node.type === 'cascade' ? {
        active_interface: mockEgressActive[node.id] || 'awg1',
        available_interfaces: ['awg1', 'awg3', 'awg4', 'awg5'],
        targets: [
          { interface: 'awg1', node: 'S1', label: 'S1 Нидерланды (Амстердам)', endpoint: '192.0.2.20:51821', available: true },
          { interface: 'awg3', node: 'S3', label: 'S3 Германия (Франкфурт)', endpoint: '192.0.2.22:51820', available: true },
          { interface: 'awg4', node: 'S4', label: 'S4 Швеция (Стокгольм)', endpoint: '192.0.2.24:51820', available: true },
          { interface: 'awg5', node: 'S5P', label: 'S5P Нидерланды PRO (Амстердам)', endpoint: '192.0.2.26:51820', available: true },
        ],
      } : undefined,
      failover: node.type === 'cascade' ? {
        in_cooldown: false,
        consecutive_failures: 0,
        failure_threshold: 2,
      } : undefined,
      client_keys: matchedKeys,
    };
  },

  async diagnoseAdminNode(id: number): Promise<NodeDetailResponse> {
    await new Promise((resolve) => setTimeout(resolve, 600));
    return this.getAdminNode(id);
  },

  async addAdminNode(
    name: string,
    type: 'cascade' | 'direct',
    apiUrl: string,
    _apiKey: string,
    isMobileOptimized?: boolean,
    countryCode?: string,
    providerUrl?: string,
    isBackup?: boolean,
    hasHysteria?: boolean,
    hasMieru?: boolean,
    hasVless?: boolean,
    portProfile?: 'stealth_quic' | 'classic_awg' | 'custom',
    awgPort?: number,
    hysteriaPort?: number
  ): Promise<AdminNode> {
    const profile = portProfile || 'classic_awg';
    let defaultAwg = 443;
    let defaultHy = 8443;
    if (profile === 'stealth_quic') {
      defaultAwg = 51820;
      defaultHy = 443;
    }
    const newNode: AdminNode = {
      id: mockNodes.length + 1,
      name,
      type,
      country_code: countryCode?.toUpperCase() || '',
      provider_url: providerUrl || '',
      api_url: apiUrl,
      is_mobile_optimized: Boolean(isMobileOptimized),
      is_backup: Boolean(isBackup),
      has_hysteria: Boolean(hasHysteria),
      has_mieru: Boolean(hasMieru),
      has_vless: type === "direct" && Boolean(hasVless),
      port_profile: profile,
      awg_port: awgPort || defaultAwg,
      hysteria_port: hysteriaPort || defaultHy,
      is_active: true,
      online: true,
      latency_ms: Math.floor(20 + Math.random() * 20),
      created_at: new Date().toISOString(),
    };
    mockNodes.push(newNode);
    return newNode;
  },

  async updateAdminNode(
    id: number,
    data: {
      name: string;
      type: 'cascade' | 'direct';
      apiUrl: string;
      apiKey?: string;
      isMobileOptimized?: boolean;
      isBackup?: boolean;
      hasHysteria?: boolean;
      hasMieru?: boolean;
      hasVless?: boolean;
      countryCode?: string;
      providerUrl?: string;
      portProfile?: 'stealth_quic' | 'classic_awg' | 'custom';
      awgPort?: number;
      hysteriaPort?: number;
      isActive?: boolean;
      isDecommissioning?: boolean;
    }
  ): Promise<AdminNode> {
    const node = mockNodes.find((n) => n.id === id);
    if (!node) {
      throw new Error('Узел не найден');
    }
    node.name = data.name;
    node.type = data.type;
    node.api_url = data.apiUrl;
    node.country_code = data.countryCode?.toUpperCase() || '';
    node.provider_url = data.providerUrl || '';
    node.is_mobile_optimized = Boolean(data.isMobileOptimized);
    if (data.isBackup !== undefined) {
      node.is_backup = Boolean(data.isBackup);
    }
    if (data.hasHysteria !== undefined) {
      node.has_hysteria = Boolean(data.hasHysteria);
    }
    node.has_vless = node.type === "direct" && (data.hasVless ?? node.has_vless ?? false);
    if (data.hasMieru !== undefined) {
      node.has_mieru = Boolean(data.hasMieru);
    }
    if (data.portProfile !== undefined) {
      node.port_profile = data.portProfile;
    }
    if (data.awgPort !== undefined) {
      node.awg_port = data.awgPort;
    }
    if (data.hysteriaPort !== undefined) {
      node.hysteria_port = data.hysteriaPort;
    }
    if (data.isDecommissioning !== undefined) {
      node.is_decommissioning = Boolean(data.isDecommissioning);
      if (node.is_decommissioning) {
        node.is_active = false;
      }
    }
    if (data.isActive !== undefined) {
      if (data.isActive && node.is_decommissioning) {
        throw new Error('Сервер помечен как выводимый из эксплуатации');
      }
      node.is_active = Boolean(data.isActive);
    }
    return { ...node };
  },

  async deleteAdminNode(id: number): Promise<{ success: boolean }> {
    if (mockKeys.some(key => key.protocol === "vless" && key.node_id === id)) throw new Error("Сначала отзовите VLESS-ключи");
    mockNodes = mockNodes.filter((n) => n.id !== id);
    return { success: true };
  },

  async restartNode(id: number): Promise<{ success: boolean; message: string }> {
    await new Promise((resolve) => setTimeout(resolve, 800)); // simulate brief restart time
    const node = mockNodes.find((n) => n.id === id);
    return {
      success: true,
      message: `Сервис AmneziaWG на ноде "${node?.name || id}" успешно перезапущен`,
    };
  },

  async backupNode(id: number): Promise<{ timestamp: string; backup_data: string }> {
    await new Promise((resolve) => setTimeout(resolve, 500));
    return {
      timestamp: new Date().toISOString(),
      backup_data: `UEsDBBQAAAAIAAWG...mock_tar_gz_backup_data_for_node_${id}...`,
    };
  },

  async restoreNode(id: number, _backupData: string): Promise<{ success: boolean; message: string }> {
    await new Promise((resolve) => setTimeout(resolve, 1000));
    const node = mockNodes.find((n) => n.id === id);
    return {
      success: true,
      message: `Конфигурация ноды "${node?.name || id}" успешно восстановлена из резервной копии`,
    };
  },

  async getNodeEgress(_id: number) {
    await new Promise((resolve) => setTimeout(resolve, 200));
    return {
      active_interface: 'awg1',
      available_interfaces: ['awg1', 'awg2', 'awg3'],
      targets: [
        {
          interface: 'awg1',
          node: 'S1',
          label: 'S1 — Нидерланды',
          endpoint: '192.0.2.10',
          available: true,
          passed_checks: 5,
          total_checks: 5,
          handshake_age_sec: 18,
          is_frozen: false,
          checks: [
            { name: 'ip', target: 'api.ipify.org', ok: true, status: 200 },
            { name: 'telegram', target: 'api.telegram.org', ok: true, status: 302 },
            { name: 'chatgpt', target: 'chatgpt.com', ok: true, status: 200 },
            { name: 'grok', target: 'grok.com', ok: true, status: 200 },
            { name: 'meta', target: 'instagram.com', ok: true, status: 200 },
          ],
        },
        {
          interface: 'awg2',
          node: 'S2',
          label: 'S2 — Финляндия',
          endpoint: '192.0.2.20',
          available: true,
          passed_checks: 5,
          total_checks: 5,
          handshake_age_sec: 45,
          is_frozen: false,
          checks: [
            { name: 'ip', target: 'icanhazip.com', ok: true, status: 200 },
            { name: 'telegram', target: 'api.telegram.org', ok: true, status: 302 },
            { name: 'chatgpt', target: 'chatgpt.com', ok: true, status: 200 },
            { name: 'grok', target: 'grok.com', ok: true, status: 200 },
            { name: 'meta', target: 'instagram.com', ok: true, status: 200 },
          ],
        },
        {
          interface: 'awg3',
          node: 'S4',
          label: 'S4 — Швеция',
          endpoint: '192.0.2.3',
          available: false,
          reason: 'Сессия WireGuard зависла: последнее рукопожатие 420 сек назад (0 B получено)',
          passed_checks: 0,
          total_checks: 5,
          handshake_age_sec: 420,
          is_frozen: true,
          recommendation: 'systemctl restart awg-quick@awg3',
          checks: [
            { name: 'ip', target: 'api.ipify.org', ok: false, error: 'connection timed out' },
            { name: 'telegram', target: 'api.telegram.org', ok: false, error: 'connection timed out' },
            { name: 'chatgpt', target: 'chatgpt.com', ok: false, error: 'connection timed out' },
            { name: 'grok', target: 'grok.com', ok: false, error: 'connection timed out' },
            { name: 'meta', target: 'instagram.com', ok: false, error: 'connection timed out' },
          ],
        },
      ],
      details: 'Mock active egress dev in table 100 is awg1',
    };
  },

  async switchNodeEgress(id: number, targetInterface: string): Promise<{ success: boolean; message: string }> {
    await new Promise((resolve) => setTimeout(resolve, 400));
    mockEgressActive[id] = targetInterface;
    return {
      success: true,
      message: `Шлюз выхода каскада переключен на ${targetInterface}`,
    };
  },

  async restartNodeEgress(id: number, targetInterface: string): Promise<{ success: boolean; message: string }> {
    await new Promise((resolve) => setTimeout(resolve, 350));
    return {
      success: true,
      message: `Туннель ${targetInterface} узла #${id} успешно перезапущен`,
    };
  },

  async updateAdminNodeFailover(
    id: number,
    autoFailoverEnabled: boolean,
    failoverPriority: string[]
  ): Promise<AdminNode> {
    await new Promise((resolve) => setTimeout(resolve, 250));
    const node = mockNodes.find((n) => n.id === id);
    if (!node) {
      throw new Error(`Node #${id} not found`);
    }
    node.auto_failover_enabled = autoFailoverEnabled;
    node.failover_priority = [...failoverPriority];
    return { ...node };
  },

  async blockAdminNode(id: number, reason?: string): Promise<{ success: boolean; message: string }> {
    await new Promise((resolve) => setTimeout(resolve, 200));
    const node = mockNodes.find((n) => n.id === id);
    if (!node) {
      throw new Error(`Node #${id} not found`);
    }
    const finalReason = reason || 'Прямой доступ к узлу заблокирован из РФ';
    node.is_blocked = true;
    node.blocked_reason = finalReason;
    node.blocked_at = new Date().toISOString();
    node.unblock_check_at = new Date().toISOString();
    node.online = false;
    node.server_status = {
      state: 'blocked',
      checked_at: new Date().toISOString(),
      reason: finalReason,
    };

    if (!mockNews.some((news) => news.category === 'incident' && news.title.includes(node.name))) {
      mockNews.unshift({
        id: Math.max(...mockNews.map((n) => n.id), 0) + 1,
        title: `⚠️ [Ограничение доступа] Сервер «${node.name}» временно заблокирован`,
        content: `Зафиксировано ограничение прямого доступа к серверу «${node.name}» из сетей РФ. Другие узлы кластера и каскадные маршруты работают в штатном режиме. Система выполняет автоматическую проверку доступности каждые 15 минут.`,
        category: 'incident',
        is_pinned: true,
        author_name: 'System Sentinel',
        notify_telegram: false,
        created_at: new Date().toISOString(),
        updated_at: new Date().toISOString(),
      });
    }

    return { success: true, message: 'Узел помечен как заблокированный' };
  },

  async unblockAdminNode(id: number): Promise<{ success: boolean; message: string }> {
    await new Promise((resolve) => setTimeout(resolve, 200));
    const node = mockNodes.find((n) => n.id === id);
    if (!node) {
      throw new Error(`Node #${id} not found`);
    }
    node.is_blocked = false;
    node.blocked_reason = undefined;
    node.blocked_at = undefined;
    node.online = true;
    node.latency_ms = 28;
    node.server_status = {
      state: 'green',
      checked_at: new Date().toISOString(),
      reason: 'Связь восстановлена, отклик API 28 ms',
    };

    mockNews = mockNews.filter((news) => !(news.category === 'incident' && news.title.includes(node.name)));

    return { success: true, message: 'Блокировка с узла снята' };
  },

  async checkAdminNodeUnblock(id: number): Promise<CheckUnblockResponse> {
    await new Promise((resolve) => setTimeout(resolve, 350));
    const node = mockNodes.find((n) => n.id === id);
    if (!node) {
      throw new Error(`Node #${id} not found`);
    }
    await this.unblockAdminNode(id);
    return {
      unblocked: true,
      message: `Узел «${node.name}» успешно ответил на проверочный запрос (28 ms). Блокировка снята!`,
      latency_ms: 28,
    };
  },

  async getAdminKeys(params?: {
    search?: string;
    nodeId?: number;
    activity?: 'all' | 'online' | 'active_week' | 'zombies' | 'never';
    page?: number;
    limit?: number;
  }): Promise<PaginatedKeysResponse> {
    let filtered = [...mockKeys];

    if (params?.nodeId) {
      filtered = filtered.filter((k) => k.node_id === params.nodeId);
    }

    if (params?.search) {
      const q = params.search.toLowerCase().trim();
      filtered = filtered.filter((k) => {
        const u = mockUsers.find((user) => user.id === k.user_id);
        const userName = u ? u.username.toLowerCase() : '';
        return (
          k.device_name.toLowerCase().includes(q) ||
          k.client_name.toLowerCase().includes(q) ||
          (k.node_name && k.node_name.toLowerCase().includes(q)) ||
          userName.includes(q)
        );
      });
    }

    const now = Math.floor(Date.now() / 1000);
    if (params?.activity && params.activity !== 'all') {
      filtered = filtered.filter((k) => {
        const epoch = k.last_handshake_epoch || 0;
        switch (params.activity) {
          case 'online': return epoch > 0 && epoch > now - 15 * 60;
          case 'active_week': return epoch > 0 && epoch >= now - 7 * 86400;
          case 'zombies': return epoch <= 0 || epoch < now - 30 * 86400;
          case 'never': return epoch <= 0;
          default: return true;
        }
      });
    }

    // Sort ID descending
    filtered.sort((a, b) => b.id - a.id);

    const page = params?.page && params.page > 0 ? params.page : 1;
    const limit = params?.limit && params.limit > 0 ? params.limit : 10;
    const totalCount = filtered.length;
    const totalPages = Math.max(1, Math.ceil(totalCount / limit));

    const startIndex = (page - 1) * limit;
    const paged = filtered.slice(startIndex, startIndex + limit).map((k) => {
      const u = mockUsers.find((user) => user.id === k.user_id);
      return {
        id: k.id,
        user_id: k.user_id,
        username: u ? u.username : 'User',
        node_id: k.node_id,
        client_name: k.client_name,
        device_name: k.device_name,
        node_name: k.node_name,
        node_type: k.node_type,
        node_country_code: mockNodes.find((n) => n.id === k.node_id)?.country_code,
        protocol: k.protocol || 'awg',
        last_handshake: k.last_handshake || 'Не подключался',
        last_handshake_epoch: k.last_handshake_epoch,
        total_traffic_bytes: k.total_traffic_bytes || 524288000,
        month_traffic_bytes: k.month_traffic_bytes || 524288000,
        total_traffic_formatted: k.total_traffic_formatted || '500.00 MB',
        month_traffic_formatted: k.month_traffic_formatted || '500.00 MB',
        created_at: k.created_at,
      };
    });

    return {
      keys: paged,
      total_count: totalCount,
      page,
      limit,
      total_pages: totalPages,
    };
  },

  async getAdminAuditLogs(params?: AuditLogFilterParams): Promise<PaginatedAuditLogsResponse> {
    let filtered = [...mockLogs];

    if (params?.userId) {
      filtered = filtered.filter((l) => l.user_id === params.userId);
    }

    if (params?.username) {
      const u = params.username.toLowerCase().trim();
      filtered = filtered.filter((l) => l.username.toLowerCase().includes(u));
    }

    if (params?.category) {
      filtered = filtered.filter((l) => l.category === params.category);
    }

    if (params?.action) {
      filtered = filtered.filter((l) => l.action === params.action);
    }

    if (params?.from) {
      const fromTime = new Date(params.from).getTime();
      filtered = filtered.filter((l) => new Date(l.created_at).getTime() >= fromTime);
    }

    if (params?.to) {
      const toTime = new Date(params.to).getTime() + 86400000; // end of day
      filtered = filtered.filter((l) => new Date(l.created_at).getTime() <= toTime);
    }

    const page = params?.page && params.page > 0 ? params.page : 1;
    const limit = params?.limit && params.limit > 0 ? params.limit : 50;
    const totalCount = filtered.length;
    const totalPages = Math.max(1, Math.ceil(totalCount / limit));

    const startIndex = (page - 1) * limit;
    const paged = filtered.slice(startIndex, startIndex + limit);

    return {
      logs: paged,
      total_count: totalCount,
      page,
      limit,
      total_pages: totalPages,
    };
  },

  async cleanupAdminAuditLogs(days: number = 90): Promise<CleanupLogsResponse> {
    const cutoff = Date.now() - days * 86400000;
    const beforeCount = mockLogs.length;
    mockLogs = mockLogs.filter((l) => new Date(l.created_at).getTime() >= cutoff);
    const deleted = beforeCount - mockLogs.length;

    // Log the cleanup action in mock
    mockLogs.unshift({
      id: mockLogs.length + 1,
      user_id: mockCurrentUser.id,
      username: mockCurrentUser.username,
      action: 'admin_logs_cleanup',
      category: 'admin',
      ip_address: '127.0.0.1',
      details: `Очищен журнал аудита старше ${days} дней (удалено записей: ${deleted})`,
      created_at: new Date().toISOString(),
    });

    return {
      success: true,
      message: `Успешно удалено записей старше ${days} дней: ${deleted}`,
      deleted_count: deleted,
    };
  },

  async getDashboardStats(_fresh?: boolean): Promise<DashboardStats> {
    const totalUsers = mockUsers.length;
    const activeUsers = mockUsers.filter((u) => u.is_active).length;
    const pendingUsers = mockUsers.filter((u) => !u.is_active).length;
    const totalKeys = mockKeys.length;
    const activeDevicesOnline = mockKeys.filter(
      (k) => k.last_handshake && !k.last_handshake.includes('Не')
    ).length;

    let totalTrafficBytes = 0;
    let monthTrafficBytes = 0;
    let cascadeTrafficBytes = 0;
    let directTrafficBytes = 0;

    for (const k of mockKeys) {
      const bytes = k.total_traffic_bytes || 524288000;
      const mBytes = k.month_traffic_bytes || 524288000;
      totalTrafficBytes += bytes;
      monthTrafficBytes += mBytes;
      if (k.node_type === 'cascade') {
        cascadeTrafficBytes += bytes;
      } else {
        directTrafficBytes += bytes;
      }
    }

    const combined = cascadeTrafficBytes + directTrafficBytes;
    const cascadePercentage = combined > 0 ? Math.round((cascadeTrafficBytes * 100) / combined) : 50;
    const directPercentage = 100 - cascadePercentage;

    const activeMockNodes = mockNodes.filter((n) => n.is_active !== false);
    const onlineNodes = activeMockNodes.filter((n) => n.online).length;
    const avgLatencyMs =
      onlineNodes > 0
        ? Math.round(
            activeMockNodes.reduce((acc, n) => acc + (n.latency_ms || 25), 0) / activeMockNodes.length
          )
        : 0;

    const nodesOverview = activeMockNodes.map((n) => {
      const nodeKeys = mockKeys.filter((k) => k.node_id === n.id);
      const nodeTraffic = nodeKeys.reduce((acc, k) => acc + (k.total_traffic_bytes || 0), 0);
      return {
        id: n.id,
        name: n.name,
        type: n.type,
        country_code: n.country_code,
        is_backup: n.is_backup,
        is_blocked: n.is_blocked || false,
        active_egress: n.type === 'cascade' ? 'awg3' : undefined,
        online: n.online,
        latency_ms: n.latency_ms || 25,
        peer_count: nodeKeys.length,
        total_traffic_formatted: (nodeTraffic / (1024 * 1024 * 1024)).toFixed(2) + ' GB',
      };
    });

    const formatB = (b: number) => {
      if (b <= 0) return '0 B';
      if (b < 1024) return b + ' B';
      if (b < 1024 * 1024) return (b / 1024).toFixed(2) + ' KB';
      if (b < 1024 * 1024 * 1024) return (b / (1024 * 1024)).toFixed(2) + ' MB';
      if (b < 1024 * 1024 * 1024 * 1024) return (b / (1024 * 1024 * 1024)).toFixed(2) + ' GB';
      return (b / (1024 * 1024 * 1024 * 1024)).toFixed(2) + ' TB';
    };

    return {
      total_users: totalUsers,
      active_users: activeUsers,
      pending_users: mockCurrentUser.role === 'admin' ? pendingUsers : undefined,
      total_keys: totalKeys,
      active_devices_online: activeDevicesOnline,
      total_traffic_bytes: totalTrafficBytes,
      month_traffic_bytes: monthTrafficBytes,
      total_traffic_formatted: formatB(totalTrafficBytes),
      month_traffic_formatted: formatB(monthTrafficBytes),
      total_nodes: activeMockNodes.length,
      online_nodes: onlineNodes,
      avg_latency_ms: avgLatencyMs,
      system_status: onlineNodes === activeMockNodes.length ? 'operational' : 'degraded',
      topology_breakdown: {
        cascade_traffic_bytes: cascadeTrafficBytes,
        direct_traffic_bytes: directTrafficBytes,
        cascade_traffic_formatted: formatB(cascadeTrafficBytes),
        direct_traffic_formatted: formatB(directTrafficBytes),
        cascade_percentage: cascadePercentage,
        direct_percentage: directPercentage,
      },
      nodes: nodesOverview,
      generated_at: new Date().toISOString(),
    };
  },

  // Billing Mock Methods
  async getBillingStatus(): Promise<BillingStatus> {
    initializeMockBilling();
    const user = mockCurrentUser;
    const history = mockBillingRecords.filter((r) => r.user_id === user.id);
    const lastPaidAt = history.find((r) => r.status === 'confirmed')?.created_at;
    const nextDueAt = mockPaidUntil[user.id] ?? Date.parse(user.created_at) + 30 * 86400000;
    const daysRemaining = Math.ceil((nextDueAt - Date.now()) / 86400000);
    const snoozedUntil = mockSnoozeMap[user.id];
    const pending = history.some((r) => r.status === 'pending');
    const snoozed = !!snoozedUntil && Date.now() < Date.parse(snoozedUntil);
    const status: BillingStatus['status'] = pending ? 'pending' : daysRemaining <= 0 ? (snoozed ? 'snoozed' : 'due') : 'paid';
    const keyCount = mockKeys.filter((k) => k.user_id === user.id).length;
    const month = new Date().toISOString().substring(0, 7);
    const cents = mockAllocations.filter((a) => a.month === month).reduce((sum, a) => sum + a.cents, 0);
    const costCents = mockNodes.reduce((sum, n) => sum + Math.round((mockNodeCosts[n.id] ?? 0) * 100), 0);
    return {
      is_due: status === 'due', days_remaining: daysRemaining, next_due_at: new Date(nextDueAt).toISOString(),
      last_paid_at: lastPaidAt, snoozed_until: snoozedUntil, status, is_pro: !!user.is_pro,
      key_count: keyCount, recommended_amount: mockRecommended(user), history,
      collection: { month, collected: cents / 100, target: Math.floor((costCents * 3 + 1) / 2) / 100 },
    };
  },

  async payDues(amount?: number, note = ''): Promise<BillingStatus> {
    initializeMockBilling();
    validateMockAmount(amount);
    if (new TextEncoder().encode(note).length > 2000) throw new Error('Комментарий слишком длинный');
    mockBillingRecords.unshift({ id: nextMockBillingID(), user_id: mockCurrentUser.id, username: mockCurrentUser.username,
      amount: amount!, currency: 'RUB', period_month: new Date().toISOString().substring(0, 7),
      status: 'pending', note, created_at: new Date().toISOString() });
    return this.getBillingStatus();
  },

  async snoozeReminder(days: number = 1): Promise<BillingStatus> {
    mockSnoozeMap[mockCurrentUser.id] = new Date(Date.now() + (days || 1) * 86400000).toISOString();
    return this.getBillingStatus();
  },

  async getAdminBilling(): Promise<AdminBillingSummary> {
    initializeMockBilling();
    const dueCount = mockUsers.filter((u) => u.is_active &&
      !mockBillingRecords.some((r) => r.user_id === u.id && r.status === 'pending') &&
      Date.now() >= (mockPaidUntil[u.id] ?? Date.parse(u.created_at) + 30 * 86400000) &&
      !(mockSnoozeMap[u.id] && Date.now() < Date.parse(mockSnoozeMap[u.id]))).length;
    return { total_payments: mockBillingRecords.filter((r) => r.status === 'confirmed').length,
      users_due_count: dueCount, total_users: mockUsers.length, records: [...mockBillingRecords],
      node_costs: mockNodes.map((n) => ({ id: n.id, name: n.name, monthly_cost: mockNodeCosts[n.id] ?? 0 })) };
  },

  async reviewBillingPayment(id: number, action: 'confirm' | 'reject'): Promise<void> {
    initializeMockBilling();
    const rec = mockBillingRecords.find((r) => r.id === id);
    if (!rec || rec.status !== 'pending') throw new Error('Заявка уже рассмотрена');
    if (action === 'confirm') applyMockPayment(rec, Date.now());
    rec.status = action === 'confirm' ? 'confirmed' : 'rejected';
  },

  async recordBillingPayment(userId: number, amount: number, note: string): Promise<BillingRecord> {
    initializeMockBilling(); validateMockAmount(amount);
    if (new TextEncoder().encode(note).length > 2000) throw new Error('Комментарий слишком длинный');
    const user = mockUsers.find((u) => u.id === userId);
    if (!user) throw new Error('Пользователь не найден');
    const rec: BillingRecord = { id: nextMockBillingID(), user_id: user.id, username: user.username, amount,
      currency: 'RUB', period_month: new Date().toISOString().substring(0, 7), status: 'confirmed', note, created_at: new Date().toISOString() };
    applyMockPayment(rec, Date.now()); mockBillingRecords.unshift(rec); return rec;
  },

  async setBillingNodeCost(id: number, monthlyCost: number): Promise<void> {
    if (!mockNodes.some((n) => n.id === id)) throw new Error('Сервер не найден');
    validateMockAmount(monthlyCost, true); mockNodeCosts[id] = monthlyCost;
  },

  async getBillingRequisites(): Promise<BillingRequisites> {
    return { ...mockRequisites };
  },

  async updateBillingRequisites(req: BillingRequisites): Promise<BillingRequisites> {
    mockRequisites = { ...req };
    return { ...mockRequisites };
  },

  async getTelegramStatus(): Promise<TelegramStatusResponse> {
    await new Promise((resolve) => setTimeout(resolve, 200));
    return {
      enabled: mockTelegramSettings.enabled,
      bot_username: mockTelegramSettings.bot_username || 'AvariKeysBot',
      settings: { ...mockTelegramSettings },
      subscribers: [...mockTelegramSubscribers],
      total_subscribers: mockTelegramSubscribers.length,
    };
  },

  async getTelegramSettings(): Promise<TelegramSettings> {
    await new Promise((resolve) => setTimeout(resolve, 200));
    return { ...mockTelegramSettings };
  },

  async updateTelegramSettings(settings: TelegramSettings): Promise<TelegramSettings> {
    await new Promise((resolve) => setTimeout(resolve, 300));
    mockTelegramSettings = { ...settings };
    return { ...mockTelegramSettings };
  },

  async deleteTelegramSubscriber(chatId: number): Promise<{ success: boolean; message: string }> {
    await new Promise((resolve) => setTimeout(resolve, 200));
    mockTelegramSubscribers = mockTelegramSubscribers.filter((s) => s.chat_id !== chatId);
    return { success: true, message: 'Получатель удален' };
  },

  async toggleTelegramSubscriber(chatId: number, alertsEnabled: boolean): Promise<{ success: boolean; message: string }> {
    await new Promise((resolve) => setTimeout(resolve, 200));
    const sub = mockTelegramSubscribers.find((s) => s.chat_id === chatId);
    if (sub) {
      sub.alerts_enabled = alertsEnabled;
    }
    return { success: true, message: alertsEnabled ? 'Оповещения включены' : 'Оповещения отключены' };
  },

  async sendTelegramTestAlert(): Promise<{ success: boolean; message: string }> {
    await new Promise((resolve) => setTimeout(resolve, 500));
    return {
      success: true,
      message: `Тестовое оповещение успешно отправлено в Telegram @${mockTelegramSettings.bot_username || 'AvariKeysBot'}`,
    };
  },

  async getUserTelegramStatus(): Promise<UserTelegramStatus> {
    await new Promise((resolve) => setTimeout(resolve, 150));
    const sub = mockTelegramSubscribers.find((s) => s.user_id === mockCurrentUser.id || s.username === mockCurrentUser.username);
    const botName = mockTelegramSettings.bot_username || 'AvariKeysBot';
    return {
      bot_username: botName,
      bot_enabled: mockTelegramSettings.enabled,
      is_linked: !!sub,
      telegram_chat_id: sub ? sub.chat_id : undefined,
      telegram_username: sub ? sub.username : undefined,
      alerts_enabled: sub ? sub.alerts_enabled : false,
      deep_link: `https://t.me/${botName}?start=link_mock_sec_${mockCurrentUser.id}_tkn`,
    };
  },

  async unlinkUserTelegram(): Promise<{ success: boolean; message: string }> {
    await new Promise((resolve) => setTimeout(resolve, 200));
    mockTelegramSubscribers = mockTelegramSubscribers.filter((s) => s.user_id !== mockCurrentUser.id && s.username !== mockCurrentUser.username);
    return { success: true, message: 'Telegram успешно отвязан от вашего аккаунта' };
  },

  // News & Announcements
  async getNews(): Promise<NewsItem[]> {
    await new Promise((resolve) => setTimeout(resolve, 150));
    return [...mockNews].sort((a, b) => {
      if (a.is_pinned !== b.is_pinned) {
        return a.is_pinned ? -1 : 1;
      }
      return new Date(b.created_at).getTime() - new Date(a.created_at).getTime();
    });
  },

  async createNews(payload: CreateNewsPayload): Promise<NewsItem> {
    await new Promise((resolve) => setTimeout(resolve, 200));
    const newItem: NewsItem = {
      id: Math.max(...mockNews.map((n) => n.id), 0) + 1,
      title: payload.title,
      content: payload.content,
      category: payload.category,
      is_pinned: payload.is_pinned,
      author_name: mockCurrentUser.username,
      notify_telegram: payload.notify_telegram,
      created_at: new Date().toISOString(),
      updated_at: new Date().toISOString(),
    };
    mockNews.unshift(newItem);
    return newItem;
  },

  async updateNews(id: number, payload: UpdateNewsPayload): Promise<NewsItem> {
    await new Promise((resolve) => setTimeout(resolve, 200));
    const idx = mockNews.findIndex((n) => n.id === id);
    if (idx === -1) {
      throw new Error('Новость не найдена');
    }
    mockNews[idx] = {
      ...mockNews[idx],
      title: payload.title,
      content: payload.content,
      category: payload.category,
      is_pinned: payload.is_pinned,
      updated_at: new Date().toISOString(),
    };
    return mockNews[idx];
  },

  async deleteNews(id: number): Promise<{ success: boolean; message: string }> {
    await new Promise((resolve) => setTimeout(resolve, 200));
    mockNews = mockNews.filter((n) => n.id !== id);
    return { success: true, message: 'Новость успешно удалена' };
  },

  async getUpdateMode(): Promise<UpdateModeResponse> { return { mode: mockUpdateMode, applied_nodes: 0, failed_nodes: 0 }; },
  async updateUpdateMode(mode: UpdateMode): Promise<UpdateModeResponse> { mockUpdateMode = mode; return { mode, applied_nodes: 1, failed_nodes: 0 }; },
  async resetTorrentBlocklist(): Promise<TorrentBlocklistEntry[]> {
    mockTorrentBlocklist = defaultMockTorrentDomains.map((domain, i) => ({ id: i + 1, domain, added_by: 'system', created_at: new Date().toISOString() }));
    return [...mockTorrentBlocklist];
  },

  async getTrafficPolicy(): Promise<TrafficPolicyView> {
    await new Promise((resolve) => setTimeout(resolve, 150));
    return {
      mode: mockTrafficPolicyMode,
      blocklist: [...mockTorrentBlocklist],
    };
  },

  async updateTrafficPolicy(mode: TrafficPolicyMode): Promise<TrafficPolicyFanoutResponse> {
    await new Promise((resolve) => setTimeout(resolve, 300));
    mockTrafficPolicyMode = mode;
    return {
      mode,
      applied_nodes: 3,
      failed_nodes: 0,
      errors: [],
    };
  },

  async listTorrentBlocklist(): Promise<TorrentBlocklistEntry[]> {
    await new Promise((resolve) => setTimeout(resolve, 150));
    return [...mockTorrentBlocklist];
  },

  async addTorrentBlocklist(domain: string): Promise<TorrentBlocklistEntry> {
    await new Promise((resolve) => setTimeout(resolve, 200));
    const normalized = domain.trim().toLowerCase();
    const existing = mockTorrentBlocklist.find((e) => e.domain === normalized);
    if (existing) {
      return { ...existing };
    }
    const entry: TorrentBlocklistEntry = {
      id: mockTorrentBlocklist.length ? Math.max(...mockTorrentBlocklist.map((e) => e.id)) + 1 : 1,
      domain: normalized,
      added_by: 'Forve',
      created_at: new Date().toISOString(),
    };
    mockTorrentBlocklist = [...mockTorrentBlocklist, entry];
    return entry;
  },

  async deleteTorrentBlocklist(id: number): Promise<{ success: boolean; message: string }> {
    await new Promise((resolve) => setTimeout(resolve, 200));
    mockTorrentBlocklist = mockTorrentBlocklist.filter((e) => e.id !== id);
    return { success: true, message: 'Домен удален из блок-листа' };
  },
};

let mockNews: NewsItem[] = [
  {
    id: 99,
    title: '⚠️ [Ограничение доступа] Сервер «Прямой туннель S2 (Франкфурт)» временно заблокирован',
    content: 'Зафиксировано ограничение прямого доступа к серверу «Прямой туннель S2 (Франкфурт)» из сетей РФ. Другие узлы кластера и каскадные маршруты работают в штатном режиме. Система выполняет автоматическую проверку доступности каждые 15 минут.',
    category: 'incident',
    is_pinned: true,
    author_name: 'System Sentinel',
    notify_telegram: false,
    created_at: new Date(Date.now() - 3600000 * 2).toISOString(),
    updated_at: new Date(Date.now() - 3600000 * 2).toISOString(),
  },
  {
    id: 1,
    title: 'Горячее переключение каскада: выбор выходного узла на лету',
    content: 'Реализовали гибкое управление выходом каскадных туннелей M0! Теперь администраторы могут на лету переключать зарубежный шлюз выхода (S1, S2, S3, S4) прямо из панели управления в ручном режиме. Клиентам не нужно перевыпускать конфигурации или менять настройки на устройствах — переключение происходит бесшовно. Автоматический failover уже в разработке.',
    category: 'general',
    is_pinned: true,
    author_name: 'Forve',
    notify_telegram: true,
    created_at: new Date(Date.now() - 3600000 * 2).toISOString(),
    updated_at: new Date(Date.now() - 3600000 * 2).toISOString(),
  },
  {
    id: 2,
    title: 'Забыли пароль? Запущена функция быстрого сброса',
    content: 'На экране входа появилась кнопка «Забыли пароль?». Теперь при утере доступа не нужно писать в ЛС: укажите логин и желаемый пароль — администратор мгновенно получит уведомление в Telegram с кнопками быстрого подтверждения. Ваши VPN-ключи и профиль остаются в полной сохранности.',
    category: 'keys',
    is_pinned: false,
    author_name: 'Forve',
    notify_telegram: true,
    created_at: new Date(Date.now() - 86400000 * 1).toISOString(),
    updated_at: new Date(Date.now() - 86400000 * 1).toISOString(),
  },
  {
    id: 3,
    title: 'Возвращение легенды: сервер VDSina добавлен в кластер как S4',
    content: 'Восстановили и вернули в строй наш проверенный временем сервер VDSina. Он интегрирован в архитектуру кластера под номером S4 и работает как дополнительный стабильный шлюз. Узел полностью готов к работе и доступен для прямого подключения и каскадных маршрутов.',
    category: 'general',
    is_pinned: false,
    author_name: 'Forve',
    notify_telegram: true,
    created_at: new Date(Date.now() - 86400000 * 2).toISOString(),
    updated_at: new Date(Date.now() - 86400000 * 2).toISOString(),
  },
  {
    id: 4,
    title: 'Сбой серверов S1 и S2: блокировка IP и подготовка к замене',
    content: 'Серверы S1 и S2 в настоящий момент остаются недоступными из-за блокировки на уровне IP-адресов. Мы уже занимаемся подбором альтернативных площадок и в ближайшее время заменим эти серверы на новые узлы. Рекомендуем пока переключиться на доступные локации (S3 / S4).',
    category: 'incident',
    is_pinned: false,
    author_name: 'Forve',
    notify_telegram: true,
    created_at: new Date(Date.now() - 86400000 * 3).toISOString(),
    updated_at: new Date(Date.now() - 86400000 * 3).toISOString(),
  },
  {
    id: 5,
    title: 'Напоминание о кооперативных взносах за октябрь',
    content: 'Напоминаем о своевременном внесении взносов за поддержание выделенных зарубежных серверов. Проверить статус взносов и реквизиты СБП можно во вкладке «Биллинг» или через Telegram-бота.',
    category: 'billing',
    is_pinned: false,
    author_name: 'Forve',
    notify_telegram: true,
    created_at: new Date(Date.now() - 86400000 * 5).toISOString(),
    updated_at: new Date(Date.now() - 86400000 * 5).toISOString(),
  },
];

// Mock state helpers
let mockTelegramSettings: TelegramSettings = {
  enabled: true,
  bot_token: '123456789:AAFakeTokenForDevelopmentOnly_XYZ',
  bot_username: 'AvariKeysBot',
  admin_secret: 'secret123',
  notify_on_node_down: true,
  notify_on_node_recover: true,
  notify_on_new_user: true,
};

let mockTelegramSubscribers: TelegramChat[] = [
  {
    chat_id: 123456789,
    username: 'ForveAdmin',
    first_name: 'Forve',
    is_admin: true,
    alerts_enabled: true,
    created_at: new Date().toISOString(),
  },
];

let mockRequisites: BillingRequisites = {
  sbp_phone: '+7 (999) 000-00-00',
  sbp_bank: 'Т-Банк / Сбербанк',
};
const mockBillingRecords: BillingRecord[] = [
  {
    id: 1,
    user_id: 2,
    username: 'alice',
    amount: 150,
    currency: 'RUB',
    period_month: '2026-08',
    status: 'confirmed',
    note: 'Кооперативный взнос (СБП)',
    created_at: new Date(Date.now() - 32 * 86400000).toISOString(),
  },
  {
    id: 2,
    user_id: 1,
    username: 'Forve',
    amount: 300,
    currency: 'RUB',
    period_month: '2026-09',
    status: 'confirmed',
    note: 'Поддержание VPS нод M0/S1',
    created_at: new Date(Date.now() - 10 * 86400000).toISOString(),
  }
];

const mockSnoozeMap: Record<number, string> = {};
const mockPaidUntil: Record<number, number> = {};
const mockNodeCosts: Record<number, number> = { 1: 800, 2: 700 };
const mockAllocations: { month: string; cents: number }[] = [];
let mockBillingInitialized = false;

function validateMockAmount(amount: number | undefined, allowZero = false): void {
  if (amount === undefined || !Number.isFinite(amount) || amount < 0 || (!allowZero && amount === 0) || amount > 1e9 || Math.abs(amount * 100 - Math.round(amount * 100)) > 1e-6) throw new Error('Укажите корректную сумму в рублях и копейках');
}
function nextMockBillingID(): number { return Math.max(0, ...mockBillingRecords.map((r) => r.id)) + 1; }
function mockRecommended(user: User): number {
  const count = mockKeys.filter((k) => k.user_id === user.id).length;
  return (user.is_pro ? 300 : 200) + Math.max(0, count - 3) * (user.is_pro ? 50 : 30);
}
function applyMockPayment(rec: BillingRecord, now: number): void {
  const user = mockUsers.find((u) => u.id === rec.user_id);
  if (!user) throw new Error('Пользователь не найден');
  const start = Math.max(now, mockPaidUntil[user.id] ?? Date.parse(user.created_at) + 30 * 86400000);
  const cents = Math.round(rec.amount * 100);
  const seconds = Math.floor(cents * 2592000 / (mockRecommended(user) * 100));
  if (seconds <= 0 || seconds > 100 * 365 * 86400) throw new Error('Некорректный период оплаты');
  const end = start + seconds * 1000;
  let cursor = start, assigned = 0;
  while (cursor < end) {
    const d = new Date(cursor);
    const boundary = Math.min(end, Date.UTC(d.getUTCFullYear(), d.getUTCMonth() + 1, 1));
    const elapsed = Math.floor((boundary - start) / 1000);
    const cumulative = Number(BigInt(cents) * BigInt(elapsed) / BigInt(seconds));
    mockAllocations.push({ month: d.toISOString().substring(0, 7), cents: cumulative - assigned });
    assigned = cumulative; cursor = boundary;
  }
  mockPaidUntil[user.id] = end;
  delete mockSnoozeMap[user.id];
}
function initializeMockBilling(): void {
  if (mockBillingInitialized) return;
  mockBillingInitialized = true;
  [...mockBillingRecords].filter((r) => r.status === 'confirmed').reverse().forEach((r) => applyMockPayment(r, Date.parse(r.created_at)));
}


let mockUpdateMode: UpdateMode = 'off';
const defaultMockTorrentDomains = ['openbittorrent.com', 'tracker.opentrackr.org', 'thetracker.org', 'tracker.leechers-paradise.org', 'router.bittorrent.com', 'router.utorrent.com', 'dht.transmissionbt.com', 'dht.libtorrent.org'];
let mockTrafficPolicyMode: TrafficPolicyMode = 'off';

let mockTorrentBlocklist: TorrentBlocklistEntry[] = [
  { id: 1, domain: 'openbittorrent.com', added_by: 'system', created_at: new Date().toISOString() },
  { id: 2, domain: 'tracker.opentrackr.org', added_by: 'system', created_at: new Date().toISOString() },
  { id: 3, domain: 'thetracker.org', added_by: 'system', created_at: new Date().toISOString() },
  { id: 8, domain: 'tracker.leechers-paradise.org', added_by: 'system', created_at: new Date().toISOString() },
  { id: 4, domain: 'router.bittorrent.com', added_by: 'system', created_at: new Date().toISOString() },
  { id: 5, domain: 'router.utorrent.com', added_by: 'system', created_at: new Date().toISOString() },
  { id: 6, domain: 'dht.transmissionbt.com', added_by: 'system', created_at: new Date().toISOString() },
  { id: 7, domain: 'dht.libtorrent.org', added_by: 'system', created_at: new Date().toISOString() },
];



