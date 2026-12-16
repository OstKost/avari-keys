import { VlessUnavailableError } from '../utils/vlessDiagnostics';
import { KeyNameConflictError } from '../utils/keyNames';
import {
  User,
  NodePublic,
  AdminNode,
  NodeDetailResponse,
  ClientConfigSummary,
  ClientConfigDetail,
  PaginatedKeysResponse,
  PaginatedAuditLogsResponse,
  AuditLogFilterParams,
  CleanupLogsResponse,
  DashboardStats,
  EgressStatusResponse,
  BillingStatus,
  AdminBillingSummary,
  BillingRecord,
  BillingRequisites,
  TelegramStatusResponse,
  TelegramSettings,
  UserTelegramStatus,
  NewsItem,
  CreateNewsPayload,
  UpdateNewsPayload,
  TelegramProxyInfo,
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

import { mockApi } from './mockClient';

const API_BASE = '/api/v1';

// Check if Mock mode is active (via env var or localStorage)
export const isMockMode = (): boolean => {
  return (
    import.meta.env.VITE_USE_MOCK === 'true' ||
    localStorage.getItem('use_mock_mode') === 'true'
  );
};

export const setMockMode = (enabled: boolean) => {
  if (enabled) {
    localStorage.setItem('use_mock_mode', 'true');
  } else {
    localStorage.removeItem('use_mock_mode');
  }
};

export const loginAsDemoUser = async (username: string): Promise<User> => {
  setMockMode(true);
  return mockApi.setDemoUser(username);
};

let inMemoryToken: string | null = null;
try {
  inMemoryToken = typeof localStorage !== 'undefined' ? localStorage.getItem('token') : null;
} catch {
  // Ignore localStorage access errors
}

let unauthorizedHandler: (() => void) | null = null;
let lastUnauthorizedAt = 0;

// Registers a single consumer that reacts to an expired/invalid session.
export const setUnauthorizedHandler = (handler: (() => void) | null) => {
  unauthorizedHandler = handler;
};

export const setAuthToken = (token: string | null) => {
  inMemoryToken = token;
  if (token) {
    lastUnauthorizedAt = 0;
  }
  try {
    if (token) {
      localStorage.setItem('token', token);
    } else {
      localStorage.removeItem('token');
    }
  } catch (e) {
    console.warn('[API Client] localStorage write failed:', e);
  }
};

export const getAuthToken = (): string | null => {
  if (inMemoryToken) return inMemoryToken;
  try {
    const stored = typeof localStorage !== 'undefined' ? localStorage.getItem('token') : null;
    if (stored) {
      inMemoryToken = stored;
      return stored;
    }
  } catch (e) {
    console.warn('[API Client] localStorage read failed:', e);
  }
  return null;
};

function getAuthHeaders(): HeadersInit {
  const token = getAuthToken();
  const headers: HeadersInit = {
    'Content-Type': 'application/json',
  };
  if (token) {
    headers['Authorization'] = `Bearer ${token}`;
  }
  return headers;
}

export class UnauthorizedError extends Error {
  constructor() {
    super('Сессия истекла. Войдите снова.');
    this.name = 'UnauthorizedError';
  }
}

async function handleResponse<T>(res: Response): Promise<T> {
  if (!res.ok) {
    let unauthorized = false;
    if (res.status === 401 && !isAuthRequest(res.url) && unauthorizedHandler) {
      const now = Date.now();
      if (now - lastUnauthorizedAt > 1000) {
        lastUnauthorizedAt = now;
        setAuthToken(null);
        unauthorizedHandler();
      }
      unauthorized = true;
    }
    let errorMsg = `HTTP Error ${res.status}`;
    try {
      const data = await res.json();
      if (data && data.error) {
        errorMsg = data.error;
      }
    } catch {
      // fallback
    }
    if (unauthorized) {
      throw new UnauthorizedError();
    }
    throw new Error(errorMsg);
  }
  return res.json();
}

function isAuthRequest(url: string): boolean {
  return /\/(auth\/login|auth\/telegram-miniapp|auth\/register|auth\/reset-password)(\?|$)/.test(url);
}

const realApi = {
  // Auth
  async login(username: string, password: string): Promise<{ token: string; user: User }> {
    const res = await fetch(`${API_BASE}/auth/login`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ username, password }),
    });
    const data = await handleResponse<{ token: string; user: User }>(res);
    setAuthToken(data.token);
    return data;
  },

  async authenticateTelegramMiniApp(initData: string): Promise<TelegramMiniAppAuthResponse> {
    const res = await fetch(`${API_BASE}/auth/telegram-miniapp`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ init_data: initData }),
    });
    const data = await handleResponse<TelegramMiniAppAuthResponse>(res);
    setAuthToken(data.token);
    return data;
  },

  async register(username: string, password: string): Promise<{ message: string; user: User }> {
    const res = await fetch(`${API_BASE}/auth/register`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ username, password }),
    });
    return handleResponse<{ message: string; user: User }>(res);
  },

  async requestPasswordReset(username: string, newPassword: string): Promise<{ message: string }> {
    const res = await fetch(`${API_BASE}/auth/reset-password`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ username, new_password: newPassword }),
    });
    return handleResponse<{ message: string }>(res);
  },

  async getMe(): Promise<User> {
    const res = await fetch(`${API_BASE}/auth/me`, {
      headers: getAuthHeaders(),
    });
    return handleResponse<User>(res);
  },

  async updateProfile(data: { username?: string; password?: string }): Promise<{ token: string; user: User }> {
    const res = await fetch(`${API_BASE}/auth/profile`, {
      method: 'PUT',
      headers: getAuthHeaders(),
      body: JSON.stringify(data),
    });
    const result = await handleResponse<{ token: string; user: User }>(res);
    if (result.token) {
      setAuthToken(result.token);
    }
    return result;
  },

  logout() {
    setAuthToken(null);
  },

  // User: Nodes & Keys
  async getNodes(): Promise<NodePublic[]> {
    const res = await fetch(`${API_BASE}/nodes`, {
      headers: getAuthHeaders(),
    });
    const data = await handleResponse<NodePublic[]>(res);
    return Array.isArray(data) ? data : [];
  },

  async getKeys(): Promise<ClientConfigSummary[]> {
    const res = await fetch(`${API_BASE}/keys`, {
      headers: getAuthHeaders(),
    });
    const data = await handleResponse<ClientConfigSummary[]>(res);
    return Array.isArray(data) ? data : [];
  },

  async getTelegramProxies(): Promise<TelegramProxyInfo[]> {
    if (isMockMode()) {
      return mockApi.getTelegramProxies();
    }
    const res = await fetch(`${API_BASE}/proxies/telegram`, {
      headers: getAuthHeaders(),
    });
    const data = await handleResponse<TelegramProxyInfo[]>(res);
    return Array.isArray(data) ? data : [];
  },

  async createKey(nodeId: number, deviceName: string, psk?: boolean, protocol?: ProtocolType, routeBlockedResources = false): Promise<ClientConfigDetail> {
    if (isMockMode()) {
      return mockApi.createKey(nodeId, deviceName, psk, protocol, routeBlockedResources);
    }
    const res = await fetch(`${API_BASE}/keys`, {
      method: 'POST',
      headers: getAuthHeaders(),
      body: JSON.stringify({
        node_id: nodeId,
        device_name: deviceName,
        psk: psk || false,
        protocol: protocol || 'awg',
        route_blocked_resources: protocol === 'awg' && routeBlockedResources,
      }),
    });
    if (res.status === 409) throw new KeyNameConflictError();
    if (res.status === 503 && protocol === 'vless') {
      const data = await res.json().catch(() => undefined);
      throw new VlessUnavailableError(data?.reason);
    }
    return handleResponse<ClientConfigDetail>(res);
  },

  async getKey(id: number): Promise<ClientConfigDetail> {
    const res = await fetch(`${API_BASE}/keys/${id}`, {
      headers: getAuthHeaders(),
    });
    return handleResponse<ClientConfigDetail>(res);
  },

  async updateKeyRoutes(id: number, enabled: boolean): Promise<boolean> {
    if (isMockMode()) return mockApi.updateKeyRoutes(id, enabled);
    const res = await fetch(`${API_BASE}/keys/${id}/routes`, { method: 'PUT', headers: getAuthHeaders(), body: JSON.stringify({ route_blocked_resources: enabled }) });
    const data = await handleResponse<{ route_blocked_resources: boolean }>(res);
    return data.route_blocked_resources;
  },

  async deleteKey(id: number, force = false): Promise<{ success: boolean; message: string }> {
    const query = force ? '?force=true' : '';
    const res = await fetch(`${API_BASE}/keys/${id}${query}`, {
      method: 'DELETE',
      headers: getAuthHeaders(),
    });
    return handleResponse<{ success: boolean; message: string }>(res);
  },

  // Admin
  async getAdminUsers(): Promise<User[]> {
    const res = await fetch(`${API_BASE}/admin/users`, {
      headers: getAuthHeaders(),
    });
    const data = await handleResponse<User[]>(res);
    return Array.isArray(data) ? data : [];
  },

  async activateUser(id: number): Promise<{ success: boolean }> {
    const res = await fetch(`${API_BASE}/admin/users/${id}/activate`, {
      method: 'POST',
      headers: getAuthHeaders(),
    });
    return handleResponse<{ success: boolean }>(res);
  },

  async deactivateUser(id: number): Promise<{ success: boolean }> {
    const res = await fetch(`${API_BASE}/admin/users/${id}/deactivate`, {
      method: 'POST',
      headers: getAuthHeaders(),
    });
    return handleResponse<{ success: boolean }>(res);
  },

  async setUserRole(id: number, role: 'admin' | 'user'): Promise<{ success: boolean; message: string }> {
    const res = await fetch(`${API_BASE}/admin/users/${id}/role`, {
      method: 'POST',
      headers: getAuthHeaders(),
      body: JSON.stringify({ role }),
    });
    return handleResponse<{ success: boolean; message: string }>(res);
  },

  async setUserPro(id: number, isPro: boolean): Promise<{ success: boolean; message: string }> {
    const res = await fetch(`${API_BASE}/admin/users/${id}/pro`, {
      method: 'POST',
      headers: getAuthHeaders(),
      body: JSON.stringify({ is_pro: isPro }),
    });
    return handleResponse<{ success: boolean; message: string }>(res);
  },

  async deleteUser(id: number): Promise<{ success: boolean }> {
    const res = await fetch(`${API_BASE}/admin/users/${id}`, {
      method: 'DELETE',
      headers: getAuthHeaders(),
    });
    return handleResponse<{ success: boolean }>(res);
  },

  async approvePasswordReset(id: number): Promise<{ success: boolean; message: string }> {
    const res = await fetch(`${API_BASE}/admin/users/${id}/approve-password-reset`, {
      method: 'POST',
      headers: getAuthHeaders(),
    });
    return handleResponse<{ success: boolean; message: string }>(res);
  },

  async rejectPasswordReset(id: number): Promise<{ success: boolean; message: string }> {
    const res = await fetch(`${API_BASE}/admin/users/${id}/reject-password-reset`, {
      method: 'POST',
      headers: getAuthHeaders(),
    });
    return handleResponse<{ success: boolean; message: string }>(res);
  },

  async getAdminNodes(): Promise<AdminNode[]> {
    const res = await fetch(`${API_BASE}/admin/nodes`, {
      headers: getAuthHeaders(),
    });
    const data = await handleResponse<AdminNode[]>(res);
    return Array.isArray(data) ? data : [];
  },

  async getAdminNode(id: number): Promise<NodeDetailResponse> {
    const res = await fetch(`${API_BASE}/admin/nodes/${id}`, {
      headers: getAuthHeaders(),
    });
    return handleResponse<NodeDetailResponse>(res);
  },

  async diagnoseAdminNode(id: number): Promise<NodeDetailResponse> {
    const res = await fetch(`${API_BASE}/admin/nodes/${id}/diagnose`, {
      method: 'POST',
      headers: getAuthHeaders(),
    });
    return handleResponse<NodeDetailResponse>(res);
  },

  async addAdminNode(
    name: string,
    type: 'cascade' | 'direct',
    apiUrl: string,
    apiKey: string,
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
    if (isMockMode()) {
      return mockApi.addAdminNode(name, type, apiUrl, apiKey, isMobileOptimized, countryCode, providerUrl, isBackup, hasHysteria, hasMieru, hasVless, portProfile, awgPort, hysteriaPort);
    }
    const res = await fetch(`${API_BASE}/admin/nodes`, {
      method: 'POST',
      headers: getAuthHeaders(),
      body: JSON.stringify({
        name,
        type,
        api_url: apiUrl,
        api_key: apiKey,
        is_mobile_optimized: isMobileOptimized || false,
        is_backup: isBackup || false,
        has_hysteria: hasHysteria || false,
        has_mieru: hasMieru || false,
        has_vless: hasVless || false,
        country_code: countryCode || '',
        provider_url: providerUrl || '',
        port_profile: portProfile || 'classic_awg',
        awg_port: awgPort,
        hysteria_port: hysteriaPort,
      }),
    });
    return handleResponse<AdminNode>(res);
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
    }
  ): Promise<AdminNode> {
    if (isMockMode()) {
      return mockApi.updateAdminNode(id, data);
    }
    const res = await fetch(`${API_BASE}/admin/nodes/${id}`, {
      method: 'PUT',
      headers: getAuthHeaders(),
      body: JSON.stringify({
        name: data.name,
        type: data.type,
        api_url: data.apiUrl,
        api_key: data.apiKey || '',
        is_mobile_optimized: data.isMobileOptimized || false,
        is_backup: data.isBackup || false,
        has_hysteria: data.hasHysteria || false,
        has_mieru: data.hasMieru || false,
        has_vless: data.hasVless,
        country_code: data.countryCode || '',
        provider_url: data.providerUrl || '',
        port_profile: data.portProfile,
        awg_port: data.awgPort,
        hysteria_port: data.hysteriaPort,
      }),
    });
    return handleResponse<AdminNode>(res);
  },

  async deleteAdminNode(id: number): Promise<{ success: boolean }> {
    const res = await fetch(`${API_BASE}/admin/nodes/${id}`, {
      method: 'DELETE',
      headers: getAuthHeaders(),
    });
    return handleResponse<{ success: boolean }>(res);
  },

  async restartNode(id: number): Promise<{ success: boolean; message: string }> {
    const res = await fetch(`${API_BASE}/admin/nodes/${id}/restart`, {
      method: 'POST',
      headers: getAuthHeaders(),
    });
    return handleResponse<{ success: boolean; message: string }>(res);
  },

  async backupNode(id: number): Promise<{ timestamp: string; backup_data: string }> {
    const res = await fetch(`${API_BASE}/admin/nodes/${id}/backup`, {
      headers: getAuthHeaders(),
    });
    return handleResponse<{ timestamp: string; backup_data: string }>(res);
  },

  async restoreNode(id: number, backupData: string): Promise<{ success: boolean; message: string }> {
    const res = await fetch(`${API_BASE}/admin/nodes/${id}/restore`, {
      method: 'POST',
      headers: getAuthHeaders(),
      body: JSON.stringify({ backup_data: backupData }),
    });
    return handleResponse<{ success: boolean; message: string }>(res);
  },

  async getNodeEgress(id: number): Promise<EgressStatusResponse> {
    const res = await fetch(`${API_BASE}/admin/nodes/${id}/egress`, {
      headers: getAuthHeaders(),
    });
    return handleResponse<EgressStatusResponse>(res);
  },

  async switchNodeEgress(id: number, targetInterface: string): Promise<{ success: boolean; message: string }> {
    const res = await fetch(`${API_BASE}/admin/nodes/${id}/egress`, {
      method: 'POST',
      headers: getAuthHeaders(),
      body: JSON.stringify({ interface: targetInterface }),
    });
    return handleResponse<{ success: boolean; message: string }>(res);
  },

  async restartNodeEgress(id: number, targetInterface: string): Promise<{ success: boolean; message: string }> {
    const res = await fetch(`${API_BASE}/admin/nodes/${id}/egress/restart`, {
      method: 'POST',
      headers: getAuthHeaders(),
      body: JSON.stringify({ interface: targetInterface }),
    });
    return handleResponse<{ success: boolean; message: string }>(res);
  },

  async updateAdminNodeFailover(
    id: number,
    autoFailoverEnabled: boolean,
    failoverPriority: string[]
  ): Promise<AdminNode> {
    const res = await fetch(`${API_BASE}/admin/nodes/${id}/failover`, {
      method: 'POST',
      headers: getAuthHeaders(),
      body: JSON.stringify({
        auto_failover_enabled: autoFailoverEnabled,
        failover_priority: failoverPriority,
      }),
    });
    return handleResponse<AdminNode>(res);
  },

  async blockAdminNode(id: number, reason?: string): Promise<{ success: boolean; message: string }> {
    if (isMockMode()) {
      return mockApi.blockAdminNode(id, reason);
    }
    const res = await fetch(`${API_BASE}/admin/nodes/${id}/block`, {
      method: 'POST',
      headers: getAuthHeaders(),
      body: JSON.stringify({ reason: reason || 'Прямой доступ заблокирован из РФ' }),
    });
    return handleResponse<{ success: boolean; message: string }>(res);
  },

  async unblockAdminNode(id: number): Promise<{ success: boolean; message: string }> {
    if (isMockMode()) {
      return mockApi.unblockAdminNode(id);
    }
    const res = await fetch(`${API_BASE}/admin/nodes/${id}/unblock`, {
      method: 'POST',
      headers: getAuthHeaders(),
    });
    return handleResponse<{ success: boolean; message: string }>(res);
  },

  async checkAdminNodeUnblock(id: number): Promise<CheckUnblockResponse> {
    if (isMockMode()) {
      return mockApi.checkAdminNodeUnblock(id);
    }
    const res = await fetch(`${API_BASE}/admin/nodes/${id}/check-unblock`, {
      method: 'POST',
      headers: getAuthHeaders(),
    });
    return handleResponse<CheckUnblockResponse>(res);
  },

  async getAdminKeys(params?: {
    search?: string;
    nodeId?: number;
    page?: number;
    limit?: number;
  }): Promise<PaginatedKeysResponse> {
    const query = new URLSearchParams();
    if (params?.search) query.set('search', params.search);
    if (params?.nodeId) query.set('node_id', params.nodeId.toString());
    if (params?.page) query.set('page', params.page.toString());
    if (params?.limit) query.set('limit', params.limit.toString());

    const qs = query.toString() ? `?${query.toString()}` : '';
    const res = await fetch(`${API_BASE}/admin/keys${qs}`, {
      headers: getAuthHeaders(),
    });
    const data = await handleResponse<PaginatedKeysResponse>(res);
    return {
      ...data,
      keys: Array.isArray(data?.keys) ? data.keys : [],
      total_count: data?.total_count || 0,
      page: data?.page || 1,
      limit: data?.limit || 10,
      total_pages: data?.total_pages || 1,
    };
  },

  async getAdminAuditLogs(params?: AuditLogFilterParams): Promise<PaginatedAuditLogsResponse> {
    const query = new URLSearchParams();
    if (params?.userId) query.set('user_id', params.userId.toString());
    if (params?.username) query.set('username', params.username);
    if (params?.category) query.set('category', params.category);
    if (params?.action) query.set('action', params.action);
    if (params?.from) query.set('from', params.from);
    if (params?.to) query.set('to', params.to);
    if (params?.page) query.set('page', params.page.toString());
    if (params?.limit) query.set('limit', params.limit.toString());

    const qs = query.toString() ? `?${query.toString()}` : '';
    const res = await fetch(`${API_BASE}/admin/logs${qs}`, {
      headers: getAuthHeaders(),
    });
    const data = await handleResponse<PaginatedAuditLogsResponse>(res);
    return {
      ...data,
      logs: Array.isArray(data?.logs) ? data.logs : [],
      total_count: data?.total_count || 0,
      page: data?.page || 1,
      limit: data?.limit || 50,
      total_pages: data?.total_pages || 1,
    };
  },

  async cleanupAdminAuditLogs(days: number = 90): Promise<CleanupLogsResponse> {
    const res = await fetch(`${API_BASE}/admin/logs/cleanup`, {
      method: 'POST',
      headers: getAuthHeaders(),
      body: JSON.stringify({ days }),
    });
    return handleResponse<CleanupLogsResponse>(res);
  },

  async getDashboardStats(fresh?: boolean): Promise<DashboardStats> {
    const qs = fresh ? '?fresh=true' : '';
    const res = await fetch(`${API_BASE}/stats/dashboard${qs}`, {
      headers: getAuthHeaders(),
    });
    const data = await handleResponse<DashboardStats>(res);
    return {
      ...data,
      nodes: Array.isArray(data?.nodes) ? data.nodes : [],
    };
  },

  // Billing
  async getBillingStatus(): Promise<BillingStatus> {
    const res = await fetch(`${API_BASE}/billing/status`, {
      headers: getAuthHeaders(),
    });
    const data = await handleResponse<BillingStatus>(res);
    return {
      ...data,
      history: Array.isArray(data?.history) ? data.history : [],
    };
  },

  async payDues(amount?: number, note?: string): Promise<BillingStatus> {
    const res = await fetch(`${API_BASE}/billing/pay`, {
      method: 'POST',
      headers: getAuthHeaders(),
      body: JSON.stringify({ amount: amount || 0, note: note || '' }),
    });
    const data = await handleResponse<BillingStatus>(res);
    return {
      ...data,
      history: Array.isArray(data?.history) ? data.history : [],
    };
  },

  async snoozeReminder(days: number = 1): Promise<BillingStatus> {
    const res = await fetch(`${API_BASE}/billing/snooze`, {
      method: 'POST',
      headers: getAuthHeaders(),
      body: JSON.stringify({ days }),
    });
    const data = await handleResponse<BillingStatus>(res);
    return {
      ...data,
      history: Array.isArray(data?.history) ? data.history : [],
    };
  },

  async getAdminBilling(): Promise<AdminBillingSummary> {
    const res = await fetch(`${API_BASE}/admin/billing`, {
      headers: getAuthHeaders(),
    });
    const data = await handleResponse<AdminBillingSummary>(res);
    return {
      ...data,
      records: Array.isArray(data?.records) ? data.records : [],
      node_costs: Array.isArray(data?.node_costs) ? data.node_costs : [],
    };
  },

  async reviewBillingPayment(id: number, action: 'confirm' | 'reject'): Promise<void> {
    const res = await fetch(`${API_BASE}/admin/billing/payments/${id}/review`, { method: 'POST', headers: getAuthHeaders(), body: JSON.stringify({ action }) });
    await handleResponse(res);
  },

  async recordBillingPayment(userId: number, amount: number, note: string): Promise<BillingRecord> {
    const res = await fetch(`${API_BASE}/admin/billing/payments`, { method: 'POST', headers: getAuthHeaders(), body: JSON.stringify({ user_id: userId, amount, note }) });
    return handleResponse<BillingRecord>(res);
  },

  async setBillingNodeCost(id: number, monthlyCost: number): Promise<void> {
    const res = await fetch(`${API_BASE}/admin/billing/nodes/${id}/cost`, { method: 'PUT', headers: getAuthHeaders(), body: JSON.stringify({ monthly_cost: monthlyCost }) });
    await handleResponse(res);
  },

  async getBillingRequisites(): Promise<BillingRequisites> {
    const res = await fetch(`${API_BASE}/billing/requisites`, {
      headers: getAuthHeaders(),
    });
    return handleResponse<BillingRequisites>(res);
  },

  async updateBillingRequisites(req: BillingRequisites): Promise<BillingRequisites> {
    const res = await fetch(`${API_BASE}/admin/billing/requisites`, {
      method: 'PUT',
      headers: getAuthHeaders(),
      body: JSON.stringify(req),
    });
    return handleResponse<BillingRequisites>(res);
  },

  async getTelegramStatus(): Promise<TelegramStatusResponse> {
    const res = await fetch(`${API_BASE}/admin/telegram/status`, {
      headers: getAuthHeaders(),
    });
    return handleResponse<TelegramStatusResponse>(res);
  },

  async getTelegramSettings(): Promise<TelegramSettings> {
    const res = await fetch(`${API_BASE}/admin/telegram/settings`, {
      headers: getAuthHeaders(),
    });
    return handleResponse<TelegramSettings>(res);
  },

  async updateTelegramSettings(settings: TelegramSettings): Promise<TelegramSettings> {
    const res = await fetch(`${API_BASE}/admin/telegram/settings`, {
      method: 'PUT',
      headers: getAuthHeaders(),
      body: JSON.stringify(settings),
    });
    return handleResponse<TelegramSettings>(res);
  },

  async deleteTelegramSubscriber(chatId: number): Promise<{ success: boolean; message: string }> {
    const res = await fetch(`${API_BASE}/admin/telegram/subscribers/${chatId}`, {
      method: 'DELETE',
      headers: getAuthHeaders(),
    });
    return handleResponse<{ success: boolean; message: string }>(res);
  },

  async toggleTelegramSubscriber(chatId: number, alertsEnabled: boolean): Promise<{ success: boolean; message: string }> {
    const res = await fetch(`${API_BASE}/admin/telegram/subscribers/${chatId}/toggle`, {
      method: 'POST',
      headers: getAuthHeaders(),
      body: JSON.stringify({ alerts_enabled: alertsEnabled }),
    });
    return handleResponse<{ success: boolean; message: string }>(res);
  },

  async sendTelegramTestAlert(): Promise<{ success: boolean; message: string }> {
    const res = await fetch(`${API_BASE}/admin/telegram/test`, {
      method: 'POST',
      headers: getAuthHeaders(),
    });
    return handleResponse<{ success: boolean; message: string }>(res);
  },

  async getUserTelegramStatus(): Promise<UserTelegramStatus> {
    const res = await fetch(`${API_BASE}/user/telegram`, {
      headers: getAuthHeaders(),
    });
    return handleResponse<UserTelegramStatus>(res);
  },

  async unlinkUserTelegram(): Promise<{ success: boolean; message: string }> {
    const res = await fetch(`${API_BASE}/user/telegram/unlink`, {
      method: 'POST',
      headers: getAuthHeaders(),
    });
    return handleResponse<{ success: boolean; message: string }>(res);
  },

  // News & Announcements
  async getNews(): Promise<NewsItem[]> {
    const res = await fetch(`${API_BASE}/news`, {
      headers: getAuthHeaders(),
    });
    return handleResponse<NewsItem[]>(res);
  },

  async createNews(data: CreateNewsPayload): Promise<NewsItem> {
    const res = await fetch(`${API_BASE}/admin/news`, {
      method: 'POST',
      headers: getAuthHeaders(),
      body: JSON.stringify(data),
    });
    return handleResponse<NewsItem>(res);
  },

  async updateNews(id: number, data: UpdateNewsPayload): Promise<NewsItem> {
    const res = await fetch(`${API_BASE}/admin/news/${id}`, {
      method: 'PUT',
      headers: getAuthHeaders(),
      body: JSON.stringify(data),
    });
    return handleResponse<NewsItem>(res);
  },

  async deleteNews(id: number): Promise<{ success: boolean; message: string }> {
    const res = await fetch(`${API_BASE}/admin/news/${id}`, {
      method: 'DELETE',
      headers: getAuthHeaders(),
    });
    return handleResponse<{ success: boolean; message: string }>(res);
  },

  async getUpdateMode(): Promise<UpdateModeResponse> {
    const res = await fetch(`${API_BASE}/admin/update-mode`, { headers: getAuthHeaders() });
    return handleResponse<UpdateModeResponse>(res);
  },
  async updateUpdateMode(mode: UpdateMode): Promise<UpdateModeResponse> {
    const res = await fetch(`${API_BASE}/admin/update-mode`, { method: 'PUT', headers: getAuthHeaders(), body: JSON.stringify({ mode }) });
    return handleResponse<UpdateModeResponse>(res);
  },
  async resetTorrentBlocklist(): Promise<TorrentBlocklistEntry[]> {
    const res = await fetch(`${API_BASE}/admin/torrent-blocklist/reset`, { method: 'POST', headers: getAuthHeaders() });
    return handleResponse<TorrentBlocklistEntry[]>(res);
  },

  // Traffic Policy
  async getTrafficPolicy(): Promise<TrafficPolicyView> {
    const res = await fetch(`${API_BASE}/admin/traffic-policy`, {
      headers: getAuthHeaders(),
    });
    const data = await handleResponse<TrafficPolicyView>(res);
    return {
      ...data,
      blocklist: Array.isArray(data?.blocklist) ? data.blocklist : [],
    };
  },

  async updateTrafficPolicy(mode: TrafficPolicyMode): Promise<TrafficPolicyFanoutResponse> {
    const res = await fetch(`${API_BASE}/admin/traffic-policy`, {
      method: 'PUT',
      headers: getAuthHeaders(),
      body: JSON.stringify({ mode }),
    });
    return handleResponse<TrafficPolicyFanoutResponse>(res);
  },

  async listTorrentBlocklist(): Promise<TorrentBlocklistEntry[]> {
    const res = await fetch(`${API_BASE}/admin/torrent-blocklist`, {
      headers: getAuthHeaders(),
    });
    const data = await handleResponse<TorrentBlocklistEntry[]>(res);
    return Array.isArray(data) ? data : [];
  },

  async addTorrentBlocklist(domain: string): Promise<TorrentBlocklistEntry> {
    const res = await fetch(`${API_BASE}/admin/torrent-blocklist`, {
      method: 'POST',
      headers: getAuthHeaders(),
      body: JSON.stringify({ domain }),
    });
    return handleResponse<TorrentBlocklistEntry>(res);
  },

  async deleteTorrentBlocklist(id: number): Promise<{ success: boolean; message: string }> {
    const res = await fetch(`${API_BASE}/admin/torrent-blocklist/${id}`, {
      method: 'DELETE',
      headers: getAuthHeaders(),
    });
    return handleResponse<{ success: boolean; message: string }>(res);
  },
};

// Dispatcher API: delegates to mockApi or realApi
export const api = new Proxy(realApi, {
  get(target, prop: keyof typeof realApi) {
    if (isMockMode()) {
      return (mockApi as any)[prop] || (target as any)[prop];
    }
    return (target as any)[prop];
  },
});
