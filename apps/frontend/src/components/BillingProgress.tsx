import { BillingStatus } from '../types';

export function BillingProgress({ collection }: { collection: BillingStatus['collection'] }) {
  const { month, collected, target } = collection;
  const percent = target > 0 ? Math.min(100, Math.max(0, collected / target * 100)) : 0;
  const amount = (value: number) => value.toLocaleString('ru-RU', { maximumFractionDigits: 2 });
  return (
    <section className="bg-[#0D222C]/90 border border-[#1C3945] rounded-3xl p-5 space-y-3" aria-label="Общий сбор за месяц">
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <h3 className="font-serif text-lg font-bold text-[#F2F0E8]">Общий сбор за {month}</h3>
        <span className="text-sm font-mono text-[#F0D48D]">{amount(collected)} ₽ {target > 0 ? `из ${amount(target)} ₽` : '· цель не задана'}</span>
      </div>
      <div className="h-3 overflow-hidden rounded-full bg-[#06141B]" role="progressbar" aria-label="Прогресс сбора" aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.round(percent)}>
        <div className="h-full rounded-full bg-gradient-to-r from-[#A98A48] to-[#F0D48D] transition-all" style={{ width: `${percent}%` }} />
      </div>
      <p className="text-xs text-[#A8B4B7]">Учитываются подтверждённые взносы за этот месяц.</p>
    </section>
  );
}
