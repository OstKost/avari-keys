package telegram_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/telegram"
)

func TestUpdateNotificationOnlySubscribedAdmins(t *testing.T) {
	var ids []int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			ChatID int64  `json:"chat_id"`
			Text   string `json:"text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		ids = append(ids, body.ChatID)
		if strings.Contains(body.Text, "<bad>") {
			t.Error("node name was not escaped")
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	store, cleanup := setupTestStorage(t)
	defer cleanup()
	for _, chat := range []models.TelegramChat{{ChatID: 1, IsAdmin: true, AlertsEnabled: true}, {ChatID: 2, IsAdmin: false, AlertsEnabled: true}, {ChatID: 3, IsAdmin: true, AlertsEnabled: false}} {
		if err := store.SaveTelegramChat(context.Background(), chat); err != nil {
			t.Fatal(err)
		}
	}
	bot := telegram.NewBot(telegram.Config{APIURL: server.URL, Token: "secret", Storage: store})
	if err := bot.NotifyUpdate(models.Node{ID: 1, Name: "<bad>"}, "v1.0.0", "v1.1.0"); err != nil {
		t.Fatal(err)
	}
	if len(ids) != 1 || ids[0] != 1 {
		t.Fatalf("unexpected recipients %v", ids)
	}
}
