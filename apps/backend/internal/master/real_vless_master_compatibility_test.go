package master_test

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/master"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/runner"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/slave"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/storage"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/vless"
)

// TestVlessMasterSlaveGateCRUDAndRevocation exercises Master key CRUD through
// the real Slave handler. By default it uses a local Gate contract fixture; set
// TEST_SERVER_GATE_DIR and TEST_REAL_XRAY to use the isolated real Gate/Xray
// harness in a neighboring checkout. Both modes are opt-in.
func TestVlessMasterSlaveGateCRUDAndRevocation(t *testing.T) {
	if os.Getenv("TEST_VLESS_MASTER_GATE") != "1" {
		t.Skip("set TEST_VLESS_MASTER_GATE=1 to run Master -> Slave -> Gate lifecycle")
	}
	t.Setenv("HYSTERIA_ENABLED", "0")
	t.Setenv("MIERU_ENABLED", "0")
	t.Setenv("ADMIN_USER", "Forve")
	t.Setenv("ADMIN_PASSWORD", "AdminPass123!")

	gateURL, tokenPath := "", ""
	var realHarness *externalGateHarness
	if gateDir := os.Getenv("TEST_SERVER_GATE_DIR"); gateDir != "" {
		realHarness = startExternalGateHarness(t, gateDir, os.Getenv("TEST_REAL_XRAY"))
		t.Cleanup(func() { realHarness.close(t) })
		gateURL, tokenPath = realHarness.URL, realHarness.TokenFile
	} else {
		var err error
		gateURL, tokenPath, err = startMockVlessGate(t)
		if err != nil {
			t.Fatal(err)
		}
	}
	backend, err := vless.NewBackend("127.0.0.1", "gate", gateURL, tokenPath, filepath.Join(t.TempDir(), "no-legacy-config"))
	if err != nil {
		t.Fatal(err)
	}

	dbPath := filepath.Join(t.TempDir(), "master.db")
	store, err := storage.NewSQLiteStorage(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	slaveToken := "temporary-test-slave-token"
	slaveServer := slave.NewServer(slave.Config{APIKey: slaveToken, VlessBackend: backend}, runner.NewMockRunner(true))
	slaveAPI := httptest.NewServer(slaveServer.Handler())
	defer slaveAPI.Close()
	if _, err := store.CreateNode(context.Background(), "VLESS contract test node", "direct", "DE", "", slaveAPI.URL, slaveToken, false, false, false, false, true); err != nil {
		t.Fatal(err)
	}
	masterServer := master.NewServer(master.Config{JWTSecret: "temporary-vless-test-jwt-secret", TelegramBotUsername: "TestBot"}, store)
	masterAPI := httptest.NewServer(masterServer.Handler())
	defer masterAPI.Close()
	client := &http.Client{}

	admin := loginMasterTestUser(t, client, masterAPI.URL, "Forve", "AdminPass123!")
	participants := []struct{ username, password, device string }{
		{"vless-alice", "VlessAlicePass123!", "alice-phone"},
		{"vless-bob", "VlessBobPass123!", "bob-laptop"},
	}
	tokens := make([]string, 0, len(participants))
	for _, participant := range participants {
		register := masterAPIRequest(t, client, masterAPI.URL, http.MethodPost, "/api/v1/auth/register", "", models.RegisterRequest{Username: participant.username, Password: participant.password})
		_ = register.Body.Close()
		if register.StatusCode != http.StatusCreated {
			t.Fatalf("register %s: %d", participant.username, register.StatusCode)
		}
		usersResp := masterAPIRequest(t, client, masterAPI.URL, http.MethodGet, "/api/v1/admin/users", admin, nil)
		var users []models.UserPublic
		if err := json.NewDecoder(usersResp.Body).Decode(&users); err != nil {
			_ = usersResp.Body.Close()
			t.Fatal(err)
		}
		_ = usersResp.Body.Close()
		var userID int64
		for _, user := range users {
			if user.Username == participant.username {
				userID = user.ID
				break
			}
		}
		if userID == 0 {
			t.Fatalf("Master API did not return user %s", participant.username)
		}
		activate := masterAPIRequest(t, client, masterAPI.URL, http.MethodPost, fmt.Sprintf("/api/v1/admin/users/%d/activate", userID), admin, nil)
		_ = activate.Body.Close()
		if activate.StatusCode != http.StatusOK {
			t.Fatalf("activate %s: %d", participant.username, activate.StatusCode)
		}
		tokens = append(tokens, loginMasterTestUser(t, client, masterAPI.URL, participant.username, participant.password))
	}
	nodesResp := masterAPIRequest(t, client, masterAPI.URL, http.MethodGet, "/api/v1/nodes", tokens[0], nil)
	var nodes []models.NodePublic
	if err := json.NewDecoder(nodesResp.Body).Decode(&nodes); err != nil {
		_ = nodesResp.Body.Close()
		t.Fatal(err)
	}
	_ = nodesResp.Body.Close()
	if nodesResp.StatusCode != http.StatusOK || len(nodes) != 1 || !nodes[0].HasVless {
		t.Fatalf("expected registered VLESS Slave: status=%d nodes=%+v", nodesResp.StatusCode, nodes)
	}

	createKey := func(token, device string) (int64, string) {
		t.Helper()
		resp := masterAPIRequest(t, client, masterAPI.URL, http.MethodPost, "/api/v1/keys", token, models.CreateKeyRequest{NodeID: nodes[0].ID, DeviceName: device, Protocol: "vless"})
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusCreated {
			payload, _ := io.ReadAll(resp.Body)
			t.Fatalf("create %s: status=%d body=%s", device, resp.StatusCode, payload)
		}
		var key struct {
			ID     int64  `json:"id"`
			VPNURI string `json:"vpn_uri"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&key); err != nil {
			t.Fatalf("decode %s: %v", device, err)
		}
		if !strings.HasPrefix(key.VPNURI, "vless://") || key.ID == 0 {
			t.Fatalf("incomplete VLESS profile %s: %+v", device, key)
		}
		return key.ID, key.VPNURI
	}
	// Provision Alice first, then verify the exact Gate state before Bob exists.
	aliceID, aliceURI := createKey(tokens[0], participants[0].device)
	assertGateClients(t, backend, 1)
	bobID, bobURI := createKey(tokens[1], participants[1].device)
	assertGateClients(t, backend, 2)
	aliceUUID, err := parseVlessUUID(aliceURI)
	if err != nil {
		t.Fatal(err)
	}
	bobUUID, err := parseVlessUUID(bobURI)
	if err != nil {
		t.Fatal(err)
	}
	if aliceID == bobID || aliceUUID == bobUUID {
		t.Fatal("Master reused participant key identity")
	}
	if realHarness != nil {
		if err := probeMasterVlessTraffic(t, os.Getenv("TEST_REAL_XRAY"), realHarness.Port, aliceURI, realHarness.TargetURL); err != nil {
			t.Fatalf("Alice real Xray request before revoke: %v", err)
		}
		if err := probeMasterVlessTraffic(t, os.Getenv("TEST_REAL_XRAY"), realHarness.Port, bobURI, realHarness.TargetURL); err != nil {
			t.Fatalf("Bob real Xray request before revoke: %v", err)
		}
	}

	deleteAlice := masterAPIRequest(t, client, masterAPI.URL, http.MethodDelete, fmt.Sprintf("/api/v1/keys/%d", aliceID), tokens[0], nil)
	_ = deleteAlice.Body.Close()
	if deleteAlice.StatusCode != http.StatusOK {
		t.Fatalf("revoke Alice: %d", deleteAlice.StatusCode)
	}
	getAlice := masterAPIRequest(t, client, masterAPI.URL, http.MethodGet, fmt.Sprintf("/api/v1/keys/%d", aliceID), tokens[0], nil)
	_ = getAlice.Body.Close()
	if getAlice.StatusCode != http.StatusNotFound {
		t.Fatalf("Alice key survived revoke: %d", getAlice.StatusCode)
	}
	getBob := masterAPIRequest(t, client, masterAPI.URL, http.MethodGet, fmt.Sprintf("/api/v1/keys/%d", bobID), tokens[1], nil)
	_ = getBob.Body.Close()
	if getBob.StatusCode != http.StatusOK {
		t.Fatalf("Bob key affected by Alice revoke: %d", getBob.StatusCode)
	}
	assertGateClients(t, backend, 1)
	if realHarness != nil {
		if err := probeMasterVlessTraffic(t, os.Getenv("TEST_REAL_XRAY"), realHarness.Port, bobURI, realHarness.TargetURL); err != nil {
			t.Fatalf("Bob real Xray request after Alice revoke: %v", err)
		}
		if err := probeMasterVlessTraffic(t, os.Getenv("TEST_REAL_XRAY"), realHarness.Port, aliceURI, realHarness.TargetURL); err == nil {
			t.Fatal("revoked Alice still established a real Xray HTTP request")
		}
	}
}

func startMockVlessGate(t *testing.T) (string, string, error) {
	t.Helper()
	gateListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", "", err
	}
	t.Cleanup(func() { _ = gateListener.Close() })
	gatePort := gateListener.Addr().(*net.TCPAddr).Port
	var gateMu sync.Mutex
	clients := map[string]string{}
	gate := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer temporary-test-gate-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		gateMu.Lock()
		defer gateMu.Unlock()
		switch {
		case r.URL.Path == "/v1/vless/status" && r.Method == http.MethodGet:
			_ = json.NewEncoder(w).Encode(map[string]any{"installed": true, "configured": true, "systemd_active": true, "port": gatePort})
		case r.URL.Path == "/v1/vless/clients" && r.Method == http.MethodGet:
			names := make([]string, 0, len(clients))
			for name := range clients {
				names = append(names, name)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"clients": names})
		case r.URL.Path == "/v1/vless/clients" && r.Method == http.MethodPost:
			var req struct {
				Name string `json:"name"`
			}
			if json.NewDecoder(r.Body).Decode(&req) != nil || req.Name == "" {
				http.Error(w, "invalid client", http.StatusBadRequest)
				return
			}
			id, err := vless.NewUUID()
			if err != nil {
				t.Errorf("generate fixture UUID: %v", err)
				http.Error(w, "failed", 500)
				return
			}
			clients[req.Name] = id
			w.WriteHeader(http.StatusCreated)
			writeMockGateProfile(w, req.Name, id)
		case strings.HasPrefix(r.URL.Path, "/v1/vless/clients/"):
			name := strings.TrimPrefix(r.URL.Path, "/v1/vless/clients/")
			id, ok := clients[name]
			if !ok {
				http.NotFound(w, r)
				return
			}
			if r.Method == http.MethodDelete {
				delete(clients, name)
				w.WriteHeader(http.StatusNoContent)
				return
			}
			if r.Method == http.MethodGet {
				writeMockGateProfile(w, name, id)
				return
			}
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(gate.Close)
	tokenPath := filepath.Join(t.TempDir(), "gate-token")
	if err := os.WriteFile(tokenPath, []byte("temporary-test-gate-token"), 0600); err != nil {
		return "", "", err
	}
	return gate.URL + "/v1", tokenPath, nil
}

func assertGateClients(t *testing.T, backend vless.Backend, want int) {
	t.Helper()
	clients, err := backend.List()
	if err != nil || len(clients) != want {
		t.Fatalf("Gate client list: got=%v err=%v want=%d", clients, err, want)
	}
}

type gateHarnessReady struct {
	URL       string `json:"url"`
	TokenFile string `json:"token_file"`
	Port      int    `json:"port"`
	TargetURL string `json:"target_url"`
}

type externalGateHarness struct {
	cmd       *exec.Cmd
	exit      chan error
	URL       string
	TokenFile string
	Port      int
	TargetURL string
	mu        sync.Mutex
	output    strings.Builder
	stderr    synchronizedTestBuffer
}

func startExternalGateHarness(t *testing.T, gateDir, xrayBinary string) *externalGateHarness {
	t.Helper()
	if xrayBinary == "" {
		t.Fatal("TEST_REAL_XRAY must point to the verified Xray binary for the external Gate harness")
	}
	if _, err := os.Stat(filepath.Join(gateDir, "go.mod")); err != nil {
		t.Fatalf("TEST_SERVER_GATE_DIR must point to the Server Gate checkout: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	binary := filepath.Join(t.TempDir(), "server-gate-harness.test")
	build := exec.CommandContext(ctx, "go", "test", "-c", "-o", binary, "./internal/transport/http")
	build.Dir = gateDir
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("compile isolated Server Gate test harness: %v\n%s", err, output)
	}
	cmd := exec.Command(binary, "-test.run=^TestOptInVlessLoopbackHTTPHarness$", "-test.v", "-test.timeout=90s")
	cmd.Dir = gateDir
	cmd.Env = append(os.Environ(), "TEST_GATE_XRAY_HARNESS=1", "TEST_REAL_XRAY="+xrayBinary)
	harness := &externalGateHarness{cmd: cmd, exit: make(chan error, 1)}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = &harness.stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start Server Gate harness: %v", err)
	}
	lines := make(chan string, 64)
	go func() {
		scanner := bufio.NewScanner(stdout)
		for scanner.Scan() {
			line := scanner.Text()
			harness.mu.Lock()
			harness.output.WriteString(line + "\n")
			harness.mu.Unlock()
			select {
			case lines <- line:
			default:
			}
		}
	}()
	go func() { harness.exit <- cmd.Wait() }()
	deadline := time.NewTimer(45 * time.Second)
	defer deadline.Stop()
	for {
		select {
		case line := <-lines:
			const prefix = "GATE_HARNESS_READY "
			if !strings.HasPrefix(line, prefix) {
				continue
			}
			var ready gateHarnessReady
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, prefix)), &ready); err != nil {
				harness.forceStop()
				t.Fatalf("decode Gate harness readiness: %v; output=%s stderr=%s", err, harness.transcript(), harness.stderr.String())
			}
			if !strings.HasPrefix(ready.URL, "http://127.0.0.1:") || ready.TokenFile == "" || ready.Port == 0 || ready.TargetURL == "" {
				harness.forceStop()
				t.Fatalf("incomplete or non-loopback Gate harness readiness: %+v", ready)
			}
			harness.URL, harness.TokenFile, harness.Port, harness.TargetURL = ready.URL, ready.TokenFile, ready.Port, ready.TargetURL
			return harness
		case err := <-harness.exit:
			t.Fatalf("Server Gate harness exited before readiness: %v; output=%s stderr=%s", err, harness.transcript(), harness.stderr.String())
		case <-deadline.C:
			harness.forceStop()
			t.Fatalf("Server Gate harness readiness timed out; output=%s stderr=%s", harness.transcript(), harness.stderr.String())
		}
	}
}

type synchronizedTestBuffer struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (b *synchronizedTestBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *synchronizedTestBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func (h *externalGateHarness) transcript() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.output.String()
}

func (h *externalGateHarness) close(t *testing.T) {
	t.Helper()
	if h.cmd == nil || h.cmd.Process == nil {
		return
	}
	_ = h.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case err := <-h.exit:
		if err != nil {
			t.Errorf("stop Server Gate harness: %v; output=%s", err, h.transcript())
		}
	case <-time.After(7 * time.Second):
		_ = h.cmd.Process.Kill()
		select {
		case <-h.exit:
		case <-time.After(2 * time.Second):
			t.Errorf("Server Gate harness process did not exit after kill")
		}
	}
}

func (h *externalGateHarness) forceStop() {
	if h.cmd != nil && h.cmd.Process != nil {
		_ = h.cmd.Process.Kill()
		select {
		case <-h.exit:
		case <-time.After(2 * time.Second):
		}
	}
}

func probeMasterVlessTraffic(t *testing.T, xrayBinary string, serverPort int, profileURI, targetURL string) error {
	t.Helper()
	uri, err := url.Parse(profileURI)
	if err != nil || uri.Scheme != "vless" || uri.User == nil {
		return fmt.Errorf("invalid Master VLESS profile URI")
	}
	port, err := strconv.Atoi(uri.Port())
	if err != nil || port != serverPort {
		return fmt.Errorf("Master profile endpoint port %q, want %d", uri.Port(), serverPort)
	}
	query := uri.Query()
	socksPort, err := freeVlessProbePort()
	if err != nil {
		return err
	}
	clientConfig := map[string]any{
		"log":       map[string]any{"loglevel": "warning"},
		"inbounds":  []any{map[string]any{"listen": "127.0.0.1", "port": socksPort, "protocol": "socks", "settings": map[string]any{"udp": false}}},
		"outbounds": []any{map[string]any{"tag": "master-vless", "protocol": "vless", "settings": map[string]any{"vnext": []any{map[string]any{"address": "127.0.0.1", "port": port, "users": []any{map[string]any{"id": uri.User.Username(), "encryption": "none", "flow": query.Get("flow")}}}}}, "streamSettings": map[string]any{"network": "tcp", "security": "reality", "realitySettings": map[string]any{"serverName": query.Get("sni"), "fingerprint": query.Get("fp"), "publicKey": query.Get("pbk"), "shortId": query.Get("sid")}}}},
	}
	configBytes, err := json.Marshal(clientConfig)
	if err != nil {
		return err
	}
	configPath := filepath.Join(t.TempDir(), "client.json")
	if err := os.WriteFile(configPath, configBytes, 0600); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, xrayBinary, "run", "-c", configPath)
	var logs synchronizedTestBuffer
	cmd.Stdout, cmd.Stderr = &logs, &logs
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	defer func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
		}
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	}()
	if !waitVlessProbePort(socksPort, 3*time.Second) {
		return fmt.Errorf("Xray client SOCKS listener failed; output=%s", logs.String())
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(socksPort)), time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(4 * time.Second))
	if _, err := conn.Write([]byte{5, 1, 0}); err != nil {
		return err
	}
	methodReply := make([]byte, 2)
	if _, err := io.ReadFull(conn, methodReply); err != nil || methodReply[0] != 5 || methodReply[1] != 0 {
		return fmt.Errorf("SOCKS auth negotiation failed: reply=%v err=%v", methodReply, err)
	}
	target, err := url.Parse(targetURL)
	if err != nil {
		return err
	}
	targetPort, err := strconv.Atoi(target.Port())
	if err != nil {
		return err
	}
	ip := net.ParseIP(target.Hostname()).To4()
	if ip == nil {
		return fmt.Errorf("test target is not loopback IPv4: %s", target.Hostname())
	}
	request := []byte{5, 1, 0, 1, ip[0], ip[1], ip[2], ip[3], byte(targetPort >> 8), byte(targetPort)}
	if _, err := conn.Write(request); err != nil {
		return err
	}
	connectReply := make([]byte, 10)
	if _, err := io.ReadFull(conn, connectReply); err != nil || connectReply[1] != 0 {
		return fmt.Errorf("SOCKS CONNECT failed: reply=%v err=%v", connectReply, err)
	}
	if _, err := fmt.Fprintf(conn, "GET / HTTP/1.1\r\nHost: %s\r\nConnection: close\r\n\r\n", target.Host); err != nil {
		return err
	}
	response, err := http.ReadResponse(bufio.NewReader(conn), &http.Request{Method: http.MethodGet})
	if err != nil {
		return fmt.Errorf("read proxied HTTP response: %w; Xray output=%s", err, logs.String())
	}
	body, err := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if err != nil {
		return err
	}
	if response.StatusCode != http.StatusOK || string(body) != "local-vless-target" {
		return fmt.Errorf("proxied target response status=%d body=%q", response.StatusCode, body)
	}
	return nil
}

func freeVlessProbePort() (int, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer listener.Close()
	return listener.Addr().(*net.TCPAddr).Port, nil
}

func waitVlessProbePort(port int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 100*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return true
		}
		time.Sleep(25 * time.Millisecond)
	}
	return false
}

func writeMockGateProfile(w http.ResponseWriter, name, uuid string) {
	_ = json.NewEncoder(w).Encode(map[string]any{
		"name": name, "uuid": uuid, "port": 443,
		"public_key": base64.RawURLEncoding.EncodeToString(make([]byte, 32)),
		"short_id":   "ab", "sni": "example.test", "flow": "xtls-rprx-vision", "fingerprint": "chrome",
	})
}

func loginMasterTestUser(t *testing.T, client *http.Client, baseURL, username, password string) string {
	t.Helper()
	resp := masterAPIRequest(t, client, baseURL, http.MethodPost, "/api/v1/auth/login", "", models.LoginRequest{Username: username, Password: password})
	defer resp.Body.Close()
	var result models.LoginResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil || resp.StatusCode != http.StatusOK || result.Token == "" {
		t.Fatalf("login %s: status=%d err=%v", username, resp.StatusCode, err)
	}
	return result.Token
}

func parseVlessUUID(raw string) (string, error) {
	uri, err := url.Parse(raw)
	if err != nil || uri.Scheme != "vless" || uri.User == nil {
		return "", fmt.Errorf("invalid VLESS URI")
	}
	return uri.User.Username(), nil
}
