# TASK-096: Casual User Mode Wizard, 1-Click Deep Links & Recommended Client Guidance

## 1. Описание задачи
Упростить пользовательский опыт создания ключей и подключения устройств за счет разделения на два четких сценария:
1. **Casual User Mode (Быстрый подбор)**:
   - Пошаговый мастер подбора по целям («Умный режим» для нейросетей/работы, «Ультра-скорость» для YouTube 4K/игр, «Надежность» для сотовых сетей/поездок, «Макс. скрытность» для Deep Bypass).
   - Автоматический подбор оптимального протокола (Hysteria 2, AmneziaWG, VLESS+Reality, Mieru) и скоростного сервера с понятным объяснением выбора.
   - Опция раздельного туннелирования (Split Tunneling) для автоматического сохранения прямого доступа к сервисам РФ (Госуслуги, банки, Сбер) без замедления.
   - Автоматическое определение операционной системы пользователя (`iOS`, `Android`, `macOS`, `Windows`, `Linux`) и подсказка рекомендуемого приложения.
2. **Expert User Mode (Экспертный режим)**:
   - Полный ручной контроль над выбором протокола, сервера, каскадных/прямых маршрутов, опции Shadowrocket PSK и детальных параметров.
3. **Решение проблемы сканирования QR на смартфонах**:
   - Пользователь, создавая ключ на телефоне, физически не может направить камеру на свой же экран.
   - Внедрена кнопка **«Подключить в 1 клик»** (One-Tap Deep Link) для `hysteria2://`, `vless://`, `mierus://`, которая сразу открывает установленный клиент (Happ, Shadowrocket, v2rayNG) с автоимпортом.
   - Внедрен нативный вызов системного меню «Поделиться» (**Web Share API**) для файлов `.conf` AmneziaWG, позволяющий в 1 клик отправить профиль в приложение AmneziaWG на iOS и Android.
   - Блок рекомендаций приложений по платформе с прямыми ссылками на скачивание и понятной инструкцией в 3 шага.

---

## 2. Реализованные изменения

### Фронтенд (`apps/frontend`):
1. **`src/utils/clientRecommendations.ts`**:
   - Реализована функция `detectUserOS()`, определяющая ОС клиента (`ios`, `android`, `macos`, `windows`, `linux`).
   - Составлен справочник рекомендуемых клиентов (`getRecommendedApps`) под каждый протокол и платформу:
     - `iOS`: Happ Proxy (рекомендуется для Hysteria 2 / VLESS, бесплатный в App Store с 1-клик импортом), Shadowrocket (универсальный), AmneziaWG, Sing-box.
     - `Android`: Happ Proxy, v2rayNG, NekoBox, AmneziaWG.
     - `macOS / Windows`: Happ Desktop, v2rayN, NekoBox, AmneziaWG.
   - Добавлены пошаговые подсказки подключения (`getConnectionInstructions`).
2. **`src/components/CreateKeyModal.tsx`**:
   - Добавлен переключатель режимов: `[ 🧭 Быстрый подбор (Casual) ]` и `[ ⚙️ Эксперт (Expert) ]` с сохранением выбора в `localStorage`.
   - В режиме Casual:
     - 4 карточки сценариев с бейджами и описанием преимуществ.
     - Карточка рекомендованного протокола с пояснением и возможностью сменить протокол.
     - Тумблер раздельного туннелирования (Split Tunneling).
     - Поле названия устройства с быстрыми чипами (`iPhone`, `Android`, `MacBook`, `Windows`, `Роутер`).
     - Подсказка по клиенту под текущую платформу.
   - В режиме Expert:
     - Сохранен детальный выбор протоколов, серверов, LTE-статусов, каскадов и опции Shadowrocket PSK.
3. **`src/components/KeyModal.tsx`**:
   - Добавлен баннер быстрого подключения с кнопкой **«Открыть в приложении»** (One-Tap Deep Link).
   - Для мобильных пользователей AmneziaWG добавлена кнопка **«Импортировать в AmneziaWG»** через `navigator.share` с файлом `.conf`.
   - Добавлен блок «Рекомендуемые приложения для {ОС}» с бейджами, описанием, кнопками скачивания и порядком действий.
   - Улучшены всплывающие уведомления (Smart Copy) с подсказкой открыть приложение для автоматического добавления.

### E2E Тесты (`apps/frontend/e2e`):
- **`key-creation.spec.ts`**:
  - Добавлен сценарий `casual user mode wizard guides through scenario goals, split tunneling, client guidance and creates key`.
  - Обновлены сценарии экспертного режима `expert mode: opens modal, switches protocols, grays out incompatible servers and creates key` и `expert mode: validates incompatible server clicking and error notifications`.
  - 100% PASS (21/21 тестов Playwright во всех браузерах).

---

## 3. Верификация
1. `npm --prefix apps/frontend run build`: сборка TypeScript и Vite завершается без ошибок.
2. `npm --prefix apps/frontend run test:e2e`: 21 тест Playwright успешно пройден (Chromium, Firefox, WebKit).
3. `make test`: тесты бэкенда с флагом `-race` пройдены на 100%.
4. `make check-ci`: полный верификационный барьер успешно пройден.
