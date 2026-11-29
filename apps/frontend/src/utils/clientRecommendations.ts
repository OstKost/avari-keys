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

export const AVARI_GATE_APP: AppRecommendation = {
  id: 'avari-gate',
  name: 'Avari Gate',
  badge: '⭐ Фирменный клиент',
  badgeColor: 'bg-[#102833] text-[#F0D48D] border border-[#D9B96E]/50',
  isPrimary: true,
  description: 'Официальный клиент нашей сети. Поддержка всех протоколов (AmneziaWG, Hysteria 2, Mieru, VLESS) и импорт профиля в 1 клик.',
  websiteUrl: 'https://ostkost.github.io/avari-gate/',
  supportsDeepLink: true,
};

export const AVARI_GATE_IOS_DEV_APP: AppRecommendation = {
  id: 'avari-gate-ios',
  name: 'Avari Gate for iOS',
  badge: 'Скоро (В разработке)',
  badgeColor: 'bg-purple-950/80 text-purple-300 border-purple-500/40',
  isPrimary: false,
  description: 'Фирменный клиент для iOS находится в активной разработке. Пока используйте проверенные приложения ниже.',
  websiteUrl: 'https://ostkost.github.io/avari-gate/',
  supportsDeepLink: false,
};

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
          AVARI_GATE_IOS_DEV_APP,
        ];

      case 'android':
        return [
          {
            ...AVARI_GATE_APP,
            isPrimary: true,
          },
          {
            id: 'happ',
            name: 'Happ Proxy',
            badge: 'Рекомендуется (Google Play)',
            badgeColor: 'bg-emerald-950/80 text-emerald-300 border-emerald-500/40',
            isPrimary: false,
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
            ...AVARI_GATE_APP,
            isPrimary: true,
          },
          {
            id: 'happ-mac',
            name: 'Happ Desktop / Sing-box',
            badge: 'Альтернатива',
            badgeColor: 'bg-emerald-950/80 text-emerald-300 border-emerald-500/40',
            isPrimary: false,
            description: 'Удобное графическое приложение с импортом ссылки в 1 клик для macOS (Apple Silicon и Intel).',
            websiteUrl: 'https://github.com/SagerNet/sing-box/releases',
            supportsDeepLink: true,
          },
          {
            id: 'v2rayxs',
            name: 'V2RayXS / NekoBox',
            badge: 'Open Source',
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
            ...AVARI_GATE_APP,
            isPrimary: true,
          },
          {
            id: 'happ-win',
            name: 'Happ Desktop / v2rayN',
            badge: 'Альтернатива',
            badgeColor: 'bg-emerald-950/80 text-emerald-300 border-emerald-500/40',
            isPrimary: false,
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
            ...AVARI_GATE_APP,
            isPrimary: true,
          },
          {
            id: 'nekobox',
            name: 'NekoBox for Android',
            badge: 'Альтернатива',
            badgeColor: 'bg-emerald-950/80 text-emerald-300 border-emerald-500/40',
            isPrimary: false,
            description: 'Поддерживает протокол Mieru и прямое сканирование QR-кода.',
            websiteUrl: 'https://github.com/MatsuriDayo/NekoBoxForAndroid/releases',
            supportsDeepLink: true,
          },
          {
            id: 'mieru-android',
            name: 'Mieru Official',
            badge: 'Официальный core',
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
            badge: 'Рекомендуется (App Store)',
            badgeColor: 'bg-emerald-950/80 text-emerald-300 border-emerald-500/40',
            isPrimary: true,
            description: 'Универсальное приложение для iOS с поддержкой Mieru и Reality.',
            appStoreUrl: 'https://apps.apple.com/app/sing-box/id6451272673',
            supportsDeepLink: true,
          },
          AVARI_GATE_IOS_DEV_APP,
        ];
      default:
        return [
          {
            ...AVARI_GATE_APP,
            isPrimary: true,
          },
          {
            id: 'mieru-desktop',
            name: 'Mieru GUI / NekoRay',
            badge: 'Альтернатива',
            badgeColor: 'bg-emerald-950/80 text-emerald-300 border-emerald-500/40',
            isPrimary: false,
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
          badge: 'Рекомендуется (App Store)',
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
        AVARI_GATE_IOS_DEV_APP,
      ];

    case 'android':
      return [
        {
          ...AVARI_GATE_APP,
          isPrimary: true,
        },
        {
          id: 'amneziawg-android',
          name: 'AmneziaWG for Android',
          badge: 'Классика',
          badgeColor: 'bg-emerald-950/80 text-emerald-300 border-emerald-500/40',
          isPrimary: false,
          description: 'Официальное приложение AmneziaWG. Импортирует скачанный файл .conf или открывает через меню «Поделиться».',
          googlePlayUrl: 'https://play.google.com/store/apps/details?id=org.amnezia.awg',
          websiteUrl: 'https://github.com/amnezia-vpn/amneziawg-android/releases',
          supportsDeepLink: false,
        },
      ];

    case 'macos':
      return [
        {
          ...AVARI_GATE_APP,
          isPrimary: true,
        },
        {
          id: 'amneziawg-mac',
          name: 'AmneziaWG for macOS',
          badge: 'Классика',
          badgeColor: 'bg-emerald-950/80 text-emerald-300 border-emerald-500/40',
          isPrimary: false,
          description: 'Нативный клиент AmneziaWG для macOS. Импорт файла .conf за пару кликов.',
          websiteUrl: 'https://github.com/amnezia-vpn/amneziawg-apple/releases',
          supportsDeepLink: false,
        },
      ];

    case 'windows':
    default:
      return [
        {
          ...AVARI_GATE_APP,
          isPrimary: true,
        },
        {
          id: 'amneziawg-win',
          name: 'AmneziaWG for Windows',
          badge: 'Классика',
          badgeColor: 'bg-emerald-950/80 text-emerald-300 border-emerald-500/40',
          isPrimary: false,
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
        'Установите Avari Gate (или Happ Proxy / v2rayNG).',
        'Нажмите «Подключить в 1 клик» (или скопируйте ссылку).',
        'Подтвердите добавление профиля и запустите VPN.',
      ];
    }
    return [
      'Установите Avari Gate (или Happ Desktop / v2rayN / NekoBox).',
      'Нажмите «Подключить в 1 клик» или скопируйте ссылку в буфер обмена.',
      'Импортируйте профиль и включите системный прокси / TUN режим.',
    ];
  }

  if (protocol === 'mieru') {
    return [
      'Установите официальный клиент Avari Gate (или NekoBox / Sing-box).',
      'Скопируйте ссылку подключения или отсканируйте QR-код.',
      'Активируйте профиль в приложении.',
    ];
  }

  // AWG
  if (os === 'ios') {
    return [
      'Установите приложение AmneziaWG (или Shadowrocket) из App Store.',
      'Нажмите «Импортировать в AmneziaWG» (через меню «Поделиться») или скачайте файл .conf.',
      'В приложении активируйте туннель.',
    ];
  }
  if (os === 'android') {
    return [
      'Установите клиент Avari Gate или AmneziaWG из Google Play.',
      'Нажмите «Скачать файл .conf» или передайте через «Поделиться».',
      'В приложении нажмите «+» → «Импорт из файла» и включите соединение.',
    ];
  }
  return [
    'Установите клиент Avari Gate или AmneziaWG для вашего компьютера.',
    'Скачайте файл .conf и импортируйте его в клиент.',
    'Нажмите кнопку «Подключить».',
  ];
}
