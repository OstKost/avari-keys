package telegram_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"sort"
	"testing"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/storage"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/telegram"
)

func TestNodeAlertRecipients(t *testing.T) {
	ctx := context.Background()
	store, cleanup := setupTestStorage(t)
	defer cleanup()

	createUser := func(name string) *models.User {
		t.Helper()
		user, err := store.CreateUser(ctx, name, "password123")
		if err != nil {
			t.Fatal(err)
		}
		return user
	}
	owner := createUser("owner")
	other := createUser("other")
	disabled := createUser("disabled")
	adminOwner := createUser("adminowner")
	node, err := store.CreateNode(ctx, "Cascade", "cascade", "NL", "", "http://localhost:8081", "key", false, false, false)
	if err != nil {
		t.Fatal(err)
	}
	otherNode, err := store.CreateNode(ctx, "Other", "direct", "DE", "", "http://localhost:8082", "key", false, false, false)
	if err != nil {
		t.Fatal(err)
	}
	createKey := func(userID, nodeID int64, name string) int64 {
		t.Helper()
		key, err := store.CreateClientConfig(ctx, userID, nodeID, name, name)
		if err != nil {
			t.Fatal(err)
		}
		return key.ID
	}
	first := createKey(owner.ID, node.ID, "phone")
	second := createKey(owner.ID, node.ID, "laptop")
	createKey(other.ID, otherNode.ID, "other")
	createKey(disabled.ID, node.ID, "disabled")
	createKey(adminOwner.ID, node.ID, "admin")
	chats := []models.TelegramChat{
		{ChatID: 1, UserID: &owner.ID, AlertsEnabled: true},
		{ChatID: 2, UserID: &other.ID, AlertsEnabled: true},
		{ChatID: 3, UserID: &disabled.ID, AlertsEnabled: false},
		{ChatID: 4, IsAdmin: true, AlertsEnabled: true},
		{ChatID: 5, UserID: &adminOwner.ID, IsAdmin: true, AlertsEnabled: true},
		{ChatID: 6, AlertsEnabled: true},
		{ChatID: 7, IsAdmin: true, AlertsEnabled: false},
	}
	for _, chat := range chats {
		if err := store.SaveTelegramChat(ctx, chat); err != nil {
			t.Fatal(err)
		}
	}

	var recipients []int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			ChatID int64 `json:"chat_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		recipients = append(recipients, payload.ChatID)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()
	bot := telegram.NewBot(telegram.Config{APIURL: server.URL, Token: "token", Storage: store})
	target := models.EgressTarget{Interface: "awg1"}
	events := map[string]func(){
		"down":             func() { bot.NotifyNodeDown(*node, "timeout") },
		"recovered":        func() { bot.NotifyNodeRecovered(*node, 20) },
		"blocked":          func() { bot.NotifyNodeBlocked(*node, "blocked") },
		"unblocked":        func() { bot.NotifyNodeUnblocked(*node, 20) },
		"failover":         func() { bot.NotifyCascadeFailover(*node, "awg1", "awg2", "", "", "") },
		"frozen":           func() { bot.NotifyCascadeEgressFrozen(*node, target, true) },
		"egress recovered": func() { bot.NotifyCascadeEgressRecovered(*node, target, true) },
	}
	assertRecipients := func(want []int64) {
		t.Helper()
		sort.Slice(recipients, func(i, j int) bool { return recipients[i] < recipients[j] })
		if !reflect.DeepEqual(recipients, want) {
			t.Fatalf("got recipients %v, want %v", recipients, want)
		}
		recipients = nil
	}
	for name, notify := range events {
		t.Run(name, func(t *testing.T) {
			notify()
			assertRecipients([]int64{1, 4, 5})
		})
	}
	if err := store.DeleteClientConfig(ctx, first); err != nil {
		t.Fatal(err)
	}
	bot.NotifyNodeDown(*node, "timeout")
	assertRecipients([]int64{1, 4, 5})
	if err := store.DeleteClientConfig(ctx, second); err != nil {
		t.Fatal(err)
	}
	bot.NotifyNodeDown(*node, "timeout")
	assertRecipients([]int64{4, 5})
}

func TestNodeAlertOwnerLookupFailureStillNotifiesAdmins(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	store, err := storage.NewSQLiteStorage(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	user, err := store.CreateUser(ctx, "owner", "password123")
	if err != nil {
		t.Fatal(err)
	}
	for _, chat := range []models.TelegramChat{
		{ChatID: 1, UserID: &user.ID, AlertsEnabled: true},
		{ChatID: 2, IsAdmin: true, AlertsEnabled: true},
	} {
		if err := store.SaveTelegramChat(ctx, chat); err != nil {
			t.Fatal(err)
		}
	}
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.ExecContext(ctx, "DROP TABLE client_configs"); err != nil {
		t.Fatal(err)
	}
	var recipients []int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload struct {
			ChatID int64 `json:"chat_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
		}
		recipients = append(recipients, payload.ChatID)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()
	bot := telegram.NewBot(telegram.Config{APIURL: server.URL, Token: "token", Storage: store})
	bot.NotifyNodeDown(models.Node{ID: 1, Name: "node"}, "timeout")
	if !reflect.DeepEqual(recipients, []int64{2}) {
		t.Fatalf("got recipients %v, want only admin", recipients)
	}
}
