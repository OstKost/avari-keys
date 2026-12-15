import { useState, useEffect, useMemo } from 'react';
import { animatedPortal as createPortal } from './animatedPortal';
import {
  X,
  Copy,
  Check,
  Download,
  QrCode as QrIcon,
  FileText,
  AlertTriangle,
  ChevronDown,
  ChevronUp,
  Zap,
  ShieldCheck,
  HelpCircle,
  Smartphone,
  Eye,
  Share2,
  ExternalLink,
} from 'lucide-react';
import QRCode from 'qrcode';
import { api } from '../api/client';
import { ClientConfigDetail } from '../types';
import { useToast } from '../context/ToastContext';
import { formatNodeRouting } from '../utils/country';
import { MascotAvatar, MascotFaqModal } from './MascotAssistant';
import {
  detectUserOS,
  getOSDisplayName,
  getRecommendedApps,
  getConnectionInstructions,
} from '../utils/clientRecommendations';

interface Props {
  keyData: ClientConfigDetail;
  onClose: () => void;
}

// Client-side sanitizer for AmneziaWG / WireGuard config
function sanitizeConfig(raw: string): string {
  if (!raw) return '';
  const withoutAnsi = raw.replace(/\x1b\[[0-9;]*[a-zA-Z]|\x1b\([a-zA-Z]/g, '');
  const lines = withoutAnsi.split(/\r?\n/);
  const result: string[] = [];
  let inConfig = false;
  let seenPeer = false;

  for (const line of lines) {
    const trimmed = line.trim();
    if (!inConfig) {
      if (trimmed.toLowerCase() === '[interface]') {
        inConfig = true;
        result.push('[Interface]');
      }
      continue;
    }

    if (
      trimmed.startsWith('QR Code') ||
      trimmed.startsWith('Scan ') ||
      trimmed.startsWith('===') ||
      trimmed.startsWith('---') ||
      /[█▀▄░▒▓]/.test(trimmed)
    ) {
      break;
    }

    if (trimmed.toLowerCase() === '[peer]') {
      seenPeer = true;
      result.push('[Peer]');
      continue;
    }

    if (trimmed.toLowerCase() === '[interface]') {
      result.push('[Interface]');
      continue;
    }

    if (trimmed === '') {
      if (result.length > 0 && result[result.length - 1] !== '') {
        result.push('');
      }
      continue;
    }

    if (trimmed.startsWith('#') || trimmed.includes('=')) {
      result.push(trimmed);
      continue;
    }

    if (seenPeer) {
      break;
    }
  }

  while (result.length > 0 && result[result.length - 1] === '') {
    result.pop();
  }

  return inConfig && result.length > 0 ? result.join('\n') : '';
}

export function KeyModal({ keyData, onClose }: Props) {
  const { toast } = useToast();
  const detectedOS = useMemo(() => detectUserOS(), []);
  const osDisplayName = useMemo(() => getOSDisplayName(detectedOS), [detectedOS]);

  const mobileOS = detectedOS === 'ios'
    ? 'ios'
    : detectedOS === 'android'
      ? 'android'
      : null;

  const isVless = keyData.protocol === 'vless';
  const proxyLabel = isVless ? 'VLESS+Reality' : 'Mieru';
  const proxyScheme = isVless ? 'vless://' : 'mierus://';

  const isJsonProxy = Boolean(
    isVless ||
    keyData.protocol === 'mieru' ||
    (keyData.vpn_uri && keyData.vpn_uri.toLowerCase().startsWith('mierus://')) ||
    (keyData.config && keyData.config.includes('"protocol_type": "mieru"')) ||
    (keyData.config && keyData.config.includes('"protocol_type":"mieru"'))
  );

  const isHysteria = Boolean(
    keyData.protocol === 'hysteria2' ||
    (keyData.vpn_uri && keyData.vpn_uri.toLowerCase().startsWith('hysteria2://')) ||
    (keyData.config && !keyData.config.includes('[Interface]') && (keyData.config.includes('auth:') || keyData.config.includes('server:')))
  );

  const [protocol, setProtocol] = useState<'awg' | 'vpn' | 'hysteria2' | 'jsonProxy'>(
    isJsonProxy ? 'jsonProxy' : isHysteria ? 'hysteria2' : 'awg'
  );

  useEffect(() => {
    setProtocol(isJsonProxy ? 'jsonProxy' : isHysteria ? 'hysteria2' : 'awg');
  }, [isJsonProxy, isHysteria, keyData.id]);

  const [copied, setCopied] = useState(false);
  const [awgQrUrl, setAwgQrUrl] = useState<string>('');
  const [vpnQrUrl, setVpnQrUrl] = useState<string>('');
  const [hysteriaQrUrl, setHysteriaQrUrl] = useState<string>('');
  const [mieruQrUrl, setMieruQrUrl] = useState<string>('');
  const [showRawLogs, setShowRawLogs] = useState(false);
  const [showFaq, setShowFaq] = useState(false);
  const [showConfig, setShowConfig] = useState(false);
  const [routeEnabled, setRouteEnabled] = useState(Boolean(keyData.route_blocked_resources));
  const [routeSaving, setRouteSaving] = useState(false);
  const isAWG = !keyData.protocol || keyData.protocol === 'awg';

  const routing = useMemo(
    () => formatNodeRouting(keyData.node_type || 'direct', (keyData as any).node_country_code),
    [keyData]
  );

  const cleanConfig = useMemo(() => sanitizeConfig(keyData.config || ''), [keyData.config]);
  const [activeConfig, setActiveConfig] = useState(cleanConfig);
  useEffect(() => setActiveConfig(cleanConfig), [cleanConfig]);
  const saveRoutes = async () => {
    setRouteSaving(true);
    try {
      await api.updateKeyRoutes(keyData.id, routeEnabled);
      const refreshed = await api.getKey(keyData.id);
      setRouteEnabled(Boolean(refreshed.route_blocked_resources));
      setActiveConfig(sanitizeConfig(refreshed.config));
      keyData.route_blocked_resources = Boolean(refreshed.route_blocked_resources);
      keyData.config = refreshed.config;
      keyData.qr_code = undefined;
      toast.success('Маршруты сохранены. Скачайте обновлённый профиль и импортируйте его заново.');
    } catch (error: any) { toast.error(error?.message || 'Не удалось сохранить маршруты'); }
    finally { setRouteSaving(false); }
  };
  const isValidAwgConfig = useMemo(() => {
    return Boolean(cleanConfig && cleanConfig.includes('[Interface]') && cleanConfig.includes('[Peer]'));
  }, [cleanConfig]);

  const vpnUri = useMemo(() => (keyData.vpn_uri || '').trim(), [keyData.vpn_uri]);
  const hasVpnUri = Boolean(vpnUri);

  const rawWithoutAnsi = useMemo(() => {
    return (keyData.config || '').replace(/\x1b\[[0-9;]*[a-zA-Z]|\x1b\([a-zA-Z]/g, '').trim();
  }, [keyData.config]);

  // Current effective protocol for app recommendations
  const effectiveProtocol = isVless
    ? 'vless'
    : isHysteria
    ? 'hysteria2'
    : keyData.protocol === 'mieru'
    ? 'mieru'
    : 'awg';

  const recommendedApps = useMemo(
    () => getRecommendedApps(effectiveProtocol, detectedOS),
    [effectiveProtocol, detectedOS]
  );

  const connectionSteps = useMemo(
    () => getConnectionInstructions(effectiveProtocol, detectedOS),
    [effectiveProtocol, detectedOS]
  );

  // Generate Mieru QR
  useEffect(() => {
    if (isJsonProxy && vpnUri) {
      QRCode.toDataURL(vpnUri, {
        width: 320,
        margin: 2,
        color: { dark: '#06141B', light: '#FFFFFF' },
      })
        .then(setMieruQrUrl)
        .catch(console.error);
    }
  }, [isJsonProxy, vpnUri]);

  // Generate Hysteria QR
  useEffect(() => {
    if (isHysteria && vpnUri) {
      QRCode.toDataURL(vpnUri, {
        width: 320,
        margin: 2,
        color: { dark: '#06141B', light: '#FFFFFF' },
      })
        .then(setHysteriaQrUrl)
        .catch(console.error);
    }
  }, [isHysteria, vpnUri]);

  // Generate AWG QR
  useEffect(() => {
    if (!isValidAwgConfig) {
      setAwgQrUrl('');
      return;
    }

    if (keyData.qr_code && keyData.qr_code.startsWith('data:image/')) {
      setAwgQrUrl(keyData.qr_code);
    } else if (cleanConfig) {
      QRCode.toDataURL(activeConfig, {
        width: 320,
        margin: 2,
        color: { dark: '#06141B', light: '#FFFFFF' },
      })
        .then(setAwgQrUrl)
        .catch(console.error);
    }
  }, [keyData, activeConfig, cleanConfig, isValidAwgConfig]);

  // Generate VPN QR
  useEffect(() => {
    if (!hasVpnUri || isHysteria) {
      setVpnQrUrl('');
      return;
    }

    if (keyData.vpn_qr_code && keyData.vpn_qr_code.startsWith('data:image/')) {
      setVpnQrUrl(keyData.vpn_qr_code);
    } else {
      QRCode.toDataURL(vpnUri, {
        width: 320,
        margin: 2,
        color: { dark: '#06141B', light: '#FFFFFF' },
      })
        .then(setVpnQrUrl)
        .catch(console.error);
    }
  }, [keyData, vpnUri, hasVpnUri, isHysteria]);

  // 1-Click Deep Link Handler
  const handleOneClickConnect = () => {
    if (!vpnUri) {
      toast.error('Ссылка подключения отсутствует');
      return;
    }

    // Auto-copy to clipboard as well for seamless background detection
    try {
      navigator.clipboard.writeText(vpnUri);
    } catch (_) {}

    window.location.href = vpnUri;
    toast.success('Запрос на открытие отправлен в приложение! Ссылка также скопирована в буфер.');
  };

  // Native Share Sheet Handler (AmneziaWG / Files)
  const handleNativeShare = async () => {
    if (!isValidAwgConfig) {
      toast.error('Конфигурация некорректна');
      return;
    }

    try {
      const fileName = `${keyData.client_name || 'avari-awg'}.conf`;
      const file = new File([cleanConfig], fileName, { type: 'text/plain' });

      if (navigator.canShare && navigator.canShare({ files: [file] })) {
        await navigator.share({
          title: keyData.device_name || 'Avari Keys VPN',
          text: `Конфиг AmneziaWG: ${keyData.device_name}`,
          files: [file],
        });
        toast.success('Конфиг отправлен в приложение');
        return;
      }

      if (navigator.share) {
        await navigator.share({
          title: keyData.device_name || 'Avari Keys VPN',
          text: cleanConfig,
        });
        toast.success('Конфиг отправлен');
        return;
      }
    } catch (err: any) {
      if (err?.name === 'AbortError') return;
    }

    // Fallback: download
    handleDownload();
  };

  const handleCopy = () => {
    if (protocol === 'jsonProxy') {
      if (!hasVpnUri) {
        toast.error('Ссылка подключения отсутствует');
        return;
      }
      navigator.clipboard.writeText(vpnUri);
      setCopied(true);
      toast.success(
        isVless
          ? 'Ссылка vless:// скопирована! Откройте Happ или Shadowrocket — профиль добавится автоматически.'
          : 'Ссылка подключения скопирована в буфер обмена'
      );
      setTimeout(() => setCopied(false), 2000);
      return;
    }

    if (protocol === 'hysteria2') {
      if (!hasVpnUri) {
        toast.error('URI Hysteria 2 отсутствует');
        return;
      }
      navigator.clipboard.writeText(vpnUri);
      setCopied(true);
      toast.success('Ссылка hysteria2:// скопирована! Откройте Happ или v2rayNG — профиль добавится автоматически.');
      setTimeout(() => setCopied(false), 2000);
      return;
    }

    if (protocol === 'awg') {
      if (!isValidAwgConfig) {
        toast.error('Конфигурация некорректна, копирование невозможно');
        return;
      }
      navigator.clipboard.writeText(activeConfig);
      setCopied(true);
      toast.success('Конфигурация AmneziaWG скопирована в буфер обмена');
      setTimeout(() => setCopied(false), 2000);
    } else {
      if (!hasVpnUri) {
        toast.error('URI AmneziaVPN отсутствует для данного ключа');
        return;
      }
      navigator.clipboard.writeText(vpnUri);
      setCopied(true);
      toast.success('Ключ AmneziaVPN (vpn://) скопирован в буфер обмена');
      setTimeout(() => setCopied(false), 2000);
    }
  };

  const handleDownload = () => {
    if (protocol === 'jsonProxy') {
      const blob = new Blob([keyData.config || vpnUri], { type: 'application/json;charset=utf-8' });
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = `${keyData.client_name}.json`;
      document.body.appendChild(a);
      a.click();
      document.body.removeChild(a);
      URL.revokeObjectURL(url);
      toast.success(`Конфиг ${keyData.client_name}.json скачан`);
      return;
    }

    if (protocol === 'hysteria2') {
      const blob = new Blob([keyData.config || vpnUri], { type: 'text/yaml;charset=utf-8' });
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = `${keyData.client_name}.yaml`;
      document.body.appendChild(a);
      a.click();
      document.body.removeChild(a);
      URL.revokeObjectURL(url);
      toast.success(`Конфиг ${keyData.client_name}.yaml скачан`);
      return;
    }

    if (protocol === 'awg') {
      if (!isValidAwgConfig) {
        toast.error('Конфигурация некорректна, скачивание невозможно');
        return;
      }
      const blob = new Blob([activeConfig], { type: 'text/plain;charset=utf-8' });
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = `${keyData.client_name}.conf`;
      document.body.appendChild(a);
      a.click();
      document.body.removeChild(a);
      URL.revokeObjectURL(url);
      toast.success(`Файл ${keyData.client_name}.conf скачан`);
    } else {
      if (!hasVpnUri) {
        toast.error('URI AmneziaVPN отсутствует для данного ключа');
        return;
      }
      const blob = new Blob([vpnUri], { type: 'text/plain;charset=utf-8' });
      const url = URL.createObjectURL(blob);
      const a = document.createElement('a');
      a.href = url;
      a.download = `${keyData.client_name}.vpnuri`;
      document.body.appendChild(a);
      a.click();
      document.body.removeChild(a);
      URL.revokeObjectURL(url);
      toast.success(`Файл ${keyData.client_name}.vpnuri скачан`);
    }
  };

  return createPortal(
    <div className={`fixed inset-0 z-[999] bg-[#06141B]/85 backdrop-blur-md flex ${mobileOS ? 'items-start' : 'items-center'} justify-center p-2.5 sm:p-6 overflow-y-auto`}>
      <div className={`bg-[#0A1D26] border border-[#1C3945] hover:border-[#D9B96E]/50 rounded-3xl max-w-lg md:max-w-3xl lg:max-w-4xl w-full p-4 sm:p-6 md:p-8 shadow-2xl shadow-black/90 relative ${mobileOS ? 'my-2' : 'my-auto'} transition-all duration-300`}>
        <button
          onClick={onClose}
          className="absolute top-4 right-4 sm:top-5 sm:right-5 text-[#A8B4B7] hover:text-[#F2F0E8] p-2 rounded-xl hover:bg-[#102833] border border-transparent hover:border-[#1C3945] transition z-10"
          aria-label="Закрыть"
        >
          <X className="w-5 h-5" />
        </button>

        {/* Modal Header */}
        <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 mb-5 pr-10">
          <div className="flex items-center space-x-3 sm:space-x-3.5">
            <div className="bg-[#102833] p-2.5 sm:p-3 rounded-2xl text-[#D9B96E] border border-[#1C3945] shrink-0">
              <QrIcon className="w-5 h-5 sm:w-6 sm:h-6" />
            </div>
            <div>
              <p className="text-[10px] font-mono uppercase tracking-wider text-emerald-400">Профиль готов к работе</p>
              <h3 className="font-serif text-lg sm:text-2xl font-bold text-[#F2F0E8] tracking-wide">{keyData.device_name}</h3>
              <p className="hidden sm:flex text-xs sm:text-sm text-[#A8B4B7] mt-0.5 font-sans items-center gap-1.5 flex-wrap">
                <span>Сервер:</span>
                <strong className="text-[#D9B96E] font-medium">{keyData.node_name}</strong>
                <span className="text-[#718187]">•</span>
                <span className="bg-[#102833] text-[#D9B96E] px-2 py-0.5 rounded-md font-mono text-xs border border-[#1C3945]">
                  {routing.fullText}
                </span>
                <span className="text-[#718187]">•</span>
                {isJsonProxy ? (
                  <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md text-xs font-mono font-medium bg-emerald-950/60 text-emerald-300 border border-emerald-500/40">
                    <Eye className="w-3 h-3 text-emerald-400" />
                    {proxyLabel}
                  </span>
                ) : isHysteria ? (
                  <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md text-xs font-mono font-medium bg-purple-950/60 text-purple-300 border border-purple-500/40">
                    <Zap className="w-3 h-3 text-purple-400" />
                    Hysteria 2
                  </span>
                ) : (
                  <span className="inline-flex items-center gap-1 px-2 py-0.5 rounded-md text-xs font-mono font-medium bg-[#102833] text-[#D9B96E] border border-[#D9B96E]/30">
                    <Zap className="w-3 h-3 text-[#D9B96E]" />
                    AWG
                  </span>
                )}
              </p>
            </div>
          </div>
        </div>

        {/* ONE-TAP CONNECT PROMINENT BANNER (For Mobile & Desktop Deep Links) */}
        {hasVpnUri && (
          <div className="mb-5 rounded-2xl border border-[#D9B96E]/30 bg-gradient-to-r from-[#102833] via-[#0D222C] to-[#0A1D26] p-4 shadow-lg shadow-black/40">
            <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
              <div className="space-y-1">
                <div className="flex items-center gap-2">
                  <span className="w-2.5 h-2.5 rounded-full bg-emerald-400 animate-pulse" />
                  <span className="text-xs font-mono font-bold uppercase tracking-wider text-[#D9B96E]">
                    Быстрое подключение
                  </span>
                </div>
                <h4 className="font-serif font-bold text-base sm:text-lg text-[#F2F0E8]">
                  Подключить в 1 клик на этом устройстве
                </h4>
                <p className="text-xs text-[#A8B4B7] leading-relaxed">
                  Не нужно сканировать QR с этого же экрана. Нажмите кнопку ниже — приложение сразу откроется с настроенным профилем.
                </p>
              </div>

              <div className="flex items-center gap-2 shrink-0">
                <button
                  type="button"
                  onClick={handleOneClickConnect}
                  className="w-full sm:w-auto flex items-center justify-center gap-2 bg-gradient-to-r from-[#F0D48D] via-[#D9B96E] to-[#A98A48] hover:from-[#F0D48D] hover:to-[#D9B96E] text-[#06141B] font-bold font-mono text-xs sm:text-sm uppercase tracking-wider py-3 px-5 rounded-xl shadow-lg shadow-[#D9B96E]/20 hover:shadow-[#D9B96E]/40 transition cursor-pointer"
                >
                  <Zap className="w-4 h-4 fill-current" />
                  <span>Открыть в приложении</span>
                </button>
              </div>
            </div>
          </div>
        )}

        {/* Mobile AWG Helper Card */}
        {protocol === 'awg' && mobileOS && (
          <div className="mb-5 rounded-2xl border border-[#D9B96E]/30 bg-[#102833]/70 p-4">
            <div className="flex items-center justify-between gap-2">
              <div className="flex items-center gap-2 text-sm font-semibold text-[#F2F0E8]">
                <Smartphone className="w-4 h-4 text-[#D9B96E]" />
                Установить на {osDisplayName}
              </div>
              <span className="text-[10px] font-mono text-[#D9B96E] bg-[#06141B] px-2 py-0.5 rounded-md border border-[#D9B96E]/30">
                Без сканирования QR
              </span>
            </div>

            <ol className="mt-2.5 ml-5 list-decimal space-y-1 text-xs sm:text-sm leading-relaxed text-[#D9E1E3]">
              {mobileOS === 'ios' ? (
                <>
                  <li>Нажмите «Импортировать в AmneziaWG» (откроется меню «Поделиться»).</li>
                  <li>Выберите значок <strong>AmneziaWG</strong> в списке приложений.</li>
                  <li>В приложении переведите переключатель в положение ВКЛ.</li>
                </>
              ) : (
                <>
                  <li>Нажмите «Скачать файл .conf».</li>
                  <li>В приложении AmneziaWG нажмите <strong>+</strong> → «Импорт из файла или архива».</li>
                  <li>Выберите файл из «Загрузки» и включите соединение.</li>
                </>
              )}
            </ol>

            <div className="grid grid-cols-1 sm:grid-cols-2 gap-2 mt-3">
              <button
                type="button"
                onClick={handleNativeShare}
                disabled={!isValidAwgConfig}
                className="w-full flex items-center justify-center gap-2 bg-gradient-to-r from-[#F0D48D] via-[#D9B96E] to-[#A98A48] text-[#06141B] font-bold font-mono text-xs sm:text-sm uppercase tracking-wider py-3 px-4 rounded-xl shadow-lg shadow-[#D9B96E]/20 disabled:opacity-50 cursor-pointer"
              >
                <Share2 className="w-4 h-4" />
                <span>Импортировать в AmneziaWG</span>
              </button>

              <button
                type="button"
                onClick={handleDownload}
                disabled={!isValidAwgConfig}
                className="w-full flex items-center justify-center gap-2 bg-[#06141B] hover:bg-[#102833] text-[#D9B96E] font-bold font-mono text-xs sm:text-sm uppercase tracking-wider py-3 px-4 rounded-xl border border-[#D9B96E]/40 transition disabled:opacity-50 cursor-pointer"
              >
                <Download className="w-4 h-4" />
                <span>Скачать .conf</span>
              </button>
            </div>
          </div>
        )}

        {/* Protocol Switcher Tabs */}
        {isJsonProxy ? (
          <div className="flex p-1 bg-[#06141B] border border-[#1C3945] rounded-2xl mb-5 sm:mb-6 shadow-inner">
            <div className="flex-1 flex items-center justify-center space-x-2 py-2.5 px-3 rounded-xl text-xs sm:text-sm font-mono uppercase tracking-wider bg-[#102833] text-emerald-400 font-bold border border-emerald-500/40 shadow-md shadow-black/40">
              <Eye className="w-4 h-4 text-emerald-400" />
              <span>{proxyLabel} (TCP)</span>
            </div>
          </div>
        ) : isHysteria ? (
          <div className="flex p-1 bg-[#06141B] border border-[#1C3945] rounded-2xl mb-5 sm:mb-6 shadow-inner">
            <div className="flex-1 flex items-center justify-center space-x-2 py-2.5 px-3 rounded-xl text-xs sm:text-sm font-mono uppercase tracking-wider bg-[#102833] text-[#D9B96E] font-bold border border-[#D9B96E]/40 shadow-md shadow-black/40">
              <Zap className="w-4 h-4 text-[#D9B96E]" />
              <span>Hysteria 2 (QUIC / UDP)</span>
            </div>
          </div>
        ) : (
          <div className="flex p-1 bg-[#06141B] border border-[#1C3945] rounded-2xl mb-5 sm:mb-6 shadow-inner">
            <button
              type="button"
              onClick={() => setProtocol('awg')}
              className={`flex-1 flex items-center justify-center space-x-2 py-2.5 px-3 rounded-xl text-xs sm:text-sm font-mono uppercase tracking-wider transition duration-200 cursor-pointer ${
                protocol === 'awg'
                  ? 'bg-[#102833] text-[#D9B96E] font-bold border border-[#D9B96E]/40 shadow-md shadow-black/40'
                  : 'text-[#A8B4B7] hover:text-[#F2F0E8] hover:bg-[#102833]/40 border border-transparent'
              }`}
            >
              <Zap className="w-4 h-4 text-[#D9B96E]" />
              <span>AmneziaWG (.conf)</span>
            </button>
            <button
              type="button"
              onClick={() => setProtocol('vpn')}
              className={`flex-1 flex items-center justify-center space-x-2 py-2.5 px-3 rounded-xl text-xs sm:text-sm font-mono uppercase tracking-wider transition duration-200 cursor-pointer ${
                protocol === 'vpn'
                  ? 'bg-[#102833] text-[#D9B96E] font-bold border border-[#D9B96E]/40 shadow-md shadow-black/40'
                  : 'text-[#A8B4B7] hover:text-[#F2F0E8] hover:bg-[#102833]/40 border border-transparent'
              }`}
            >
              <ShieldCheck className="w-4 h-4 text-[#D9B96E]" />
              <span>AmneziaVPN (.vpnuri)</span>
            </button>
          </div>
        )}

        {/* Main Content Area: Adaptive 2-Column on md+ screens */}
        {protocol === 'jsonProxy' ? (
          <div className="grid grid-cols-1 md:grid-cols-12 gap-6 items-stretch mb-6">
            {/* QR Code Column */}
            <div className="md:col-span-5 flex flex-col items-center justify-center bg-white p-5 sm:p-6 rounded-2xl shadow-xl border-4 border-[#102833] min-h-[260px]">
              {mieruQrUrl ? (
                <>
                  <img src={mieruQrUrl} alt="QR-код подключения" className="w-48 h-48 sm:w-56 sm:h-56 object-contain rounded-lg" />
                  <span className="text-xs sm:text-sm text-slate-800 font-mono tracking-wider font-semibold mt-3 text-center">
                    Сканируйте с другого экрана
                  </span>
                </>
              ) : (
                <div className="flex items-center justify-center h-48 text-[#718187] text-xs font-mono">
                  Генерация QR...
                </div>
              )}
            </div>

            {/* URI Box & Actions Column */}
            <div className="md:col-span-7 flex flex-col justify-between">
              <div>
                <div className="flex justify-between items-center mb-2">
                  <span className="text-xs sm:text-sm font-mono font-semibold text-emerald-400 uppercase tracking-wider flex items-center space-x-1.5">
                    <FileText className="w-4 h-4" />
                    <span>{proxyLabel} Ссылка подключения</span>
                  </span>
                  <span className="text-xs text-[#A8B4B7] font-mono">{proxyScheme}</span>
                </div>
                <pre className="bg-[#06141B] border border-[#1C3945] text-[#F2F0E8] text-xs p-4 rounded-2xl overflow-x-auto max-h-52 md:max-h-60 font-mono scrollbar-thin leading-relaxed whitespace-pre-wrap break-all">
                  {vpnUri}
                </pre>
              </div>

              {/* Actions inside column */}
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 mt-4">
                <button
                  onClick={handleCopy}
                  className="flex items-center justify-center space-x-2 bg-[#102833] text-[#F2F0E8] font-mono text-xs sm:text-sm uppercase tracking-wider py-3.5 px-3 rounded-xl border border-[#1C3945] hover:bg-[#1C3945] hover:border-emerald-500/50 transition cursor-pointer"
                >
                  {copied ? <Check className="w-4 h-4 text-emerald-400" /> : <Copy className="w-4 h-4 text-emerald-400" />}
                  <span>{copied ? 'Скопировано!' : 'Скопировать URI'}</span>
                </button>

                <button
                  onClick={handleDownload}
                  className="flex items-center justify-center space-x-2 bg-gradient-to-r from-emerald-500 via-teal-600 to-emerald-700 hover:from-emerald-400 hover:to-teal-500 text-[#06141B] font-bold font-mono text-xs sm:text-sm uppercase tracking-wider py-3.5 px-3 rounded-xl shadow-lg shadow-emerald-500/20 hover:shadow-emerald-500/40 transition cursor-pointer"
                >
                  <Download className="w-4 h-4" />
                  <span>Скачать .json</span>
                </button>
              </div>
            </div>
          </div>
        ) : protocol === 'hysteria2' ? (
          <div className="grid grid-cols-1 md:grid-cols-12 gap-6 items-stretch mb-6">
            {/* QR Code Column */}
            <div className="md:col-span-5 flex flex-col items-center justify-center bg-white p-5 sm:p-6 rounded-2xl shadow-xl border-4 border-[#102833] min-h-[260px]">
              {hysteriaQrUrl ? (
                <>
                  <img src={hysteriaQrUrl} alt="Hysteria 2 QR Code" className="w-48 h-48 sm:w-56 sm:h-56 object-contain rounded-lg" />
                  <span className="text-xs sm:text-sm text-slate-800 font-mono tracking-wider font-semibold mt-3 text-center">
                    Сканируйте с другого экрана
                  </span>
                </>
              ) : (
                <div className="flex items-center justify-center h-48 text-[#718187] text-xs font-mono">
                  Генерация Hysteria QR...
                </div>
              )}
            </div>

            {/* URI Box & Actions Column */}
            <div className="md:col-span-7 flex flex-col justify-between">
              <div>
                <div className="flex justify-between items-center mb-2">
                  <span className="text-xs sm:text-sm font-mono font-semibold text-[#D9B96E] uppercase tracking-wider flex items-center space-x-1.5">
                    <FileText className="w-4 h-4" />
                    <span>Hysteria 2 Ссылка</span>
                  </span>
                  <span className="text-xs text-[#A8B4B7] font-mono">hysteria2://</span>
                </div>
                <pre className="bg-[#06141B] border border-[#1C3945] text-[#F2F0E8] text-xs p-4 rounded-2xl overflow-x-auto max-h-52 md:max-h-60 font-mono scrollbar-thin leading-relaxed whitespace-pre-wrap break-all">
                  {vpnUri}
                </pre>
              </div>

              {/* Actions inside column */}
              <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 mt-4">
                <button
                  onClick={handleCopy}
                  className="flex items-center justify-center space-x-2 bg-[#102833] text-[#F2F0E8] font-mono text-xs sm:text-sm uppercase tracking-wider py-3.5 px-3 rounded-xl border border-[#1C3945] hover:bg-[#1C3945] hover:border-[#D9B96E]/50 transition cursor-pointer"
                >
                  {copied ? <Check className="w-4 h-4 text-emerald-400" /> : <Copy className="w-4 h-4 text-[#D9B96E]" />}
                  <span>{copied ? 'Скопировано!' : 'Скопировать URI'}</span>
                </button>

                <button
                  onClick={handleDownload}
                  className="flex items-center justify-center space-x-2 bg-gradient-to-r from-[#F0D48D] via-[#D9B96E] to-[#A98A48] hover:from-[#F0D48D] hover:to-[#D9B96E] text-[#06141B] font-bold font-mono text-xs sm:text-sm uppercase tracking-wider py-3.5 px-3 rounded-xl shadow-lg shadow-[#D9B96E]/20 hover:shadow-[#D9B96E]/40 transition cursor-pointer"
                >
                  <Download className="w-4 h-4" />
                  <span>Скачать .yaml</span>
                </button>
              </div>
            </div>
          </div>
        ) : protocol === 'awg' ? (
          <>
            {isValidAwgConfig ? (
              <div className="grid grid-cols-1 md:grid-cols-12 gap-6 items-stretch mb-6">
                {/* QR Code Column */}
                <div className="order-2 md:order-1 md:col-span-5 flex flex-col items-center justify-center bg-white p-5 sm:p-6 rounded-2xl shadow-xl border-4 border-[#102833] min-h-[260px]">
                  {awgQrUrl ? (
                    <>
                      <img src={awgQrUrl} alt="AmneziaWG QR Code" className="w-48 h-48 sm:w-56 sm:h-56 object-contain rounded-lg" />
                      <span className="text-xs sm:text-sm text-slate-800 font-mono tracking-wider font-semibold mt-3 text-center">
                        Покажите QR-код другому устройству
                      </span>
                    </>
                  ) : (
                    <div className="flex items-center justify-center h-48 text-[#718187] text-xs font-mono">
                      Генерация AmneziaWG QR...
                    </div>
                  )}
                </div>

                {/* Config Code & Actions Column */}
                <div className="order-1 md:order-2 md:col-span-7 flex flex-col justify-between">
                  <div>
                    {isAWG && <section className="mb-4 rounded-2xl border border-[#1C3945] bg-[#06141B] p-4">
                      <label className="flex items-start gap-3 text-xs font-mono font-semibold text-[#D9B96E]">
                        <input type="checkbox" checked={routeEnabled} onChange={(e) => setRouteEnabled(e.target.checked)} className="mt-0.5 accent-[#D9B96E]" />
                        <span>Выбранные ресурсы через VPN</span>
                      </label>
                      <p className="mt-2 text-[11px] text-[#A8B4B7]">Через VPN пойдут популярные заблокированные в России ресурсы: Instagram, Facebook, YouTube, Google, ChatGPT, Claude и другие. Остальные адреса пойдут напрямую. Список обновляется автоматически; некоторые IP могут использовать посторонние сайты.</p>
                      <button type="button" disabled={routeSaving} onClick={saveRoutes} className="mt-3 rounded-lg bg-[#D9B96E] px-4 py-2 text-xs font-bold text-[#06141B] disabled:opacity-50">{routeSaving ? 'Сохранение…' : 'Сохранить настройку'}</button>
                    </section>}
                    <div className="flex justify-between items-center mb-2">
                      <span className="text-xs sm:text-sm font-mono font-semibold text-[#D9B96E] uppercase tracking-wider flex items-center space-x-1.5">
                        <FileText className="w-4 h-4" />
                        <span>Конфигурационный файл (.conf)</span>
                      </span>
                      <span className="text-xs text-[#A8B4B7] font-mono">AWG Protocol</span>
                    </div>
                    <div className="bg-[#06141B] border border-[#1C3945] rounded-2xl p-4 min-h-32 flex flex-col items-center justify-center text-center">
                      <p className="text-sm text-[#F2F0E8]">Конфигурация содержит секретный ключ устройства.</p>
                      <p className="text-xs text-[#A8B4B7] mt-1">Показывайте её только если экран виден только вам.</p>
                      <button type="button" onClick={() => setShowConfig((value) => !value)} className="mt-3 text-xs font-mono text-[#D9B96E] hover:text-[#F0D48D] underline underline-offset-4 cursor-pointer">
                        {showConfig ? 'Скрыть конфигурацию' : 'Показать конфигурацию'}
                      </button>
                    </div>
                    {showConfig && <pre className="mt-2 bg-[#06141B] border border-[#1C3945] text-[#F2F0E8] text-xs p-4 rounded-2xl overflow-x-auto max-h-52 md:max-h-60 font-mono scrollbar-thin leading-relaxed">{activeConfig}</pre>}
                  </div>

                  {/* Actions inside column */}
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 mt-4">
                    <button
                      onClick={handleCopy}
                      disabled={!isValidAwgConfig}
                      className="flex items-center justify-center space-x-2 bg-[#102833] text-[#F2F0E8] font-mono text-xs sm:text-sm uppercase tracking-wider py-3.5 px-3 rounded-xl border border-[#1C3945] hover:bg-[#1C3945] hover:border-[#D9B96E]/50 transition cursor-pointer"
                    >
                      {copied ? <Check className="w-4 h-4 text-emerald-400" /> : <Copy className="w-4 h-4 text-[#D9B96E]" />}
                      <span>{copied ? 'Скопировано!' : 'Скопировать конфиг'}</span>
                    </button>

                    <button
                      onClick={handleDownload}
                      disabled={!isValidAwgConfig}
                      className="flex items-center justify-center space-x-2 bg-gradient-to-r from-[#F0D48D] via-[#D9B96E] to-[#A98A48] hover:from-[#F0D48D] hover:to-[#D9B96E] text-[#06141B] font-bold font-mono text-xs sm:text-sm uppercase tracking-wider py-3.5 px-3 rounded-xl shadow-lg shadow-[#D9B96E]/20 hover:shadow-[#D9B96E]/40 transition cursor-pointer"
                    >
                      <Download className="w-4 h-4" />
                      <span>Скачать конфиг</span>
                    </button>
                  </div>
                </div>
              </div>
            ) : (
              <div className="space-y-4 mb-6">
                <div className="bg-amber-950/30 border border-amber-500/40 rounded-2xl p-4 text-amber-200">
                  <div className="flex items-start space-x-3">
                    <AlertTriangle className="w-5 h-5 text-amber-400 shrink-0 mt-0.5" />
                    <div className="text-sm space-y-1.5 font-sans">
                      <p className="font-semibold text-amber-300">Конфигурация не найдена на сервере</p>
                      <p className="text-amber-200/80 leading-relaxed">
                        Узел не вернул файл конфигурации AmneziaWG (.conf). Убедитесь, что на сервере <strong>{keyData.node_name}</strong> запущен сервис <code>avari-slave</code>.
                      </p>
                    </div>
                  </div>
                </div>

                <div>
                  <button
                    onClick={() => setShowRawLogs(!showRawLogs)}
                    className="flex items-center justify-between w-full text-sm font-mono text-[#A8B4B7] hover:text-[#D9B96E] py-1 transition cursor-pointer"
                  >
                    <span>{showRawLogs ? 'Скрыть технический ответ узла' : 'Показать технический ответ узла'}</span>
                    {showRawLogs ? <ChevronUp className="w-4 h-4" /> : <ChevronDown className="w-4 h-4" />}
                  </button>
                  {showRawLogs && (
                    <pre className="mt-2 bg-[#06141B] border border-[#1C3945] text-red-300/80 text-xs p-3.5 rounded-xl overflow-x-auto max-h-36 font-mono scrollbar-thin leading-relaxed whitespace-pre-wrap break-all">
                      {rawWithoutAnsi || 'Пустой ответ'}
                    </pre>
                  )}
                </div>
              </div>
            )}
          </>
        ) : (
          <>
            {hasVpnUri ? (
              <div className="grid grid-cols-1 md:grid-cols-12 gap-6 items-stretch mb-6">
                {/* QR Code Column */}
                <div className="md:col-span-5 flex flex-col items-center justify-center bg-white p-5 sm:p-6 rounded-2xl shadow-xl border-4 border-[#102833] min-h-[260px]">
                  {vpnQrUrl ? (
                    <>
                      <img src={vpnQrUrl} alt="AmneziaVPN QR Code" className="w-48 h-48 sm:w-56 sm:h-56 object-contain rounded-lg" />
                      <span className="text-xs sm:text-sm text-slate-800 font-mono tracking-wider font-semibold mt-3 text-center">
                        Сканируйте в приложении AmneziaVPN
                      </span>
                    </>
                  ) : (
                    <div className="flex items-center justify-center h-48 text-[#718187] text-xs font-mono">
                      Генерация AmneziaVPN QR...
                    </div>
                  )}
                </div>

                {/* URI Box & Actions Column */}
                <div className="md:col-span-7 flex flex-col justify-between">
                  <div>
                    <div className="flex justify-between items-center mb-2">
                      <span className="text-xs sm:text-sm font-mono font-semibold text-[#D9B96E] uppercase tracking-wider flex items-center space-x-1.5">
                        <FileText className="w-4 h-4" />
                        <span>Ключ подключения (.vpnuri)</span>
                      </span>
                      <span className="text-xs text-[#A8B4B7] font-mono">AmneziaVPN Client</span>
                    </div>
                    <pre className="bg-[#06141B] border border-[#1C3945] text-[#F2F0E8] text-xs p-4 rounded-2xl overflow-x-auto max-h-52 md:max-h-60 font-mono scrollbar-thin leading-relaxed whitespace-pre-wrap break-all">
                      {vpnUri}
                    </pre>
                  </div>

                  {/* Actions inside column */}
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-3 mt-4">
                    <button
                      onClick={handleCopy}
                      disabled={!hasVpnUri}
                      className="flex items-center justify-center space-x-2 bg-[#102833] text-[#F2F0E8] font-mono text-xs sm:text-sm uppercase tracking-wider py-3.5 px-3 rounded-xl border border-[#1C3945] hover:bg-[#1C3945] hover:border-[#D9B96E]/50 transition cursor-pointer"
                    >
                      {copied ? <Check className="w-4 h-4 text-emerald-400" /> : <Copy className="w-4 h-4 text-[#D9B96E]" />}
                      <span>{copied ? 'Скопировано!' : 'Скопировать URI'}</span>
                    </button>

                    <button
                      onClick={handleDownload}
                      disabled={!hasVpnUri}
                      className="flex items-center justify-center space-x-2 bg-gradient-to-r from-[#F0D48D] via-[#D9B96E] to-[#A98A48] hover:from-[#F0D48D] hover:to-[#D9B96E] text-[#06141B] font-bold font-mono text-xs sm:text-sm uppercase tracking-wider py-3.5 px-3 rounded-xl shadow-lg shadow-[#D9B96E]/20 hover:shadow-[#D9B96E]/40 transition cursor-pointer"
                    >
                      <Download className="w-4 h-4" />
                      <span>Скачать .vpnuri</span>
                    </button>
                  </div>
                </div>
              </div>
            ) : (
              <div className="bg-amber-950/30 border border-amber-500/40 rounded-2xl p-4 mb-6 text-amber-200">
                <div className="flex items-start space-x-3">
                  <AlertTriangle className="w-5 h-5 text-amber-400 shrink-0 mt-0.5" />
                  <div className="text-sm space-y-1.5 font-sans">
                    <p className="font-semibold text-amber-300">Файл AmneziaVPN (.vpnuri) не найден</p>
                    <p className="text-amber-200/80 leading-relaxed">
                      Для этого ключа на сервере <strong>{keyData.node_name}</strong> не был сформирован файл <code>.vpnuri</code>. Вы можете использовать вкладку <strong>AmneziaWG (.conf)</strong> или пересоздать ключ.
                    </p>
                  </div>
                </div>
              </div>
            )}
          </>
        )}

        {/* RECOMMENDED CLIENTS FOR THIS OS & PROTOCOL */}
        <div className="mt-5 rounded-2xl border border-[#1C3945] bg-[#07171F] p-4 space-y-3">
          <div className="flex items-center justify-between gap-2">
            <div className="flex items-center space-x-2 min-w-0">
              <Smartphone className="w-4 h-4 text-[#D9B96E] shrink-0" />
              <h4 className="font-serif font-bold text-sm text-[#F2F0E8] truncate">
                Рекомендуемые приложения для {osDisplayName}
              </h4>
            </div>
            <span className="text-[10px] font-mono text-[#D9B96E] bg-[#06141B] px-2 py-0.5 rounded-md border border-[#D9B96E]/30 shrink-0">
              {keyData.protocol ? keyData.protocol.toUpperCase() : 'VPN'}
            </span>
          </div>

          {/* Quick Steps Guide */}
          <div className="p-2.5 rounded-xl bg-[#0A1D26] border border-[#1C3945]/70 text-xs text-[#D9E1E3] space-y-1">
            <span className="font-mono text-[10px] text-[#8C9BA0] uppercase tracking-wider block">
              Порядок подключения:
            </span>
            <div className="flex flex-col sm:flex-row sm:items-center gap-1.5 sm:gap-3 text-[11px] sm:text-xs">
              {connectionSteps.map((step, idx) => (
                <div key={idx} className="flex items-center gap-1.5">
                  <span className="w-4 h-4 rounded-full bg-[#102833] text-[#D9B96E] text-[10px] font-mono font-bold flex items-center justify-center shrink-0 border border-[#D9B96E]/40">
                    {idx + 1}
                  </span>
                  <span>{step}</span>
                </div>
              ))}
            </div>
          </div>

          {/* App Cards Grid */}
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
            {recommendedApps.map((app) => (
              <div
                key={app.id}
                className={`p-3 rounded-xl border flex flex-col justify-between ${
                  app.isPrimary
                    ? 'border-[#D9B96E]/50 bg-[#102833]/60'
                    : 'border-[#1C3945] bg-[#0A1D26]'
                }`}
              >
                <div>
                  <div className="flex items-center justify-between gap-1 mb-1">
                    <span className="font-serif font-bold text-xs sm:text-sm text-[#F2F0E8] truncate">
                      {app.name}
                    </span>
                    <span className={`text-[9px] font-mono font-bold uppercase tracking-wider px-1.5 py-0.2 rounded shrink-0 ${app.badgeColor}`}>
                      {app.badge}
                    </span>
                  </div>
                  <p className="text-[11px] text-[#8C9BA0] leading-snug line-clamp-2">
                    {app.description}
                  </p>
                </div>

                <div className="mt-2.5 pt-2 border-t border-[#1C3945]/60 flex items-center justify-between text-xs">
                  {app.supportsDeepLink && hasVpnUri ? (
                    <button
                      type="button"
                      onClick={handleOneClickConnect}
                      className="text-[#D9B96E] hover:text-[#F0D48D] font-mono text-[11px] font-semibold flex items-center gap-1 cursor-pointer"
                    >
                      <Zap className="w-3 h-3 fill-current" />
                      <span>Открыть в 1 клик</span>
                    </button>
                  ) : (
                    <span className="text-[#718187] text-[10px] font-mono">
                      Импорт через файл или QR
                    </span>
                  )}

                  <div className="flex items-center space-x-1.5">
                    {app.appStoreUrl && (
                      <a
                        href={app.appStoreUrl}
                        target="_blank"
                        rel="noopener noreferrer"
                        className="text-[10px] font-mono text-[#6EA8C4] hover:text-[#F2F0E8] flex items-center gap-0.5 underline underline-offset-2"
                      >
                        <span>App Store</span>
                        <ExternalLink className="w-2.5 h-2.5" />
                      </a>
                    )}
                    {app.googlePlayUrl && (
                      <a
                        href={app.googlePlayUrl}
                        target="_blank"
                        rel="noopener noreferrer"
                        className="text-[10px] font-mono text-[#6EA8C4] hover:text-[#F2F0E8] flex items-center gap-0.5 underline underline-offset-2"
                      >
                        <span>Google Play</span>
                        <ExternalLink className="w-2.5 h-2.5" />
                      </a>
                    )}
                    {app.websiteUrl && (
                      <a
                        href={app.websiteUrl}
                        target="_blank"
                        rel="noopener noreferrer"
                        className="text-[10px] font-mono text-[#6EA8C4] hover:text-[#F2F0E8] flex items-center gap-0.5 underline underline-offset-2"
                      >
                        <span>Скачать</span>
                        <ExternalLink className="w-2.5 h-2.5" />
                      </a>
                    )}
                  </div>
                </div>
              </div>
            ))}
          </div>
        </div>

        {/* Ari Quick Tip & FAQ Link with Rotating Golden Sheen Border */}
        <div className="mt-5 gold-rotating-border">
          <div className="gold-rotating-border-content p-3.5 flex flex-col sm:flex-row items-center justify-between gap-3">
            <div className="flex items-center space-x-3 text-left">
              <MascotAvatar size="xs" withGlow={false} />
              <div className="text-xs text-[#D9E1E3] font-sans">
                {isJsonProxy ? (
                  <span>Откройте актуальный профиль в Happ или скопируйте ссылку <code>{proxyScheme}</code>. Если администратор изменил SNI, добавьте профиль в приложение заново.</span>
                ) : isHysteria ? (
                  <span>Нажмите «Подключить в 1 клик» для Happ / Shadowrocket или скопируйте ссылку <code>hysteria2://</code>.</span>
                ) : (
                  <span>Нажмите «Импортировать в AmneziaWG» на телефоне или сохраните .conf для компьютера.</span>
                )}
                <span className="ml-2 font-serif font-bold text-[#D9B96E] whitespace-nowrap">— Ари</span>
              </div>
            </div>
            <button
              type="button"
              onClick={() => setShowFaq(true)}
              className="flex items-center space-x-1.5 text-xs font-mono font-bold text-[#D9B96E] hover:text-[#06141B] hover:bg-[#D9B96E] uppercase tracking-wider px-3.5 py-2 rounded-xl bg-[#06141B] border border-[#D9B96E]/40 transition shrink-0 cursor-pointer"
            >
              <HelpCircle className="w-3.5 h-3.5" />
              <span>Частые вопросы (FAQ)</span>
            </button>
          </div>
        </div>

        {/* Mascot FAQ Modal */}
        <MascotFaqModal
          isOpen={showFaq}
          onClose={() => setShowFaq(false)}
          initialQuestionId="how-to-connect"
        />
      </div>
    </div>,
    document.body
  );
}
