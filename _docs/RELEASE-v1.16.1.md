# Релиз v1.16.1

## Патч-релиз: Корректировка рекомендаций клиентов под iOS (App Store приоритет)

Релиз **v1.16.1** является хотфикс-обновлением к релизу **v1.16.0**:

- **Корректировка iOS-клиентов ([`clientRecommendations.ts`](../apps/frontend/src/utils/clientRecommendations.ts))**:
  - Клиент **Avari Gate** для iOS помечен как находящийся в разработке (`in_development: true`, бейдж `🛠️ Скоро в App Store`, прямая ссылка отключена до прохождения модерации Apple).
  - В качестве приоритетного рекомендованного клиента на iOS возвращен **Happ Proxy** (прямая ссылка на App Store, 1-Click Import).
  - Альтернативные проверенные клиенты из App Store: **Shadowrocket** и **AmneziaWG**.
  - На платформах Android, Windows, macOS и Linux приоритетным флагманским клиентом остается **Avari Gate**.

---

### 🛡️ Верификация

- `make lint` — без ошибок.
- `apps/frontend build` — строгая компиляция TypeScript и сборка Vite SPA пройдены успешно.
- `check_private_inventory.py` — проверка Zero-Leakage пройдена.
