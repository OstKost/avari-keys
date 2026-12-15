import { VlessUnavailableError } from '../utils/vlessDiagnostics';
import React, { useState, useMemo, useEffect } from 'react';
import {
  ArrowLeft,
  Plus,
  Zap,
  ShieldCheck,
  Smartphone,
  HelpCircle,
  Sparkles,
  Eye,
  Check,
  Compass,
  Sliders,
  ChevronDown,
  ChevronUp,
  AlertTriangle,
  Activity,
  Layers,
} from 'lucide-react';
import { ClientConfigSummary, User, NodePublic, ProtocolType } from '../types';
import { DEVICE_NAME_TEMPLATES, KeyNameConflictError, MAX_KEY_NAME_LENGTH, keyNameSuggestions, normalizeKeyName } from '../utils/keyNames';
import { formatNodeRouting, getCountryFlag } from '../utils/country';
import {
  detectUserOS,
  getOSDisplayName,
  getRecommendedApps,
} from '../utils/clientRecommendations';
import { PROTOCOLS, isNodeProtocolSupported, getProtocolDisplayName } from './CreateKeyModal';

interface Props {
  nodes: NodePublic[];
  keys: ClientConfigSummary[];
  currentUser?: User | null;
  onBack: () => void;
  onDiagnoseNode?: (nodeId: number) => void;
  onCreate: (nodeId: number, deviceName: string, psk: boolean, protocol?: ProtocolType, routeBlockedResources?: boolean) => Promise<void>;
}

export type WizardMode = 'casual' | 'expert';
export type ScenarioGoal = 'smart' | 'speed' | 'stability' | 'stealth';

interface GoalConfig {
  id: ScenarioGoal;
  title: string;
  subtitle: string;
  badge: string;
  badgeBg: string;
  badgeColor: string;
  icon: typeof Zap;
  iconColor: string;
  preferredProtocols: ProtocolType[];
  preferredNodeType?: 'cascade' | 'direct';
  splitTunnelingDefault: boolean;
  description: string;
  reason: string;
}

const SCENARIO_GOALS: GoalConfig[] = [
  {
    id: 'smart',
    title: 'Умный режим',
    subtitle: 'Серверный сплит: банки РФ + зарубежный интернет',
    badge: 'Популярный',
    badgeBg: 'bg-purple-950/80',
    badgeColor: 'text-purple-300 border border-purple-500/40',
    icon: Sparkles,
    iconColor: 'text-purple-400',
    preferredProtocols: ['awg', 'hysteria2', 'vless'],
    preferredNodeType: 'cascade',
    splitTunnelingDefault: true,
    description:
      'Трафик автоматически разделяется на сервере в Москве: российские сервисы (Госуслуги, Сбер, банки, Avito, Кинопоиск) открываются напрямую с московского IP на полной скорости. Зарубежные сайты, YouTube и нейросети — через Европу. Дополнительно настраивать клиент не требуется.',
    reason:
      'Оптимально для повседневной жизни: доступ ко всем российским и зарубежным ресурсам без переключения VPN.',
  },
  {
    id: 'speed',
    title: 'Ультра-скорость',
    subtitle: 'YouTube 4K, стриминг, игры без задержек',
    badge: 'Макс. скорость',
    badgeBg: 'bg-amber-950/80',
    badgeColor: 'text-amber-300 border border-amber-500/40',
    icon: Zap,
    iconColor: 'text-amber-400',
    preferredProtocols: ['hysteria2', 'vless', 'awg'],
    preferredNodeType: 'direct',
    splitTunnelingDefault: true,
    description:
      'Прямой скоростной протокол UDP на базе QUIC с BBRv3 перегрузками без промежуточного каскада. Минимальный пинг, мгновенная буферизация видео 4K и стабильное соединение для игр.',
    reason:
      'Hysteria 2 на базе QUIC обеспечивает минимальную задержку и выжимает максимум из интернет-канала.',
  },
  {
    id: 'stability',
    title: 'Надежность',
    subtitle: 'Публичный Wi-Fi, отели, поездки',
    badge: 'Изоляция 100%',
    badgeBg: 'bg-[#06141B]',
    badgeColor: 'text-[#D9B96E] border border-[#D9B96E]/40',
    icon: ShieldCheck,
    iconColor: 'text-[#D9B96E]',
    preferredProtocols: ['awg'],
    preferredNodeType: 'cascade',
    splitTunnelingDefault: false,
    description:
      '100% трафика направляется через зашифрованный каскадный шлюз без выхода в локальную сеть РФ. Полная анонимизация и защита от провайдеров в поездках.',
    reason:
      'AmneziaWG с фирменной маскировкой заголовков (Jc/Jmin/Jmax) идеален для нестабильных сотовых сетей и изоляции трафика.',
  },
  {
    id: 'stealth',
    title: 'Макс. скрытность',
    subtitle: 'Строгие фильтры, Deep Bypass',
    badge: 'Stealth TCP',
    badgeBg: 'bg-sky-950/80',
    badgeColor: 'text-sky-300 border border-sky-500/40',
    icon: Eye,
    iconColor: 'text-sky-400',
    preferredProtocols: ['vless', 'mieru', 'awg'],
    preferredNodeType: 'direct',
    splitTunnelingDefault: false,
    description:
      'VLESS+Reality или Mieru. Прямая мимикрия под TLS-трафик реальных зарубежных ресурсов (Apple/Microsoft). Обход жестких блокировок при полном отключении протокола UDP.',
    reason:
      'VLESS+Reality невозможно отличить от обычного захода на зарубежные HTTPS-ресурсы.',
  },
];


type PublicNodeState = 'online' | 'degraded' | 'offline' | 'blocked' | 'unknown';

function getNodePublicState(node: NodePublic): PublicNodeState {
  if (node.is_blocked) return 'blocked';
  const state = node.server_status?.state;
  if (
    state === 'online' ||
    state === 'degraded' ||
    state === 'offline' ||
    state === 'blocked' ||
    state === 'unknown'
  ) {
    return state;
  }
  if (node.online === false) return 'offline';
  if (node.online === true) return 'online';
  return 'unknown';
}

function isNodeStatusSelectable(node: NodePublic): boolean {
  const state = getNodePublicState(node);
  return state === 'online' || state === 'degraded' || state === 'unknown';
}

function formatNodeLatency(node: NodePublic): string {
  if (getNodePublicState(node) === 'offline' || getNodePublicState(node) === 'blocked') return '—';
  if (typeof node.latency_ms === 'number' && node.latency_ms > 0) return `${node.latency_ms} ms`;
  return '—';
}

function getNodeStatusLabel(node: NodePublic): string {
  switch (getNodePublicState(node)) {
    case 'online':
      return 'Онлайн';
    case 'degraded':
      return 'Ограничен';
    case 'offline':
      return 'Недоступен';
    case 'blocked':
      return 'Заблокирован';
    default:
      return 'Проверка';
  }
}

function getNodeStatusClasses(node: NodePublic): string {
  switch (getNodePublicState(node)) {
    case 'online':
      return 'text-emerald-400 bg-emerald-950/40 border-emerald-500/30';
    case 'degraded':
      return 'text-amber-300 bg-amber-950/40 border-amber-500/30';
    case 'offline':
      return 'text-rose-300 bg-rose-950/40 border-rose-500/30';
    case 'blocked':
      return 'text-rose-300 bg-rose-950/40 border-rose-500/30';
    default:
      return 'text-[#8C9BA0] bg-[#06141B] border-[#1C3945]';
  }
}

export const CreateKeyPage: React.FC<Props> = ({
  nodes,
  keys,
  currentUser,
  onBack,
  onCreate,
  onDiagnoseNode,
}) => {
  const safeNodes = Array.isArray(nodes) ? nodes : [];
  const isUserProOrAdmin = Boolean(currentUser?.is_pro || currentUser?.role === 'admin');
  const detectedOS = useMemo(() => detectUserOS(), []);
  const osDisplayName = useMemo(() => getOSDisplayName(detectedOS), [detectedOS]);

  const mobileOS = detectedOS === 'ios'
    ? 'iPhone'
    : detectedOS === 'android'
      ? 'Android'
      : '';

  // Mode state: Casual vs Expert
  const [mode, setMode] = useState<WizardMode>(() => {
    try {
      const saved = localStorage.getItem('avari_key_wizard_mode');
      if (saved === 'casual' || saved === 'expert') return saved;
    } catch (_) {}
    return 'casual';
  });

  // Casual Mode State
  const [goal, setGoal] = useState<ScenarioGoal>('smart');
  const [splitTunneling, setSplitTunneling] = useState<boolean>(true);

  const [showAlternativeProtocols, setShowAlternativeProtocols] = useState(false);

  // Helper: Find best protocol for goal
  const findBestProtocolForGoal = (targetGoal: ScenarioGoal): ProtocolType => {
    const config = SCENARIO_GOALS.find((g) => g.id === targetGoal) || SCENARIO_GOALS[0];
    for (const proto of config.preferredProtocols) {
      const exists = safeNodes.some(
        (n) => !n.is_blocked && isNodeStatusSelectable(n) && isNodeProtocolSupported(n, proto) && (!n.is_backup || isUserProOrAdmin)
      );
      if (exists) return proto;
    }
    return 'awg';
  };

  // Helper: Find best node for protocol
  const findBestNode = (
    proto: ProtocolType,
    preferredType?: 'cascade' | 'direct',
    preferredId?: number
  ): number => {
    if (preferredId) {
      const current = safeNodes.find((n) => n.id === preferredId);
      if (
        current &&
        !current.is_blocked &&
        isNodeStatusSelectable(current) &&
        isNodeProtocolSupported(current, proto) &&
        (!current.is_backup || isUserProOrAdmin)
      ) {
        return current.id;
      }
    }

    if (preferredType) {
      const matchingType = safeNodes.find(
        (n) =>
          !n.is_blocked &&
          isNodeStatusSelectable(n) &&
          n.type === preferredType &&
          isNodeProtocolSupported(n, proto) &&
          (!n.is_backup || isUserProOrAdmin)
      );
      if (matchingType) return matchingType.id;
    }

    if (detectedOS === 'ios' || detectedOS === 'android') {
      const mobileOptimized = safeNodes.find(
        (n) =>
          !n.is_blocked &&
          isNodeStatusSelectable(n) &&
          n.is_mobile_optimized &&
          isNodeProtocolSupported(n, proto) &&
          (!n.is_backup || isUserProOrAdmin)
      );
      if (mobileOptimized) return mobileOptimized.id;
    }

    const availableStandard = safeNodes.find(
      (n) =>
        !n.is_blocked &&
        isNodeStatusSelectable(n) &&
        isNodeProtocolSupported(n, proto) &&
        (!n.is_backup || isUserProOrAdmin)
    );
    if (availableStandard) return availableStandard.id;

    const anyUnblocked = safeNodes.find(
      (n) => !n.is_blocked && isNodeProtocolSupported(n, proto)
    );
    if (anyUnblocked) return anyUnblocked.id;

    const anySupported = safeNodes.find((n) => isNodeProtocolSupported(n, proto));
    return anySupported?.id || safeNodes[0]?.id || 0;
  };

  const initialProto = mode === 'casual' ? findBestProtocolForGoal('smart') : 'awg';
  const [protocol, setProtocol] = useState<ProtocolType>(initialProto);
  const [selectedNodeId, setSelectedNodeId] = useState<number>(() =>
    findBestNode(initialProto, mode === 'casual' ? 'cascade' : undefined)
  );

  const [editedName, setEditedName] = useState<string | null>(null);
  const [psk, setPsk] = useState(false);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [unavailableNode, setUnavailableNode] = useState<number | null>(null);
  const occupiedNames = new Set(keys.map((key) => normalizeKeyName(key.device_name)));
  const defaultName = keyNameSuggestions([mobileOS || 'Моё устройство'], occupiedNames)[0];
  const deviceName = editedName ?? defaultName;
  const nameSuggestions = keyNameSuggestions(
    occupiedNames.has(normalizeKeyName(deviceName))
      ? [deviceName.trim(), ...DEVICE_NAME_TEMPLATES]
      : DEVICE_NAME_TEMPLATES,
    occupiedNames,
  );
  const [expandedNodeIds, setExpandedNodeIds] = useState<Record<number, boolean>>({});
  const [showPskInfo, setShowPskInfo] = useState(false);

  const hasBackupNodes = safeNodes.some((n) => n.is_backup);

  // Synchronize initial node selection when safeNodes finish loading
  useEffect(() => {
    if (safeNodes.length > 0) {
      const current = safeNodes.find((n) => n.id === selectedNodeId);
      if (!current || !isNodeProtocolSupported(current, protocol) || !isNodeStatusSelectable(current)) {
        const targetGoalMeta = SCENARIO_GOALS.find((g) => g.id === goal);
        const best = findBestNode(
          protocol,
          mode === 'casual' ? targetGoalMeta?.preferredNodeType : undefined
        );
        if (best) setSelectedNodeId(best);
      }
    }
  }, [safeNodes, protocol, goal, mode]);

  // Handle Mode Change
  const handleModeChange = (newMode: WizardMode) => {
    setMode(newMode);
    try {
      localStorage.setItem('avari_key_wizard_mode', newMode);
    } catch (_) {}
    if (newMode === 'expert') {
      setProtocol('awg');
      setSelectedNodeId(findBestNode('awg'));
    } else {
      const proto = findBestProtocolForGoal(goal);
      setProtocol(proto);
      const targetGoalMeta = SCENARIO_GOALS.find((g) => g.id === goal);
      setSelectedNodeId(findBestNode(proto, targetGoalMeta?.preferredNodeType));
    }
  };

  // Handle Scenario Goal Switch (Casual Mode)
  const handleGoalSelect = (selectedGoal: ScenarioGoal) => {
    setGoal(selectedGoal);
    setError(null);
    const goalMeta = SCENARIO_GOALS.find((g) => g.id === selectedGoal)!;
    setSplitTunneling(goalMeta.splitTunnelingDefault);

    const optimalProto = findBestProtocolForGoal(selectedGoal);
    setProtocol(optimalProto);

    const bestId = findBestNode(optimalProto, goalMeta.preferredNodeType);
    setSelectedNodeId(bestId);
  };

  const toggleNodeInfo = (nodeId: number, e: React.MouseEvent) => {
    e.preventDefault();
    e.stopPropagation();
    setExpandedNodeIds((prev) => ({
      ...prev,
      [nodeId]: !prev[nodeId],
    }));
  };

  const setDeviceName = (name: string) => {
    setEditedName(name);
    setError(null);
  };

  const handleProtocolChange = (newProto: ProtocolType) => {
    setProtocol(newProto);
    setError(null);

    const bestId = findBestNode(newProto, undefined, selectedNodeId);
    setSelectedNodeId(bestId);

    const targetNode = safeNodes.find((n) => n.id === bestId);
    if (!targetNode || !isNodeProtocolSupported(targetNode, newProto)) {
      setError(
        `В кластере пока нет серверов с поддержкой протокола «${getProtocolDisplayName(
          newProto
        )}».`
      );
    }
  };

  const handleSelectNode = (node: NodePublic) => {
    if (!isNodeProtocolSupported(node, protocol)) {
      setError(
        `Сервер «${node.name}» не поддерживает протокол ${getProtocolDisplayName(
          protocol
        )}. Выберите другой сервер или протокол.`
      );
      return;
    }
    if (!isNodeStatusSelectable(node)) {
      setError(
        node.is_blocked
          ? `Сервер «${node.name}» заблокирован: прямой доступ из РФ ограничен. Создание ключей временно приостановлено.`
          : `Сервер «${node.name}» сейчас недоступен. Выберите другой сервер.`
      );
      return;
    }
    if (node.is_backup && !isUserProOrAdmin) {
      setError(`Сервер «${node.name}» является запасным и доступен только для тарифа PRO.`);
      return;
    }

    setError(null);
    setSelectedNodeId(node.id);
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!selectedNodeId) {
      setError('Пожалуйста, выберите сервер');
      return;
    }

    const targetNode = safeNodes.find((n) => n.id === selectedNodeId);
    if (!targetNode) {
      setError('Выбранный сервер не найден');
      return;
    }

    if (!isNodeProtocolSupported(targetNode, protocol)) {
      setError(
        `Сервер «${targetNode.name}» не поддерживает протокол ${getProtocolDisplayName(
          protocol
        )}`
      );
      return;
    }

    if (!isNodeStatusSelectable(targetNode)) {
      setError(
        targetNode.is_blocked
          ? 'Выбранный сервер временно заблокирован для прямых подключений из РФ'
          : 'Выбранный сервер сейчас недоступен. Выберите другой сервер.'
      );
      return;
    }
    if (targetNode.is_backup && !isUserProOrAdmin) {
      setError('Выбранный сервер доступен только для тарифа PRO');
      return;
    }

    const cleanName = deviceName.trim();
    if (!cleanName) {
      setError('Пожалуйста, укажите имя устройства');
      return;
    }

    if (Array.from(cleanName).length > MAX_KEY_NAME_LENGTH) {
      setError('Название устройства должно быть не длиннее 64 символов');
      return;
    }
    if (occupiedNames.has(normalizeKeyName(cleanName))) {
      setError(new KeyNameConflictError().message);
      return;
    }

    try {
      setLoading(true);
      setError(null);
      setUnavailableNode(null);
      await onCreate(
        selectedNodeId,
        cleanName,
        protocol === 'awg' ? psk : false,
        protocol,
        protocol === 'awg' ? splitTunneling : false
      );
    } catch (err: any) {
      setError(err.message || 'Ошибка создания ключа');
      if (err instanceof VlessUnavailableError) setUnavailableNode(selectedNodeId);
    } finally {
      setLoading(false);
    }
  };

  const selectedProtoMeta = PROTOCOLS.find((p) => p.type === protocol);
  const selectedNode = safeNodes.find((n) => n.id === selectedNodeId);
  const currentGoalMeta = SCENARIO_GOALS.find((g) => g.id === goal)!;
  const autoNodeId = findBestNode(protocol, currentGoalMeta.preferredNodeType);
  const autoNode = safeNodes.find((n) => n.id === autoNodeId);
  const casualNodes = useMemo(
    () =>
      safeNodes
        .filter((n) => isNodeProtocolSupported(n, protocol) && (!n.is_backup || isUserProOrAdmin))
        .sort(
          (a, b) =>
            (a.country_code || '').localeCompare(b.country_code || '') ||
            a.name.localeCompare(b.name)
        ),
    [safeNodes, protocol, isUserProOrAdmin]
  );
  const recommendedApps = useMemo(
    () => getRecommendedApps(protocol, detectedOS),
    [protocol, detectedOS]
  );
  const primaryApp = recommendedApps.find((a) => a.isPrimary) || recommendedApps[0];

  // Dynamic Category Classifier for Expert Mode
  const detectedCategory = useMemo(() => {
    if (!selectedNode) {
      return {
        title: 'Выбор сервера...',
        badge: 'Не определено',
        badgeClass: 'bg-[#102833] text-[#8C9BA0]',
        icon: Sliders,
        iconColor: 'text-[#8C9BA0]',
      };
    }

    if (selectedNode.type === 'cascade' && protocol === 'awg' && splitTunneling) {
      return {
        title: 'Умный каскад (РФ напрямую + выход в Европу)',
        badge: '🧠 Умный режим',
        badgeClass: 'bg-purple-950/80 text-purple-300 border border-purple-500/40',
        icon: Sparkles,
        iconColor: 'text-purple-400',
      };
    }

    if (selectedNode.type === 'cascade' && protocol === 'awg' && !splitTunneling) {
      return {
        title: 'Надежность (100% изоляция через шлюз РФ)',
        badge: '🛡️ Надежность',
        badgeClass: 'bg-[#06141B] text-[#D9B96E] border border-[#D9B96E]/40',
        icon: ShieldCheck,
        iconColor: 'text-[#D9B96E]',
      };
    }

    if (protocol === 'hysteria2' && selectedNode.type === 'direct') {
      return {
        title: 'Ультра-скорость (Прямой QUIC туннель)',
        badge: '⚡ Скорость',
        badgeClass: 'bg-amber-950/80 text-amber-300 border border-amber-500/40',
        icon: Zap,
        iconColor: 'text-amber-400',
      };
    }

    if (protocol === 'vless' || protocol === 'mieru') {
      return {
        title: 'Скрытный обход (TLS Reality / Stealth TCP)',
        badge: '👻 Скрытность',
        badgeClass: 'bg-sky-950/80 text-sky-300 border border-sky-500/40',
        icon: Eye,
        iconColor: 'text-sky-400',
      };
    }

    if (protocol === 'awg' && selectedNode.type === 'direct') {
      return {
        title: 'Прямой AmneziaWG (Стандартный туннель)',
        badge: '🛡️ Прямой AWG',
        badgeClass: 'bg-[#102833] text-[#D9B96E] border border-[#D9B96E]/30',
        icon: ShieldCheck,
        iconColor: 'text-[#D9B96E]',
      };
    }

    return {
      title: 'Кастомная конфигурация',
      badge: '⚙️ Эксперт',
      badgeClass: 'bg-[#102833] text-[#6EA8C4] border border-[#6EA8C4]/30',
      icon: Sliders,
      iconColor: 'text-[#6EA8C4]',
    };
  }, [selectedNode, protocol, splitTunneling]);

  return (
    <div className="w-full max-w-4xl mx-auto px-3 sm:px-6 py-4 sm:py-8 space-y-6">
      {/* Top Navigation Bar: Back Button & Mode Switcher */}
      <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4 pb-4 border-b border-[#1C3945]/70">
        <button
          type="button"
          onClick={onBack}
          className="inline-flex items-center space-x-2 text-xs sm:text-sm font-mono text-[#A8B4B7] hover:text-[#F2F0E8] transition group cursor-pointer w-fit"
        >
          <ArrowLeft className="w-4 h-4 text-[#D9B96E] group-hover:-translate-x-1 transition-transform" />
          <span>Назад к списку устройств</span>
        </button>

        {/* Mode Switcher */}
        <div className="flex p-1 bg-[#06141B] border border-[#1C3945] rounded-2xl shadow-inner w-full sm:w-auto">
          <button
            type="button"
            id="wizard-mode-casual"
            onClick={() => handleModeChange('casual')}
            className={`flex-1 sm:flex-initial flex items-center justify-center space-x-2 py-2 px-3.5 rounded-xl text-xs sm:text-sm font-mono uppercase tracking-wider transition-all cursor-pointer ${
              mode === 'casual'
                ? 'bg-[#102833] text-[#D9B96E] font-bold border border-[#D9B96E]/40 shadow-md shadow-black/40'
                : 'text-[#8C9BA0] hover:text-[#F2F0E8] border border-transparent'
            }`}
          >
            <Compass className="w-4 h-4 text-[#D9B96E]" />
            <span>Быстрый подбор</span>
            <span className="text-[10px] px-1.5 py-0.5 bg-[#06141B] text-[#D9B96E] rounded-md border border-[#D9B96E]/30 hidden sm:inline">
              Для всех
            </span>
          </button>

          <button
            type="button"
            id="wizard-mode-expert"
            onClick={() => handleModeChange('expert')}
            className={`flex-1 sm:flex-initial flex items-center justify-center space-x-2 py-2 px-3.5 rounded-xl text-xs sm:text-sm font-mono uppercase tracking-wider transition-all cursor-pointer ${
              mode === 'expert'
                ? 'bg-[#102833] text-[#D9B96E] font-bold border border-[#D9B96E]/40 shadow-md shadow-black/40'
                : 'text-[#8C9BA0] hover:text-[#F2F0E8] border border-transparent'
            }`}
          >
            <Sliders className="w-4 h-4 text-[#6EA8C4]" />
            <span>Эксперт</span>
            <span className="text-[10px] px-1.5 py-0.5 bg-[#06141B] text-[#6EA8C4] rounded-md border border-[#6EA8C4]/30 hidden sm:inline">
              Все опции
            </span>
          </button>
        </div>
      </div>

      {/* Page Title & Intro */}
      <div className="space-y-1.5">
        <div className="flex items-center space-x-2.5">
          <div className="bg-[#102833] p-2 rounded-xl text-[#D9B96E] border border-[#1C3945]">
            <Plus className="w-5 h-5" />
          </div>
          <h2 className="font-serif text-xl sm:text-2xl font-bold text-[#F2F0E8] tracking-wide">
            Подключить устройство
          </h2>
        </div>
        <p className="text-xs sm:text-sm text-[#8C9BA0]">
          {mode === 'casual'
            ? 'Выберите желаемый сценарий подключения, и система подберет оптимальный маршрут.'
            : 'Полный ручной контроль: выберите протокол, сервер кластера и параметры туннеля.'}
        </p>
      </div>

      {/* Main Content Form */}
      <form onSubmit={handleSubmit} className="space-y-6">
        {error && (
          <div className="bg-rose-950/60 border border-rose-800/80 text-rose-300 text-xs sm:text-sm p-4 rounded-2xl shadow-lg animate-in fade-in">
            {error}
            {unavailableNode === selectedNodeId && unavailableNode !== null && onDiagnoseNode && (
              <button type="button" className="ml-2 underline" onClick={() => onDiagnoseNode(unavailableNode)}>
                Диагностика узла
              </button>
            )}
          </div>
        )}

        {/* ========================================================================= */}
        {/* CASUAL USER MODE WIZARD                                                   */}
        {/* ========================================================================= */}
        {mode === 'casual' ? (
          <div className="space-y-6">
            {/* Step 1: SCENARIO GOALS CARDS */}
            <div>
              <div className="flex items-center justify-between mb-3">
                <div>
                  <label className="block text-xs font-mono font-semibold text-[#D9B96E] uppercase tracking-wider">
                    1. Какая главная цель подключения?
                  </label>
                  <p className="text-[11px] text-[#8C9BA0] mt-0.5">
                    Выберите сценарий — система настроит сервер и протокол
                  </p>
                </div>
              </div>

              {/* Horizontal Scroll on Mobile with Peek Margin / Grid on Desktop */}
              <div className="flex sm:grid sm:grid-cols-2 gap-3 overflow-x-auto sm:overflow-x-visible pb-2 sm:pb-0 scroll-smooth snap-x snap-mandatory -mx-3 px-3 sm:mx-0 sm:px-0">
                {SCENARIO_GOALS.map((g) => {
                  const isSelected = goal === g.id;
                  const Icon = g.icon;

                  return (
                    <div
                      key={g.id}
                      onClick={() => handleGoalSelect(g.id)}
                      className={`min-w-[85vw] sm:min-w-0 snap-start p-4 rounded-2xl border text-left transition-all duration-200 relative flex flex-col justify-between cursor-pointer select-none ${
                        isSelected
                          ? 'border-[#D9B96E] bg-[#102833] shadow-lg shadow-[#D9B96E]/15 ring-1 ring-inset border-[#D9B96E]'
                          : 'border-[#1C3945] bg-[#0D222C] hover:border-[#1C3945]/80 hover:bg-[#0D222C]/80'
                      }`}
                    >
                      <div>
                        <div className="flex items-center justify-between gap-1.5 mb-2">
                          <div className="flex items-center space-x-2 min-w-0">
                            <Icon className={`w-4 h-4 shrink-0 ${g.iconColor}`} />
                            <span className="font-serif font-bold text-sm sm:text-base text-[#F2F0E8] truncate">
                              {g.title}
                            </span>
                          </div>
                          <span
                            className={`text-[9px] sm:text-[10px] font-mono font-bold uppercase tracking-wider px-2 py-0.5 rounded-md shrink-0 ${g.badgeBg} ${g.badgeColor}`}
                          >
                            {g.badge}
                          </span>
                        </div>

                        <p className="text-xs text-[#D9E1E3] font-semibold leading-snug mb-1.5">
                          {g.subtitle}
                        </p>
                        <p className="text-xs text-[#8C9BA0] leading-relaxed">
                          {g.description}
                        </p>
                      </div>

                      {isSelected && (
                        <div className="mt-3 pt-2.5 border-t border-[#1C3945]/70 flex items-center justify-between text-xs">
                          <span className="text-[#D9B96E] font-mono font-semibold flex items-center gap-1.5">
                            <Check className="w-3.5 h-3.5" /> Выбранный сценарий
                          </span>
                        </div>
                      )}
                    </div>
                  );
                })}
              </div>
            </div>

            {/* Step 2: RECOMMENDED PROTOCOL & DYNAMIC EXIT BANNER */}
            <div className="rounded-2xl border border-[#D9B96E]/30 bg-[#102833]/70 p-4 sm:p-5 space-y-3.5 shadow-lg">
              <div className="flex flex-col sm:flex-row sm:items-start justify-between gap-3">
                <div className="space-y-1.5 min-w-0">
                  <div className="flex items-center gap-2 flex-wrap">
                    <span className="text-[10px] font-mono font-bold uppercase tracking-wider px-2 py-0.5 rounded-md bg-[#06141B] text-[#D9B96E] border border-[#D9B96E]/30">
                      Рекомендованный маршрут
                    </span>
                    {selectedNode && (
                      <span className="text-xs font-mono text-[#D9E1E3] flex items-center gap-1.5 bg-[#06141B] px-2.5 py-0.5 rounded-md border border-[#1C3945]">
                        <span>{getCountryFlag(selectedNode.country_code)}</span>
                        <span className="font-semibold">{selectedNode.name}</span>
                        <span className="text-[#718187]">•</span>
                        <span
                          className={`text-[10px] font-mono font-bold uppercase tracking-wider px-2 py-0.5 rounded-md border ${getNodeStatusClasses(
                            selectedNode
                          )}`}
                        >
                          {getNodeStatusLabel(selectedNode)}
                        </span>
                        <span className="text-[#D9E1E3] font-medium">
                          {formatNodeLatency(selectedNode)}
                        </span>
                      </span>
                    )}
                  </div>

                  <h3 className="font-serif text-base sm:text-lg font-bold text-[#F2F0E8] flex items-center gap-2">
                    {selectedProtoMeta && (
                      <selectedProtoMeta.icon className={`w-4 h-4 ${selectedProtoMeta.iconColor}`} />
                    )}
                    <span>{selectedProtoMeta?.title}</span>
                  </h3>

                  <p className="text-xs sm:text-sm text-[#D9E1E3] leading-relaxed">
                    {currentGoalMeta.reason}
                  </p>

                  {/* Dynamic Cascade Route Explanation */}
                  {selectedNode?.type === 'cascade' && (
                    <div className="mt-2 text-xs font-mono text-[#D9B96E] bg-[#06141B] p-2.5 rounded-xl border border-[#D9B96E]/20 flex items-center gap-2">
                      <Layers className="w-4 h-4 shrink-0" />
                      <span>
                        Маршрут: 🇷🇺 Москва (Вход M0) ➔ 🇩🇪 Германия / Финляндия (Активный Egress)
                      </span>
                    </div>
                  )}
                </div>

                <button
                  type="button"
                  onClick={() => setShowAlternativeProtocols(!showAlternativeProtocols)}
                  className="text-xs font-mono text-[#D9B96E] hover:text-[#F0D48D] py-1.5 px-3 rounded-xl bg-[#06141B] border border-[#1C3945] hover:border-[#D9B96E]/40 transition shrink-0 cursor-pointer flex items-center justify-center gap-1.5"
                >
                  <span>{showAlternativeProtocols ? 'Скрыть выбор' : 'Выбрать другой'}</span>
                  {showAlternativeProtocols ? <ChevronUp className="w-3.5 h-3.5" /> : <ChevronDown className="w-3.5 h-3.5" />}
                </button>
              </div>

              {/* Collapsible Alternative Protocol Selector */}
              {showAlternativeProtocols && (
                <div className="pt-3 border-t border-[#1C3945]/70 grid grid-cols-2 sm:grid-cols-4 gap-2.5 animate-in fade-in">
                  {PROTOCOLS.map((p) => {
                    const isSelected = protocol === p.type;
                    const isSupportedAnywhere = safeNodes.some((n) => isNodeProtocolSupported(n, p.type));

                    return (
                      <button
                        key={p.type}
                        type="button"
                        disabled={!isSupportedAnywhere}
                        onClick={() => handleProtocolChange(p.type)}
                        className={`p-2.5 rounded-xl border text-left transition cursor-pointer ${
                          isSelected
                            ? `${p.activeBorder} ${p.activeBg} ring-1 ring-inset ${p.activeBorder}`
                            : 'border-[#1C3945] bg-[#0D222C] hover:border-[#1C3945]/80'
                        } disabled:opacity-40 disabled:cursor-not-allowed`}
                      >
                        <div className="flex items-center space-x-1.5 mb-1">
                          <p.icon className={`w-3.5 h-3.5 ${p.iconColor}`} />
                          <span className="font-serif font-bold text-xs text-[#F2F0E8] truncate">
                            {p.title}
                          </span>
                        </div>
                        <span className={`text-[9px] font-mono px-1.5 py-0.5 rounded block truncate ${p.badgeBg} ${p.badgeColor}`}>
                          {p.badge}
                        </span>
                      </button>
                    );
                  })}
                </div>
              )}
            </div>

            {/* Step 2: COUNTRY / SERVER CHOICE */}
            <div className="rounded-2xl border border-[#1C3945] bg-[#0D222C] p-4 sm:p-5 space-y-3">
              <div>
                <label className="block text-xs font-mono font-semibold text-[#D9B96E] uppercase tracking-wider">
                  2. Страна и сервер
                </label>
                <p className="text-[11px] text-[#8C9BA0] mt-0.5">
                  Оставьте «Авто» или выберите конкретный узел. Недоступные серверы отключены.
                </p>
              </div>

              <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
                <button
                  type="button"
                  disabled={!autoNode || !isNodeStatusSelectable(autoNode)}
                  onClick={() => autoNodeId && setSelectedNodeId(autoNodeId)}
                  className={`p-3 rounded-2xl border text-left flex items-center gap-3 transition-all duration-200 ${
                    autoNode && selectedNodeId === autoNodeId
                      ? 'border-[#D9B96E] bg-[#102833] shadow-lg shadow-[#D9B96E]/10'
                      : 'border-[#1C3945] bg-[#0D222C] hover:border-[#D9B96E]/50 hover:bg-[#102833]/60'
                  } disabled:opacity-50 disabled:cursor-not-allowed cursor-pointer`}
                >
                  <Sparkles className="w-5 h-5 text-[#D9B96E] shrink-0" />
                  <div className="min-w-0 flex-1">
                    <div className="font-serif font-bold text-sm text-[#F2F0E8]">
                      Авто (рекомендуется)
                    </div>
                    <div className="text-[11px] text-[#8C9BA0] truncate">
                      {autoNode
                        ? `${getCountryFlag(autoNode.country_code)} ${autoNode.name}`
                        : 'Нет доступных узлов'}
                    </div>
                  </div>
                  {autoNode && (
                    <span
                      className={`text-[10px] font-mono font-bold uppercase tracking-wider px-2 py-0.5 rounded-md border shrink-0 ${getNodeStatusClasses(
                        autoNode
                      )}`}
                    >
                      {getNodeStatusLabel(autoNode)} · {formatNodeLatency(autoNode)}
                    </span>
                  )}
                </button>

                {casualNodes.map((node) => {
                  const selectable = isNodeStatusSelectable(node) && (!node.is_backup || isUserProOrAdmin);
                  const isSelected = selectedNodeId === node.id && node.id !== autoNodeId;
                  const routing = formatNodeRouting(node.type, node.country_code);
                  return (
                    <button
                      key={node.id}
                      type="button"
                      disabled={!selectable}
                      onClick={() => handleSelectNode(node)}
                      className={`p-3 rounded-2xl border text-left flex items-center gap-3 transition-all duration-200 ${
                        isSelected
                          ? 'border-[#D9B96E] bg-[#102833] shadow-lg shadow-[#D9B96E]/10'
                          : selectable
                          ? 'border-[#1C3945] bg-[#0D222C] hover:border-[#D9B96E]/50 hover:bg-[#102833]/60'
                          : 'border-rose-900/40 bg-[#140b10] opacity-60 cursor-not-allowed'
                      } ${selectable ? 'cursor-pointer' : ''}`}
                    >
                      <span className="text-lg leading-none shrink-0" role="img" aria-label="country">
                        {getCountryFlag(node.country_code)}
                      </span>
                      <div className="min-w-0 flex-1">
                        <div className="font-serif font-bold text-sm text-[#F2F0E8] truncate">
                          {node.name}
                        </div>
                        <div className="text-[11px] text-[#8C9BA0] truncate">
                          {routing.fullText}
                          {node.is_backup && !isUserProOrAdmin ? ' · только PRO' : ''}
                        </div>
                      </div>
                      <span
                        className={`text-[10px] font-mono font-bold uppercase tracking-wider px-2 py-0.5 rounded-md border shrink-0 ${getNodeStatusClasses(
                          node
                        )}`}
                      >
                        {node.is_backup && !isUserProOrAdmin
                          ? 'PRO'
                          : `${getNodeStatusLabel(node)} · ${formatNodeLatency(node)}`}
                      </span>
                      {isSelected && <Check className="w-4 h-4 text-[#D9B96E] shrink-0" />}
                    </button>
                  );
                })}
              </div>

              {casualNodes.length === 0 && (
                <p className="text-xs text-amber-300">
                  Для выбранного протокола нет доступных серверов. Смените цель или протокол.
                </p>
              )}
            </div>

            {/* Step 3: SPLIT TUNNELING (РАЗДЕЛЬНОЕ ТУННЕЛИРОВАНИЕ) */}
            <div
              onClick={() => setSplitTunneling(!splitTunneling)}
              className={`p-4 rounded-2xl border cursor-pointer transition-all duration-200 select-none ${
                splitTunneling
                  ? 'border-[#D9B96E] bg-[#102833] shadow-md shadow-[#D9B96E]/10'
                  : 'border-[#1C3945] bg-[#0D222C] hover:border-[#1C3945]/80'
              }`}
            >
              <div className="flex items-start justify-between gap-3">
                <div className="flex items-start space-x-3 min-w-0 flex-1">
                  <div className="pt-0.5 shrink-0">
                    <input
                      type="checkbox"
                      id="split-tunneling-toggle"
                      checked={splitTunneling}
                      onChange={(e) => setSplitTunneling(e.target.checked)}
                      onClick={(e) => e.stopPropagation()}
                      className="w-4 h-4 rounded text-[#D9B96E] bg-[#06141B] border-[#1C3945] focus:ring-[#D9B96E] accent-[#D9B96E] cursor-pointer"
                    />
                  </div>
                  <div className="min-w-0">
                    <div className="flex items-center gap-2 flex-wrap">
                      <span className="font-serif font-bold text-sm sm:text-base text-[#F2F0E8]">
                        Выбранные ресурсы через VPN
                      </span>
                      <span className="text-[10px] font-mono font-bold uppercase tracking-wider px-2 py-0.5 rounded bg-emerald-950/80 text-emerald-300 border border-emerald-500/40">
                        Рекомендуется
                      </span>
                    </div>
                    <p className="text-xs text-[#A8B4B7] mt-1.5 leading-relaxed">
                      {splitTunneling ? (
                        <span>
                          Через VPN пойдут популярные заблокированные в России ресурсы: Instagram, Facebook, YouTube, Google, ChatGPT, Claude и другие. Остальные адреса пойдут напрямую.
                        </span>
                      ) : (
                        <span>
                          Все адреса будут идти напрямую, без VPN.
                        </span>
                      )}
                    </p>
                  </div>
                </div>
              </div>
            </div>

            {/* Contextual Warning if user UNCHECKS Split Tunneling in Smart Mode */}
            {!splitTunneling && goal === 'smart' && (
              <div className="bg-amber-950/40 border border-amber-500/50 text-amber-200 text-xs sm:text-sm p-4 rounded-2xl flex items-start space-x-3 animate-in fade-in shadow-lg">
                <AlertTriangle className="w-5 h-5 text-amber-400 shrink-0 mt-0.5" />
                <div className="space-y-1">
                  <p className="font-semibold text-amber-300">
                    Внимание: вы отключили раздельное туннелирование
                  </p>
                  <p className="text-amber-200/90 leading-relaxed text-xs">
                    Без фильтрации весь трафик пойдет целиком через заграничный узел. Российские банки и Госуслуги могут блокировать вход. Конфигурация переходит в режим <strong>«Надежность»</strong> (для каскада) или <strong>«Скорость»</strong> (для прямого подключения).
                  </p>
                </div>
              </div>
            )}

            {/* Step 4: DEVICE NAME & QUICK SUGGESTIONS */}
            <div>
              <label
                className="block text-xs font-mono font-semibold text-[#D9B96E] uppercase tracking-wider mb-1.5"
                htmlFor="device-name"
              >
                3. Название устройства
              </label>
              <input
                id="device-name"
                type="text"
                placeholder="Например, iPhone или Ноутбук"
                value={deviceName}
                onChange={(e) => setDeviceName(e.target.value)}
                className="w-full bg-[#0D222C] border border-[#1C3945] focus:border-[#D9B96E] rounded-xl px-4 py-3 text-sm sm:text-base text-[#F2F0E8] placeholder-[#718187] focus:outline-none focus:ring-1 focus:ring-[#D9B96E]/50 transition shadow-inner"
                required
              />

              {/* Quick Suggestion Chips */}
              <div className="flex items-center gap-1.5 flex-wrap mt-2">
                <span className="text-[11px] text-[#718187] mr-1">Быстрый выбор:</span>
                {nameSuggestions.map((suggestion) => (
                  <button
                    key={suggestion}
                    type="button"
                    onClick={() => setDeviceName(suggestion)}
                    className={`text-[11px] font-mono px-2.5 py-1 rounded-lg border transition-all cursor-pointer ${
                      deviceName === suggestion
                        ? 'border-[#D9B96E] bg-[#102833] text-[#F0D48D]'
                        : 'border-[#1C3945]/70 bg-[#0D222C] text-[#8C9BA0] hover:text-[#D9E1E3] hover:border-[#1C3945]'
                    }`}
                  >
                    {suggestion}
                  </button>
                ))}
              </div>
            </div>

            {/* Guidance Banner: Recommended Client for User's OS */}
            <div className="rounded-2xl border border-[#1C3945] bg-[#07171F] p-4 flex items-start gap-3.5 shadow-md">
              <Smartphone className="w-5 h-5 text-[#D9B96E] shrink-0 mt-0.5" />
              <div className="text-xs sm:text-sm text-[#D9E1E3] leading-relaxed">
                <p className="font-semibold text-[#F2F0E8]">
                  Рекомендуемый клиент для {osDisplayName}: <span className="text-[#D9B96E] font-medium">{primaryApp.name}</span>
                </p>
                <p className="text-[#8C9BA0] text-xs mt-0.5">
                  {primaryApp.description} После создания ключа вы сможете подключить его <strong>в 1 клик без необходимости сканировать QR-код</strong>.
                </p>
              </div>
            </div>
          </div>
        ) : (
          /* ========================================================================= */
          /* EXPERT USER MODE (LOW-LEVEL FULL CONTROL)                                  */
          /* ========================================================================= */
          <div className="space-y-6">
            {/* Device Name */}
            <div>
              <label
                className="block text-xs font-mono font-semibold text-[#D9B96E] uppercase tracking-wider mb-1.5"
                htmlFor="device-name"
              >
                Название устройства
              </label>
              <input
                id="device-name"
                type="text"
                placeholder="Например, iPhone или Ноутбук"
                value={deviceName}
                onChange={(e) => setDeviceName(e.target.value)}
                className="w-full bg-[#0D222C] border border-[#1C3945] focus:border-[#D9B96E] rounded-xl px-4 py-3 text-sm sm:text-base text-[#F2F0E8] placeholder-[#718187] focus:outline-none focus:ring-1 focus:ring-[#D9B96E]/50 transition shadow-inner"
                required
              />

              {/* Quick Suggestion Chips */}
              <div className="flex items-center gap-1.5 flex-wrap mt-2">
                <span className="text-[11px] text-[#718187] mr-1">Быстрый выбор:</span>
                {nameSuggestions.map((suggestion) => (
                  <button
                    key={suggestion}
                    type="button"
                    onClick={() => setDeviceName(suggestion)}
                    className={`text-[11px] font-mono px-2.5 py-1 rounded-lg border transition-all cursor-pointer ${
                      deviceName === suggestion
                        ? 'border-[#D9B96E] bg-[#102833] text-[#F0D48D]'
                        : 'border-[#1C3945]/70 bg-[#0D222C] text-[#8C9BA0] hover:text-[#D9E1E3] hover:border-[#1C3945]'
                    }`}
                  >
                    {suggestion}
                  </button>
                ))}
              </div>
            </div>

            {/* Protocol Selection */}
            <div>
              <div className="flex items-center justify-between mb-2">
                <div>
                  <label className="block text-xs font-mono font-semibold text-[#D9B96E] uppercase tracking-wider">
                    1. Выберите протокол
                  </label>
                  <p className="text-[11px] text-[#8C9BA0] mt-0.5">
                    Серверы ниже подстроятся под выбранный протокол
                  </p>
                </div>
              </div>

              {/* Protocol Grid */}
              <div className="grid grid-cols-2 sm:grid-cols-4 gap-2.5">
                {PROTOCOLS.map((p) => {
                  const isSelected = protocol === p.type;
                  const Icon = p.icon;

                  return (
                    <button
                      key={p.type}
                      type="button"
                      onClick={() => handleProtocolChange(p.type)}
                      className={`p-3 rounded-2xl border text-left transition-all relative flex flex-col justify-between cursor-pointer ${
                        isSelected
                          ? `${p.activeBorder} ${p.activeBg} shadow-md shadow-black/50 ring-1 ring-inset ${p.activeBorder}`
                          : 'border-[#1C3945] bg-[#0D222C] hover:border-[#1C3945]/80 hover:bg-[#0D222C]/80'
                      }`}
                    >
                      <div>
                        <div className="flex items-center justify-between gap-1 mb-1.5">
                          <div className="flex items-center space-x-1.5 min-w-0">
                            <Icon className={`w-4 h-4 shrink-0 ${p.iconColor}`} />
                            <span className="font-serif font-bold text-xs sm:text-sm text-[#F2F0E8] truncate">
                              {p.title}
                            </span>
                          </div>
                          {isSelected && (
                            <span className="w-4 h-4 rounded-full bg-[#D9B96E] text-[#06141B] flex items-center justify-center shrink-0">
                              <Check className="w-3 h-3 stroke-[3]" />
                            </span>
                          )}
                        </div>

                        <span
                          className={`text-[9px] sm:text-[10px] font-mono font-bold uppercase tracking-wider px-1.5 py-0.5 rounded-md inline-block mb-1 ${p.badgeBg} ${p.badgeColor}`}
                        >
                          {p.badge}
                        </span>
                      </div>

                      <p className="text-[10px] sm:text-[11px] text-[#8C9BA0] leading-snug line-clamp-2 mt-1">
                        {p.shortDesc}
                      </p>
                    </button>
                  );
                })}
              </div>
            </div>

            {/* Server Selection with Ping & Country Cards */}
            <div>
              <div className="flex items-center justify-between mb-2">
                <div>
                  <label className="block text-xs font-mono font-semibold text-[#D9B96E] uppercase tracking-wider">
                    2. Выберите сервер
                  </label>
                  <p className="text-[11px] text-[#8C9BA0] mt-0.5">
                    Узлы для протокола <span className="text-[#F0D48D] font-medium">{selectedProtoMeta?.title}</span>
                  </p>
                </div>
              </div>

              {hasBackupNodes && (
                <div className="mb-3 p-3 rounded-xl bg-purple-950/30 border border-purple-800/40 text-xs text-[#A8B4B7] flex items-start space-x-2">
                  <Sparkles className="w-4 h-4 text-purple-300 shrink-0 mt-0.5" />
                  <p className="font-sans text-[11px] leading-relaxed text-[#A8B4B7]">
                    {isUserProOrAdmin
                      ? 'Вам доступны как основные, так и резервные серверы PRO.'
                      : 'Резервные серверы с повышенной стабильностью доступны на тарифе PRO.'}
                  </p>
                </div>
              )}

              {/* Server List */}
              <div className="space-y-2.5">
                {safeNodes.map((node) => {
                  const isExpanded = !!expandedNodeIds[node.id];
                  const isSelected = selectedNodeId === node.id;
                  const isSupported = isNodeProtocolSupported(node, protocol);
                  const isNodeBlocked = Boolean(node.is_blocked);
                  const nodeState = getNodePublicState(node);
                  const isStatusUnavailable = nodeState === 'offline' || nodeState === 'blocked';
                  const isProLocked = Boolean(node.is_backup) && !isUserProOrAdmin;
                  const isSelectable = isSupported && !isNodeBlocked && !isStatusUnavailable && !isProLocked;
                  const routing = formatNodeRouting(node.type, node.country_code);
                  const flag = getCountryFlag(node.country_code);
                  const latencyLabel = formatNodeLatency(node);

                  return (
                    <div
                      key={node.id}
                      onClick={() => handleSelectNode(node)}
                      className={`p-3.5 sm:p-4 rounded-2xl border transition-all duration-200 select-none ${
                        !isSupported
                          ? 'opacity-40 bg-[#07141A]/70 border-[#142833] cursor-not-allowed'
                          : isNodeBlocked || isStatusUnavailable
                          ? 'opacity-55 bg-[#140b10] border-rose-900/40 hover:border-rose-700/50 cursor-pointer'
                          : isProLocked
                          ? 'opacity-60 bg-[#091820] border-[#1C3945]/60 hover:border-purple-800/50 cursor-pointer'
                          : isSelected
                          ? 'border-[#D9B96E] bg-[#102833] shadow-lg shadow-[#D9B96E]/10 cursor-pointer'
                          : 'border-[#1C3945] bg-[#0D222C] hover:border-[#1C3945]/80 hover:bg-[#0D222C]/80 cursor-pointer'
                      }`}
                    >
                      <div className="flex items-start gap-3">
                        <div className="pt-0.5 shrink-0">
                          <input
                            type="radio"
                            name="node"
                            value={node.id}
                            checked={isSelected}
                            disabled={!isSelectable}
                            onChange={() => handleSelectNode(node)}
                            onClick={(e) => e.stopPropagation()}
                            className="w-4 h-4 text-[#D9B96E] focus:ring-[#D9B96E] accent-[#D9B96E] cursor-pointer disabled:opacity-30"
                          />
                        </div>

                        <div className="min-w-0 flex-1">
                          <div className="flex items-center justify-between gap-2">
                            <div className="flex items-center gap-2.5 min-w-0 flex-1">
                              <span className="text-lg leading-none shrink-0" role="img" aria-label="country">
                                {flag}
                              </span>
                              <span
                                className={`font-serif font-bold text-sm sm:text-base leading-snug break-words ${
                                  !isSupported || isProLocked || isNodeBlocked
                                    ? 'text-[#8A989C]'
                                    : 'text-[#F2F0E8]'
                                }`}
                              >
                                {node.name}
                              </span>
                            </div>

                            <div className="flex items-center space-x-2 shrink-0">
                              <span
                                className={`text-[11px] font-mono font-medium px-2 py-0.5 rounded-md border flex items-center gap-1 ${getNodeStatusClasses(
                                  node
                                )}`}
                              >
                                <Activity className="w-3 h-3" />
                                <span>{getNodeStatusLabel(node)}</span>
                                {nodeState !== 'offline' && nodeState !== 'blocked' && (
                                  <span className="text-[#8C9BA0]">· {latencyLabel}</span>
                                )}
                              </span>

                              <button
                                type="button"
                                onClick={(e) => toggleNodeInfo(node.id, e)}
                                className="p-1 rounded-lg text-[#718187] hover:text-[#D9B96E] hover:bg-[#06141B] transition cursor-pointer"
                                title={isExpanded ? 'Скрыть пояснение' : 'Показать пояснение о сервере'}
                              >
                                <HelpCircle
                                  className={`w-4 h-4 sm:w-4.5 sm:h-4.5 ${
                                    isExpanded ? 'text-[#D9B96E]' : 'text-[#718187]'
                                  }`}
                                />
                              </button>
                            </div>
                          </div>

                          {/* Badges row */}
                          <div className="flex items-center flex-wrap gap-1.5 mt-2">
                            {!isSupported && (
                              <span className="inline-flex items-center text-[10px] sm:text-xs font-mono font-medium px-2 py-0.5 rounded-full bg-[#16222A] text-[#8A989C] border border-[#223540]">
                                Нет {selectedProtoMeta?.title}
                              </span>
                            )}

                            {isNodeBlocked && (
                              <span
                                className="inline-flex items-center text-[10px] sm:text-xs font-mono font-bold uppercase tracking-wider px-2 py-0.5 rounded-full bg-rose-950/80 text-rose-300 border border-rose-500/50 shrink-0"
                                title="Прямой доступ к IP заблокирован из РФ"
                              >
                                🚫 Заблокирован
                              </span>
                            )}

                            {!isNodeBlocked && nodeState === 'offline' && (
                              <span className="inline-flex items-center text-[10px] sm:text-xs font-mono font-bold uppercase tracking-wider px-2 py-0.5 rounded-full bg-rose-950/80 text-rose-300 border border-rose-500/50 shrink-0">
                                Недоступен
                              </span>
                            )}

                            {nodeState === 'degraded' && (
                              <span className="inline-flex items-center text-[10px] sm:text-xs font-mono font-bold uppercase tracking-wider px-2 py-0.5 rounded-full bg-amber-950/80 text-amber-300 border border-amber-500/50 shrink-0">
                                Ограничен
                              </span>
                            )}

                            {node.is_backup && (
                              <span
                                className="inline-flex items-center space-x-1 text-[10px] sm:text-xs font-mono font-bold uppercase tracking-wider px-2 py-0.5 rounded-full bg-purple-950/80 text-purple-300 border border-purple-600/40 shrink-0"
                                title={isUserProOrAdmin ? 'Запасной сервер PRO' : 'Доступен только для тарифа PRO'}
                              >
                                <Sparkles className="w-3 h-3 text-purple-300" />
                                <span>{isUserProOrAdmin ? 'Запасной (PRO)' : 'Только PRO'}</span>
                              </span>
                            )}

                            <span
                              className={`text-[10px] sm:text-xs font-mono font-bold uppercase tracking-wider px-2 py-0.5 rounded-full shrink-0 ${
                                node.type === 'cascade'
                                  ? 'bg-amber-950/70 text-amber-300 border border-amber-600/40'
                                  : 'bg-[#06141B] text-[#6EA8C4] border border-[#6EA8C4]/40'
                              }`}
                            >
                              {routing.fullText}
                            </span>

                            {node.is_mobile_optimized && (
                              <span
                                className="inline-flex items-center space-x-1 text-[10px] sm:text-xs font-mono font-bold uppercase tracking-wider px-2 py-0.5 rounded-full bg-[#06141B] text-[#D9B96E] border border-[#D9B96E]/40 shrink-0"
                                title="Оптимизирован для мобильных сетей"
                              >
                                <Smartphone className="w-3 h-3" />
                                <span>LTE</span>
                              </span>
                            )}
                          </div>

                          {/* Expandable Info Block */}
                          {isExpanded && (
                            <div className="mt-2.5 pt-2.5 border-t border-[#1C3945]/60 text-xs text-[#A8B4B7] font-sans leading-relaxed animate-in fade-in duration-150">
                              {node.is_backup && (
                                <p className="text-purple-300 mb-1 font-medium">
                                  Резервный сервер. Доступен на тарифе PRO.
                                </p>
                              )}
                              {node.type === 'cascade' ? (
                                <p>Двухкаскадный маршрут: вход через российский шлюз M0 и выход через защищенный зарубежный узел.</p>
                              ) : (
                                <p>Прямое подключение к зарубежному серверу без промежуточного каскада.</p>
                              )}
                              {node.is_mobile_optimized && (
                                <p className="text-[#F0D48D] mt-1 font-medium">
                                  Оптимизирован для сотовых операторов (порт 443 / UDP).
                                </p>
                              )}
                              {!isSupported && (
                                <p className="text-rose-300/90 mt-1">
                                  На этом сервере не развернут сервис {selectedProtoMeta?.title}.
                                </p>
                              )}
                            </div>
                          )}
                        </div>
                      </div>
                    </div>
                  );
                })}
              </div>
            </div>

            {/* Split Tunneling Toggle (Expert Mode) */}
            <div
              onClick={() => setSplitTunneling(!splitTunneling)}
              className={`p-4 rounded-2xl border cursor-pointer transition-all duration-200 select-none ${
                splitTunneling
                  ? 'border-[#D9B96E] bg-[#102833] shadow-md shadow-[#D9B96E]/10'
                  : 'border-[#1C3945] bg-[#0D222C] hover:border-[#1C3945]/80'
              }`}
            >
              <div className="flex items-center justify-between gap-3">
                <div className="flex items-center space-x-3 min-w-0 flex-1">
                  <input
                    type="checkbox"
                    id="expert-split-tunneling"
                    checked={splitTunneling}
                    onChange={(e) => setSplitTunneling(e.target.checked)}
                    onClick={(e) => e.stopPropagation()}
                    className="w-4 h-4 rounded text-[#D9B96E] bg-[#06141B] border-[#1C3945] focus:ring-[#D9B96E] accent-[#D9B96E] cursor-pointer"
                  />
                  <div className="min-w-0">
                    <span className="font-serif font-bold text-xs sm:text-sm text-[#F2F0E8] truncate block">
                      Выбранные ресурсы через VPN
                    </span>
                    <p className="text-[11px] text-[#8C9BA0] leading-tight truncate">
                      Через VPN пойдут популярные заблокированные ресурсы: Meta/Instagram, Google/YouTube, ChatGPT, Claude и другие. IP могут быть общими для других сайтов; список обновляется автоматически.
                    </p>
                  </div>
                </div>
              </div>
            </div>

            {/* SHADOWROCKET / PSK OPTION (Only for AmneziaWG) */}
            {protocol === 'awg' && (
              <div
                onClick={() => setPsk(!psk)}
                className={`p-4 rounded-2xl border cursor-pointer transition-all duration-200 select-none ${
                  psk
                    ? 'border-[#D9B96E] bg-[#102833] shadow-md shadow-[#D9B96E]/10'
                    : 'border-[#1C3945] bg-[#0D222C] hover:border-[#1C3945]/80 hover:bg-[#0D222C]/80'
                }`}
              >
                <div className="flex items-center justify-between gap-2.5">
                  <div className="flex items-center space-x-2.5 min-w-0 flex-1">
                    <input
                      type="checkbox"
                      id="psk-toggle"
                      checked={psk}
                      onChange={(e) => setPsk(e.target.checked)}
                      onClick={(e) => e.stopPropagation()}
                      className="w-4 h-4 rounded text-[#D9B96E] bg-[#06141B] border-[#1C3945] focus:ring-[#D9B96E] accent-[#D9B96E] cursor-pointer shrink-0"
                    />
                    <div className="min-w-0">
                      <span className="font-serif font-bold text-xs sm:text-sm text-[#F2F0E8] truncate block">
                        Совместимость с Shadowrocket (PSK)
                      </span>
                      <p className="text-[11px] text-[#8C9BA0] leading-tight truncate">
                        Для приложения Shadowrocket на iPhone и Mac
                      </p>
                    </div>
                  </div>

                  <div className="flex items-center space-x-1.5 shrink-0">
                    <span className="text-[10px] font-mono font-bold uppercase tracking-wider px-2 py-0.5 rounded-full bg-[#06141B] text-[#D9B96E] border border-[#D9B96E]/30 hidden sm:inline-block">
                      AmneziaWG
                    </span>
                    <button
                      type="button"
                      onClick={(e) => {
                        e.preventDefault();
                        e.stopPropagation();
                        setShowPskInfo(!showPskInfo);
                      }}
                      className="p-1 rounded-lg text-[#718187] hover:text-[#D9B96E] hover:bg-[#06141B] transition cursor-pointer"
                      title={showPskInfo ? 'Скрыть пояснение' : 'Показать подробности'}
                    >
                      <HelpCircle className={`w-4 h-4 ${showPskInfo ? 'text-[#D9B96E]' : 'text-[#718187]'}`} />
                    </button>
                  </div>
                </div>

                {showPskInfo && (
                  <p className="text-xs text-[#A8B4B7] mt-2.5 pt-2.5 border-t border-[#1C3945]/60 font-sans leading-relaxed animate-in fade-in">
                    Добавляет параметр <code className="text-[#D9B96E] font-mono text-xs px-1.5 py-0.5 bg-[#06141B] rounded">PresharedKey</code> в конфигурацию. Опция необходима для импорта в Shadowrocket на iOS/macOS. Для протоколов Hysteria 2, Mieru и VLESS опция не требуется — они подключаются по ссылке напрямую.
                  </p>
                )}
              </div>
            )}
          </div>
        )}

        {/* FLOATING CATEGORY CLASSIFIER (EXPERT MODE) */}
        {mode === 'expert' && (
          <div className="sticky bottom-4 z-20 w-full animate-in fade-in">
            <div className="flex items-center justify-between p-3.5 sm:p-4 rounded-2xl bg-[#0A1D26]/95 border border-[#1C3945] backdrop-blur-md shadow-2xl shadow-black/80">
              <div className="flex items-center space-x-3 min-w-0">
                <detectedCategory.icon className={`w-5 h-5 shrink-0 ${detectedCategory.iconColor}`} />
                <div className="min-w-0">
                  <span className="text-[10px] font-mono text-[#8C9BA0] uppercase tracking-wider block">
                    Определенная категория сборки:
                  </span>
                  <span className="font-serif font-bold text-xs sm:text-sm text-[#F2F0E8] truncate block">
                    {detectedCategory.title}
                  </span>
                </div>
              </div>
              <span className={`text-[10px] sm:text-xs font-mono font-bold uppercase tracking-wider px-2.5 py-1 rounded-lg shrink-0 ${detectedCategory.badgeClass}`}>
                {detectedCategory.badge}
              </span>
            </div>
          </div>
        )}

        {/* Submit Action Button */}
        <div className="pt-2">
          <button
            type="submit"
            disabled={loading || !selectedNodeId}
            className="w-full bg-gradient-to-r from-[#F0D48D] via-[#D9B96E] to-[#A98A48] hover:from-[#F0D48D] hover:to-[#D9B96E] text-[#06141B] font-bold font-mono text-xs sm:text-sm uppercase tracking-wider py-4 px-6 rounded-2xl shadow-xl shadow-[#D9B96E]/20 hover:shadow-[#D9B96E]/40 disabled:opacity-50 transition-all duration-200 flex items-center justify-center space-x-2 cursor-pointer"
          >
            {loading ? (
              <span>Создание профиля...</span>
            ) : (
              <>
                <Zap className="w-5 h-5 fill-current" />
                <span>
                  Создать профиль ({selectedProtoMeta?.title})
                </span>
              </>
            )}
          </button>
        </div>
      </form>
    </div>
  );
};
