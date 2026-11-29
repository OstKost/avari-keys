# TASK-097: Выделенная страница создания ключа, 4 продуктовых режима, серверный сплит M0 и плавающий классификатор

## 1. Метаданные
- **Ветка**: `feature/TASK-097-create-key-page-and-cluster-split`
- **Базовая ветка**: `develop`
- **Затрагиваемые компоненты**: Frontend SPA (`CreateKeyPage.tsx`, `CreateKeyModal.tsx`, `App.tsx`, `route.ts`), Инфраструктурные скрипты (`scripts/setup_cascade_split.sh`, `scripts/bootstrap_node.sh`), Архитектурная документация (`_docs/architecture/CASCADE_SPLIT_AND_ROUTING_MODES.md`, `_docs/TASKS.md`).
- **Статус**: ✅ Выполнено / Готово к слиянию

---

## 2. Цели задачи
1. **Выделенная страница создания ключа (`/keys/new` / `/create-key`)**:
   - Перенос логики выбора сценария и параметров из ограниченного модального окна на отдельную полноэкранную страницу со своим URL, кнопкой «Назад» и сохранением состояния в HTML5 History API.
   - Возможность перехода из модального окна на полную страницу по кнопке «Развернуть на весь экран».
2. **4 понятных продуктовых сценария**:
   - **🧠 Умный режим**: M0 (Москва) ➔ Серверный сплит (РФ напрямую с московского IP, зарубеж через Egress в Европу) ➔ динамический показ текущей страны и узла выхода (`🇷🇺 Москва ➔ 🇩🇪 Германия / Финляндия`). Клиентский сплит для Hysteria 2 / VLESS. При отключении сплита — предупреждение о трансформации в «Надежность» или «Скорость».
   - **⚡ Скорость**: Hysteria 2 / VLESS напрямую на зарубежные Slave (S1 Амстердам, S2 Франкфурт).
   - **🛡️ Надежность**: M0 (Москва) ➔ 100% зашифрованный каскад ➔ Зарубежный Slave (без локального выхода в РФ, строгая изоляция).
   - **👻 Скрытность**: VLESS+Reality / Mieru на разные Slave (защита от жестких блокировок и фильтрации UDP).
3. **Плавающий классификатор сборки (Smart Classifier)** в Expert Mode:
   - Анализ выбранных экспертом параметров (протокол, тип сервера, сплит) и динамическое отображение результирующей категории (`🧠 Умный каскад`, `⚡ Ультра-скорость`, `🛡️ Надежность`, `👻 Скрытный обход`, `⚙️ Кастомная`).
4. **Мобильный UX со свайп-каруселью Peek**:
   - Горизонтальный свайп карточек сценариев с эффектом Peek (зазор следующей карточки 20–25px) с `scroll-snap-type: x mandatory`.
   - Живые RTT пинги и статусы доступности на карточках серверов.
5. **Серверный сплит-туннель на M0 (Этап 2 / Инфраструктура)**:
   - Идемпотентный повторяемый скрипт [`scripts/setup_cascade_split.sh`](file:///Volumes/KingstonM2/Projects/avari-keys-mvp/scripts/setup_cascade_split.sh) для настройки с нуля: `ipset ru_subnets`, маркировка `fwmark 0x10`, policy routing `table 100`, MASQUERADE и systemd timer ежедневного обновления подсетей РФ (04:30 AM).
   - Интеграция флага `ENABLE_CASCADE_SPLIT=1` в [`scripts/bootstrap_node.sh`](file:///Volumes/KingstonM2/Projects/avari-keys-mvp/scripts/bootstrap_node.sh).
   - Полное продуктовое и сетевое описание в [`_docs/architecture/CASCADE_SPLIT_AND_ROUTING_MODES.md`](file:///Volumes/KingstonM2/Projects/avari-keys-mvp/_docs/architecture/CASCADE_SPLIT_AND_ROUTING_MODES.md).
   - Четкий регламент перевыпуска ключей: **существующим пользователям AmneziaWG на M0 перевыпуск НЕ требуется**!

---

## 3. Выполненные работы

### Frontend SPA
- [`apps/frontend/src/utils/route.ts`](file:///Volumes/KingstonM2/Projects/avari-keys-mvp/apps/frontend/src/utils/route.ts): Добавлен таб `'create-key'`, маппинг на канонический путь `/keys/new`, обработка алиасов `/keys/create` и `/create-key`.
- [`apps/frontend/src/App.tsx`](file:///Volumes/KingstonM2/Projects/avari-keys-mvp/apps/frontend/src/App.tsx): Ленивая загрузка `CreateKeyPage`, автозагрузка данных кластера `loadDashboardData` при переходе на таб `'create-key'`, навигация между списком ключей и выделенной страницей.
- [`apps/frontend/src/components/CreateKeyPage.tsx`](file:///Volumes/KingstonM2/Projects/avari-keys-mvp/apps/frontend/src/components/CreateKeyPage.tsx): Создан полноценный компонент страницы с шапкой, кнопкой возврата, сегментированным переключателем Casual/Expert, динамическим Egress-баннером, свайп-каруселью с эффектом Peek, алертами предупреждения при отключении сплита и плавающим классификатором.
- [`apps/frontend/src/components/CreateKeyModal.tsx`](file:///Volumes/KingstonM2/Projects/avari-keys-mvp/apps/frontend/src/components/CreateKeyModal.tsx): Синхронизированы сценарии подбора, предупреждения об отключении сплита и добавлена кнопка перехода на полноэкранную страницу `[ ↗ Развернуть на весь экран ]`.
- [`apps/frontend/e2e/key-creation.spec.ts`](file:///Volumes/KingstonM2/Projects/avari-keys-mvp/apps/frontend/e2e/key-creation.spec.ts): Добавлен комплексный E2E-тест для выделенной страницы `/keys/new`, проверяющий переключение сценариев, алерт при отключении сплит-туннелирования, работу плавающего классификатора в Expert Mode и кнопку возврата.

### Инфраструктура и автоматизация
- [`scripts/setup_cascade_split.sh`](file:///Volumes/KingstonM2/Projects/avari-keys-mvp/scripts/setup_cascade_split.sh): Разработан повторяемый скрипт настройки сплит-маршрутизации ядра Linux на узле M0. Поддерживает режимы установки, `--status`, `--test <ip/домен>`, `--update` и `--uninstall`. Атомарное обновление ipset через swap.
- [`scripts/bootstrap_node.sh`](file:///Volumes/KingstonM2/Projects/avari-keys-mvp/scripts/bootstrap_node.sh): Добавлена поддержка флага `ENABLE_CASCADE_SPLIT=1` для автоматического развертывания сплита при инициализации slave/ingress узла.
- [`_docs/architecture/CASCADE_SPLIT_AND_ROUTING_MODES.md`](file:///Volumes/KingstonM2/Projects/avari-keys-mvp/_docs/architecture/CASCADE_SPLIT_AND_ROUTING_MODES.md): Разработано исчерпывающее продуктовое руководство с диаграммами пакетопотока, описанием режимов и ответом на вопрос о перевыпуске ключей.

---

## 4. Верификация
1. **Frontend сборка**: `npm --prefix apps/frontend run build` — успешно за 1.53с, сгенерирован чанк `CreateKeyPage-*.js`.
2. **Playwright E2E**: `npm --prefix apps/frontend run test:e2e` — 24 теста успешно пройдены (100% pass across Chromium, Firefox, WebKit, Mobile).
3. **Синтаксис Bash**: `bash -n scripts/setup_cascade_split.sh` и `bash -n scripts/bootstrap_node.sh` — 0 ошибок.
4. **Контракты и инварианты**: Инварианты #1 (Zero CGo), #5 (Mock Mode), #9 (SPA routing) и #11 (Brand Neutrality) полностью соблюдены.
