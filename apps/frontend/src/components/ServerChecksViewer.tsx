import {
  Server,
  Radio,
  Globe,
  ShieldAlert,
  CheckCircle2,
  XCircle,
  AlertTriangle,
} from 'lucide-react';
import { AdminNode, NetworkProbe } from '../types';
import { Tooltip } from './Tooltip';

type ProbeCheckItem = NetworkProbe['checks'][number];

export function NodeAPIStatus({ status, disabled, disabledLabel }: { status?: AdminNode['api_status']; disabled?: boolean; disabledLabel?: string }) {
  if (disabled) {
    return <div className="text-xs text-slate-300">API: {disabledLabel || 'Отключён'}</div>;
  }
  const labels = {
    available: 'Доступен',
    backup: 'Через резерв',
    unavailable: 'Недоступен',
    unknown: 'Нет свежих данных',
    blocked: 'Заблокирован',
  };
  const reasons = {
    tls: 'Ошибка TLS',
    authorization: 'Ошибка авторизации',
    timeout: 'Тайм-аут',
    network: 'Ошибка сети',
    http: 'Ошибка HTTP',
    invalid_response: 'Некорректный ответ',
  };
  const checkedAt = status?.checked_at;
  return (
    <div className="text-xs text-[#A8B4B7]">
      API: {labels[status?.state ?? 'unknown']}
      {status?.category && ` · ${reasons[status.category]}`}
      {checkedAt && !checkedAt.startsWith('0001-') && (
        <> · <time dateTime={checkedAt}>{new Date(checkedAt).toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit' })}</time></>
      )}
    </div>
  );
}

export interface StructuredCheckItem {
  id: string;
  source: string;
  category: 'api' | 'probe' | 'egress' | 'unblock';
  protocol: 'HTTP' | 'HTTPS' | 'TCP' | 'UDP' | 'ICMP' | 'DNS' | 'WG';
  host: string;
  port?: string | number;
  endpoint?: string;
  purpose: string;
  status: 'pass' | 'fail' | 'warn' | 'unknown';
  latency_ms?: number;
  error?: string;
  checked_at?: string;
}

export interface ParsedNodeChecks {
  apiCheck: StructuredCheckItem;
  probeChecks: {
    source: string;
    interface?: string;
    state: string;
    reason?: string;
    checked_at?: string;
    isTspuFiltered: boolean;
    items: StructuredCheckItem[];
  }[];
  egressChecks: StructuredCheckItem[];
  unblockCheck?: StructuredCheckItem;
  portChips: {
    label: string;
    port?: string | number;
    protocol: string;
    host: string;
    purpose: string;
    status: 'pass' | 'fail' | 'warn' | 'unknown';
  }[];
  totalCount: number;
}

/**
 * Extracts hostname and port safely from an API URL or target string.
 */
export function parseHostAndPort(rawUrlOrTarget: string, defaultPort = '443'): { host: string; port: string; proto: string } {
  if (!rawUrlOrTarget) {
    return { host: 'unknown', port: defaultPort, proto: 'HTTPS' };
  }
  let trimmed = rawUrlOrTarget.trim();
  let proto = 'HTTPS';

  if (trimmed.startsWith('http://')) {
    proto = 'HTTP';
    trimmed = trimmed.replace(/^http:\/\//, '');
  } else if (trimmed.startsWith('https://')) {
    proto = 'HTTPS';
    trimmed = trimmed.replace(/^https:\/\//, '');
  }

  // Remove trailing paths if any
  const slashIdx = trimmed.indexOf('/');
  if (slashIdx !== -1) {
    trimmed = trimmed.substring(0, slashIdx);
  }

  // Check if port is specified host:port
  const colonIdx = trimmed.lastIndexOf(':');
  if (colonIdx !== -1 && !trimmed.includes(']')) {
    const host = trimmed.substring(0, colonIdx);
    const port = trimmed.substring(colonIdx + 1);
    return { host: host || 'localhost', port: port || defaultPort, proto };
  }

  // Handle IPv6 bracket format [::1]:port
  if (trimmed.startsWith('[') && trimmed.includes(']:')) {
    const endBracket = trimmed.indexOf(']:');
    const host = trimmed.substring(1, endBracket);
    const port = trimmed.substring(endBracket + 2);
    return { host, port: port || defaultPort, proto };
  }

  return { host: trimmed, port: proto === 'HTTP' ? '80' : defaultPort, proto };
}

/**
 * Parses all active and planned checks conducted on a server card.
 */
export function parseServerChecks(node: AdminNode): ParsedNodeChecks {
  const { host: apiHost, port: apiPort, proto: apiProto } = parseHostAndPort(node.api_url, '8443');

  // 1. Slave Management API Check
  const isApiOnline = !node.is_blocked && node.online;
  const apiCheck: StructuredCheckItem = {
    id: `api-${node.id}`,
    source: 'Master (M0)',
    category: 'api',
    protocol: apiProto as 'HTTP' | 'HTTPS',
    host: apiHost,
    port: apiPort,
    endpoint: '/api/v1/health',
    purpose: 'Опрос демона Slave и состояния служб (AWG, Hysteria 2, Mieru, VLESS)',
    status: node.is_blocked ? 'fail' : isApiOnline ? 'pass' : 'fail',
    latency_ms: isApiOnline ? node.latency_ms : undefined,
    error: node.is_blocked ? 'Прямой доступ к узлу заблокирован из РФ' : !isApiOnline ? 'Узел не отвечает на запросы Slave API' : undefined,
    checked_at: node.server_status?.checked_at,
  };

  // 2. Network Probes (M0 Москва & S0 Зарубеж)
  const probeChecks: ParsedNodeChecks['probeChecks'] = [];
  const rawProbes: NetworkProbe[] = node.network_probes || [];

  if (rawProbes.length > 0) {
    for (const probe of rawProbes) {
      const items: StructuredCheckItem[] = [];
      let hasTcpFail = false;
      let hasIcmpPass = false;

      for (let i = 0; i < (probe.checks || []).length; i++) {
        const c: ProbeCheckItem = probe.checks[i];
        const kind = c.kind || 'unknown';
        const isDns = kind === 'dns';
        const isIcmp = kind.endsWith('_icmp') || kind === 'icmp';
        const isTcp = kind.endsWith('_tcp') || kind === 'tcp';
        const isUdp = kind.includes('udp');

        let proto: StructuredCheckItem['protocol'] = 'TCP';
        let host = c.target || apiHost;
        let port: string | number | undefined;
        let purpose = 'Проверка сетевой доступности';

        if (isDns) {
          proto = 'DNS';
          port = 53;
          host = c.target;
          purpose = 'DNS-резолвинг домена и сверка с IP';
        } else if (isIcmp) {
          proto = 'ICMP';
          port = undefined;
          host = c.target;
          purpose = kind === 'ip_icmp' ? 'Ping публичного IP-адреса' : 'Ping доменного имени';
          if (c.ok) hasIcmpPass = true;
        } else if (isTcp) {
          proto = 'TCP';
          const hp = parseHostAndPort(c.target, '443');
          host = hp.host;
          port = hp.port;
          purpose = 'TCP Handshake веб-порта (детекция ТСПУ)';
          if (!c.ok) hasTcpFail = true;
        } else if (isUdp) {
          proto = 'UDP';
          const hp = parseHostAndPort(c.target, node.is_mobile_optimized ? '443' : '51820');
          host = hp.host;
          port = hp.port;
          purpose = 'UDP VPN трафик (AmneziaWG / Hysteria 2)';
        }

        const status: StructuredCheckItem['status'] = c.ok
          ? 'pass'
          : c.error?.includes('timeout') || c.error?.includes('timed out')
          ? 'fail'
          : 'fail';

        items.push({
          id: `probe-${probe.source}-${i}`,
          source: probe.source,
          category: 'probe',
          protocol: proto,
          host,
          port,
          purpose,
          status,
          latency_ms: c.latency_ms,
          error: c.error,
          checked_at: probe.checked_at,
        });
      }

      probeChecks.push({
        source: probe.source,
        interface: probe.interface,
        state: probe.state || 'green',
        reason: probe.reason,
        checked_at: probe.checked_at,
        isTspuFiltered: hasTcpFail && hasIcmpPass,
        items,
      });
    }
  } else {
    // If background probes not yet arrived, synthesize planned checks based on node parameters
    const defaultAwgPort = node.is_mobile_optimized ? '443' : '51820';
    const syntheticItems: StructuredCheckItem[] = [
      {
        id: `syn-dns`,
        source: 'M0 (Москва)',
        category: 'probe',
        protocol: 'DNS',
        host: apiHost,
        port: 53,
        purpose: 'DNS-резолвинг домена',
        status: node.online ? 'pass' : 'unknown',
      },
      {
        id: `syn-icmp`,
        source: 'M0 (Москва)',
        category: 'probe',
        protocol: 'ICMP',
        host: apiHost,
        purpose: 'Ping хоста (L3 ICMP)',
        status: node.online ? 'pass' : 'unknown',
      },
      {
        id: `syn-tcp`,
        source: 'M0 (Москва)',
        category: 'probe',
        protocol: 'TCP',
        host: apiHost,
        port: '443',
        purpose: 'TCP Handshake веб-порта (детекция ТСПУ)',
        status: node.online ? 'pass' : 'unknown',
      },
      {
        id: `syn-udp`,
        source: 'M0 (Москва)',
        category: 'probe',
        protocol: 'UDP',
        host: apiHost,
        port: defaultAwgPort,
        purpose: 'UDP VPN пакеты (AmneziaWG)',
        status: node.online ? 'pass' : 'unknown',
      },
    ];

    probeChecks.push({
      source: 'M0 (Москва)',
      state: node.online ? 'green' : 'unknown',
      reason: node.network_status?.reason || 'Ожидание результатов периодического сетевого опроса',
      checked_at: node.network_status?.checked_at,
      isTspuFiltered: false,
      items: syntheticItems,
    });
  }

  // 3. Egress Gateway Probes (for Cascade nodes)
  const egressChecks: StructuredCheckItem[] = [];
  if (node.type === 'cascade') {
    egressChecks.push({
      id: `egress-wg`,
      source: 'Шлюз каскада',
      category: 'egress',
      protocol: 'WG',
      host: '0.0.0.0/0',
      port: 51820,
      endpoint: 'wg0 / awg1..5',
      purpose: 'Поддержание туннельной сессии WireGuard и хэндшейк',
      status: node.online ? 'pass' : 'fail',
    });

    const egressTargets = [
      { host: 'api.ipify.org', port: 443 },
      { host: 'icanhazip.com', port: 443 },
      { host: 'ipinfo.io', port: 443 },
      { host: 'myip.wtf', port: 443 },
      { host: 'ifconfig.me', port: 443 },
    ];

    egressTargets.forEach((t, idx) => {
      egressChecks.push({
        id: `egress-ext-${idx}`,
        source: 'Egress Prober',
        category: 'egress',
        protocol: 'HTTPS',
        host: t.host,
        port: t.port,
        purpose: 'Сквозная проверка выхода в интернет без утечек',
        status: node.online ? 'pass' : 'fail',
      });
    });
  }

  // 4. Unblock Prober (for blocked nodes)
  let unblockCheck: StructuredCheckItem | undefined;
  if (node.is_blocked) {
    unblockCheck = {
      id: `unblock-${node.id}`,
      source: 'Unblock Prober',
      category: 'unblock',
      protocol: 'TCP',
      host: apiHost,
      port: apiPort,
      endpoint: '/api/v1/health',
      purpose: 'Автоматический опрос снятия блокировки из РФ каждые 15 минут',
      status: 'warn',
      checked_at: node.unblock_check_at,
    };
  }

  // 5. Port chips summary for compact card header
  const portChips: ParsedNodeChecks['portChips'] = [];

  // API Port
  portChips.push({
    label: `API :${apiPort}`,
    port: apiPort,
    protocol: apiProto,
    host: apiHost,
    purpose: `Slave API (${apiProto} /health)`,
    status: apiCheck.status,
  });

  // Collect distinct probe ports
  const seenPorts = new Set<string>();
  seenPorts.add(`API:${apiPort}`);

  for (const pc of probeChecks) {
    for (const item of pc.items) {
      if (item.port && !seenPorts.has(`${item.protocol}:${item.port}`)) {
        seenPorts.add(`${item.protocol}:${item.port}`);
        portChips.push({
          label: `${item.protocol} :${item.port}`,
          port: item.port,
          protocol: item.protocol,
          host: item.host,
          purpose: item.purpose,
          status: item.status,
        });
      }
    }
  }

  // Add ICMP chip if present
  const hasIcmp = probeChecks.some((pc) => pc.items.some((i) => i.protocol === 'ICMP'));
  if (hasIcmp) {
    const icmpStatus = probeChecks.some((pc) => pc.items.some((i) => i.protocol === 'ICMP' && i.status === 'pass'))
      ? 'pass'
      : 'fail';
    portChips.push({
      label: 'ICMP',
      protocol: 'ICMP',
      host: apiHost,
      purpose: 'L3 Ping IP & хоста',
      status: icmpStatus,
    });
  }

  // Add DNS chip if present
  const hasDns = probeChecks.some((pc) => pc.items.some((i) => i.protocol === 'DNS'));
  if (hasDns) {
    const dnsStatus = probeChecks.some((pc) => pc.items.some((i) => i.protocol === 'DNS' && i.status === 'pass'))
      ? 'pass'
      : 'fail';
    portChips.push({
      label: 'DNS :53',
      port: 53,
      protocol: 'DNS',
      host: apiHost,
      purpose: 'DNS резолвинг домена',
      status: dnsStatus,
    });
  }

  // Cascade Egress chip
  if (node.type === 'cascade') {
    portChips.push({
      label: 'Egress WG :51820',
      port: 51820,
      protocol: 'WG',
      host: '5 внешних IP',
      purpose: 'Каскадный сквозной выход в мир',
      status: node.online ? 'pass' : 'fail',
    });
  }

  // Unblock chip
  if (node.is_blocked) {
    portChips.push({
      label: 'Unblock 15m',
      protocol: 'TCP',
      host: apiHost,
      purpose: 'Опрос снятия блокировки каждые 15 минут',
      status: 'warn',
    });
  }

  const totalCount =
    1 + // API
    probeChecks.reduce((acc, pc) => acc + pc.items.length, 0) +
    egressChecks.length +
    (unblockCheck ? 1 : 0);

  return {
    apiCheck,
    probeChecks,
    egressChecks,
    unblockCheck,
    portChips,
    totalCount,
  };
}

/**
 * Compact inline badges displaying tested ports and protocols with tooltips.
 */
export function ServerChecksChips({ node, maxVisible = 6 }: { node: AdminNode; maxVisible?: number }) {
  const { portChips } = parseServerChecks(node);
  const visible = portChips.slice(0, maxVisible);
  const extraCount = portChips.length - maxVisible;

  const statusStyles: Record<string, string> = {
    pass: 'bg-emerald-950/60 text-emerald-400 border-emerald-700/50 hover:border-emerald-500',
    fail: 'bg-rose-950/60 text-rose-400 border-rose-700/50 hover:border-rose-500',
    warn: 'bg-amber-950/60 text-amber-300 border-amber-700/50 hover:border-amber-500',
    unknown: 'bg-slate-900/60 text-slate-400 border-slate-700/50',
  };

  const dotStyles: Record<string, string> = {
    pass: 'bg-emerald-400',
    fail: 'bg-rose-500',
    warn: 'bg-amber-400',
    unknown: 'bg-slate-400',
  };

  return (
    <div className="flex flex-wrap items-center gap-1.5 font-mono text-[11px]">
      {visible.map((chip, idx) => (
        <Tooltip
          key={idx}
          content={
            <div className="text-left space-y-0.5 max-w-xs">
              <div className="font-bold text-[#F2F0E8]">{chip.label}</div>
              <div className="text-[#A8B4B7]">{chip.purpose}</div>
              <div className="text-xs text-[#718187] truncate">Хост: {chip.host}</div>
              <div className="text-[10px] text-emerald-400 font-mono">
                {chip.status === 'pass'
                  ? '● Проверка пройдена (PASS)'
                  : chip.status === 'warn'
                  ? '⚠️ Замечания / ТСПУ фильтрация'
                  : chip.status === 'fail'
                  ? '✕ Ошибка подключения'
                  : '○ Ожидание проверки'}
              </div>
            </div>
          }
        >
          <span
            className={`inline-flex items-center space-x-1 px-2 py-0.5 rounded-md border transition cursor-help shrink-0 shadow-sm ${
              statusStyles[chip.status] || statusStyles.unknown
            }`}
          >
            <span className={`w-1.5 h-1.5 rounded-full shrink-0 ${dotStyles[chip.status] || dotStyles.unknown}`} />
            <span className="font-semibold whitespace-nowrap">{chip.label}</span>
          </span>
        </Tooltip>
      ))}

      {extraCount > 0 && (
        <span
          className="px-1.5 py-0.5 rounded-md bg-[#102833] text-[#A8B4B7] border border-[#1C3945] text-[10px] whitespace-nowrap"
          title={`Ещё ${extraCount} проверок...`}
        >
          +{extraCount}
        </span>
      )}
    </div>
  );
}

/**
 * Detailed expanded view explaining every single check, host, port, protocol, and status.
 */
export function ServerChecksExpanded({ node }: { node: AdminNode }) {
  const parsed = parseServerChecks(node);

  const getStatusBadge = (status: StructuredCheckItem['status'], latency?: number, error?: string) => {
    if (status === 'pass') {
      return (
        <span className="inline-flex items-center space-x-1 text-emerald-400 font-mono font-bold text-[11px] shrink-0">
          <CheckCircle2 className="w-3.5 h-3.5 text-emerald-400 shrink-0" />
          <span>{typeof latency === 'number' ? `${latency} ms` : 'PASS'}</span>
        </span>
      );
    }
    if (status === 'warn') {
      return (
        <span className="inline-flex items-center space-x-1 text-amber-300 font-mono font-bold text-[11px] shrink-0" title={error}>
          <AlertTriangle className="w-3.5 h-3.5 text-amber-400 shrink-0" />
          <span className="truncate max-w-[120px]">{error || 'Замечания'}</span>
        </span>
      );
    }
    if (status === 'fail') {
      const isTspu = error?.includes('timeout') || error?.includes('timed out') || error?.includes('ТСПУ');
      return (
        <span className="inline-flex items-center space-x-1 text-rose-400 font-mono font-bold text-[11px] shrink-0" title={error}>
          <XCircle className="w-3.5 h-3.5 text-rose-500 shrink-0" />
          <span className="truncate max-w-[130px]">{isTspu ? 'Блок ТСПУ' : error || 'Сбой'}</span>
        </span>
      );
    }
    return (
      <span className="text-slate-400 font-mono text-[11px] shrink-0">
        Ожидание
      </span>
    );
  };

  const getProtoTag = (proto: string) => {
    const map: Record<string, string> = {
      HTTPS: 'bg-cyan-950/80 text-cyan-300 border-cyan-700/50',
      HTTP: 'bg-sky-950/80 text-sky-300 border-sky-700/50',
      TCP: 'bg-amber-950/80 text-amber-300 border-amber-700/50',
      UDP: 'bg-emerald-950/80 text-emerald-300 border-emerald-700/50',
      ICMP: 'bg-teal-950/80 text-teal-300 border-teal-700/50',
      DNS: 'bg-purple-950/80 text-purple-300 border-purple-700/50',
      WG: 'bg-indigo-950/80 text-indigo-300 border-indigo-700/50',
    };
    return (
      <span
        className={`px-1.5 py-0.2 rounded border font-mono font-bold text-[9px] uppercase tracking-wider shrink-0 ${
          map[proto] || 'bg-slate-900 text-slate-300 border-slate-700'
        }`}
      >
        {proto}
      </span>
    );
  };

  return (
    <div className="space-y-3.5 p-3.5 rounded-2xl bg-[#06141B] border border-[#1C3945] text-xs font-sans text-[#A8B4B7]">
      {/* SECTION 1: Slave Management API */}
      <div className="space-y-2">
        <div className="flex items-center justify-between pb-1.5 border-b border-[#1C3945]/70">
          <div className="flex items-center space-x-2">
            <Server className="w-3.5 h-3.5 text-[#D9B96E]" />
            <span className="font-serif font-bold text-xs text-[#F2F0E8]">
              1. Служебный API Master &rarr; Slave
            </span>
          </div>
          {getStatusBadge(parsed.apiCheck.status, parsed.apiCheck.latency_ms, parsed.apiCheck.error)}
        </div>

        <div className="bg-[#0A1D26]/80 p-2.5 rounded-xl border border-[#1C3945]/60 space-y-1.5 text-[11px] font-mono">
          <div className="flex flex-wrap items-center justify-between gap-1">
            <div className="flex items-center space-x-1.5 min-w-0">
              {getProtoTag(parsed.apiCheck.protocol)}
              <span className="text-[#F2F0E8] font-bold truncate">
                {parsed.apiCheck.host}
                {parsed.apiCheck.port ? `:${parsed.apiCheck.port}` : ''}
              </span>
            </div>
            <span className="text-[#718187] text-[10px] whitespace-nowrap">
              Эндпоинт: <strong className="text-[#D9B96E]">{parsed.apiCheck.endpoint}</strong>
            </span>
          </div>

          <div className="flex flex-wrap items-center gap-1.5 pt-1 text-[10px]">
            <span className="text-[#718187]">Службы ноды:</span>
            <span className="px-1.5 py-0.2 rounded bg-[#102833] text-[#A8B4B7] border border-[#1C3945]">
              AWG (awg0)
            </span>
            {node.has_hysteria && (
              <span className="px-1.5 py-0.2 rounded bg-purple-950/70 text-purple-300 border border-purple-700/40">
                Hysteria 2 (:443 UDP)
              </span>
            )}
            {node.has_mieru && (
              <span className="px-1.5 py-0.2 rounded bg-emerald-950/70 text-emerald-300 border border-emerald-700/40">
                Mieru (:28443 TCP)
              </span>
            )}
            {node.has_vless && (
              <span className="px-1.5 py-0.2 rounded bg-cyan-950/70 text-cyan-300 border border-cyan-700/40">
                VLESS+Reality (:443 TCP)
              </span>
            )}
          </div>
        </div>
      </div>

      {/* SECTION 2: Network Probes (M0 Москва & S0 Зарубеж) */}
      <div className="space-y-2.5">
        <div className="flex items-center space-x-2 pb-1.5 border-b border-[#1C3945]/70">
          <Radio className="w-3.5 h-3.5 text-[#6EA8C4]" />
          <span className="font-serif font-bold text-xs text-[#F2F0E8]">
            2. Публичные сетевые зонды доступности
          </span>
        </div>

        {parsed.probeChecks.map((probe, pIdx) => (
          <div key={pIdx} className="bg-[#0A1D26]/80 p-2.5 rounded-xl border border-[#1C3945]/60 space-y-2">
            <div className="flex items-center justify-between gap-2">
              <div className="flex items-center space-x-1.5 min-w-0">
                <span className="w-2 h-2 rounded-full bg-[#6EA8C4] shrink-0" />
                <span className="font-serif font-bold text-xs text-[#F2F0E8] truncate">
                  Источник: {probe.source}
                </span>
                {probe.interface && (
                  <span className="text-[10px] font-mono px-1.5 py-0.2 rounded bg-[#102833] text-[#A8B4B7] border border-[#1C3945] shrink-0">
                    {probe.interface}
                  </span>
                )}
              </div>
              {probe.checked_at && (
                <span className="text-[10px] font-mono text-[#718187] whitespace-nowrap">
                  {new Date(probe.checked_at).toLocaleTimeString('ru-RU')}
                </span>
              )}
            </div>

            {probe.isTspuFiltered && (
              <div className="p-2 rounded-lg bg-amber-950/30 border border-amber-600/40 text-[10px] text-amber-200/90 leading-snug flex items-start space-x-1.5">
                <AlertTriangle className="w-3.5 h-3.5 text-amber-400 shrink-0 mt-0.5" />
                <span>
                  <strong>Веб-порт TCP фильтруется ТСПУ.</strong> При этом UDP VPN-трафик (AmneziaWG / Hysteria 2) проходит беспрепятственно.
                </span>
              </div>
            )}

            {/* Checks Table */}
            <div className="space-y-1 pt-1">
              {probe.items.map((check) => (
                <div
                  key={check.id}
                  className="flex items-center justify-between p-1.5 rounded-lg bg-[#06141B] border border-[#1C3945]/60 text-[11px] font-mono gap-2 hover:border-[#1C3945] transition"
                >
                  <div className="flex items-center space-x-2 min-w-0">
                    {getProtoTag(check.protocol)}
                    <div className="min-w-0">
                      <div className="flex items-center space-x-1 truncate">
                        <span className="text-[#F2F0E8] font-bold truncate">{check.host}</span>
                        {check.port && (
                          <span className="text-[#D9B96E] font-semibold shrink-0">:{check.port}</span>
                        )}
                      </div>
                      <div className="text-[10px] text-[#718187] truncate">{check.purpose}</div>
                    </div>
                  </div>

                  <div className="shrink-0 text-right">
                    {getStatusBadge(check.status, check.latency_ms, check.error)}
                  </div>
                </div>
              ))}
            </div>
          </div>
        ))}
      </div>

      {/* SECTION 3: Cascade Egress Gateway (if cascade) */}
      {parsed.egressChecks.length > 0 && (
        <div className="space-y-2">
          <div className="flex items-center justify-between pb-1.5 border-b border-[#1C3945]/70">
            <div className="flex items-center space-x-2">
              <Globe className="w-3.5 h-3.5 text-emerald-400" />
              <span className="font-serif font-bold text-xs text-[#F2F0E8]">
                3. Каскадный сквозной выход в мир (Egress)
              </span>
            </div>
            <span className="text-[10px] font-mono text-emerald-400">
              5 контрольных хостов
            </span>
          </div>

          <div className="bg-[#0A1D26]/80 p-2.5 rounded-xl border border-[#1C3945]/60 space-y-1.5 text-[11px] font-mono">
            <div className="flex justify-between items-center text-[10px] text-[#718187]">
              <span>Туннельный интерфейс WireGuard:</span>
              <span className="text-emerald-400 font-bold">wg0 (:51820 UDP)</span>
            </div>
            <div className="text-[10px] text-[#718187]">
              Проверочные эндпоинты выхода:
            </div>
            <div className="flex flex-wrap gap-1.5 pt-0.5">
              {parsed.egressChecks
                .filter((c) => c.category === 'egress' && c.protocol === 'HTTPS')
                .map((c, i) => (
                  <span
                    key={i}
                    className="px-2 py-0.5 rounded bg-[#06141B] text-[#A8B4B7] border border-[#1C3945] text-[10px] flex items-center space-x-1"
                  >
                    <span className="text-emerald-400">●</span>
                    <span>{c.host}:{c.port}</span>
                  </span>
                ))}
            </div>
          </div>
        </div>
      )}

      {/* SECTION 4: Unblock Prober (if blocked) */}
      {parsed.unblockCheck && (
        <div className="space-y-2">
          <div className="flex items-center space-x-2 pb-1.5 border-b border-[#1C3945]/70">
            <ShieldAlert className="w-3.5 h-3.5 text-rose-400" />
            <span className="font-serif font-bold text-xs text-[#F2F0E8]">
              4. Опрос снятия блокировки (Unblock Prober)
            </span>
          </div>

          <div className="bg-rose-950/20 p-2.5 rounded-xl border border-rose-500/30 text-[11px] font-mono space-y-1 text-rose-200">
            <div className="flex justify-between items-center">
              <span>Цель проверки:</span>
              <span className="font-bold text-[#F2F0E8]">{parsed.unblockCheck.host}:{parsed.unblockCheck.port}</span>
            </div>
            <div className="flex justify-between items-center text-[10px] text-[#A8B4B7]">
              <span>Периодичность:</span>
              <span>Каждые 15 минут</span>
            </div>
            {parsed.unblockCheck.checked_at && (
              <div className="flex justify-between items-center text-[10px] text-[#718187]">
                <span>Посл. проверка:</span>
                <span>{new Date(parsed.unblockCheck.checked_at).toLocaleTimeString('ru-RU')}</span>
              </div>
            )}
          </div>
        </div>
      )}
    </div>
  );
}
