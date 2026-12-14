export const vlessRecommendations = {
  config: 'Проверьте конфигурацию VLESS и состояние службы Xray.',
  gate_unavailable: 'Проверьте доступность локального Server Gate API.',
  gate_token: 'Проверьте токен Server Gate и права Slave на его чтение.',
  gate_capabilities: 'Проверьте, поддерживает ли Server Gate управление VLESS-клиентами.',
  listener: 'Проверьте, какой конфиг загрузил Xray и слушает ли он порт VLESS.',
  slave_health: 'Проверьте маршрут к Slave и ответ /health.',
  xray_version_incompatible: 'Сверьте версию Xray с матрицей совместимости клиентских ядер.',
  reality_target_incompatible: 'Сверьте REALITY target и SNI с проверенной конфигурацией.',
};

export type VlessReason = keyof typeof vlessRecommendations;

export class VlessUnavailableError extends Error {
  reason: VlessReason;

  constructor(reason: unknown) {
    super('VLESS недоступен на ноде. Выберите другой сервер или обратитесь к администратору.');
    this.reason = typeof reason === 'string' && Object.prototype.hasOwnProperty.call(vlessRecommendations, reason)
      ? reason as VlessReason
      : 'slave_health';
  }
}
