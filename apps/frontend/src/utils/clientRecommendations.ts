import { ProtocolType } from '../types';

export type DetectedOS = 'ios' | 'android' | 'macos' | 'windows' | 'linux';

export interface AppRecommendation {
  id: string;
  name: string;
  badge: string;
  badgeColor: string;
  isPrimary: boolean;
  description: string;
  appStoreUrl?: string;
  googlePlayUrl?: string;
  websiteUrl?: string;
  supportsDeepLink: boolean;
}

export function detectUserOS(): DetectedOS {
  if (typeof window === 'undefined') return 'windows';
  const ua = navigator.userAgent || '';
  if (/iPad|iPhone|iPod/.test(ua)) return 'ios';
  if (/Android/.test(ua)) return 'android';
  if (/Macintosh|Mac OS X/.test(ua)) return 'macos';
  if (/Windows/.test(ua)) return 'windows';
  if (/Linux/.test(ua)) return 'linux';
  return 'windows';
}

export function getOSDisplayName(os: DetectedOS): string {
  switch (os) {
    case 'ios':
      return 'iPhone / iPad (iOS)';
    case 'android':
      return 'Android';
    case 'macos':
      return 'macOS (Mac)';
    case 'windows':
      return 'Windows';
    case 'linux':
      return 'Linux';
    default:
      return 'Устройство';
  }
}

export function getRecommendedApps(protocol: ProtocolType, os: DetectedOS): AppRecommendation[] {
  // Protocol: Hysteria 2 or VLESS+Reality
  if (protocol === 'hysteria2' || protocol === 'vless') {
    switch (os) {
      case 'ios':
        return [
          {
            id: 'happ',
            name: 'Happ Proxy',
            badge: 'Рекомендуется (В 1 клик)',
            badgeColor: 'bg-emerald-950/80 text-emerald-300 border-emerald-500/40',
            isPrimary: true,
            description: 'Бесплатный, быстрый клиент с автоматическим импортом в 1 клик и встроенными правилами обхода.',
            appStoreUrl: 'https://apps.apple.com/app/happ-proxy-utility/id6504287215',
            supportsDeepLink: true,
          },
          {
            id: 'shadowrocket',
            name: 'Shadowrocket',
            badge: 'Универсальный',
            badgeColor: 'bg-purple-950/80 text-purple-300 border-purple-500/40',
            isPrimary: false,
            description: 'Швейцарский нож для iOS: поддерживает Hysteria 2, VLESS, AmneziaWG (с PSK) и раздельное туннелирование.',
            appStoreUrl: 'https://apps.apple.com/app/shadowrocket/id932747118',
            supportsDeepLink: true,
          },
          {
            id: 'singbox',
            name: 'Sing-box',
            badge: 'Open Source',
            badgeColor: 'bg-sky-950/80 text-sky-300 border-sky-500/40',
            isPrimary: false,
            description: 'Современное открытое ядро с поддержкой всех передовых протоколов.',
            appStoreUrl: 'https://apps.apple.com/app/sing-box/id6451272673',
            supportsDeepLink: true,
          },
        ];

      case 'android':
        return [
          {
            id: 'happ',
            name: 'Happ Proxy',
            badge: 'Рекомендуется (В 1 клик)',
            badgeColor: 'bg-emerald-950/80 text-emerald-300 border-emerald-500/40',
            isPrimary: true,
            description: 'Современный клиент с мгновенным импортом по кнопке «Подключить в 1 клик».',
            googlePlayUrl: 'https://play.google.com/store/apps/details?id=com.happproxy.app',
            supportsDeepLink: true,
          },
          {
            id: 'v2rayng',
            name: 'v2rayNG',
            badge: 'Классика',
            badgeColor: 'bg-purple-950/80 text-purple-300 border-purple-500/40',
            isPrimary: false,
            description: 'Популярный клиент с поддержкой VLESS+Reality и Hysteria 2 через Xray/Sing-box core.',
            googlePlayUrl: 'https://play.google.com/store/apps/details?id=com.v2ray.ang',
            supportsDeepLink: true,
          },
          {
            id: 'nekobox',
            name: 'NekoBox',
            badge: 'Open Source',
            badgeColor: 'bg-sky-950/80 text-sky-300 border-sky-500/40',
            isPrimary: false,
            description: 'Мощный клиент на Sing-box с поддержкой Hysteria 2, VLESS и Mieru.',
            websiteUrl: 'https://github.com/MatsuriDayo/NekoBoxForAndroid/releases',
            supportsDeepLink: true,
          },
        ];

      case 'macos':
        return [
          {
            id: 'happ-mac',
            name: 'Happ Desktop / Sing-box',
            badge: 'Рекомендуется',
            badgeColor: 'bg-emerald-950/80 text-emerald-300 border-emerald-500/40',
            isPrimary: true,
            description: 'Удобное графическое приложение с импортом ссылки в 1 клик для macOS (Apple Silicon и Intel).',
            websiteUrl: 'https://github.com/SagerNet/sing-box/releases',
            supportsDeepLink: true,
          },
          {
            id: 'v2rayxs',
            name: 'V2RayXS / NekoBox',
            badge: 'Альтернатива',
            badgeColor: 'bg-[#102833] text-[#D9B96E] border-[#D9B96E]/40',
            isPrimary: false,
            description: 'Полнофункциональный GUI-клиент для прямого управления маршрутами.',
            websiteUrl: 'https://github.com/yanue/V2rayU/releases',
            supportsDeepLink: true,
          },
        ];

      case 'windows':
      default:
        return [
          {
            id: 'happ-win',
            name: 'Happ Desktop / v2rayN',
            badge: 'Рекомендуется',
            badgeColor: 'bg-emerald-950/80 text-emerald-300 border-emerald-500/40',
            isPrimary: true,
            description: 'Быстрый клиент для Windows с поддержкой Hysteria 2, VLESS+Reality и системного прокси.',
            websiteUrl: 'https://github.com/2dust/v2rayN/releases',
            supportsDeepLink: true,
          },
          {
            id: 'nekoray',
            name: 'NekoRay / NekoBox',
            badge: 'Open Source',
            badgeColor: 'bg-sky-950/80 text-sky-300 border-sky-500/40',
            isPrimary: false,
            description: 'Современный клиент на базе Sing-box ядра с поддержкой TUN режима.',
            websiteUrl: 'https://github.com/MatsuriDayo/nekoray/releases',
            supportsDeepLink: true,
          },
        ];
    }
  }

  // Protocol: Mieru
  if (protocol === 'mieru') {
    switch (os) {
      case 'android':
        return [
          {
            id: 'nekobox',
            name: 'NekoBox for Android',
            badge: 'Рекомендуется',
            badgeColor: 'bg-emerald-950/80 text-emerald-300 border-emerald-500/40',
            isPrimary: true,
            description: 'Поддерживает протокол Mieru и прямое сканирование QR-кода.',
            websiteUrl: 'https://github.com/MatsuriDayo/NekoBoxForAndroid/releases',
            supportsDeepLink: true,
          },
          {
            id: 'mieru-android',
            name: 'Mieru Official',
            badge: 'Официальный',
            badgeColor: 'bg-[#102833] text-[#D9B96E] border-[#D9B96E]/40',
            isPrimary: false,
            description: 'Официальное приложение Mieru для Android.',
            websiteUrl: 'https://github.com/enfein/mieru/releases',
            supportsDeepLink: false,
          },
        ];
      case 'ios':
        return [
          {
            id: 'singbox',
            name: 'Sing-box',
            badge: 'Рекомендуется',
            badgeColor: 'bg-emerald-950/80 text-emerald-300 border-emerald-500/40',
            isPrimary: true,
            description: 'Универсальное приложение для iOS с поддержкой Mieru и Reality.',
            appStoreUrl: 'https://apps.apple.com/app/sing-box/id6451272673',
            supportsDeepLink: true,
          },
        ];
      default:
        return [
          {
            id: 'mieru-desktop',
            name: 'Mieru GUI / NekoRay',
            badge: 'Рекомендуется',
            badgeColor: 'bg-emerald-950/80 text-emerald-300 border-emerald-500/40',
            isPrimary: true,
            description: 'Клиент Mieru с авто-маршрутизацией для десктопных систем.',
            websiteUrl: 'https://github.com/enfein/mieru/releases',
            supportsDeepLink: false,
          },
        ];
    }
  }

  // Default: AmneziaWG
  switch (os) {
    case 'ios':
      return [
        {
          id: 'amneziawg-ios',
          name: 'AmneziaWG',
          badge: 'Рекомендуется',
          badgeColor: 'bg-emerald-950/80 text-emerald-300 border-emerald-500/40',
          isPrimary: true,
          description: 'Официальное приложение с поддержкой обфускации заголовков AmneziaWG. Импорт через «Поделиться» или сканирование QR.',
          appStoreUrl: 'https://apps.apple.com/app/amneziawg/id6478942364',
          supportsDeepLink: false,
        },
        {
          id: 'shadowrocket-ios',
          name: 'Shadowrocket',
          badge: 'С опцией PSK',
          badgeColor: 'bg-purple-950/80 text-purple-300 border-purple-500/40',
          isPrimary: false,
          description: 'Импортирует конфигурацию AWG при включенной опции совместимости (PSK).',
          appStoreUrl: 'https://apps.apple.com/app/shadowrocket/id932747118',
          supportsDeepLink: true,
        },
      ];

    case 'android':
      return [
        {
          id: 'amneziawg-android',
          name: 'AmneziaWG for Android',
          badge: 'Рекомендуется',
          badgeColor: 'bg-emerald-950/80 text-emerald-300 border-emerald-500/40',
          isPrimary: true,
          description: 'Официальное приложение AmneziaWG. Импортирует скачанный файл .conf или открывает через меню «Поделиться».',
          googlePlayUrl: 'https://play.google.com/store/apps/details?id=org.amnezia.awg',
          websiteUrl: 'https://github.com/amnezia-vpn/amneziawg-android/releases',
          supportsDeepLink: false,
        },
      ];

    case 'macos':
      return [
        {
          id: 'amneziawg-mac',
          name: 'AmneziaWG for macOS',
          badge: 'Рекомендуется',
          badgeColor: 'bg-emerald-950/80 text-emerald-300 border-emerald-500/40',
          isPrimary: true,
          description: 'Нативный клиент AmneziaWG для macOS. Импорт файла .conf за пару кликов.',
          websiteUrl: 'https://github.com/amnezia-vpn/amneziawg-apple/releases',
          supportsDeepLink: false,
        },
      ];

    case 'windows':
    default:
      return [
        {
          id: 'amneziawg-win',
          name: 'AmneziaWG for Windows',
          badge: 'Рекомендуется',
          badgeColor: 'bg-emerald-950/80 text-emerald-300 border-emerald-500/40',
          isPrimary: true,
          description: 'Официальный Windows-клиент AmneziaWG с интеграцией в панель задач и TUN-драйвером.',
          websiteUrl: 'https://github.com/amnezia-vpn/amneziawg-windows/releases',
          supportsDeepLink: false,
        },
      ];
  }
}

export function getConnectionInstructions(protocol: ProtocolType, os: DetectedOS): string[] {
  if (protocol === 'hysteria2' || protocol === 'vless') {
    if (os === 'ios') {
      return [
        'Установите бесплатный Happ Proxy (или Shadowrocket) из App Store.',
        'Нажмите «Подключить в 1 клик» — профиль откроется в приложении.',
        'В приложении переведите переключатель в положение ВКЛ.',
      ];
    }
    if (os === 'android') {
      return [
        'Установите Happ Proxy или v2rayNG из Google Play / GitHub.',
        'Нажмите «Подключить в 1 клик» (или скопируйте ссылку).',
        'Подтвердите добавление профиля и запустите VPN.',
      ];
    }
    return [
      'Установите Happ Desktop, v2rayN или NekoBox.',
      'Нажмите «Подключить в 1 клик» или скопируйте ссылку в буфер обмена.',
      'Импортируйте профиль и включите системный прокси / TUN режим.',
    ];
  }

  if (protocol === 'mieru') {
    return [
      'Установите NekoBox или Sing-box.',
      'Скопируйте ссылку подключения или отсканируйте QR-код.',
      'Активируйте профиль в приложении.',
    ];
  }

  // AWG
  if (os === 'ios') {
    return [
      'Установите приложение AmneziaWG из App Store.',
      'Нажмите «Импортировать в AmneziaWG» (через меню «Поделиться») или скачайте файл .conf.',
      'В приложении AmneziaWG активируйте туннель.',
    ];
  }
  if (os === 'android') {
    return [
      'Установите приложение AmneziaWG из Google Play.',
      'Нажмите «Скачать файл .conf» или передайте через «Поделиться».',
      'В AmneziaWG нажмите «+» → «Импорт из файла» и включите соединение.',
    ];
  }
  return [
    'Установите клиент AmneziaWG для вашего компьютера.',
    'Скачайте файл .conf и импортируйте его в клиент.',
    'Нажмите кнопку «Подключить».',
  ];
}
