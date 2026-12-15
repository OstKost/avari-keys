import { useState, useEffect, lazy, Suspense } from 'react';
import { Key, Server, Users, LogOut, Plus, AlertCircle, Sparkles, ShieldCheck, ShieldAlert, User as UserIcon, ScrollText, Radio, CreditCard, Settings, Newspaper, Send, Smartphone } from 'lucide-react';
import { api, isMockMode, setMockMode, setUnauthorizedHandler } from './api/client';
import { KeyNameConflictError } from './utils/keyNames';
import { User, NodePublic, ClientConfigSummary, ClientConfigDetail, BillingStatus, NewsItem, TelegramProxyInfo, ProtocolType } from './types';
import { AuthModal } from './components/AuthModal';
import { ConfirmModal } from './components/ConfirmModal';
import { useToast } from './context/ToastContext';
import { Loader } from './components/Loader';
import { TelegramBanner } from './components/TelegramBanner';
import { NewsBanner } from './components/NewsBanner';
import { ClientKeysView } from './components/ClientKeysView';
import { Tooltip } from './components/Tooltip';
import { FloatingMascot, MascotFaqModal, MASCOT_IMAGE_SRC } from './components/MascotAssistant';
import { OnboardingTour } from './components/OnboardingTour';
import { EgressPanicBar } from './components/EgressPanicBar';
import { TabType, AppMode, ADMIN_TABS, isAdminTab, resolveRouteFromUrl, tabToPath, updateDocumentTitle } from './utils/route';

// Lazy-loaded standalone views & modals to optimize initial bundle size & TMA loading
const TelegramMiniApp = lazy(() => import('./components/TelegramMiniApp').then((m) => ({ default: m.TelegramMiniApp })));
const KeyModal = lazy(() => import('./components/KeyModal').then((m) => ({ default: m.KeyModal })));
const CreateKeyModal = lazy(() => import('./components/CreateKeyModal').then((m) => ({ default: m.CreateKeyModal })));
const CreateKeyPage = lazy(() => import('./components/CreateKeyPage').then((m) => ({ default: m.CreateKeyPage })));
const TelegramProxyModal = lazy(() => import('./components/TelegramProxyModal').then((m) => ({ default: m.TelegramProxyModal })));
const BillingReminderModal = lazy(() => import('./components/BillingReminderModal').then((m) => ({ default: m.BillingReminderModal })));

// Lazy-loaded tab views
const NetworkDashboard = lazy(() => import('./components/NetworkDashboard').then((m) => ({ default: m.NetworkDashboard })));
const NewsPage = lazy(() => import('./components/NewsPage').then((m) => ({ default: m.NewsPage })));
const AdminOverview = lazy(() => import('./components/AdminOverview').then((m) => ({ default: m.AdminOverview })));
const AdminNodes = lazy(() => import('./components/AdminNodes').then((m) => ({ default: m.AdminNodes })));
const AdminUsers = lazy(() => import('./components/AdminUsers').then((m) => ({ default: m.AdminUsers })));
const AdminAllKeys = lazy(() => import('./components/AdminAllKeys').then((m) => ({ default: m.AdminAllKeys })));
const AdminAuditLogs = lazy(() => import('./components/AdminAuditLogs').then((m) => ({ default: m.AdminAuditLogs })));
const AdminSettings = lazy(() => import('./components/AdminSettings').then((m) => ({ default: m.AdminSettings })));
const ServerDetailPage = lazy(() => import('./components/ServerDetailPage').then((m) => ({ default: m.ServerDetailPage })));
const BillingPage = lazy(() => import('./components/BillingPage').then((m) => ({ default: m.BillingPage })));
const UserProfile = lazy(() => import('./components/UserProfile').then((m) => ({ default: m.UserProfile })));

export default function App() {
  const { toast } = useToast();
  const [currentUser, setCurrentUser] = useState<User | null>(null);
  const [authLoading, setAuthLoading] = useState(true);
  const initialRoute = resolveRouteFromUrl();
  const [activeTab, setActiveTab] = useState<TabType>(() => initialRoute.tab);
  const [selectedNodeId, setSelectedNodeId] = useState<number | null>(() => initialRoute.nodeId || null);

  const [appMode, setAppMode] = useState<AppMode>(() => {
    if (typeof window !== 'undefined') {
      if (isAdminTab(initialRoute.tab)) return 'admin';
      const saved = localStorage.getItem('avari_app_mode') as AppMode | null;
      if (saved === 'admin' || saved === 'client') return saved;
    }
    return 'client';
  });

  const [adminPendingCount, setAdminPendingCount] = useState(0);

  const navigateToTab = (tab: TabType, replace = false, nodeId: number | null = null) => {
    let target = tab;
    if (ADMIN_TABS.includes(target)) {
      if (currentUser && currentUser.role !== 'admin') {
        target = 'keys';
      } else {
        setAppMode('admin');
        try {
          localStorage.setItem('avari_app_mode', 'admin');
        } catch {}
      }
    }
    setActiveTab(target);
    setSelectedNodeId(nodeId);
    try {
      const targetPath = tabToPath(target, nodeId);
      if (replace) {
        window.history.replaceState({ tab: target, nodeId }, '', targetPath);
      } else if (window.location.pathname !== targetPath) {
        window.history.pushState({ tab: target, nodeId }, '', targetPath);
      }
      localStorage.setItem('avari_active_tab', target);
    } catch {
      // Ignore history/storage errors
    }
    updateDocumentTitle(target);
  };

  const handleSwitchMode = (mode: AppMode) => {
    if (currentUser?.role !== 'admin') return;
    setAppMode(mode);
    try {
      localStorage.setItem('avari_app_mode', mode);
    } catch {}

    if (mode === 'admin') {
      if (!isAdminTab(activeTab)) {
        navigateToTab('overview');
      }
    } else {
      if (isAdminTab(activeTab)) {
        navigateToTab('keys');
      }
    }
  };

  // News State
  const [newsList, setNewsList] = useState<NewsItem[]>([]);
  const [hasUnreadNews, setHasUnreadNews] = useState(false);

  // Keys State
  const [keys, setKeys] = useState<ClientConfigSummary[]>([]);
  const [nodes, setNodes] = useState<NodePublic[]>([]);
  const [keysLoading, setKeysLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);

  // Billing State
  const [billingStatus, setBillingStatus] = useState<BillingStatus | null>(null);
  const [dismissedReminder, setDismissedReminder] = useState(false);

  // Modals
  const [viewingKey, setViewingKey] = useState<ClientConfigDetail | null>(null);
  const [showCreateModal, setShowCreateModal] = useState(false);
  const [showTelegramProxyModal, setShowTelegramProxyModal] = useState(false);
  const [telegramProxies, setTelegramProxies] = useState<TelegramProxyInfo[]>([]);
  const [keyToDelete, setKeyToDelete] = useState<ClientConfigSummary | null>(null);
  const [deletingKey, setDeletingKey] = useState(false);

  // Mascot Assistant & Onboarding State
  const [showGlobalFaq, setShowGlobalFaq] = useState(false);
  const [showOnboarding, setShowOnboarding] = useState(false);
  const [onboardingStep, setOnboardingStep] = useState(1);

  // React to an expired/invalid session exactly once per request burst. The
  // TMA manages its own token lifecycle, so the web handler is disabled there.
  useEffect(() => {
    if (activeTab === 'miniapp') {
      setUnauthorizedHandler(null);
      return;
    }
    setUnauthorizedHandler(() => {
      api.logout();
      setCurrentUser(null);
      setAuthLoading(false);
    });
    return () => setUnauthorizedHandler(null);
  }, [activeTab]);

  // Check existing session
  useEffect(() => {
    // If in TMA mode, skip root session validation to avoid race conditions
    // where api.logout() wipes the fresh Telegram Mini App token
    if (activeTab === 'miniapp') {
      setAuthLoading(false);
      return;
    }

    const token = localStorage.getItem('token');
    const mock = isMockMode();
    if (!token && !mock) {
      setAuthLoading(false);
      return;
    }

    api.getMe()
      .then((user) => {
        setCurrentUser(user);
        api.getBillingStatus()
          .then((b) => setBillingStatus(b))
          .catch(() => {});
      })
      .catch(() => {
        api.logout();
        setMockMode(false);
      })
      .finally(() => setAuthLoading(false));
  }, [activeTab]);

  // Check billing status whenever user is set
  useEffect(() => {
    if (currentUser) {
      api.getBillingStatus()
        .then((b) => setBillingStatus(b))
        .catch(() => {});
    }
  }, [currentUser]);

  // Synchronize route and title with browser history (popstate)
  useEffect(() => {
    const handlePopState = () => {
      const resolved = resolveRouteFromUrl(currentUser?.role);
      if (isAdminTab(resolved.tab)) {
        setAppMode('admin');
      }
      setActiveTab(resolved.tab);
      setSelectedNodeId(resolved.nodeId || null);
      updateDocumentTitle(resolved.tab);
    };

    window.addEventListener('popstate', handlePopState);
    return () => window.removeEventListener('popstate', handlePopState);
  }, [currentUser]);

  // Keep admin pending tasks count updated
  useEffect(() => {
    if (currentUser?.role === 'admin') {
      api.getAdminUsers()
        .then((usersList) => {
          const count = (Array.isArray(usersList) ? usersList : []).filter(
            (u) => !u.is_active || u.has_pending_password_reset
          ).length;
          setAdminPendingCount(count);
        })
        .catch(() => {});
    }
  }, [currentUser, activeTab]);

  // Synchronize route and canonical URL when user logs in or profile changes
  useEffect(() => {
    if (currentUser) {
      const resolved = resolveRouteFromUrl(currentUser.role);
      setActiveTab(resolved.tab);
      setSelectedNodeId(resolved.nodeId || null);
      updateDocumentTitle(resolved.tab);
      const canonical = tabToPath(resolved.tab, resolved.nodeId);
      if (window.location.pathname !== canonical && window.location.pathname !== '/') {
        try {
          window.history.replaceState({ tab: resolved.tab, nodeId: resolved.nodeId }, '', canonical);
        } catch {}
      }
    }
  }, [currentUser]);

  // Ensure document title matches current tab on mount and tab switch
  useEffect(() => {
    updateDocumentTitle(activeTab);
  }, [activeTab]);

  // Load keys & nodes & news when user logs in
  const loadDashboardData = async (silent = false) => {
    if (!currentUser) return;
    try {
      if (!silent) setKeysLoading(true);
      setError(null);
      const [keysData, nodesData] = await Promise.all([api.getKeys(), api.getNodes()]);
      const safeKeys = Array.isArray(keysData) ? keysData : [];
      setKeys(safeKeys);
      setNodes(Array.isArray(nodesData) ? nodesData : []);

      // Auto-trigger onboarding for users with no keys
      if (safeKeys.length === 0 && !silent) {
        const completed = localStorage.getItem('avari_onboarding_completed') === 'true';
        if (!completed) {
          setShowOnboarding(true);
          setOnboardingStep(1);
        }
      }
    } catch (err: any) {
      setError(err.message || 'Ошибка загрузки данных');
    } finally {
      if (!silent) setKeysLoading(false);
    }

    // Load news and check unread status
    loadNewsData();
  };

  const loadNewsData = async () => {
    try {
      const data = await api.getNews();
      const safeNews = Array.isArray(data) ? data : [];
      setNewsList(safeNews);
      if (safeNews.length > 0) {
        const lastViewed = parseInt(localStorage.getItem('avari_last_viewed_news_id') || '0', 10);
        const maxId = Math.max(...safeNews.map((n) => n.id));
        if (maxId > lastViewed) {
          setHasUnreadNews(true);
        }
      }
    } catch {
      // Ignore background fetch error
    }
  };

  const handleOpenNewsTab = () => {
    navigateToTab('news');
    setHasUnreadNews(false);
    if (newsList.length > 0) {
      const maxId = Math.max(...newsList.map((n) => n.id));
      localStorage.setItem('avari_last_viewed_news_id', maxId.toString());
    }
  };

  const handleStartOnboarding = () => {
    navigateToTab('keys');
    setShowOnboarding(true);
    setOnboardingStep(1);
  };

  const handleCompleteOnboarding = () => {
    setShowOnboarding(false);
    localStorage.setItem('avari_onboarding_completed', 'true');
  };

  const handleOpenCreateModal = () => {
    navigateToTab('create-key');
    if (showOnboarding) {
      setOnboardingStep(2);
    }
  };

  useEffect(() => {
    if (currentUser && (activeTab === 'keys' || activeTab === 'create-key')) {
      loadDashboardData();
    }
  }, [currentUser, activeTab]);

  const handleLogout = () => {
    api.logout();
    setMockMode(false);
    setCurrentUser(null);
    navigateToTab('keys', true);
    try {
      localStorage.removeItem('avari_active_tab');
    } catch {}
    toast.info('Вы успешно вышли из системы');
  };

  const handleOpenTelegramProxies = async () => {
    try {
      const data = await api.getTelegramProxies();
      setTelegramProxies(data);
      setShowTelegramProxyModal(true);
    } catch (err: any) {
      toast.error('Не удалось загрузить данные прокси Telegram');
    }
  };

  const handleCreateKey = async (nodeId: number, deviceName: string, psk: boolean, protocol?: ProtocolType, routeBlockedResources = false) => {
    try {
      const newKey = await api.createKey(nodeId, deviceName, psk, protocol, routeBlockedResources);
      setViewingKey(newKey);
      if (showOnboarding) {
        setOnboardingStep(4);
      }
      const targetNode = nodes.find((n) => n.id === nodeId);
      const newSummary: ClientConfigSummary = {
        id: newKey.id,
        user_id: currentUser ? currentUser.id : 0,
        node_id: newKey.node_id,
        node_name: newKey.node_name || (targetNode ? targetNode.name : 'Node'),
        node_type: newKey.node_type || (targetNode ? targetNode.type : 'direct'),
        node_country_code: targetNode ? targetNode.country_code : undefined,
        protocol: newKey.protocol || protocol || 'awg',
        client_name: newKey.client_name,
        device_name: newKey.device_name,
        created_at: newKey.created_at,
        total_traffic_bytes: 0,
        month_traffic_bytes: 0,
        total_traffic_formatted: '0 B',
        month_traffic_formatted: '0 B',
      };
      setKeys((prev) => [newSummary, ...(prev || []).filter((k) => k.id !== newKey.id)]);
      loadDashboardData(true);
    } catch (err) {
      if (err instanceof KeyNameConflictError) {
        await api.getKeys().then(setKeys).catch(() => undefined);
      }
      throw err;
    }
  };

  const handleViewKey = async (id: number) => {
    try {
      const keyDetail = await api.getKey(id);
      const existingSummary = keys.find((k) => k.id === id);
      if (!keyDetail.protocol && existingSummary?.protocol) {
        keyDetail.protocol = existingSummary.protocol;
      }
      setViewingKey(keyDetail);
    } catch (err: any) {
      toast.error(err.message || 'Ошибка получения конфигурации');
    }
  };

  const handleConfirmDeleteKey = async () => {
    if (!keyToDelete) return;
    const targetKey = keyToDelete;
    try {
      setDeletingKey(true);
      await api.deleteKey(targetKey.id);
      setKeys((prev) => prev.filter((k) => k.id !== targetKey.id));
      setKeyToDelete(null);
      toast.success(`Ключ «${targetKey.device_name}» успешно отозван`);
      loadDashboardData(true);
    } catch (err: any) {
      // The Master keeps the record when the Slave did not confirm the
      // revoke, so the key must stay visible and the modal must stay open.
      toast.error(err.message || 'Ошибка удаления ключа');
      loadDashboardData(true);
    } finally {
      setDeletingKey(false);
    }
  };

  if (activeTab === 'miniapp') {
    return (
      <Suspense fallback={<Loader size="fullscreen" text="Загрузка Avari Keys..." />}>
        <TelegramMiniApp onExitToWeb={() => navigateToTab('keys')} />
      </Suspense>
    );
  }

  if (authLoading) {
    return <Loader size="fullscreen" text="Загрузка Avari Keys..." />;
  }

  if (!currentUser) {
    return <AuthModal onSuccess={(user) => setCurrentUser(user)} />;
  }

  return (
    <div className="min-h-screen bg-[#06141B] text-[#F2F0E8] flex flex-col selection:bg-[#D9B96E]/30 selection:text-[#F0D48D]">
      {/* Header */}
      <header className="border-b border-[#1C3945]/80 bg-[#0A1D26]/80 backdrop-blur-md sticky top-0 z-40 transition-all">
        <div className="max-w-[1680px] mx-auto px-3 sm:px-6 lg:px-10 h-16 sm:h-20 flex items-center justify-between">
          
          {/* Logo & Subtitle */}
          <div className="flex items-center space-x-2.5 sm:space-x-3.5 min-w-0">
            <div className="relative group flex items-center justify-center p-1.5 rounded-2xl bg-[#102833]/80 border border-[#1C3945] hover:border-[#D9B96E]/50 transition shrink-0">
              <img 
                src="/assets/logo_star.png" 
                alt="Logo Star" 
                className="w-7 h-7 sm:w-8 sm:h-8 object-contain filter drop-shadow-[0_0_8px_rgba(217,185,110,0.4)]" 
              />
            </div>
            <div className="min-w-0">
              <div className="flex items-center space-x-1.5 sm:space-x-2">
                <span className="font-serif text-lg sm:text-xl font-bold tracking-wider text-gold-gradient uppercase truncate">
                  Avari Keys
                </span>
                <span className="hidden lg:inline text-xs sm:text-sm font-mono font-semibold uppercase tracking-wider px-2 sm:px-2.5 py-0.5 rounded-full bg-[#102833] text-[#D9B96E] border border-[#1C3945] shrink-0">
                  AWG
                </span>
                {isMockMode() && (
                  <span className="hidden lg:inline text-xs sm:text-sm font-bold px-2 sm:px-2.5 py-0.5 rounded-full bg-amber-950/80 text-amber-300 border border-amber-600/40 shadow-sm font-mono shrink-0">
                    ⚡ Mock
                  </span>
                )}
              </div>
              <p className="text-xs sm:text-sm text-[#A8B4B7] tracking-wider font-mono hidden lg:block">
                Кооперативная виртуальная сеть
              </p>
            </div>
          </div>

          {/* User Profile & Logout */}
          <div className="flex items-center space-x-2 sm:space-x-4 shrink-0">
            {/* Mode Switcher for Admin */}
            {currentUser.role === 'admin' && (
              <div className="flex items-center bg-[#06141B] p-1 rounded-2xl border border-[#1C3945] shadow-inner shrink-0 mr-1 sm:mr-3">
                <button
                  onClick={() => handleSwitchMode('client')}
                  aria-label="Клиент"
                  className={`flex items-center space-x-1.5 px-2 sm:px-3 py-1.5 rounded-xl font-mono text-xs font-semibold transition ${
                    appMode === 'client'
                      ? 'bg-gradient-to-r from-[#F0D48D] via-[#D9B96E] to-[#A98A48] text-[#06141B] shadow-md font-bold'
                      : 'text-[#A8B4B7] hover:text-[#F2F0E8]'
                  }`}
                >
                  <UserIcon className="w-3.5 h-3.5" />
                  <span className="hidden lg:inline">Клиент</span>
                </button>

                <button
                  onClick={() => handleSwitchMode('admin')}
                  aria-label="Центр управления"
                  className={`flex items-center space-x-1.5 px-2 sm:px-3 py-1.5 rounded-xl font-mono text-xs font-semibold transition ${
                    appMode === 'admin'
                      ? 'bg-gradient-to-r from-purple-500 via-indigo-500 to-purple-600 text-white shadow-md shadow-purple-900/40 font-bold'
                      : 'text-[#A8B4B7] hover:text-[#F2F0E8]'
                  }`}
                >
                  <ShieldAlert className="w-3.5 h-3.5 text-purple-400" />
                  <span className="hidden lg:inline">Центр управления</span>
                  {adminPendingCount > 0 && (
                    <span className="w-2 h-2 rounded-full bg-amber-400 animate-pulse ml-0.5" />
                  )}
                </button>
              </div>
            )}

            <button
              onClick={() => navigateToTab('profile')}
              title="Перейти в Мой профиль"
              className="text-right hidden lg:block px-3 py-1.5 rounded-xl hover:bg-[#102833] border border-transparent hover:border-[#1C3945] transition group cursor-pointer"
            >
              <div className="text-sm font-semibold text-[#F2F0E8] group-hover:text-gold-gradient flex items-center justify-end space-x-1.5 transition">
                <span>{currentUser.username}</span>
                {currentUser.role === 'admin' ? (
                  <ShieldCheck className="w-4 h-4 text-[#D9B96E]" />
                ) : (
                  <UserIcon className="w-4 h-4 text-[#A8B4B7] group-hover:text-[#D9B96E]" />
                )}
              </div>
              <div className="text-sm text-[#D9B96E] uppercase tracking-wider font-mono font-medium">
                {currentUser.role === 'admin' ? 'Администратор' : 'Хранитель'}
              </div>
            </button>

            <Tooltip content="Выйти из системы">
              <button
                onClick={handleLogout}
                aria-label="Выйти"
                className="text-[#A8B4B7] hover:text-[#F2F0E8] p-2 sm:p-2.5 rounded-xl bg-[#0D222C] border border-[#1C3945] hover:border-[#D9B96E]/40 hover:bg-[#102833] transition shadow-sm"
              >
                <LogOut className="w-4 h-4" />
              </button>
            </Tooltip>
          </div>
        </div>
      </header>

      {/* Main Content Area */}
      <main className="flex-1 max-w-[1680px] mx-auto px-3 sm:px-6 lg:px-10 py-5 sm:py-8 w-full">
        
        {/* Navigation Tabs */}
        {currentUser.role === 'admin' && appMode === 'admin' ? (
          <div className="space-y-4 pb-3 mb-6 sm:mb-8 border-b border-[#1C3945]/80">
            {/* Admin Tabs */}
            <div className="flex items-center gap-2 overflow-x-auto no-scrollbar -mx-3 px-3 sm:mx-0 sm:px-0 flex-nowrap">
              <button
                onClick={() => navigateToTab('overview')}
                className={`flex-shrink-0 whitespace-nowrap flex items-center space-x-2 px-3.5 sm:px-4 py-2 sm:py-2.5 rounded-xl font-medium text-xs sm:text-sm uppercase tracking-wider font-mono transition duration-200 ${
                  activeTab === 'overview'
                    ? 'bg-gradient-to-r from-purple-500 via-indigo-500 to-purple-600 text-white font-bold shadow-lg shadow-purple-500/25 border border-purple-400/30'
                    : 'text-[#A8B4B7] hover:text-[#F2F0E8] bg-[#0A1D26] hover:bg-[#102833] border border-[#1C3945]'
                }`}
              >
                <Sparkles className="w-4 h-4 text-purple-300" />
                <span>Сводка (Mission Control)</span>
              </button>

              <button
                onClick={() => navigateToTab('nodes')}
                className={`flex-shrink-0 whitespace-nowrap flex items-center space-x-2 px-3.5 sm:px-4 py-2 sm:py-2.5 rounded-xl font-medium text-xs sm:text-sm uppercase tracking-wider font-mono transition duration-200 ${
                  activeTab === 'nodes'
                    ? 'bg-gradient-to-r from-purple-500 via-indigo-500 to-purple-600 text-white font-bold shadow-lg shadow-purple-500/25 border border-purple-400/30'
                    : 'text-[#A8B4B7] hover:text-[#F2F0E8] bg-[#0A1D26] hover:bg-[#102833] border border-[#1C3945]'
                }`}
              >
                <Server className="w-4 h-4" />
                <span>Серверы (Ноды)</span>
              </button>

              <button
                onClick={() => navigateToTab('users')}
                className={`flex-shrink-0 whitespace-nowrap flex items-center space-x-2 px-3.5 sm:px-4 py-2 sm:py-2.5 rounded-xl font-medium text-xs sm:text-sm uppercase tracking-wider font-mono transition duration-200 ${
                  activeTab === 'users'
                    ? 'bg-gradient-to-r from-purple-500 via-indigo-500 to-purple-600 text-white font-bold shadow-lg shadow-purple-500/25 border border-purple-400/30'
                    : 'text-[#A8B4B7] hover:text-[#F2F0E8] bg-[#0A1D26] hover:bg-[#102833] border border-[#1C3945]'
                }`}
              >
                <Users className="w-4 h-4" />
                <span>Пользователи</span>
                {adminPendingCount > 0 && (
                  <span className="px-1.5 py-0.2 rounded-full text-[10px] bg-amber-950 text-amber-300 font-bold border border-amber-500/50 animate-pulse ml-0.5">
                    {adminPendingCount}
                  </span>
                )}
              </button>

              <button
                onClick={() => navigateToTab('all-keys')}
                className={`flex-shrink-0 whitespace-nowrap flex items-center space-x-2 px-3.5 sm:px-4 py-2 sm:py-2.5 rounded-xl font-medium text-xs sm:text-sm uppercase tracking-wider font-mono transition duration-200 ${
                  activeTab === 'all-keys'
                    ? 'bg-gradient-to-r from-purple-500 via-indigo-500 to-purple-600 text-white font-bold shadow-lg shadow-purple-500/25 border border-purple-400/30'
                    : 'text-[#A8B4B7] hover:text-[#F2F0E8] bg-[#0A1D26] hover:bg-[#102833] border border-[#1C3945]'
                }`}
              >
                <Key className="w-4 h-4" />
                <span>Все ключи</span>
              </button>

              <button
                onClick={() => navigateToTab('logs')}
                className={`flex-shrink-0 whitespace-nowrap flex items-center space-x-2 px-3.5 sm:px-4 py-2 sm:py-2.5 rounded-xl font-medium text-xs sm:text-sm uppercase tracking-wider font-mono transition duration-200 ${
                  activeTab === 'logs'
                    ? 'bg-gradient-to-r from-purple-500 via-indigo-500 to-purple-600 text-white font-bold shadow-lg shadow-purple-500/25 border border-purple-400/30'
                    : 'text-[#A8B4B7] hover:text-[#F2F0E8] bg-[#0A1D26] hover:bg-[#102833] border border-[#1C3945]'
                }`}
              >
                <ScrollText className="w-4 h-4" />
                <span>Логи действий</span>
              </button>

              <button
                onClick={() => navigateToTab('settings')}
                className={`flex-shrink-0 whitespace-nowrap flex items-center space-x-2 px-3.5 sm:px-4 py-2 sm:py-2.5 rounded-xl font-medium text-xs sm:text-sm uppercase tracking-wider font-mono transition duration-200 ${
                  activeTab === 'settings'
                    ? 'bg-gradient-to-r from-purple-500 via-indigo-500 to-purple-600 text-white font-bold shadow-lg shadow-purple-500/25 border border-purple-400/30'
                    : 'text-[#A8B4B7] hover:text-[#F2F0E8] bg-[#0A1D26] hover:bg-[#102833] border border-[#1C3945]'
                }`}
              >
                <Settings className="w-4 h-4" />
                <span>Настройки</span>
              </button>

              <button
                onClick={() => navigateToTab('miniapp')}
                title="Открыть Telegram Mini App"
                className="flex-shrink-0 whitespace-nowrap flex items-center space-x-2 px-3.5 sm:px-4 py-2 sm:py-2.5 rounded-xl font-medium text-xs sm:text-sm uppercase tracking-wider font-mono transition duration-200 text-[#A8B4B7] hover:text-[#F2F0E8] bg-[#0A1D26] hover:bg-[#102833] border border-[#1C3945]"
              >
                <Smartphone className="w-4 h-4 text-cyan-400" />
                <span>Telegram App</span>
              </button>
            </div>

            {/* Panic Bar / Egress Quick-Switch Bar */}
            <EgressPanicBar onNavigateNodes={() => navigateToTab('nodes')} />
          </div>
        ) : (
          <div className="flex items-center gap-2 overflow-x-auto no-scrollbar pb-3 mb-6 sm:mb-8 border-b border-[#1C3945]/80 -mx-3 px-3 sm:mx-0 sm:px-0 flex-nowrap">
            <button
              onClick={() => navigateToTab('keys')}
              className={`flex-shrink-0 whitespace-nowrap flex items-center space-x-2 px-3.5 sm:px-4 py-2 sm:py-2.5 rounded-xl font-medium text-xs sm:text-sm uppercase tracking-wider font-mono transition duration-200 ${
                activeTab === 'keys'
                  ? 'bg-gradient-to-r from-[#F0D48D] via-[#D9B96E] to-[#A98A48] text-[#06141B] font-bold shadow-lg shadow-[#D9B96E]/20'
                  : 'text-[#A8B4B7] hover:text-[#F2F0E8] bg-[#0A1D26] hover:bg-[#102833] border border-[#1C3945]'
              }`}
            >
              <Key className="w-4 h-4" />
              <span>Мои устройства</span>
            </button>

            <button
              onClick={() => navigateToTab('dashboard')}
              className={`flex-shrink-0 whitespace-nowrap flex items-center space-x-2 px-3.5 sm:px-4 py-2 sm:py-2.5 rounded-xl font-medium text-xs sm:text-sm uppercase tracking-wider font-mono transition duration-200 ${
                activeTab === 'dashboard'
                  ? 'bg-gradient-to-r from-[#F0D48D] via-[#D9B96E] to-[#A98A48] text-[#06141B] font-bold shadow-lg shadow-[#D9B96E]/20'
                  : 'text-[#A8B4B7] hover:text-[#F2F0E8] bg-[#0A1D26] hover:bg-[#102833] border border-[#1C3945]'
              }`}
            >
              <Radio className="w-4 h-4" />
              <span>Статус сети</span>
            </button>

            <button
              onClick={handleOpenNewsTab}
              className={`flex-shrink-0 whitespace-nowrap flex items-center space-x-2 px-3.5 sm:px-4 py-2 sm:py-2.5 rounded-xl font-medium text-xs sm:text-sm uppercase tracking-wider font-mono transition duration-200 ${
                activeTab === 'news'
                  ? 'bg-gradient-to-r from-[#F0D48D] via-[#D9B96E] to-[#A98A48] text-[#06141B] font-bold shadow-lg shadow-[#D9B96E]/20'
                  : 'text-[#A8B4B7] hover:text-[#F2F0E8] bg-[#0A1D26] hover:bg-[#102833] border border-[#1C3945]'
              }`}
            >
              <Newspaper className="w-4 h-4" />
              <span>Новости</span>
              {hasUnreadNews && (
                <span className="w-2 h-2 rounded-full bg-[#F0D48D] shadow-sm shadow-[#F0D48D] animate-pulse ml-0.5" />
              )}
            </button>

            <button
              onClick={() => navigateToTab('billing')}
              className={`flex-shrink-0 whitespace-nowrap flex items-center space-x-2 px-3.5 sm:px-4 py-2 sm:py-2.5 rounded-xl font-medium text-xs sm:text-sm uppercase tracking-wider font-mono transition duration-200 ${
                activeTab === 'billing'
                  ? 'bg-gradient-to-r from-[#F0D48D] via-[#D9B96E] to-[#A98A48] text-[#06141B] font-bold shadow-lg shadow-[#D9B96E]/20'
                  : 'text-[#A8B4B7] hover:text-[#F2F0E8] bg-[#0A1D26] hover:bg-[#102833] border border-[#1C3945]'
              }`}
            >
              <CreditCard className="w-4 h-4" />
              <span>Биллинг</span>
              {billingStatus?.is_due && (
                <span className="w-2 h-2 rounded-full bg-amber-400 animate-pulse ml-0.5" />
              )}
            </button>

            <button
              onClick={() => navigateToTab('profile')}
              className={`flex-shrink-0 whitespace-nowrap flex items-center space-x-2 px-3.5 sm:px-4 py-2 sm:py-2.5 rounded-xl font-medium text-xs sm:text-sm uppercase tracking-wider font-mono transition duration-200 ${
                activeTab === 'profile'
                  ? 'bg-gradient-to-r from-[#F0D48D] via-[#D9B96E] to-[#A98A48] text-[#06141B] font-bold shadow-lg shadow-[#D9B96E]/20'
                  : 'text-[#A8B4B7] hover:text-[#F2F0E8] bg-[#0A1D26] hover:bg-[#102833] border border-[#1C3945]'
              }`}
            >
              <UserIcon className="w-4 h-4" />
              <span>Мой профиль</span>
            </button>
          </div>
        )}

        {/* Tab Container */}
        <div className="bg-[#0A1D26]/70 border border-[#1C3945] rounded-2xl sm:rounded-3xl p-4 sm:p-6 lg:p-8 backdrop-blur-xl shadow-2xl relative overflow-hidden min-h-[520px]">
          
          {/* Subtle Elven Glow Overlay */}
          <div className="absolute top-0 right-0 w-96 h-96 bg-[radial-gradient(circle_at_100%_0%,rgba(217,185,110,0.05)_0%,transparent_70%)] pointer-events-none" />

          <div key={activeTab} className="animate-fadeIn">
          {activeTab === 'keys' && (
            <div>
              <div className="flex flex-col lg:flex-row lg:items-center justify-between gap-4 mb-6 sm:mb-8">
                <div>
                  <h2 className="font-serif text-xl sm:text-2xl font-bold text-[#F2F0E8] tracking-wide flex items-center space-x-2">
                    <span>VPN Конфигурации</span>
                  </h2>
                  <p className="text-xs sm:text-sm text-[#A8B4B7] mt-1 font-sans">
                    Создавайте и управляйте конфигурациями доступа к виртуальной сети
                  </p>
                </div>

                <div className="flex flex-col sm:flex-row items-stretch sm:items-center gap-2.5 sm:gap-3 w-full sm:w-auto shrink-0">
                  <button
                    onClick={handleOpenTelegramProxies}
                    className="flex items-center justify-center space-x-2 bg-[#102833] hover:bg-[#1C3945] text-[#2AABEE] border border-[#2AABEE]/40 hover:border-[#2AABEE] font-bold text-xs sm:text-sm uppercase tracking-wider font-mono px-4 py-3 rounded-xl shadow-md transition-all duration-200 cursor-pointer"
                    title="Подключить прокси для Telegram в 1 клик"
                  >
                    <Send className="w-4 h-4" />
                    <span>Telegram Прокси</span>
                  </button>

                  <button
                    onClick={handleOpenCreateModal}
                    disabled={(nodes || []).length === 0}
                    className="flex items-center justify-center space-x-2 bg-gradient-to-r from-[#F0D48D] via-[#D9B96E] to-[#A98A48] hover:from-[#F0D48D] hover:to-[#D9B96E] text-[#06141B] font-bold text-xs sm:text-sm uppercase tracking-wider font-mono px-5 py-3 rounded-xl shadow-lg shadow-[#D9B96E]/20 hover:shadow-[#D9B96E]/40 disabled:opacity-50 transition-all duration-300 cursor-pointer"
                  >
                    <Plus className="w-4 h-4" />
                    <span>Подключить устройство</span>
                  </button>
                </div>
              </div>

              {/* Top News Announcement Banner */}
              <NewsBanner news={newsList} onNavigateToNews={handleOpenNewsTab} />

              {/* Telegram Bot Alerts Invitation Banner */}
              <TelegramBanner currentUser={currentUser} />

              {/* Backup Servers / PRO Banner */}
              {(() => {
                const backupNodes = (nodes || []).filter((n) => n.is_backup);
                if (backupNodes.length === 0) return null;
                const isProUser = Boolean(currentUser?.is_pro || currentUser?.role === 'admin');

                if (isProUser) {
                  return (
                    <div className="bg-gradient-to-r from-purple-950/30 via-[#102833] to-[#0A1D26] border border-purple-600/40 rounded-2xl p-4 sm:p-5 mb-6 flex items-start sm:items-center justify-between gap-3 shadow-lg">
                      <div className="flex items-start sm:items-center space-x-3">
                        <div className="p-2.5 rounded-xl bg-purple-950/80 text-purple-300 border border-purple-600/50 shrink-0">
                          <Sparkles className="w-5 h-5" />
                        </div>
                        <div>
                          <div className="flex items-center space-x-2">
                            <h4 className="font-serif font-bold text-sm sm:text-base text-[#F2F0E8]">
                              Тариф PRO активен
                            </h4>
                            <span className="text-[11px] font-mono font-bold uppercase tracking-wider px-2 py-0.5 rounded-full bg-purple-900/60 text-purple-300 border border-purple-500/40">
                              PRO
                            </span>
                          </div>
                          <p className="text-xs sm:text-sm text-[#A8B4B7] mt-0.5 font-sans">
                            Вам открыт доступ ко всем основным и запасным серверам ({backupNodes.map((n) => n.name).join(', ')}).
                          </p>
                        </div>
                      </div>
                    </div>
                  );
                }

                return (
                  <div className="bg-gradient-to-r from-[#102833] via-[#0D222C] to-[#0A1D26] border border-purple-800/40 rounded-2xl p-4 sm:p-5 mb-6 flex items-start sm:items-center justify-between gap-3 shadow-lg">
                    <div className="flex items-start space-x-3">
                      <div className="p-2.5 rounded-xl bg-purple-950/50 text-purple-300 border border-purple-800/40 shrink-0">
                        <ShieldCheck className="w-5 h-5" />
                      </div>
                      <div>
                        <div className="flex items-center space-x-2">
                          <h4 className="font-serif font-bold text-sm sm:text-base text-[#F2F0E8]">
                            Доступны запасные серверы высокой надежности
                          </h4>
                          <span className="text-[11px] font-mono font-bold uppercase tracking-wider px-2 py-0.5 rounded-full bg-purple-950 text-purple-300 border border-purple-700/50">
                            Тариф PRO
                          </span>
                        </div>
                        <p className="text-xs sm:text-sm text-[#A8B4B7] mt-1 font-sans leading-relaxed">
                          Резервные узлы: <strong className="text-[#F2F0E8]">{backupNodes.map((n) => n.name).join(', ')}</strong>. Они обеспечивают дополнительную надежность и доступны на тарифе PRO. Получить доступ можно у администратора.
                        </p>
                      </div>
                    </div>
                  </div>
                );
              })()}

              {error && (
                <div className="flex items-center space-x-2 bg-rose-950/60 border border-rose-800/80 text-rose-300 text-sm p-4 rounded-xl mb-6 shadow-lg">
                  <AlertCircle className="w-4 h-4" />
                  <span>{error}</span>
                </div>
              )}

              {(nodes || []).length === 0 && !keysLoading && (
                <div className="bg-[#102833] border border-[#D9B96E]/30 text-[#D9B96E] text-sm p-5 rounded-2xl mb-6 flex items-start space-x-3">
                  <Sparkles className="w-5 h-5 flex-shrink-0 mt-0.5 text-[#F0D48D]" />
                  <div>
                    <div className="font-semibold text-base text-[#F0D48D]">Нет доступных серверов</div>
                    <p className="text-[#A8B4B7] mt-0.5">
                      {isMockMode() || import.meta.env.DEV
                        ? currentUser?.role === 'admin'
                          ? 'В демо-режиме нет активных серверов. Выберите пользователя Alice для просмотра примера или добавьте ноду в админ-разделе.'
                          : 'В демо-режиме нет доступных серверов. Выберите пример пользователя Alice или попробуйте позже.'
                        : 'Сейчас нет доступных серверов. Попробуйте позже или свяжитесь с поддержкой.'}
                    </p>
                  </div>
                </div>
              )}

              {/* Keys Grid */}
              {keysLoading ? (
                <Loader size="section" text="Получение ключей из хранилища..." />
              ) : (keys || []).length === 0 ? (
                <div className="py-10 px-4 sm:px-6 flex flex-col md:flex-row items-center justify-center gap-6 max-w-2xl mx-auto">
                  <div className="shrink-0 select-none">
                    <img 
                      src={MASCOT_IMAGE_SRC} 
                      alt="Ари" 
                      className="w-36 sm:w-44 max-h-60 object-contain object-bottom filter drop-shadow-[0_10px_20px_rgba(0,0,0,0.8)] drop-shadow-[0_0_15px_rgba(217,185,110,0.25)] pointer-events-none"
                    />
                  </div>
                  <div className="flex-1 w-full gold-rotating-border">
                    <div className="gold-rotating-border-content p-6">
                      <h4 className="font-serif text-xl font-bold text-[#F2F0E8] mb-2">
                        У вас пока нет созданных ключей
                      </h4>
                      <p className="text-sm text-[#A8B4B7] font-sans leading-relaxed">
                        Я помогу настроить ваш первый AmneziaWG ключ для смартфона или компьютера за пару секунд.
                      </p>
                      <div className="text-right mt-2 mb-4 text-xs font-serif font-bold text-[#D9B96E]">
                        — Ари
                      </div>
                      <div className="flex flex-wrap items-center gap-3">
                        <button
                          onClick={handleOpenCreateModal}
                          disabled={(nodes || []).length === 0}
                          className="flex items-center space-x-2 bg-gradient-to-r from-[#F0D48D] via-[#D9B96E] to-[#A98A48] hover:from-[#F0D48D] hover:to-[#D9B96E] text-[#06141B] font-bold text-xs uppercase tracking-wider font-mono px-5 py-2.5 rounded-xl shadow-lg shadow-[#D9B96E]/20 transition cursor-pointer"
                        >
                          <Plus className="w-4 h-4" />
                          <span>Создать первый ключ</span>
                        </button>
                        <button
                          onClick={() => setShowGlobalFaq(true)}
                          className="flex items-center space-x-1.5 text-xs font-mono font-bold text-[#D9B96E] hover:text-[#F0D48D] uppercase tracking-wider px-4 py-2.5 rounded-xl bg-[#06141B] hover:bg-[#102833] border border-[#D9B96E]/30 transition cursor-pointer"
                        >
                          <span>5 частых вопросов</span>
                        </button>
                      </div>
                    </div>
                  </div>
                </div>
              ) : (
                <ClientKeysView
                  keys={keys || []}
                  user={currentUser}
                  onViewKey={handleViewKey}
                  onDeleteKey={setKeyToDelete}
                />
              )}
            </div>
          )}

          <Suspense fallback={<Loader size="section" text="Загрузка раздела..." />}>
            {activeTab === 'create-key' && (
              <CreateKeyPage
                nodes={nodes}
                keys={keys}
                currentUser={currentUser}
                onBack={() => navigateToTab('keys')}
                onDiagnoseNode={currentUser?.role === 'admin' ? (id) => navigateToTab('nodes', false, id) : undefined}
                onCreate={async (nodeId, devName, psk, proto) => {
                  await handleCreateKey(nodeId, devName, psk, proto);
                  navigateToTab('keys');
                }}
              />
            )}
            {activeTab === 'dashboard' && (
              <NetworkDashboard
                currentUser={currentUser}
                onNavigateTab={(tab, nodeId) => navigateToTab(tab, false, nodeId)}
              />
            )}
            {activeTab === 'news' && (
              <NewsPage
                currentUser={currentUser}
                onNewsRead={() => setHasUnreadNews(false)}
              />
            )}
            {activeTab === 'overview' && (
              <AdminOverview onNavigateTab={(tab, nodeId) => navigateToTab(tab, false, nodeId)} />
            )}
            {activeTab === 'nodes' && (
              selectedNodeId ? (
                <ServerDetailPage
                  nodeId={selectedNodeId}
                  onBack={() => navigateToTab('nodes', false, null)}
                  onNodeUpdated={() => loadDashboardData(true)}
                />
              ) : (
                <AdminNodes onSelectNode={(id) => navigateToTab('nodes', false, id)} />
              )
            )}
            {activeTab === 'users' && <AdminUsers />}
            {activeTab === 'all-keys' && <AdminAllKeys />}
            {activeTab === 'logs' && <AdminAuditLogs />}
            {activeTab === 'settings' && <AdminSettings />}
            {activeTab === 'billing' && <BillingPage currentUser={currentUser} />}
            {activeTab === 'profile' && <UserProfile user={currentUser} onUserUpdated={(u) => setCurrentUser(u)} />}
          </Suspense>
          </div>
        </div>
      </main>

      {/* Modals with lazy suspense */}
      <Suspense fallback={null}>
        {viewingKey && <KeyModal keyData={viewingKey} onClose={() => setViewingKey(null)} />}
        {showCreateModal && (
          <CreateKeyModal
            nodes={nodes}
            keys={keys}
            currentUser={currentUser}
            onClose={() => setShowCreateModal(false)}
            onCreate={handleCreateKey}
          />
        )}
        {showTelegramProxyModal && (
          <TelegramProxyModal
            proxies={telegramProxies}
            onClose={() => setShowTelegramProxyModal(false)}
          />
        )}
        {billingStatus?.is_due && !dismissedReminder && (
          <BillingReminderModal
            daysRemaining={billingStatus.days_remaining}
            recommendedAmount={billingStatus.recommended_amount}
            keyCount={billingStatus.key_count}
            onPay={async (note) => {
              const updated = await api.payDues(0, note);
              setBillingStatus(updated);
              setDismissedReminder(true);
              toast.success('Оплата взноса успешно зафиксирована!');
            }}
            onSnooze={async (days) => {
              const updated = await api.snoozeReminder(days || 1);
              setBillingStatus(updated);
              setDismissedReminder(true);
              toast.info(`Напоминание отложено на ${days || 1} дн. (до завтра)`);
            }}
            onOpenBillingTab={() => {
              setDismissedReminder(true);
              navigateToTab('billing');
            }}
          />
        )}
      </Suspense>

      {/* Confirm Delete Key Modal */}
      <ConfirmModal
        isOpen={Boolean(keyToDelete)}
        title="Отозвать VPN-ключ?"
        variant="danger"
        confirmText="Да, отозвать ключ"
        cancelText="Отмена"
        isLoading={deletingKey}
        onConfirm={handleConfirmDeleteKey}
        onClose={() => setKeyToDelete(null)}
        message={
          keyToDelete && (
            <div>
              Вы собираетесь отозвать и удалить ключ для устройства{' '}
              <strong className="text-[#F2F0E8]">«{keyToDelete.device_name}»</strong> (узел{' '}
              <span className="text-[#D9B96E]">{keyToDelete.node_name || 'Node'}</span>).
              Конфигурация на устройстве перестанет подключаться к сети.
            </div>
          )
        }
      />

      {/* Persistent Floating Mascot Assistant */}
      <FloatingMascot
        onOpenFaq={() => setShowGlobalFaq(true)}
        onStartOnboarding={handleStartOnboarding}
      />

      {/* Global 5 Questions & Answers Modal */}
      <MascotFaqModal
        isOpen={showGlobalFaq}
        onClose={() => setShowGlobalFaq(false)}
      />

      {/* Step-by-Step Onboarding Walkthrough */}
      <OnboardingTour
        isActive={showOnboarding}
        currentStep={onboardingStep}
        onComplete={handleCompleteOnboarding}
      />

      {/* Footer */}
      <footer className="border-t border-[#1C3945]/60 py-6 text-center text-sm text-[#718187] font-mono tracking-wider flex flex-col sm:flex-row items-center justify-center gap-2">
        <span>Avari Keys &copy; 2026 — «Добровольный кооператив • Частная виртуальная сеть»</span>
        <span className="inline-flex items-center px-2 py-0.5 rounded-full text-xs font-semibold bg-[#112630] border border-[#1C3945] text-cyan-400">
          {__APP_VERSION__}
        </span>
      </footer>
    </div>
  );
}
