export const MAX_KEY_NAME_LENGTH = 64;

export const DEVICE_NAME_TEMPLATES = ['iPhone', 'Android', 'MacBook', 'Windows', 'Роутер'];

export class KeyNameConflictError extends Error {
  constructor() {
    super('У вас уже есть ключ с таким именем. Выберите другое имя.');
  }
}

export function normalizeKeyName(name: string): string {
  return name.trim().toLowerCase();
}

export function keyNameSuggestions(templates: string[], occupied: ReadonlySet<string>): string[] {
  const unavailable = new Set(occupied);
  const suggestions: string[] = [];

  function offer(name: string): boolean {
    const normalized = normalizeKeyName(name);
    if (unavailable.has(normalized)) return false;
    unavailable.add(normalized);
    suggestions.push(name);
    return true;
  }

  for (const template of new Set(templates)) {
    if (offer(template)) continue;
    const addSuffix = (suffix: string) => {
      const base = Array.from(template).slice(0, MAX_KEY_NAME_LENGTH - suffix.length).join('').trimEnd();
      return offer(base + suffix);
    };
    const targetCount = suggestions.length + 3;
    for (let number = 2; ; number++) {
      if (addSuffix(` ${number}`)) break;
    }
    addSuffix(' — рабочий');
    addSuffix(' — личный');
    for (let number = 2; suggestions.length < targetCount; number++) {
      addSuffix(` ${number}`);
    }
  }

  return suggestions;
}
