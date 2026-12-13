package monitor

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/storage"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/telegram"
)

// The guest harness drives real SSH bans and the Slave process while this test
// runs in the banned namespace. Telegram requests remain on loopback.
func TestSSHBanHealthAndAlertsVM(t *testing.T) {
	control := os.Getenv("TEST_SSH_BAN_VM_CONTROL")
	if control == "" {
		t.Skip("run scripts/test_fail2ban_bootstrap_vm.sh for the isolated fail2ban integration")
	}
	t.Setenv("ADMIN_USER", "fixture-admin")
	t.Setenv("ADMIN_PASSWORD", "fixture-admin-password")
	ctx := t.Context()
	store, err := storage.NewSQLiteStorage(filepath.Join(t.TempDir(), "monitor.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()

	node, err := store.CreateNode(ctx, "Fixture", "direct", "TST", "", "http://192.0.2.1:18081", "fixture-slave-key", false, false, false)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("NETWORK_PROBE_TARGETS", fmt.Sprintf(`[{"node_id":%d,"domain":"fail2ban-node.test","port":8443}]`, node.ID))
	t.Setenv("NETWORK_PROBE_INTERFACE", "")
	if err := store.SaveTelegramChat(ctx, models.TelegramChat{ChatID: 1, IsAdmin: true, AlertsEnabled: true}); err != nil {
		t.Fatal(err)
	}

	delivered := make(chan string, 8)
	telegramFixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Text string }
		if r.Method != http.MethodPost || r.URL.Path != "/botfixture-token/sendMessage" || json.NewDecoder(r.Body).Decode(&body) != nil {
			t.Error("unexpected request to local Telegram fixture")
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		select {
		case delivered <- body.Text:
		default:
			t.Error("too many Telegram requests")
		}
		_, _ = w.Write([]byte(`{"ok":true,"result":{"message_id":1}}`))
	}))
	defer telegramFixture.Close()
	bot := telegram.NewBot(telegram.Config{APIURL: telegramFixture.URL, Token: "fixture-token", Storage: store})
	var events []string
	checker := NewHealthChecker(Config{
		Storage: store, Bot: bot, Interval: time.Minute, Timeout: time.Second, FailureThreshold: 2,
		LogActivity: func(_ models.AuditLogCategory, action, _ string) {
			events = append(events, action)
		},
	})

	for _, stage := range []struct {
		name, server, api, event, alertText string
		online                              bool
	}{
		{name: "baseline", server: "green", api: "available", online: true},
		{name: "one-ban", server: "green", api: "available", online: true},
		{name: "two-bans", server: "green", api: "available", online: true},
		{name: "unban", server: "green", api: "available", online: true},
		{name: "api-stop", server: "red", api: "unavailable", event: "node_down", alertText: "Сервер недоступен"},
		{name: "api-restart", server: "green", api: "available", event: "node_recovered", alertText: "Сервер снова онлайн", online: true},
	} {
		t.Run(stage.name, func(t *testing.T) {
			waitVMCondition(t, "guest did not signal "+stage.name, func() bool {
				_, err := os.Stat(filepath.Join(control, stage.name+".ready"))
				return err == nil
			})
			events = nil
			for range 2 {
				checker.CollectTelemetry(ctx)
				statuses, err := checker.CheckAllNodes(ctx)
				if err != nil || len(statuses) != 1 {
					t.Fatalf("unexpected node list: count=%d, error=%v", len(statuses), err)
				}
				n := statuses[0]
				if stage.online && !n.Online || n.ServerStatus.State != stage.server || n.APIStatus.State != stage.api ||
					n.NetworkStatus.State != "green" {
					t.Fatalf("status: online=%t, server=%s, API=%s, network=%s", n.Online, n.ServerStatus.State, n.APIStatus.State, n.NetworkStatus.State)
				}
			}
			detail, err := checker.GetNodeDetail(ctx, node.ID)
			if err != nil {
				t.Fatal(err)
			}
			if detail.Online != stage.online || stage.online && (detail.Health == nil || !detail.Health.AWGAvailable) {
				t.Fatalf("unexpected health detail: online=%t, health=%+v", detail.Online, detail.Health)
			}
			var wantEvents []string
			if stage.event != "" {
				wantEvents = []string{stage.event}
			}
			if !slices.Equal(events, wantEvents) {
				t.Fatalf("audit actions %v, want %v", events, wantEvents)
			}
			waitVMCondition(t, "alert worker did not drain", func() bool {
				checker.alertMu.Lock()
				defer checker.alertMu.Unlock()
				return !checker.alertWorker
			})
			if stage.alertText != "" {
				select {
				case text := <-delivered:
					if !strings.Contains(text, stage.alertText) {
						t.Fatalf("unexpected local alert %q", text)
					}
				default:
					t.Fatal("expected an alert at the local Telegram endpoint")
				}
			}
			select {
			case text := <-delivered:
				t.Fatalf("extra local alert %q", text)
			default:
			}
			if err := os.WriteFile(filepath.Join(control, stage.name+".done"), nil, 0600); err != nil {
				t.Fatal(err)
			}
		})
		if t.Failed() {
			break
		}
	}
}

func waitVMCondition(t *testing.T, reason string, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if ready() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal(reason)
}
