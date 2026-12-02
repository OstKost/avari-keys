package master_test

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
)

const (
	realHysteriaVersion = "v2.14.0"
	// Official HyNetworks/hysteria release asset:
	// app/v2.14.0/hysteria-darwin-arm64
	realHysteriaDarwinARM64SHA256 = "c68aa6677f15e572f997b346bcdf193b45a9dc9071b7e9555efffc8694c5ec05"
)

// TestRealHysteriaQUICTrafficAndRevocation launches the official, hash-pinned
// Hysteria server and clients against temporary Master/Slave fixtures and a
// local TLS target. It is opt-in because it executes a real protocol binary.
//
// Download https://github.com/HyNetworks/hysteria/releases/download/app/v2.14.0/hysteria-darwin-arm64,
// verify the published SHA-256 (c68aa6677f15e572f997b346bcdf193b45a9dc9071b7e9555efffc8694c5ec05), chmod it read-only, then run:
// TEST_REAL_HYSTERIA=/path/to/hysteria go test ./internal/master -run '^TestRealHysteriaQUICTrafficAndRevocation$' -count=1 -v -timeout=40s
func TestRealHysteriaQUICTrafficAndRevocation(t *testing.T) {
	binary := os.Getenv("TEST_REAL_HYSTERIA")
	if binary == "" {
		t.Skip("set TEST_REAL_HYSTERIA to the verified Hysteria v2.14.0 binary")
	}
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		t.Fatalf("pinned Hysteria release digest is for darwin/arm64; host is %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	if err := verifyPinnedHysteriaBinary(binary); err != nil {
		t.Fatal(err)
	}

	tempDir := t.TempDir()
	udpPort := freeHysteriaUDPPort(t)
	masterServer, slaveAPI, _, cleanup := setupTestEnvironmentWithHysteria(t, "hysteria.test", udpPort)
	defer cleanup()
	masterAPI := httptest.NewServer(masterServer.Handler())
	defer masterAPI.Close()
	certPath, keyPath, caPath := writeHysteriaTestCertificate(t, tempDir)

	// This test uses a synthetic Master node and its registered test Slave; it
	// does not read or modify Gate state. The real Hysteria process below sends
	// auth requests through that Slave's standard HTTP hook.
	hookURL := slaveAPI.URL + "/api/v1/hysteria/auth"
	serverConfigPath := filepath.Join(tempDir, "hysteria-server.yaml")
	writeHysteriaServerConfig(t, serverConfigPath, net.JoinHostPort("127.0.0.1", fmt.Sprint(udpPort)), certPath, keyPath, hookURL)
	serverProc := startHysteriaProcess(t, binary, 25*time.Second, "server", "-c", serverConfigPath)
	defer stopHysteriaProcess(t, serverProc)

	masterClient := &http.Client{Timeout: 4 * time.Second}
	userToken, nodeID := registerAndActivateMasterTestUser(t, masterClient, masterAPI.URL)
	alice := createMasterHysteriaKey(t, masterClient, masterAPI.URL, userToken, nodeID, "alice-hysteria")
	if alice.Host != "hysteria.test" || alice.Port != strconv.Itoa(udpPort) {
		t.Fatalf("Master profile does not target the synthetic Hysteria listener: host=%q port=%q", alice.Host, alice.Port)
	}

	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "local-hysteria-target")
	}))
	defer target.Close()

	probe := func(name, password string) error {
		t.Helper()
		return runHysteriaClientProbe(t, binary, tempDir, name, password, udpPort, caPath, target.URL, serverProc)
	}
	if alice.Protocol != "hysteria2" {
		t.Fatalf("Master returned protocol %q for Alice", alice.Protocol)
	}
	if err := probe("alice-initial", alice.Password); err != nil {
		t.Fatalf("first verified-TLS QUIC session failed: %v", err)
	}
	wrongCADir := filepath.Join(tempDir, "wrong-ca")
	if err := os.Mkdir(wrongCADir, 0700); err != nil {
		t.Fatal(err)
	}
	_, _, wrongCAPath := writeHysteriaTestCertificate(t, wrongCADir)
	if err := runHysteriaClientProbe(t, binary, tempDir, "alice-wrong-ca", alice.Password, udpPort, wrongCAPath, target.URL, serverProc); err == nil || !strings.Contains(strings.ToLower(err.Error()), "unknown authority") {
		t.Fatalf("TLS accepted an untrusted CA or failed for another reason: %v", err)
	}
	bob := createMasterHysteriaKey(t, masterClient, masterAPI.URL, userToken, nodeID, "bob-hysteria")
	if bob.Password == alice.Password {
		t.Fatal("Master issued the same Hysteria profile credential to both keys")
	}
	if bob.Host != alice.Host || bob.Port != alice.Port {
		t.Fatal("Master returned inconsistent Hysteria endpoint in the second profile")
	}
	if bob.Protocol != "hysteria2" {
		t.Fatalf("Master returned protocol %q for Bob", bob.Protocol)
	}
	if err := probe("bob-initial", bob.Password); err != nil {
		t.Fatalf("second independent verified-TLS QUIC session failed: %v", err)
	}

	deleteResp := masterAPIRequest(t, masterClient, masterAPI.URL, http.MethodDelete, fmt.Sprintf("/api/v1/keys/%d", alice.ID), userToken, nil)
	defer deleteResp.Body.Close()
	if deleteResp.StatusCode != http.StatusOK {
		payload, _ := io.ReadAll(deleteResp.Body)
		t.Fatalf("revoke Alice through Master API: status %d: %s", deleteResp.StatusCode, payload)
	}

	if err := probe("bob-after-alice-revoke", bob.Password); err != nil {
		t.Fatalf("Bob's QUIC session failed after Alice's independent revocation: %v", err)
	}
	if err := probe("alice-after-revoke", alice.Password); err == nil {
		t.Fatal("revoked Alice credential still established a Hysteria QUIC HTTP session")
	}
}

// TestRealHysteriaGateConfigQUICLifecycleAndRevocation drives the real Gate
// HTTP transport/controller through its temporary config and process manager,
// then verifies Master/Slave auth over real Hysteria QUIC sessions. The default
// test above remains an isolated Master/Slave fixture with a directly launched
// Hysteria process; this opt-in adds the Gate layer explicitly.
func TestRealHysteriaGateConfigQUICLifecycleAndRevocation(t *testing.T) {
	binary := os.Getenv("TEST_REAL_HYSTERIA")
	gateDir := os.Getenv("TEST_SERVER_GATE_DIR")
	if binary == "" || gateDir == "" {
		t.Skip("set TEST_REAL_HYSTERIA and TEST_SERVER_GATE_DIR for Gate HTTP + Master/Slave + real QUIC integration")
	}
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		t.Fatalf("pinned Hysteria release digest is for darwin/arm64; host is %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	if err := verifyPinnedHysteriaBinary(binary); err != nil {
		t.Fatal(err)
	}
	gate := startExternalHysteriaGateHarness(t, gateDir, binary)
	t.Cleanup(func() { gate.close(t) })

	masterServer, _, _, cleanup := setupTestEnvironmentWithHysteriaAndSlaveAddr(t, "hysteria.test", gate.Port, "127.0.0.1:8081")
	defer cleanup()
	masterAPI := httptest.NewServer(masterServer.Handler())
	defer masterAPI.Close()
	masterClient := &http.Client{Timeout: 4 * time.Second}

	config := map[string]any{
		"auth_type": "http",
		"auth_url":  "http://127.0.0.1:8081/api/v1/hysteria/auth",
		"port":      gate.Port,
		"cert_path": gate.CertPath,
		"key_path":  gate.KeyPath,
	}
	applyGateHysteriaConfig(t, gate, config)
	applyGateHysteriaConfig(t, gate, config)
	assertGateHysteriaConfig(t, gate)

	userToken, nodeID := registerAndActivateMasterTestUser(t, masterClient, masterAPI.URL)
	alice := createMasterHysteriaKey(t, masterClient, masterAPI.URL, userToken, nodeID, "alice-gate-hysteria")
	if alice.Host != "hysteria.test" || alice.Port != strconv.Itoa(gate.Port) {
		t.Fatalf("Master profile endpoint mismatch: host=%q port=%q, want hysteria.test:%d", alice.Host, alice.Port, gate.Port)
	}
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "local-hysteria-target") }))
	defer target.Close()
	probe := func(name, password string) error {
		t.Helper()
		return runHysteriaClientProbe(t, binary, t.TempDir(), name, password, gate.Port, gate.CertPath, target.URL, nil)
	}
	if err := probe("alice-initial", alice.Password); err != nil {
		t.Fatalf("Alice real QUIC request through Gate config and Slave hook failed: %v; Gate output: %s", err, gate.transcript())
	}
	wrongCADir := t.TempDir()
	_, _, wrongCAPath := writeHysteriaTestCertificate(t, wrongCADir)
	if err := runHysteriaClientProbe(t, binary, t.TempDir(), "alice-wrong-ca", alice.Password, gate.Port, wrongCAPath, target.URL, nil); err == nil || !strings.Contains(strings.ToLower(err.Error()), "unknown authority") {
		t.Fatalf("Gate synthetic TLS accepted an untrusted CA or failed for another reason: %v", err)
	}
	bob := createMasterHysteriaKey(t, masterClient, masterAPI.URL, userToken, nodeID, "bob-gate-hysteria")
	if bob.Password == alice.Password || bob.Protocol != "hysteria2" || bob.Host != alice.Host || bob.Port != alice.Port {
		t.Fatalf("Master returned invalid independent Bob profile: %+v", bob)
	}
	if err := probe("bob-initial", bob.Password); err != nil {
		t.Fatalf("Bob real QUIC request failed: %v; Gate output: %s", err, gate.transcript())
	}

	deleteResp := masterAPIRequest(t, masterClient, masterAPI.URL, http.MethodDelete, fmt.Sprintf("/api/v1/keys/%d", alice.ID), userToken, nil)
	defer deleteResp.Body.Close()
	if deleteResp.StatusCode != http.StatusOK {
		payload, _ := io.ReadAll(deleteResp.Body)
		t.Fatalf("revoke Alice through Master: status=%d body=%s", deleteResp.StatusCode, payload)
	}
	if err := probe("bob-after-alice-revoke", bob.Password); err != nil {
		t.Fatalf("Bob real QUIC request failed after Alice revoke: %v", err)
	}
	if err := probe("alice-after-revoke", alice.Password); err == nil {
		t.Fatal("revoked Alice credential still established a real QUIC HTTP session")
	}
}

type externalHysteriaGateHarness struct {
	cmd       *exec.Cmd
	exit      chan error
	URL       string
	TokenFile string
	Port      int
	CertPath  string
	KeyPath   string
	mu        sync.Mutex
	output    strings.Builder
	stderr    synchronizedTestBuffer
}

func startExternalHysteriaGateHarness(t *testing.T, gateDir, hysteriaBinary string) *externalHysteriaGateHarness {
	t.Helper()
	if _, err := os.Stat(filepath.Join(gateDir, "go.mod")); err != nil {
		t.Fatalf("TEST_SERVER_GATE_DIR must point to the Server Gate checkout: %v", err)
	}
	buildCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	testBinary := filepath.Join(t.TempDir(), "server-gate-hysteria-harness.test")
	build := exec.CommandContext(buildCtx, "go", "test", "-c", "-o", testBinary, "./internal/transport/http")
	build.Dir = gateDir
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("compile isolated Gate Hysteria test harness: %v\n%s", err, output)
	}
	cmd := exec.Command(testBinary, "-test.run=^TestOptInHysteriaLoopbackHTTPHarness$", "-test.v", "-test.timeout=90s")
	cmd.Dir = gateDir
	cmd.Env = append(os.Environ(), "TEST_GATE_HYSTERIA_HARNESS=1", "TEST_REAL_HYSTERIA="+hysteriaBinary)
	harness := &externalHysteriaGateHarness{cmd: cmd, exit: make(chan error, 1)}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	cmd.Stderr = &harness.stderr
	if err := cmd.Start(); err != nil {
		t.Fatalf("start Gate Hysteria harness: %v", err)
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
			const prefix = "GATE_HYSTERIA_HARNESS_READY "
			if !strings.HasPrefix(line, prefix) {
				continue
			}
			var ready struct {
				URL       string `json:"url"`
				TokenFile string `json:"token_file"`
				Port      int    `json:"port"`
				CertPath  string `json:"cert_path"`
				KeyPath   string `json:"key_path"`
			}
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, prefix)), &ready); err != nil {
				harness.forceStop()
				t.Fatalf("decode Gate Hysteria readiness: %v", err)
			}
			if !strings.HasPrefix(ready.URL, "http://127.0.0.1:") || ready.TokenFile == "" || ready.Port == 0 || ready.CertPath == "" || ready.KeyPath == "" {
				harness.forceStop()
				t.Fatalf("invalid Gate Hysteria readiness: %+v", ready)
			}
			harness.URL, harness.TokenFile, harness.Port, harness.CertPath, harness.KeyPath = ready.URL, ready.TokenFile, ready.Port, ready.CertPath, ready.KeyPath
			return harness
		case err := <-harness.exit:
			t.Fatalf("Gate Hysteria harness exited before readiness: %v; stdout=%s stderr=%s", err, harness.transcript(), harness.stderr.String())
		case <-deadline.C:
			harness.forceStop()
			t.Fatalf("Gate Hysteria harness readiness timed out; stdout=%s stderr=%s", harness.transcript(), harness.stderr.String())
		}
	}
}

func (h *externalHysteriaGateHarness) transcript() string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.output.String() + h.stderr.String()
}

func (h *externalHysteriaGateHarness) close(t *testing.T) {
	t.Helper()
	if h.cmd == nil || h.cmd.Process == nil {
		return
	}
	_ = h.cmd.Process.Signal(syscall.SIGTERM)
	select {
	case err := <-h.exit:
		if err != nil {
			t.Errorf("stop Gate Hysteria harness: %v; output=%s", err, h.transcript())
		}
	case <-time.After(7 * time.Second):
		_ = h.cmd.Process.Kill()
		select {
		case <-h.exit:
		case <-time.After(2 * time.Second):
			t.Error("Gate Hysteria harness process did not exit after kill")
		}
	}
}

func (h *externalHysteriaGateHarness) forceStop() {
	if h.cmd == nil || h.cmd.Process == nil {
		return
	}
	_ = h.cmd.Process.Kill()
	select {
	case <-h.exit:
	case <-time.After(2 * time.Second):
	}
}

func applyGateHysteriaConfig(t *testing.T, gate *externalHysteriaGateHarness, config map[string]any) {
	t.Helper()
	tokenData, err := os.ReadFile(gate.TokenFile)
	if err != nil {
		t.Fatalf("read external Gate token file: %v", err)
	}
	resp := masterAPIRequest(t, &http.Client{Timeout: 12 * time.Second}, gate.URL, http.MethodPut, "/hysteria/config", strings.TrimSpace(string(tokenData)), config)
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		payload, _ := io.ReadAll(resp.Body)
		t.Fatalf("apply Gate Hysteria config: status=%d body=%s; Gate harness output=%s", resp.StatusCode, payload, gate.transcript())
	}
}

func assertGateHysteriaConfig(t *testing.T, gate *externalHysteriaGateHarness) {
	t.Helper()
	tokenData, err := os.ReadFile(gate.TokenFile)
	if err != nil {
		t.Fatal(err)
	}
	resp := masterAPIRequest(t, &http.Client{Timeout: 4 * time.Second}, gate.URL, http.MethodGet, "/hysteria/config", strings.TrimSpace(string(tokenData)), nil)
	defer resp.Body.Close()
	var cfg struct {
		AuthType string `json:"auth_type"`
		AuthURL  string `json:"auth_url"`
		CertPath string `json:"cert_path"`
		KeyPath  string `json:"key_path"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&cfg); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("read Gate Hysteria config: status=%d err=%v", resp.StatusCode, err)
	}
	if cfg.AuthType != "http" || cfg.AuthURL != "http://127.0.0.1:8081/api/v1/hysteria/auth" || cfg.CertPath != gate.CertPath || cfg.KeyPath != gate.KeyPath {
		t.Fatalf("reapply changed Slave hook or synthetic TLS: %+v", cfg)
	}
}

type realMasterHysteriaKey struct {
	ID       int64
	Protocol string
	VPNURI   string
	Host     string
	Port     string
	Password string
}

func registerAndActivateMasterTestUser(t *testing.T, client *http.Client, baseURL string) (string, int64) {
	t.Helper()
	register := masterAPIRequest(t, client, baseURL, http.MethodPost, "/api/v1/auth/register", "", models.RegisterRequest{
		Username: "hysteria-user",
		Password: "HysteriaPass123!",
	})
	_ = register.Body.Close()
	if register.StatusCode != http.StatusCreated {
		t.Fatalf("register test Master user: status %d", register.StatusCode)
	}
	adminLogin := masterAPIRequest(t, client, baseURL, http.MethodPost, "/api/v1/auth/login", "", models.LoginRequest{
		Username: "Forve", Password: "AdminPass123!",
	})
	var admin models.LoginResponse
	if err := json.NewDecoder(adminLogin.Body).Decode(&admin); err != nil {
		_ = adminLogin.Body.Close()
		t.Fatalf("decode test admin login: %v", err)
	}
	_ = adminLogin.Body.Close()
	if adminLogin.StatusCode != http.StatusOK || admin.Token == "" {
		t.Fatalf("test admin login failed: status %d", adminLogin.StatusCode)
	}
	usersResp := masterAPIRequest(t, client, baseURL, http.MethodGet, "/api/v1/admin/users", admin.Token, nil)
	var users []models.UserPublic
	if err := json.NewDecoder(usersResp.Body).Decode(&users); err != nil {
		_ = usersResp.Body.Close()
		t.Fatalf("decode Master test users: %v", err)
	}
	_ = usersResp.Body.Close()
	var userID int64
	for _, user := range users {
		if user.Username == "hysteria-user" {
			userID = user.ID
			break
		}
	}
	if userID == 0 {
		t.Fatal("registered test user not found through Master API")
	}
	activate := masterAPIRequest(t, client, baseURL, http.MethodPost, fmt.Sprintf("/api/v1/admin/users/%d/activate", userID), admin.Token, nil)
	_ = activate.Body.Close()
	if activate.StatusCode != http.StatusOK {
		t.Fatalf("activate test user: status %d", activate.StatusCode)
	}
	userLogin := masterAPIRequest(t, client, baseURL, http.MethodPost, "/api/v1/auth/login", "", models.LoginRequest{
		Username: "hysteria-user", Password: "HysteriaPass123!",
	})
	var user models.LoginResponse
	if err := json.NewDecoder(userLogin.Body).Decode(&user); err != nil {
		_ = userLogin.Body.Close()
		t.Fatalf("decode test user login: %v", err)
	}
	_ = userLogin.Body.Close()
	if userLogin.StatusCode != http.StatusOK || user.Token == "" {
		t.Fatalf("test user login failed: status %d", userLogin.StatusCode)
	}
	nodesResp := masterAPIRequest(t, client, baseURL, http.MethodGet, "/api/v1/nodes", user.Token, nil)
	var nodes []models.NodePublic
	if err := json.NewDecoder(nodesResp.Body).Decode(&nodes); err != nil {
		_ = nodesResp.Body.Close()
		t.Fatalf("decode registered test Slave nodes: %v", err)
	}
	_ = nodesResp.Body.Close()
	if nodesResp.StatusCode != http.StatusOK || len(nodes) != 1 || !nodes[0].HasHysteria {
		t.Fatalf("Master did not expose the Hysteria test Slave: status %d nodes=%d", nodesResp.StatusCode, len(nodes))
	}
	return user.Token, nodes[0].ID
}

func createMasterHysteriaKey(t *testing.T, client *http.Client, baseURL, token string, nodeID int64, deviceName string) realMasterHysteriaKey {
	t.Helper()
	resp := masterAPIRequest(t, client, baseURL, http.MethodPost, "/api/v1/keys", token, models.CreateKeyRequest{
		NodeID: nodeID, DeviceName: deviceName, Protocol: "hysteria2",
	})
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		payload, _ := io.ReadAll(resp.Body)
		t.Fatalf("create %s profile through Master API: status %d: %s", deviceName, resp.StatusCode, payload)
	}
	var result struct {
		ID       int64  `json:"id"`
		Protocol string `json:"protocol"`
		VPNURI   string `json:"vpn_uri"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		t.Fatalf("decode Master profile for %s: %v", deviceName, err)
	}
	parsed, err := url.Parse(result.VPNURI)
	if err != nil || parsed.Scheme != "hysteria2" || parsed.User == nil {
		t.Fatalf("Master returned malformed Hysteria profile for %s", deviceName)
	}
	password := parsed.User.Username()
	if password == "" || result.ID == 0 {
		t.Fatalf("Master returned incomplete Hysteria profile for %s", deviceName)
	}
	return realMasterHysteriaKey{ID: result.ID, Protocol: result.Protocol, VPNURI: result.VPNURI, Host: parsed.Hostname(), Port: parsed.Port(), Password: password}
}

func masterAPIRequest(t *testing.T, client *http.Client, baseURL, method, path, token string, body any) *http.Response {
	t.Helper()
	var reader io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = strings.NewReader(string(data))
	}
	req, err := http.NewRequest(method, baseURL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("Master API %s %s: %v", method, path, err)
	}
	return resp
}

func verifyPinnedHysteriaBinary(binary string) error {
	info, err := os.Stat(binary)
	if err != nil {
		return fmt.Errorf("TEST_REAL_HYSTERIA unavailable: %w", err)
	}
	if info.Mode().Perm()&0222 != 0 {
		return fmt.Errorf("TEST_REAL_HYSTERIA must be read-only (mode 0555 or stricter), got %04o", info.Mode().Perm())
	}
	data, err := os.ReadFile(binary)
	if err != nil {
		return fmt.Errorf("read TEST_REAL_HYSTERIA: %w", err)
	}
	digest := sha256.Sum256(data)
	if got := hex.EncodeToString(digest[:]); got != realHysteriaDarwinARM64SHA256 {
		return fmt.Errorf("TEST_REAL_HYSTERIA SHA-256 mismatch: got %s", got)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, binary, "version").CombinedOutput()
	if err != nil {
		return fmt.Errorf("read Hysteria version: %w: %s", err, output)
	}
	version := string(output)
	if !strings.Contains(version, "Version:\t"+realHysteriaVersion) || !strings.Contains(version, "Platform:\tdarwin") || !strings.Contains(version, "Architecture:\tarm64") {
		return fmt.Errorf("TEST_REAL_HYSTERIA is not the pinned %s darwin/arm64 release", realHysteriaVersion)
	}
	return nil
}

func freeHysteriaUDPPort(t *testing.T) int {
	t.Helper()
	conn, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := conn.LocalAddr().(*net.UDPAddr).Port
	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	return port
}

func writeHysteriaTestCertificate(t *testing.T, dir string) (certPath, keyPath, caPath string) {
	t.Helper()
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	caTemplate := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "Hysteria Local Test CA"},
		NotBefore:    now.Add(-time.Minute), NotAfter: now.Add(time.Hour),
		IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, caTemplate, caTemplate, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caCert, err := x509.ParseCertificate(caDER)
	if err != nil {
		t.Fatal(err)
	}
	serverKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	serial, err = rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		t.Fatal(err)
	}
	serverTemplate := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "hysteria.test"},
		DNSNames:     []string{"hysteria.test"},
		NotBefore:    now.Add(-time.Minute), NotAfter: now.Add(time.Hour),
		BasicConstraintsValid: true,
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	serverDER, err := x509.CreateCertificate(rand.Reader, serverTemplate, caCert, &serverKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalPKCS8PrivateKey(serverKey)
	if err != nil {
		t.Fatal(err)
	}
	certPath = filepath.Join(dir, "hysteria-server.crt")
	keyPath = filepath.Join(dir, "hysteria-server.key")
	caPath = filepath.Join(dir, "hysteria-test-ca.crt")
	writeHysteriaTestFile(t, certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: serverDER}))
	writeHysteriaTestFile(t, keyPath, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: keyDER}))
	writeHysteriaTestFile(t, caPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER}))
	return certPath, keyPath, caPath
}

func writeHysteriaTestFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func writeHysteriaServerConfig(t *testing.T, path, listen, certPath, keyPath, hookURL string) {
	t.Helper()
	data := []byte(fmt.Sprintf("listen: %s\ntls:\n  cert: %s\n  key: %s\n  sniGuard: strict\nauth:\n  type: http\n  http:\n    url: %s\nlogLevel: warn\n",
		strconv.Quote(listen), strconv.Quote(certPath), strconv.Quote(keyPath), strconv.Quote(hookURL)))
	writeHysteriaTestFile(t, path, data)
}

func writeHysteriaClientConfig(path, serverAddr, password, caPath, socksAddr string) error {
	data := []byte(fmt.Sprintf("server: %s\nauth: %s\ntls:\n  sni: hysteria.test\n  insecure: false\n  ca: %s\nsocks5:\n  listen: %s\n  disableUDP: true\n",
		strconv.Quote(serverAddr), strconv.Quote(password), strconv.Quote(caPath), strconv.Quote(socksAddr)))
	return os.WriteFile(path, data, 0600)
}

type realHysteriaProcess struct {
	cmd     *exec.Cmd
	cancel  context.CancelFunc
	done    chan struct{}
	waitErr error
	logs    realHysteriaLog
}

func startHysteriaProcess(t *testing.T, binary string, timeout time.Duration, args ...string) *realHysteriaProcess {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	cmd := exec.CommandContext(ctx, binary, args...)
	proc := &realHysteriaProcess{cmd: cmd, cancel: cancel, done: make(chan struct{})}
	cmd.Stdout, cmd.Stderr = &proc.logs, &proc.logs
	if err := cmd.Start(); err != nil {
		cancel()
		t.Fatalf("start Hysteria %s: %v", args[0], err)
	}
	go func() {
		proc.waitErr = cmd.Wait()
		close(proc.done)
	}()
	return proc
}

func stopHysteriaProcess(t *testing.T, proc *realHysteriaProcess) {
	t.Helper()
	if proc == nil || proc.cmd.Process == nil {
		return
	}
	_ = proc.cmd.Process.Kill()
	select {
	case <-proc.done:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for Hysteria process %d; output: %s", proc.cmd.Process.Pid, proc.logs.String())
	}
	proc.cancel()
}

func runHysteriaClientProbe(t *testing.T, binary, dir, name, password string, serverPort int, caPath, targetURL string, server *realHysteriaProcess) error {
	t.Helper()
	serverOutput := "managed by the external Gate harness"
	if server != nil {
		serverOutput = server.logs.String()
	}
	proxyPort := freeHysteriaTCPPort(t)
	configPath := filepath.Join(dir, "client-"+name+".yaml")
	if err := writeHysteriaClientConfig(configPath, net.JoinHostPort("127.0.0.1", fmt.Sprint(serverPort)), password, caPath, net.JoinHostPort("127.0.0.1", fmt.Sprint(proxyPort))); err != nil {
		return err
	}
	proc := startHysteriaProcess(t, binary, 10*time.Second, "client", "-c", configPath)
	defer stopHysteriaProcess(t, proc)
	if err := waitHysteriaTCPPort(proxyPort, proc, 3*time.Second); err != nil {
		return fmt.Errorf("client %s SOCKS listener: %w; client output: %s", name, err, proc.logs.String())
	}
	proxy, _ := url.Parse(fmt.Sprintf("socks5h://127.0.0.1:%d", proxyPort))
	transport := &http.Transport{Proxy: http.ProxyURL(proxy)}
	defer transport.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return err
	}
	resp, err := (&http.Client{Transport: transport, Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		return fmt.Errorf("client %s proxied request: %w; client output: %s; server output: %s", name, err, proc.logs.String(), serverOutput)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("client %s read response: %w", name, err)
	}
	if resp.StatusCode != http.StatusOK || string(body) != "local-hysteria-target" {
		return fmt.Errorf("client %s target returned status=%d body=%q; client output: %s; server output: %s", name, resp.StatusCode, body, proc.logs.String(), serverOutput)
	}
	return nil
}

func freeHysteriaTCPPort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	return port
}

func waitHysteriaTCPPort(port int, proc *realHysteriaProcess, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		select {
		case <-proc.done:
			return fmt.Errorf("Hysteria client exited before SOCKS listener was ready: %v", proc.waitErr)
		default:
		}
		conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", fmt.Sprint(port)), 100*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return nil
		}
		time.Sleep(25 * time.Millisecond)
	}
	return fmt.Errorf("listener did not become ready before timeout")
}

type realHysteriaLog struct {
	mu  sync.Mutex
	buf strings.Builder
}

func (l *realHysteriaLog) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *realHysteriaLog) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}
