package telegram_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/storage"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/telegram"
)

func setupTestStorage(t *testing.T) (*storage.Storage, func()) {
	t.Helper()
	tmpDir, err := os.MkdirTemp("", "tg-test-*")
	if err != nil {
		t.Fatalf("failed to create temp dir: %v", err)
	}
	dbPath := filepath.Join(tmpDir, "test.db")
	store, err := storage.NewSQLiteStorage(dbPath)
	if err != nil {
		t.Fatalf("failed to create sqlite storage: %v", err)
	}
	return store, func() {
		_ = store.Close()
		_ = os.RemoveAll(tmpDir)
	}
}

func TestSendMessageRedactsTokenOnTransportError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	server.Close()
	const token = "test-secret-token"
	bot := telegram.NewBot(telegram.Config{APIURL: server.URL, Token: token})
	err := bot.SendMessage(1, "test", "")
	if err == nil {
		t.Fatal("expected transport error")
	}
	if strings.Contains(err.Error(), token) {
		t.Fatalf("transport error contains token: %s", err)
	}
}

func TestTelegramBotSendMessageAndAlerts(t *testing.T) {
	var sentMessages []map[string]any
	var mu sync.Mutex

	// Mock Telegram API Server
	mockTG := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()

		if strings.Contains(r.URL.Path, "sendMessage") {
			var payload map[string]any
			_ = json.NewDecoder(r.Body).Decode(&payload)
			sentMessages = append(sentMessages, payload)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok": true, "result": {"message_id": 123}}`))
			return
		}

		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok": true, "result": []}`))
	}))
	defer mockTG.Close()

	store, cleanup := setupTestStorage(t)
	defer cleanup()

	ctx := context.Background()
	_ = store.SaveTelegramChat(ctx, models.TelegramChat{
		ChatID:        999,
		Username:      "tester",
		FirstName:     "Tester",
		IsAdmin:       true,
		AlertsEnabled: true,
	})

	cfg := telegram.Config{
		APIURL:      mockTG.URL,
		Token:       "dummy_token",
		BotUsername: "TestElfBot",
		Storage:     store,
	}

	bot := telegram.NewBot(cfg)
	if !bot.IsEnabled() {
		t.Fatalf("expected bot to be enabled with token")
	}

	// 1. Test Node Down Notification
	node := models.Node{
		ID:          1,
		Name:        "NL Cascade",
		Type:        "cascade",
		CountryCode: "NLD",
		APIURL:      "https://node1.example.com",
	}

	bot.NotifyNodeDown(node, "connection timeout")

	// 2. Test Node Recovered Notification
	bot.NotifyNodeRecovered(node, 42)

	// 3. Test New User Notification
	user := models.User{
		ID:        7,
		Username:  "gandalf",
		CreatedAt: time.Now(),
	}
	bot.NotifyNewUser(user)

	// 4. Test Cascade Egress Frozen Notification (Active gateway)
	targetActive := models.EgressTarget{
		Interface:       "awg1",
		Node:            "S1",
		Label:           "S1 Амстердам",
		HandshakeAgeSec: 240,
		Recommendation:  "systemctl restart awg-quick@awg1",
	}
	bot.NotifyCascadeEgressFrozen(node, targetActive, true)
	bot.NotifyCascadeEgressFrozen(node, models.EgressTarget{Interface: "awg3"}, false)
	if msg := fmt.Sprintf("%v", sentMessages[len(sentMessages)-1]["text"]); !strings.Contains(msg, "ещё не установлен") {
		t.Fatalf("unexpected zero-handshake alert: %s", msg)
	}
	sentMessages = sentMessages[:len(sentMessages)-1]

	// 5. Test Cascade Egress Recovered Notification (Standby gateway)
	targetBackup := models.EgressTarget{
		Interface: "awg3",
		Node:      "S2",
		Label:     "S2 Финляндия",
	}
	bot.NotifyCascadeEgressRecovered(node, targetBackup, false)

	// 6. Test Node Blocked and Unblocked Notifications
	bot.NotifyNodeBlocked(node, "прямой доступ заблокирован")
	bot.NotifyNodeUnblocked(node, 28)

	mu.Lock()
	defer mu.Unlock()
	if len(sentMessages) < 7 {
		t.Fatalf("expected at least 7 messages, got %d", len(sentMessages))
	}

	frozenMsg := fmt.Sprintf("%v", sentMessages[3]["text"])
	if !strings.Contains(frozenMsg, "[АКТИВНЫЙ]") || !strings.Contains(frozenMsg, "Зависла сессия шлюза") || !strings.Contains(frozenMsg, "awg1") {
		t.Fatalf("unexpected frozen alert text: %s", frozenMsg)
	}

	recoveredMsg := fmt.Sprintf("%v", sentMessages[4]["text"])
	if !strings.Contains(recoveredMsg, "[РЕЗЕРВ]") || !strings.Contains(recoveredMsg, "Сессия шлюза выхода восстановилась") || !strings.Contains(recoveredMsg, "awg3") {
		t.Fatalf("unexpected recovered alert text: %s", recoveredMsg)
	}

	blockedMsg := fmt.Sprintf("%v", sentMessages[5]["text"])
	if !strings.Contains(blockedMsg, "Сервер заблокирован") || !strings.Contains(blockedMsg, "NL Cascade") {
		t.Fatalf("unexpected blocked alert text: %s", blockedMsg)
	}

	unblockedMsg := fmt.Sprintf("%v", sentMessages[6]["text"])
	if !strings.Contains(unblockedMsg, "Блокировка снята") || !strings.Contains(unblockedMsg, "28 ms") {
		t.Fatalf("unexpected unblocked alert text: %s", unblockedMsg)
	}
}

func TestTelegramBotSecurityAndLinking(t *testing.T) {
	var sentMessages []map[string]any
	var mu sync.Mutex

	mockTG := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()

		if strings.Contains(r.URL.Path, "sendMessage") {
			var payload map[string]any
			_ = json.NewDecoder(r.Body).Decode(&payload)
			sentMessages = append(sentMessages, payload)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok": true, "result": {"message_id": 123}}`))
			return
		}

		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok": true, "result": []}`))
	}))
	defer mockTG.Close()

	store, cleanup := setupTestStorage(t)
	defer cleanup()

	ctx := context.Background()

	// Create test user and activate them
	user, err := store.CreateUser(ctx, "aragorn", "sword123")
	if err != nil {
		t.Fatalf("failed to create user: %v", err)
	}
	_ = store.SetUserActive(ctx, user.ID, true)

	// Generate a link token for the user
	linkToken, err := store.GetOrCreateTelegramLinkToken(ctx, user.ID)
	if err != nil {
		t.Fatalf("failed to get link token: %v", err)
	}

	cfg := telegram.Config{
		APIURL:      mockTG.URL,
		Token:       "secret_token_123",
		BotUsername: "AvariKeysBot",
		AdminSecret: "AdminAccessSecretCode",
		Storage:     store,
	}
	bot := telegram.NewBot(cfg)

	// Helper to get last sent message text
	getLastMessageText := func() string {
		mu.Lock()
		defer mu.Unlock()
		if len(sentMessages) == 0 {
			return ""
		}
		return sentMessages[len(sentMessages)-1]["text"].(string)
	}

	unknownChatID := int64(100200300)

	// 1. Unknown user sends /start without token -> must receive decoy "Привет! Как дела?"
	bot.ProcessMessage(ctx, unknownChatID, "stranger", "Stranger", "/start")
	if getLastMessageText() != "Привет! Как дела?" {
		t.Fatalf("expected decoy response 'Привет! Как дела?', got: %q", getLastMessageText())
	}

	// 2. Unknown user sends /status -> must receive decoy "Привет! Как дела?"
	bot.ProcessMessage(ctx, unknownChatID, "stranger", "Stranger", "/status")
	if getLastMessageText() != "Привет! Как дела?" {
		t.Fatalf("expected decoy response 'Привет! Как дела?', got: %q", getLastMessageText())
	}

	// 3. Unknown user sends /billing -> must receive decoy "Привет! Как дела?"
	bot.ProcessMessage(ctx, unknownChatID, "stranger", "Stranger", "/billing")
	if getLastMessageText() != "Привет! Как дела?" {
		t.Fatalf("expected decoy response 'Привет! Как дела?', got: %q", getLastMessageText())
	}

	// 4. Unknown user sends /help or random text -> must receive decoy "Привет! Как дела?"
	bot.ProcessMessage(ctx, unknownChatID, "stranger", "Stranger", "Привет, ты бот?")
	if getLastMessageText() != "Привет! Как дела?" {
		t.Fatalf("expected decoy response 'Привет! Как дела?', got: %q", getLastMessageText())
	}

	// 5. Unknown user sends /start with invalid link token -> must receive decoy "Привет! Как дела?"
	bot.ProcessMessage(ctx, unknownChatID, "stranger", "Stranger", "/start link_invalidtoken999")
	if getLastMessageText() != "Привет! Как дела?" {
		t.Fatalf("expected decoy response 'Привет! Как дела?', got: %q", getLastMessageText())
	}

	// Verify unknown user is NOT saved in database
	chats, _ := store.ListTelegramChats(ctx)
	if len(chats) != 0 {
		t.Fatalf("expected 0 registered chats for unknown user, got %d", len(chats))
	}

	// 6. User connects using legitimate individual link token: /start link_<token>
	validUserChatID := int64(555666777)
	bot.ProcessMessage(ctx, validUserChatID, "king_aragorn", "Aragorn", "/start link_"+linkToken)
	lastText := getLastMessageText()
	if !strings.Contains(lastText, "Ваш чат успешно привязан к аккаунту <b>aragorn</b>") {
		t.Fatalf("expected welcome message for aragorn, got: %q", lastText)
	}

	// Token must be consumed
	_, err = store.GetUserByTelegramLinkToken(ctx, linkToken)
	if err == nil {
		t.Fatalf("expected link token to be consumed after successful linking")
	}

	// 7. Now linked user sends /start -> gets authorized main menu
	bot.ProcessMessage(ctx, validUserChatID, "king_aragorn", "Aragorn", "/start")
	lastText = getLastMessageText()
	if !strings.Contains(lastText, "Avari Keys Bot") || !strings.Contains(lastText, "/billing") {
		t.Fatalf("expected authorized main menu, got: %q", lastText)
	}

	// 8. Linked user sends /billing -> gets billing status
	bot.ProcessMessage(ctx, validUserChatID, "king_aragorn", "Aragorn", "/billing")
	lastText = getLastMessageText()
	if !strings.Contains(lastText, "Статус взносов") || !strings.Contains(lastText, "Общий сбор") {
		t.Fatalf("expected billing info, got: %q", lastText)
	}

	// 9. Admin links with admin secret code: /start AdminAccessSecretCode
	adminChatID := int64(999888111)
	bot.ProcessMessage(ctx, adminChatID, "superadmin", "Admin", "/start AdminAccessSecretCode")
	lastText = getLastMessageText()
	if !strings.Contains(lastText, "правами <b>Администратора</b>") {
		t.Fatalf("expected admin welcome message, got: %q", lastText)
	}

	// Verify chat is saved with IsAdmin = true
	adminChat, err := store.GetTelegramChatByChatID(ctx, adminChatID)
	if err != nil || adminChat == nil || !adminChat.IsAdmin {
		t.Fatalf("expected admin chat to be saved as admin, got: %+v, err: %v", adminChat, err)
	}

	// 10. Linked user logs out: /logout
	bot.ProcessMessage(ctx, validUserChatID, "king_aragorn", "Aragorn", "/logout")
	lastText = getLastMessageText()
	if !strings.Contains(lastText, "Ваш Telegram-чат успешно отвязан") {
		t.Fatalf("expected logout confirmation message, got: %q", lastText)
	}

	// Verify chat is deleted from DB
	unlinkedChat, _ := store.GetTelegramChatByChatID(ctx, validUserChatID)
	if unlinkedChat != nil {
		t.Fatalf("expected chat to be deleted after /logout")
	}

	// Now that user is logged out, subsequent message must receive decoy response
	bot.ProcessMessage(ctx, validUserChatID, "king_aragorn", "Aragorn", "/start")
	if getLastMessageText() != "Привет! Как дела?" {
		t.Fatalf("expected decoy response 'Привет! Как дела?' after logout, got: %q", getLastMessageText())
	}
}

func TestTelegramBotUserApprovalCallbackQuery(t *testing.T) {
	var mu sync.Mutex
	var sentMessages []map[string]any
	var answeredCallbacks []map[string]any
	var editedMessages []map[string]any

	mockTG := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()

		if strings.Contains(r.URL.Path, "sendMessage") {
			var payload map[string]any
			_ = json.NewDecoder(r.Body).Decode(&payload)
			sentMessages = append(sentMessages, payload)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok": true, "result": {"message_id": 101}}`))
			return
		}

		if strings.Contains(r.URL.Path, "answerCallbackQuery") {
			var payload map[string]any
			_ = json.NewDecoder(r.Body).Decode(&payload)
			answeredCallbacks = append(answeredCallbacks, payload)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok": true, "result": true}`))
			return
		}

		if strings.Contains(r.URL.Path, "editMessageText") {
			var payload map[string]any
			_ = json.NewDecoder(r.Body).Decode(&payload)
			editedMessages = append(editedMessages, payload)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok": true, "result": {"message_id": 101}}`))
			return
		}

		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok": true, "result": []}`))
	}))
	defer mockTG.Close()

	store, cleanup := setupTestStorage(t)
	defer cleanup()

	ctx := context.Background()

	// 1. Register admin chat
	adminChatID := int64(111222333)
	_ = store.SaveTelegramChat(ctx, models.TelegramChat{
		ChatID:        adminChatID,
		Username:      "lead_admin",
		FirstName:     "Lead",
		IsAdmin:       true,
		AlertsEnabled: true,
	})

	// 2. Register regular user chat
	regularUserChatID := int64(444555666)
	_ = store.SaveTelegramChat(ctx, models.TelegramChat{
		ChatID:        regularUserChatID,
		Username:      "regular_joe",
		FirstName:     "Joe",
		IsAdmin:       false,
		AlertsEnabled: true,
	})

	cfg := telegram.Config{
		APIURL:      mockTG.URL,
		Token:       "test_approval_token",
		BotUsername: "ApprovalElfBot",
		Storage:     store,
	}
	bot := telegram.NewBot(cfg)

	// Create a new unapproved user
	newUser, err := store.CreateUser(ctx, "frodo", "ringbearer123")
	if err != nil {
		t.Fatalf("failed to create user: %v", err)
	}
	if newUser.IsActive {
		t.Fatalf("expected new user to be inactive initially")
	}

	// 3. Test NotifyNewUser sends inline buttons
	bot.NotifyNewUser(*newUser)

	mu.Lock()
	if len(sentMessages) == 0 {
		mu.Unlock()
		t.Fatalf("expected message to be sent on NotifyNewUser")
	}
	lastMsg := sentMessages[len(sentMessages)-1]
	mu.Unlock()

	if lastMsg["reply_markup"] == nil {
		t.Fatalf("expected reply_markup with inline buttons, got nil")
	}

	// 4. Test non-admin attempts to approve user -> permission denied
	nonAdminCB := &telegram.TGCallbackQuery{
		ID: "cb_nonadmin_1",
		From: telegram.TGUser{
			ID:        regularUserChatID,
			Username:  "regular_joe",
			FirstName: "Joe",
		},
		Message: &telegram.TGMessage{
			MessageID: 101,
			Chat: telegram.TGChat{
				ID: adminChatID,
			},
		},
		Data: fmt.Sprintf("approve_user:%d", newUser.ID),
	}
	bot.ProcessCallbackQuery(ctx, nonAdminCB)

	// Verify user is still inactive
	freshUser, _ := store.GetUserByID(ctx, newUser.ID)
	if freshUser.IsActive {
		t.Fatalf("user should not have been activated by non-admin")
	}

	mu.Lock()
	if len(answeredCallbacks) == 0 || !strings.Contains(answeredCallbacks[len(answeredCallbacks)-1]["text"].(string), "нет прав") {
		mu.Unlock()
		t.Fatalf("expected unauthorized answer for non-admin callback")
	}
	mu.Unlock()

	// 5. Test admin approves user -> activation successful
	adminCB := &telegram.TGCallbackQuery{
		ID: "cb_admin_1",
		From: telegram.TGUser{
			ID:        adminChatID,
			Username:  "lead_admin",
			FirstName: "Lead",
		},
		Message: &telegram.TGMessage{
			MessageID: 101,
			Chat: telegram.TGChat{
				ID: adminChatID,
			},
		},
		Data: fmt.Sprintf("approve_user:%d", newUser.ID),
	}
	bot.ProcessCallbackQuery(ctx, adminCB)

	// Verify user is now active in database
	freshUser, _ = store.GetUserByID(ctx, newUser.ID)
	if !freshUser.IsActive {
		t.Fatalf("expected user to be active after admin approval")
	}

	mu.Lock()
	if len(answeredCallbacks) == 0 || !strings.Contains(answeredCallbacks[len(answeredCallbacks)-1]["text"].(string), "успешно одобрен") {
		mu.Unlock()
		t.Fatalf("expected success callback answer, got: %+v", answeredCallbacks)
	}

	if len(editedMessages) == 0 || !strings.Contains(editedMessages[len(editedMessages)-1]["text"].(string), "Одобрен") {
		mu.Unlock()
		t.Fatalf("expected message to be edited with approval status, got: %+v", editedMessages)
	}
	mu.Unlock()

	// 6. Test admin rejects another user -> user remains inactive
	userToReject, _ := store.CreateUser(ctx, "saruman", "isengard456")
	rejectCB := &telegram.TGCallbackQuery{
		ID: "cb_admin_2",
		From: telegram.TGUser{
			ID:        adminChatID,
			Username:  "lead_admin",
			FirstName: "Lead",
		},
		Message: &telegram.TGMessage{
			MessageID: 102,
			Chat: telegram.TGChat{
				ID: adminChatID,
			},
		},
		Data: fmt.Sprintf("reject_user:%d", userToReject.ID),
	}
	bot.ProcessCallbackQuery(ctx, rejectCB)

	freshRejected, _ := store.GetUserByID(ctx, userToReject.ID)
	if freshRejected.IsActive {
		t.Fatalf("expected rejected user to remain inactive")
	}

	mu.Lock()
	if len(editedMessages) == 0 || !strings.Contains(editedMessages[len(editedMessages)-1]["text"].(string), "Отклонен") {
		mu.Unlock()
		t.Fatalf("expected message to be edited with rejected status")
	}
	mu.Unlock()
}

func TestTelegramBotPaidDuesCallbackQuery(t *testing.T) {
	var mu sync.Mutex
	var sentMessages []map[string]any
	var answeredCallbacks []map[string]any
	var editedMessages []map[string]any

	mockTG := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()

		if strings.Contains(r.URL.Path, "sendMessage") {
			var payload map[string]any
			_ = json.NewDecoder(r.Body).Decode(&payload)
			sentMessages = append(sentMessages, payload)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok": true, "result": {"message_id": 201}}`))
			return
		}

		if strings.Contains(r.URL.Path, "answerCallbackQuery") {
			var payload map[string]any
			_ = json.NewDecoder(r.Body).Decode(&payload)
			answeredCallbacks = append(answeredCallbacks, payload)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok": true, "result": true}`))
			return
		}

		if strings.Contains(r.URL.Path, "editMessageText") {
			var payload map[string]any
			_ = json.NewDecoder(r.Body).Decode(&payload)
			editedMessages = append(editedMessages, payload)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok": true, "result": {"message_id": 201}}`))
			return
		}

		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok": true, "result": []}`))
	}))
	defer mockTG.Close()

	store, cleanup := setupTestStorage(t)
	defer cleanup()

	ctx := context.Background()

	// 1. Create user and register chat
	user, err := store.CreateUser(ctx, "legolas", "greenleaf123")
	if err != nil {
		t.Fatalf("failed to create user: %v", err)
	}
	_ = store.SetUserActive(ctx, user.ID, true)

	userChatID := int64(777888999)
	_ = store.SaveTelegramChat(ctx, models.TelegramChat{
		ChatID:        userChatID,
		UserID:        &user.ID,
		Username:      "legolas_archer",
		FirstName:     "Legolas",
		IsAdmin:       false,
		AlertsEnabled: true,
	})

	// Stranger chat
	strangerChatID := int64(333222111)
	_ = store.SaveTelegramChat(ctx, models.TelegramChat{
		ChatID:        strangerChatID,
		Username:      "gollum",
		FirstName:     "Smeagol",
		IsAdmin:       false,
		AlertsEnabled: true,
	})

	// Admin chat
	adminChatID := int64(999000111)
	_ = store.SaveTelegramChat(ctx, models.TelegramChat{
		ChatID:        adminChatID,
		Username:      "gandalf",
		FirstName:     "Mithrandir",
		IsAdmin:       true,
		AlertsEnabled: true,
	})

	cfg := telegram.Config{
		APIURL:      mockTG.URL,
		Token:       "test_paid_token",
		BotUsername: "PaidElfBot",
		Storage:     store,
	}
	bot := telegram.NewBot(cfg)

	// 2. Test SendBillingReminder attaches "✅ Оплатил" button
	reqs := &models.BillingRequisites{
		SBPPhone: "+7 (999) 111-22-33",
		SBPBank:  "Т-Банк",
	}
	err = bot.SendBillingReminder(userChatID, user.ID, user.Username, 2, 200.0, 2, reqs)
	if err != nil {
		t.Fatalf("unexpected error in SendBillingReminder: %v", err)
	}

	mu.Lock()
	if len(sentMessages) == 0 {
		mu.Unlock()
		t.Fatalf("expected billing reminder message to be sent")
	}
	reminderMsg := sentMessages[len(sentMessages)-1]
	mu.Unlock()

	if reminderMsg["reply_markup"] == nil {
		t.Fatalf("expected reply_markup with 'Оплатил' button, got nil")
	}

	// 3. Test stranger clicks "Оплатил" -> permission denied
	strangerCB := &telegram.TGCallbackQuery{
		ID: "cb_stranger_1",
		From: telegram.TGUser{
			ID:        strangerChatID,
			Username:  "gollum",
			FirstName: "Smeagol",
		},
		Message: &telegram.TGMessage{
			MessageID: 201,
			Chat: telegram.TGChat{
				ID: strangerChatID,
			},
		},
		Data: fmt.Sprintf("paid_dues:%d", user.ID),
	}
	bot.ProcessCallbackQuery(ctx, strangerCB)

	mu.Lock()
	if len(answeredCallbacks) == 0 || !strings.Contains(answeredCallbacks[len(answeredCallbacks)-1]["text"].(string), "только владельцу") {
		mu.Unlock()
		t.Fatalf("expected permission denied for stranger callback")
	}
	mu.Unlock()

	// 4. The owner is directed to enter the amount in the app.
	ownerCB := &telegram.TGCallbackQuery{
		ID: "cb_owner_1",
		From: telegram.TGUser{
			ID:        userChatID,
			Username:  "legolas_archer",
			FirstName: "Legolas",
		},
		Message: &telegram.TGMessage{
			MessageID: 201,
			Chat: telegram.TGChat{
				ID: userChatID,
			},
		},
		Data: fmt.Sprintf("paid_dues:%d", user.ID),
	}
	bot.ProcessCallbackQuery(ctx, ownerCB)

	// The callback must not create or confirm a payment without an amount.
	records, err := store.GetBillingRecords(ctx, user.ID)
	if err != nil || len(records) != 0 {
		t.Fatalf("unexpected billing records: %v, %v", records, err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(answeredCallbacks) == 0 || !strings.Contains(answeredCallbacks[len(answeredCallbacks)-1]["text"].(string), "Укажите сумму") {
		t.Fatalf("expected a prompt to enter the amount, got: %+v", answeredCallbacks)
	}

}

func TestTelegramBotPasswordResetApprovalCallbackQuery(t *testing.T) {
	var mu sync.Mutex
	var sentMessages []map[string]any
	var answeredCallbacks []map[string]any
	var editedMessages []map[string]any

	mockTG := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()

		if strings.Contains(r.URL.Path, "sendMessage") {
			var payload map[string]any
			_ = json.NewDecoder(r.Body).Decode(&payload)
			sentMessages = append(sentMessages, payload)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok": true, "result": {"message_id": 301}}`))
			return
		}

		if strings.Contains(r.URL.Path, "answerCallbackQuery") {
			var payload map[string]any
			_ = json.NewDecoder(r.Body).Decode(&payload)
			answeredCallbacks = append(answeredCallbacks, payload)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok": true, "result": true}`))
			return
		}

		if strings.Contains(r.URL.Path, "editMessageText") {
			var payload map[string]any
			_ = json.NewDecoder(r.Body).Decode(&payload)
			editedMessages = append(editedMessages, payload)
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"ok": true, "result": {"message_id": 301}}`))
			return
		}

		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok": true, "result": []}`))
	}))
	defer mockTG.Close()

	store, cleanup := setupTestStorage(t)
	defer cleanup()

	ctx := context.Background()

	adminChatID := int64(111222333)
	_ = store.SaveTelegramChat(ctx, models.TelegramChat{
		ChatID:        adminChatID,
		Username:      "lead_admin",
		FirstName:     "Lead",
		IsAdmin:       true,
		AlertsEnabled: true,
	})

	regularUserChatID := int64(444555666)
	_ = store.SaveTelegramChat(ctx, models.TelegramChat{
		ChatID:        regularUserChatID,
		Username:      "regular_joe",
		FirstName:     "Joe",
		IsAdmin:       false,
		AlertsEnabled: true,
	})

	cfg := telegram.Config{
		APIURL:      mockTG.URL,
		Token:       "test_approval_token",
		BotUsername: "ApprovalElfBot",
		Storage:     store,
	}
	bot := telegram.NewBot(cfg)

	user, err := store.CreateUser(ctx, "gandalf", "mithrandir123")
	if err != nil {
		t.Fatalf("failed to create user gandalf: %v", err)
	}

	req, _, err := store.CreatePasswordResetRequest(ctx, "gandalf", "newStaffPass999!")
	if err != nil {
		t.Fatalf("failed to create password reset request: %v", err)
	}

	// 1. NotifyPasswordReset sends alert with inline buttons
	bot.NotifyPasswordReset(*req, *user)

	mu.Lock()
	if len(sentMessages) == 0 {
		mu.Unlock()
		t.Fatalf("expected alert message to be sent")
	}
	lastMsg := sentMessages[len(sentMessages)-1]
	mu.Unlock()

	if lastMsg["reply_markup"] == nil {
		t.Fatalf("expected reply_markup with inline buttons")
	}

	// 2. Non-admin cannot approve
	nonAdminCB := &telegram.TGCallbackQuery{
		ID: "cb_nonadmin_pwd",
		From: telegram.TGUser{
			ID:        regularUserChatID,
			Username:  "regular_joe",
			FirstName: "Joe",
		},
		Message: &telegram.TGMessage{
			MessageID: 301,
			Chat: telegram.TGChat{
				ID: adminChatID,
			},
		},
		Data: fmt.Sprintf("approve_pwd_reset:%d", req.ID),
	}
	bot.ProcessCallbackQuery(ctx, nonAdminCB)

	mu.Lock()
	if len(answeredCallbacks) == 0 || !strings.Contains(answeredCallbacks[len(answeredCallbacks)-1]["text"].(string), "нет прав") {
		mu.Unlock()
		t.Fatalf("expected unauthorized callback answer for non-admin")
	}
	mu.Unlock()

	// 3. Admin approves
	adminCB := &telegram.TGCallbackQuery{
		ID: "cb_admin_pwd",
		From: telegram.TGUser{
			ID:        adminChatID,
			Username:  "lead_admin",
			FirstName: "Lead",
		},
		Message: &telegram.TGMessage{
			MessageID: 301,
			Chat: telegram.TGChat{
				ID: adminChatID,
			},
		},
		Data: fmt.Sprintf("approve_pwd_reset:%d", req.ID),
	}
	bot.ProcessCallbackQuery(ctx, adminCB)

	mu.Lock()
	if len(answeredCallbacks) == 0 || !strings.Contains(answeredCallbacks[len(answeredCallbacks)-1]["text"].(string), "успешно обновлен") {
		mu.Unlock()
		t.Fatalf("expected success callback answer for admin, got: %+v", answeredCallbacks)
	}

	if len(editedMessages) == 0 || !strings.Contains(editedMessages[len(editedMessages)-1]["text"].(string), "Одобрен") {
		mu.Unlock()
		t.Fatalf("expected message to be edited with status Одобрен, got: %+v", editedMessages)
	}
	mu.Unlock()
}

func TestBillingRemindersRespectPaidAndPendingPeriods(t *testing.T) {
	var mu sync.Mutex
	var chats []int64
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "sendMessage") {
			var payload struct {
				ChatID int64 `json:"chat_id"`
			}
			_ = json.NewDecoder(r.Body).Decode(&payload)
			mu.Lock()
			chats = append(chats, payload.ChatID)
			mu.Unlock()
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":1}}`))
	}))
	defer mock.Close()
	store, cleanup := setupTestStorage(t)
	defer cleanup()
	ctx := context.Background()
	makeUser := func(name string, id int64, due time.Time) int64 {
		t.Helper()
		u, err := store.CreateUser(ctx, name, "password123")
		if err != nil {
			t.Fatal(err)
		}
		if err = store.SetUserActive(ctx, u.ID, true); err != nil {
			t.Fatal(err)
		}
		if err = store.SaveTelegramChat(ctx, models.TelegramChat{ChatID: id, UserID: &u.ID, AlertsEnabled: true}); err != nil {
			t.Fatal(err)
		}
		if _, err = store.DB().Exec(`INSERT INTO billing_paid_until(user_id,paid_until) VALUES(?,?)`, u.ID, due); err != nil {
			t.Fatal(err)
		}
		return u.ID
	}
	now := time.Now().UTC()
	makeUser("due-user", 101, now.Add(-time.Hour))
	makeUser("near-user", 102, now.Add(time.Hour))
	pending := makeUser("pending-user", 103, now.Add(-time.Hour))
	snoozed := makeUser("snoozed-user", 104, now.Add(-time.Hour))
	if _, err := store.SubmitBillingPayment(ctx, pending, 100, ""); err != nil {
		t.Fatal(err)
	}
	if err := store.SnoozeBillingReminder(ctx, snoozed, 1); err != nil {
		t.Fatal(err)
	}
	bot := telegram.NewBot(telegram.Config{APIURL: mock.URL, Token: "test-token", Storage: store})
	if err := bot.BroadcastBillingReminders(ctx); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(chats) != 1 || chats[0] != 101 {
		t.Fatalf("unexpected reminder recipients: %v", chats)
	}
}

func TestStatusAndNodesCommandsHideInactiveNodes(t *testing.T) {
	var sent []string
	var mu sync.Mutex
	mockTG := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "sendMessage") {
			var payload map[string]any
			_ = json.NewDecoder(r.Body).Decode(&payload)
			mu.Lock()
			if text, ok := payload["text"].(string); ok {
				sent = append(sent, text)
			}
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"ok": true, "result": {"message_id": 1}}`))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok": true, "result": []}`))
	}))
	defer mockTG.Close()

	store, cleanup := setupTestStorage(t)
	defer cleanup()
	ctx := context.Background()
	_ = store.SaveTelegramChat(ctx, models.TelegramChat{ChatID: 42, Username: "admin", FirstName: "Admin", IsAdmin: true, AlertsEnabled: true})

	nodes := []models.NodeWithStatus{
		{Node: models.Node{ID: 1, Name: "Active Node", Type: "cascade", IsActive: true}, Online: true, LatencyMs: 12},
		{Node: models.Node{ID: 2, Name: "Disabled Node", Type: "direct", IsActive: false}},
	}
	bot := telegram.NewBot(telegram.Config{
		APIURL:  mockTG.URL,
		Token:   "dummy_token",
		Enabled: true,
		Storage: store,
		NodeLister: func(context.Context) ([]models.NodeWithStatus, error) {
			return nodes, nil
		},
	})

	bot.ProcessMessage(ctx, 42, "admin", "Admin", "/status")
	bot.ProcessMessage(ctx, 42, "admin", "Admin", "/nodes")

	mu.Lock()
	defer mu.Unlock()
	joined := strings.Join(sent, "\n")
	if !strings.Contains(joined, "Active Node") {
		t.Fatalf("expected active node in bot output: %s", joined)
	}
	if strings.Contains(joined, "Disabled Node") {
		t.Fatalf("disabled node leaked into bot output: %s", joined)
	}
}
