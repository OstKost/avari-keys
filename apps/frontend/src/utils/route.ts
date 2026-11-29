export type TabType = 
  | 'keys' 
  | 'create-key'
  | 'dashboard' 
  | 'news' 
  | 'billing' 
  | 'profile' 
  | 'overview'
  | 'nodes' 
  | 'users' 
  | 'all-keys' 
  | 'logs' 
  | 'settings'
  | 'miniapp';

export type AppMode = 'client' | 'admin';

export const ADMIN_TABS: readonly TabType[] = ['overview', 'nodes', 'users', 'all-keys', 'logs', 'settings'] as const;

export const CLIENT_TABS: readonly TabType[] = ['keys', 'dashboard', 'news', 'billing', 'profile'] as const;

export function isAdminTab(tab: TabType): boolean {
  return ADMIN_TABS.includes(tab);
}

export function isClientTab(tab: TabType): boolean {
  return tab === 'create-key' || CLIENT_TABS.includes(tab);
}

export const TAB_TITLES: Record<TabType, string> = {
  keys: 'Мои устройства — Avari Keys',
  'create-key': 'Создание профиля — Avari Keys',
  dashboard: 'Статус сети — Avari Keys',
  news: 'Новости — Avari Keys',
  billing: 'Биллинг и взносы — Avari Keys',
  profile: 'Мой профиль — Avari Keys',
  overview: 'Центр управления — Avari Keys Admin',
  nodes: 'Серверы кластера — Avari Keys Admin',
  users: 'Управление пользователями — Avari Keys Admin',
  'all-keys': 'Все VPN-ключи — Avari Keys Admin',
  logs: 'Журнал аудита — Avari Keys Admin',
  settings: 'Настройки системы — Avari Keys Admin',
  miniapp: 'Avari Keys — Telegram App',
};

export interface ResolvedRoute {
  tab: TabType;
  nodeId?: number;
}

/**
 * Returns canonical pathname for a given tab, optionally with a specific node ID.
 */
export function tabToPath(tab: TabType, nodeId?: number | null): string {
  if (tab === 'nodes' && nodeId) {
    return `/admin/nodes/${nodeId}`;
  }
  switch (tab) {
    case 'keys':
      return '/keys';
    case 'create-key':
      return '/keys/new';
    case 'dashboard':
      return '/dashboard';
    case 'news':
      return '/news';
    case 'billing':
      return '/billing';
    case 'profile':
      return '/profile';
    case 'overview':
      return '/admin/overview';
    case 'nodes':
      return '/admin/nodes';
    case 'users':
      return '/admin/users';
    case 'all-keys':
      return '/admin/keys';
    case 'logs':
      return '/admin/logs';
    case 'settings':
      return '/admin/settings';
    case 'miniapp':
      return '/miniapp';
    default:
      return '/keys';
  }
}

/**
 * Resolves current route (tab and optional node ID) from URL pathname, hash, or localStorage fallback.
 * Checks permissions if user role is provided.
 */
export function resolveRouteFromUrl(userRole?: string): ResolvedRoute {
  const path = (window.location.pathname || '').toLowerCase().replace(/\/$/, '') || '/';
  const hash = (window.location.hash || '').toLowerCase().replace(/^#\/?/, '');

  let detectedTab: TabType | null = null;
  let detectedNodeId: number | undefined = undefined;

  // 1. Check for specific node route, e.g. /admin/nodes/3 or /nodes/3
  const nodeMatch = path.match(/^(?:\/admin)?\/nodes\/(\d+)$/);
  if (nodeMatch) {
    detectedTab = 'nodes';
    detectedNodeId = parseInt(nodeMatch[1], 10);
  }

  // 2. Check for hash node match, e.g. #/admin/nodes/3 or #nodes/3
  if (!detectedTab && hash) {
    const hashNodeMatch = hash.match(/^(?:admin\/)?nodes\/(\d+)$/);
    if (hashNodeMatch) {
      detectedTab = 'nodes';
      detectedNodeId = parseInt(hashNodeMatch[1], 10);
    }
  }

  // 3. Pathname match (explicit subpaths)
  if (!detectedTab) {
    switch (path) {
      case '/keys':
        detectedTab = 'keys';
        break;
      case '/keys/new':
      case '/keys/create':
      case '/create-key':
        detectedTab = 'create-key';
        break;
      case '/dashboard':
      case '/network':
        detectedTab = 'dashboard';
        break;
      case '/news':
        detectedTab = 'news';
        break;
      case '/billing':
        detectedTab = 'billing';
        break;
      case '/profile':
        detectedTab = 'profile';
        break;
      case '/admin':
      case '/admin/overview':
      case '/overview':
        detectedTab = 'overview';
        break;
      case '/admin/nodes':
      case '/nodes':
        detectedTab = 'nodes';
        break;
      case '/admin/users':
      case '/users':
        detectedTab = 'users';
        break;
      case '/admin/keys':
      case '/admin/all-keys':
      case '/all-keys':
        detectedTab = 'all-keys';
        break;
      case '/admin/logs':
      case '/logs':
        detectedTab = 'logs';
        break;
      case '/admin/settings':
      case '/settings':
        detectedTab = 'settings';
        break;
      case '/miniapp':
      case '/tma':
      case '/app':
        detectedTab = 'miniapp';
        break;
      default:
        detectedTab = null;
        break;
    }
  }

  // 4. Hash match fallback (e.g. /#billing or /#news or #dashboard)
  if (!detectedTab && hash) {
    const validTabs: TabType[] = [
      'keys', 'create-key', 'dashboard', 'news', 'billing', 'profile',
      'overview', 'nodes', 'users', 'all-keys', 'logs', 'settings', 'miniapp',
    ];
    if (validTabs.includes(hash as TabType)) {
      detectedTab = hash as TabType;
    } else if (hash === 'network') {
      detectedTab = 'dashboard';
    } else if (hash === 'keys/new' || hash === 'create-key') {
      detectedTab = 'create-key';
    } else if (hash === 'admin' || hash === 'admin/overview') {
      detectedTab = 'overview';
    } else if (hash === 'admin/keys' || hash === 'admin/all-keys') {
      detectedTab = 'all-keys';
    } else if (hash === 'tma' || hash === 'app') {
      detectedTab = 'miniapp';
    }
  }

  // 4.1 Check query params (?miniapp=true or ?tma=1) or active Telegram WebApp
  if (!detectedTab) {
    try {
      const searchParams = new URLSearchParams(window.location.search);
      if (searchParams.get('miniapp') === 'true' || searchParams.get('tma') === 'true' || searchParams.has('tgWebAppData')) {
        detectedTab = 'miniapp';
      } else if (typeof window !== 'undefined' && window.Telegram?.WebApp?.initData) {
        detectedTab = 'miniapp';
      }
    } catch {
      // Ignore URL parsing errors
    }
  }

  // 5. Fallback from localStorage if at root path '/'
  if (!detectedTab) {
    try {
      const saved = localStorage.getItem('avari_active_tab') as TabType | null;
      const validTabs: TabType[] = [
        'keys', 'create-key', 'dashboard', 'news', 'billing', 'profile',
        'overview', 'nodes', 'users', 'all-keys', 'logs', 'settings', 'miniapp',
      ];
      if (saved && validTabs.includes(saved)) {
        detectedTab = saved;
      }
    } catch {
      // Ignore storage errors
    }
  }

  // 6. Default to keys
  const finalTab = detectedTab || 'keys';

  // Permission check for admin tabs
  if (ADMIN_TABS.includes(finalTab) && userRole && userRole !== 'admin') {
    return { tab: 'keys' };
  }

  return { tab: finalTab, nodeId: detectedNodeId };
}

/**
 * Resolves current tab from URL pathname, hash, or localStorage fallback.
 * Checks permissions if user role is provided.
 */
export function resolveTabFromUrl(userRole?: string): TabType {
  return resolveRouteFromUrl(userRole).tab;
}

/**
 * Updates document.title based on tab or specific node.
 */
export function updateDocumentTitle(tab: TabType, nodeName?: string): void {
  if (tab === 'nodes' && nodeName) {
    if (typeof document !== 'undefined') {
      document.title = `${nodeName} — Сервер кластера — Avari Keys Admin`;
    }
    return;
  }
  const title = TAB_TITLES[tab] || 'Avari Keys — Управление AmneziaWG';
  if (typeof document !== 'undefined') {
    document.title = title;
  }
}
