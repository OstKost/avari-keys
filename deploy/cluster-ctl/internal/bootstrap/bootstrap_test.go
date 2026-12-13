package bootstrap

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/OstKost/avari-keys-mvp/deploy/cluster-ctl/internal/masterclient"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

type recordingExecutor struct {
	command     string
	input       []byte
	err         error
	inputOutput string
	runErr      error
	runOutput   string
}

func (e *recordingExecutor) Run(_ context.Context, command string) (string, error) {
	e.command = command
	return e.runOutput, e.runErr
}
func (e *recordingExecutor) RunWithInput(_ context.Context, command string, input []byte) (string, error) {
	e.command = command
	e.input = append([]byte(nil), input...)
	return e.inputOutput, e.err
}
func (e *recordingExecutor) Close() error { return nil }

type bootstrapFakeExecutor struct {
	runCalls   []string
	inputCalls []string
	inputErr   error
}

func (e *bootstrapFakeExecutor) Run(_ context.Context, command string) (string, error) {
	e.runCalls = append(e.runCalls, command)
	return "Linux aarch64", nil
}

func (e *bootstrapFakeExecutor) RunWithInput(_ context.Context, command string, _ []byte) (string, error) {
	e.inputCalls = append(e.inputCalls, command)
	return "", e.inputErr
}

func (e *bootstrapFakeExecutor) Close() error { return nil }

type protocolHealthResult struct {
	output string
	err    error
}

type protocolHealthExecutor struct {
	healthResults []protocolHealthResult
	healthCalls   int
	commands      []string
}

func (e *protocolHealthExecutor) Run(ctx context.Context, command string) (string, error) {
	e.commands = append(e.commands, command)
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if strings.Contains(command, "curl --fail") {
		var last protocolHealthResult
		for len(e.healthResults) > 0 {
			if err := ctx.Err(); err != nil {
				return "", err
			}
			e.healthCalls++
			last = e.healthResults[0]
			e.healthResults = e.healthResults[1:]
			if last.err == nil {
				if strings.Contains(last.output, `"mieru_available":true`) {
					return "selected protocols healthy", nil
				}
				last = protocolHealthResult{output: "protocols not healthy: mieru_available", err: errors.New("unhealthy protocol")}
			}
		}
		if last.output == "" {
			return "", errors.New("unexpected health request")
		}
		return last.output, last.err
	}
	if strings.Contains(command, "systemd-run --quiet") {
		return "AVARI_FAIL2BAN existing_configuration", nil
	}
	if strings.Contains(command, "uname -s -m") {
		return "Linux x86_64", nil
	}
	if strings.Contains(command, "/etc/avari-keys/slave.env") {
		return strings.Repeat("a", 64), nil
	}
	return "ok", nil
}

func (e *protocolHealthExecutor) RunWithInput(ctx context.Context, command string, _ []byte) (string, error) {
	e.commands = append(e.commands, command)
	return "", ctx.Err()
}

func (e *protocolHealthExecutor) Close() error { return nil }

func TestHysteriaBinaryVerificationPrecedesProvisionAndMasterRegistration(t *testing.T) {
	for _, tc := range []struct {
		name         string
		digest       string
		verifyErr    error
		wantVerified bool
	}{
		{name: "missing expected digest"},
		{name: "target digest mismatch", digest: strings.Repeat("a", 64), verifyErr: errors.New("Hysteria checksum mismatch"), wantVerified: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := &bootstrapFakeExecutor{inputErr: tc.verifyErr}
			o := NewOrchestrator(Config{
				Host: "disposable-node.example.test", Name: "test-node", Type: "direct",
				Protocols: []string{"hysteria2"}, HysteriaSHA256: tc.digest,
				RegisterWithMaster: true, MasterAPIURL: "https://master.example.test",
			})
			o.executorFactory = func(Config) (Executor, error) { return e, nil }
			result := o.Execute(context.Background(), nil)
			if result.Success || result.RegisteredID != "" {
				t.Fatalf("verification failure must stop before registration: success=%t id=%q", result.Success, result.RegisteredID)
			}
			if len(result.Steps) != 3 || result.Steps[2].Status != "failed" {
				t.Fatalf("verification should fail the Gate provisioning step before later steps: %+v", result.Steps)
			}
			if tc.wantVerified {
				if len(e.inputCalls) != 1 || !strings.Contains(e.inputCalls[0], "/usr/local/bin/hysteria") {
					t.Fatalf("expected target ELF verification call, got %v", e.inputCalls)
				}
			} else if len(e.inputCalls) != 0 {
				t.Fatalf("missing operator digest must fail before target verification, got %v", e.inputCalls)
			}
			wantPreflight := []string{
				"uname -s -m", "which ip iptables || true", "ss -tulpn || netstat -tulpn || true",
				"LC_ALL=C ufw status", "LC_ALL=C fail2ban-client get sshd actions",
			}
			if strings.Join(e.runCalls, "\n") != strings.Join(wantPreflight, "\n") {
				t.Fatalf("only read-only preflight commands should run, got %v", e.runCalls)
			}
			if len(result.Warnings) != 1 || result.Warnings[0].Stage != "fail2ban_ssh_scope" {
				t.Fatalf("bootstrap should retain its fail2ban warning: %+v", result.Warnings)
			}
			for _, command := range append(append([]string{}, e.runCalls...), e.inputCalls...) {
				if strings.Contains(command, "/v1/hysteria/config") || strings.Contains(command, "systemctl enable") || strings.Contains(command, "bootstrap") {
					t.Fatalf("configuration or registration ran before verification: %q", command)
				}
			}
		})
	}
}

func TestLoadServerGateArchiveRejectsUnpinnedContent(t *testing.T) {
	archivePath := filepath.Join(t.TempDir(), "server-gate.tar.gz")
	if err := os.WriteFile(archivePath, []byte("not the pinned release"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadServerGateArchive(context.Background(), archivePath); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("expected pinned checksum rejection, got %v", err)
	}
}

func TestInstallServerGateStreamsVerifiedArchiveToRootSetup(t *testing.T) {
	archive := []byte("verified release bytes")
	e := &recordingExecutor{}
	if err := installServerGate(context.Background(), e, archive); err != nil {
		t.Fatal(err)
	}
	if string(e.input) != string(archive) {
		t.Fatalf("archive stdin mismatch: %q", e.input)
	}
	for _, want := range []string{"id -u", "sha256sum -c", "setup --no-tui", "systemctl is-active --quiet avari-server-gate"} {
		if !strings.Contains(e.command, want) {
			t.Errorf("setup command missing %q", want)
		}
	}
	digest := sha256.Sum256(archive)
	if !strings.Contains(e.command, hex.EncodeToString(digest[:])) {
		t.Fatal("setup command does not verify the pinned release checksum on target")
	}
}

func TestInstallServerGateSurfacesRemoteFailure(t *testing.T) {
	e := &recordingExecutor{err: errors.New("setup failed")}
	if err := installServerGate(context.Background(), e, []byte("archive")); err == nil || !strings.Contains(err.Error(), "setup failed") {
		t.Fatalf("expected remote setup error, got %v", err)
	}
}

func TestSlaveAPIKeyIsHighEntropyAndConfiguredOnlyThroughStdin(t *testing.T) {
	key, err := newSlaveAPIKey()
	if err != nil {
		t.Fatal(err)
	}
	if len(key) != 64 {
		t.Fatalf("expected 256-bit hex key, got length %d", len(key))
	}
	e := &recordingExecutor{}
	if err := configureSlaveService(context.Background(), e, Config{Host: "s2.example.test", Protocols: []string{"mieru", "awg"}}, key); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(e.command, key) || !strings.Contains(e.command, "systemctl enable --now avari-slave") {
		t.Fatalf("API key must not appear in remote command; command=%q", e.command)
	}
	if !strings.Contains(e.command, slaveStartupReadinessScript) || strings.Count(e.command, "curl --fail") != 1 {
		t.Fatal("service configuration must use the single bounded startup health check before protocol verification")
	}
	for _, value := range []string{key, "MIERU_ADMIN_URL=http://127.0.0.1:9081/v1", "MIERU_TOKEN_PATH=/etc/avari-server-gate/token", "AWG_PORT=51820"} {
		if !strings.Contains(string(e.input), value) {
			t.Errorf("Slave runtime input missing %q", value)
		}
	}
}

func TestConfigureSlaveServiceWaitsForTransientLoopbackConnectRefusal(t *testing.T) {
	output, status := runSlaveStartupReadiness(t, "transient")
	if status != 0 {
		t.Fatalf("transient connect refusal should recover, status=%d output=%s", status, output)
	}
	for _, want := range []string{"Slave loopback listener and health are ready", "ss_calls=2 curl_calls=2 stop_calls=0"} {
		if !strings.Contains(output, want) {
			t.Errorf("readiness output missing %q: %s", want, output)
		}
	}
}

func TestConfigureSlaveServiceRejectsWildcardBindImmediately(t *testing.T) {
	output, status := runSlaveStartupReadiness(t, "wildcard")
	if status == 0 {
		t.Fatalf("wildcard listener was accepted: %s", output)
	}
	for _, want := range []string{"must bind only 127.0.0.1:8081", "ss_calls=1 curl_calls=0 stop_calls=1"} {
		if !strings.Contains(output, want) {
			t.Errorf("wildcard failure output missing %q: %s", want, output)
		}
	}
}

func TestConfigureSlaveServiceStopsAfterPermanentStartupFailure(t *testing.T) {
	output, status := runSlaveStartupReadiness(t, "permanent")
	if status == 0 {
		t.Fatalf("permanently unavailable health endpoint was accepted: %s", output)
	}
	for _, want := range []string{"readiness timed out after 20 attempts", "ss_calls=20 curl_calls=20 stop_calls=1"} {
		if !strings.Contains(output, want) {
			t.Errorf("persistent failure output missing %q: %s", want, output)
		}
	}
}

func TestConfigureSlaveServiceStopsOnContextCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	e := &cancelingConfigureExecutor{}
	err := configureSlaveService(ctx, e, Config{Host: "node.example.test"}, strings.Repeat("a", 64))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation error, got %v", err)
	}
	if e.stopCalls != 1 || e.stopCommand != "systemctl stop avari-slave" || e.stopContextErr != nil {
		t.Fatalf("unconfirmed Slave was not stopped with an uncancelled cleanup context: %+v", e)
	}
}

type cancelingConfigureExecutor struct {
	stopCalls      int
	stopCommand    string
	stopContextErr error
}

func (e *cancelingConfigureExecutor) Run(ctx context.Context, command string) (string, error) {
	e.stopCalls++
	e.stopCommand = command
	e.stopContextErr = ctx.Err()
	return "", nil
}

func (e *cancelingConfigureExecutor) RunWithInput(ctx context.Context, _ string, _ []byte) (string, error) {
	return "", ctx.Err()
}

func (e *cancelingConfigureExecutor) Close() error { return nil }

func runSlaveStartupReadiness(t *testing.T, scenario string) (string, int) {
	t.Helper()
	script := fmt.Sprintf(`set -eu
scenario=%q
calls_dir=$(mktemp -d)
trap 'rm -rf "$calls_dir"' EXIT
touch "$calls_dir/ss" "$calls_dir/curl" "$calls_dir/stop"
systemctl() {
  case "$1" in
    is-active) return 0 ;;
    stop) printf 'stop\n' >> "$calls_dir/stop"; return 0 ;;
    *) return 0 ;;
  esac
}
ss() {
  printf 'ss\n' >> "$calls_dir/ss"
  if [ "$scenario" = wildcard ]; then
    printf 'LISTEN 0 4096 0.0.0.0:8081 0.0.0.0:*\n'
  else
    printf 'LISTEN 0 4096 127.0.0.1:8081 0.0.0.0:*\n'
  fi
}
curl() {
  printf 'curl\n' >> "$calls_dir/curl"
  curl_calls=$(wc -l < "$calls_dir/curl")
  if [ "$scenario" = permanent ] || { [ "$scenario" = transient ] && [ "$curl_calls" -eq 1 ]; }; then
    printf 'curl: (7) connection refused\n'
    return 7
  fi
  printf '{"status":"ok"}'
}
python3() { grep -Eq '"status"[[:space:]]*:[[:space:]]*"ok"'; }
sleep() { :; }
%s
if wait_for_slave_ready; then status=0; else status=$?; fi
ss_calls=$(wc -l < "$calls_dir/ss" | tr -d '[:space:]')
curl_calls=$(wc -l < "$calls_dir/curl" | tr -d '[:space:]')
stop_calls=$(wc -l < "$calls_dir/stop" | tr -d '[:space:]')
printf 'ss_calls=%%s curl_calls=%%s stop_calls=%%s\n' "$ss_calls" "$curl_calls" "$stop_calls"
exit "$status"
`, scenario, slaveStartupReadinessScript)
	cmd := exec.Command("bash", "-c", script)
	output, err := cmd.CombinedOutput()
	if err == nil {
		return string(output), 0
	}
	if exitErr, ok := err.(*exec.ExitError); ok {
		return string(output), exitErr.ExitCode()
	}
	t.Fatalf("run readiness script: %v", err)
	return string(output), -1
}

func TestInstallSlaveBinaryStreamsAndPinsRelease(t *testing.T) {
	e := &recordingExecutor{}
	binary := []byte("release binary")
	if err := installSlaveBinary(context.Background(), e, binary); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(binary)
	if string(e.input) != string(binary) || !strings.Contains(e.command, hex.EncodeToString(digest[:])) || !strings.Contains(e.command, "/usr/local/bin/avari-slave") {
		t.Fatalf("binary upload/install command invalid: %q", e.command)
	}
}

func TestVerifySelectedProtocolsMapsSupportedFlags(t *testing.T) {
	e := &recordingExecutor{}
	if err := verifySelectedProtocols(context.Background(), e, []string{"awg", "hysteria2", "mieru", "vless"}); err != nil {
		t.Fatal(err)
	}
	for _, field := range []string{"awg_available", "hysteria_available", "mieru_available", "vless_available"} {
		if !strings.Contains(e.command, field) {
			t.Errorf("health verification command missing %s", field)
		}
	}
	if err := verifySelectedProtocols(context.Background(), e, []string{"not-a-protocol"}); err == nil {
		t.Fatal("unknown protocol should not be silently omitted from health verification")
	}
}

func TestVerifySelectedProtocolsReturnsFailure(t *testing.T) {
	e := &recordingExecutor{runErr: errors.New("protocols not healthy")}
	if err := verifySelectedProtocols(context.Background(), e, []string{"mieru"}); err == nil || !strings.Contains(err.Error(), "protocols not healthy") {
		t.Fatalf("expected health failure, got %v", err)
	}
}

func TestVerifySelectedProtocolsRetriesTransientCurlFailure(t *testing.T) {
	e := &protocolHealthExecutor{healthResults: []protocolHealthResult{
		{output: "curl: (7) connection refused", err: errors.New("exit status 7")},
		{output: `{"mieru_available":true}`},
	}}
	if err := verifySelectedProtocols(context.Background(), e, []string{"mieru"}); err != nil {
		t.Fatal(err)
	}
	if e.healthCalls != 2 {
		t.Fatalf("expected retry then healthy response, got %d calls", e.healthCalls)
	}
	cmd := e.commands[len(e.commands)-1]
	for _, want := range []string{"-lt 20", "--max-time 1", "sleep 0.25", "h.get(k) is not True"} {
		if !strings.Contains(cmd, want) {
			t.Errorf("bounded retry command missing %q", want)
		}
	}
}

func TestVerifySelectedProtocolsReportsPersistentUnhealthyProtocol(t *testing.T) {
	e := &protocolHealthExecutor{healthResults: []protocolHealthResult{{
		output: "selected protocol health verification timed out after 20 attempts: protocols not healthy: mieru_available",
		err:    errors.New("exit status 1"),
	}}}
	err := verifySelectedProtocols(context.Background(), e, []string{"mieru"})
	if err == nil || !strings.Contains(err.Error(), "bounded readiness wait") || !strings.Contains(err.Error(), "mieru_available") {
		t.Fatalf("expected clear persistent health failure, got %v", err)
	}
}

func TestVerifySelectedProtocolsStopsWhenContextIsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	e := &protocolHealthExecutor{healthResults: []protocolHealthResult{{output: `{"mieru_available":true}`}}}
	err := verifySelectedProtocols(ctx, e, []string{"mieru"})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation to stop readiness wait, got %v", err)
	}
	if e.healthCalls != 0 {
		t.Fatalf("health checks continued after cancellation: %d", e.healthCalls)
	}
}

func TestProtocolHealthFailureStopsBeforeMasterRegistration(t *testing.T) {
	dir := t.TempDir()
	archivePath := filepath.Join(dir, "gate.tar.gz")
	archive := []byte("test server gate archive")
	if err := os.WriteFile(archivePath, archive, 0600); err != nil {
		t.Fatal(err)
	}
	archiveHash := sha256.Sum256(archive)
	t.Setenv("AVARI_SERVER_GATE_SHA256", hex.EncodeToString(archiveHash[:]))
	slavePath := filepath.Join(dir, "slave")
	slave := make([]byte, 64)
	copy(slave, []byte{0x7f, 'E', 'L', 'F', 2, 1, 1})
	binary.LittleEndian.PutUint16(slave[16:], 2)
	binary.LittleEndian.PutUint16(slave[18:], 62)
	binary.LittleEndian.PutUint32(slave[20:], 1)
	binary.LittleEndian.PutUint16(slave[52:], 64)
	slave = append(slave, []byte("SLAVE_HOST")...)
	if err := os.WriteFile(slavePath, slave, 0600); err != nil {
		t.Fatal(err)
	}
	slaveHash := sha256.Sum256(slave)
	t.Setenv("AVARI_SLAVE_BINARY", slavePath)
	t.Setenv("AVARI_SLAVE_SHA256", hex.EncodeToString(slaveHash[:]))
	e := &protocolHealthExecutor{healthResults: []protocolHealthResult{{
		output: "selected protocol health verification timed out after 20 attempts: protocols not healthy: mieru_available",
		err:    errors.New("exit status 1"),
	}}}
	o := NewOrchestrator(Config{
		Host: "disposable-node.example.test", Name: "test-node", Type: "direct",
		Protocols: []string{"mieru"}, ServerGateArchivePath: archivePath,
		RegisterWithMaster: true, MasterAPIURL: "https://master.example.test",
	})
	o.executorFactory = func(Config) (Executor, error) { return e, nil }
	result := o.Execute(context.Background(), nil)
	if result.Success || result.RegisteredID != "" {
		t.Fatalf("health failure must stop before registration: %+v", result)
	}
	if len(result.Steps) != 3 || result.Steps[2].Status != "failed" {
		t.Fatalf("expected protocol verification to fail before registration step: %+v", result.Steps)
	}
	if e.healthCalls == 0 {
		t.Fatal("expected protocol health checks to run")
	}
	for _, command := range e.commands {
		if strings.Contains(command, "RegisterNode") || strings.Contains(command, "update-mode") {
			t.Fatalf("registration side effect ran after health failure: %q", command)
		}
	}
}

func TestSlaveStartupReadinessFailureStopsBeforeMasterRegistration(t *testing.T) {
	dir := t.TempDir()
	archivePath := filepath.Join(dir, "gate.tar.gz")
	archive := []byte("test server gate archive")
	if err := os.WriteFile(archivePath, archive, 0600); err != nil {
		t.Fatal(err)
	}
	archiveHash := sha256.Sum256(archive)
	t.Setenv("AVARI_SERVER_GATE_SHA256", hex.EncodeToString(archiveHash[:]))
	slavePath := filepath.Join(dir, "slave")
	slave := make([]byte, 64)
	copy(slave, []byte{0x7f, 'E', 'L', 'F', 2, 1, 1})
	binary.LittleEndian.PutUint16(slave[16:], 2)
	binary.LittleEndian.PutUint16(slave[18:], 62)
	binary.LittleEndian.PutUint32(slave[20:], 1)
	binary.LittleEndian.PutUint16(slave[52:], 64)
	slave = append(slave, []byte("SLAVE_HOST")...)
	if err := os.WriteFile(slavePath, slave, 0600); err != nil {
		t.Fatal(err)
	}
	slaveHash := sha256.Sum256(slave)
	t.Setenv("AVARI_SLAVE_BINARY", slavePath)
	t.Setenv("AVARI_SLAVE_SHA256", hex.EncodeToString(slaveHash[:]))
	var registrationCalls atomic.Int32
	master := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		registrationCalls.Add(1)
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":42}`))
	}))
	defer master.Close()
	e := &slaveStartupFailureExecutor{protocolHealthExecutor: &protocolHealthExecutor{}}
	o := NewOrchestrator(Config{
		Host: "disposable-node.example.test", Name: "test-node", Type: "direct",
		Protocols: []string{"mieru"}, ServerGateArchivePath: archivePath,
		RegisterWithMaster: true, MasterAPIURL: master.URL,
	})
	o.executorFactory = func(Config) (Executor, error) { return e, nil }
	result := o.Execute(context.Background(), nil)
	if result.Success || result.RegisteredID != "" {
		t.Fatalf("startup readiness failure must stop before registration: %+v", result)
	}
	if len(result.Steps) != 3 || result.Steps[2].Status != "failed" {
		t.Fatalf("expected Slave setup to fail before protocol checks: %+v", result.Steps)
	}
	if registrationCalls.Load() != 0 {
		t.Fatalf("Master registration ran without a ready loopback listener and health: %d calls", registrationCalls.Load())
	}
}

type slaveStartupFailureExecutor struct {
	*protocolHealthExecutor
}

func (e *slaveStartupFailureExecutor) RunWithInput(ctx context.Context, command string, input []byte) (string, error) {
	e.commands = append(e.commands, command)
	if strings.Contains(command, "wait_for_slave_ready") {
		return "Slave loopback readiness timed out", errors.New("startup health unavailable")
	}
	return e.protocolHealthExecutor.RunWithInput(ctx, command, input)
}

func TestReuseSlaveAPIKey(t *testing.T) {
	key := strings.Repeat("a", 64)
	e := &recordingExecutor{runOutput: key}
	got, err := reuseSlaveAPIKey(context.Background(), e)
	if err != nil || got != key {
		t.Fatalf("existing key was not preserved: %v", err)
	}
	e.runOutput = "legacy-key"
	if _, err := reuseSlaveAPIKey(context.Background(), e); err == nil {
		t.Fatal("invalid existing key must not be overwritten")
	}
	e.runOutput = ""
	got, err = reuseSlaveAPIKey(context.Background(), e)
	if err != nil || len(got) != 64 {
		t.Fatalf("new key was not generated: %v", err)
	}
}

func TestMieruProvisionPreservesUsersAndChecksRevision(t *testing.T) {
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Error("missing Gate authentication")
			w.WriteHeader(401)
			return
		}
		paths = append(paths, r.Method+" "+r.URL.Path)
		switch r.URL.Path {
		case "/v1/config":
			if r.Method == "GET" {
				_, _ = w.Write([]byte(`{"revision":"rev1","portBindings":[{"port":1234,"protocol":"TCP"}],"users":[{"name":"existing"}]}`))
				return
			}
			var req struct {
				Revision string                     `json:"base_revision"`
				Config   map[string]json.RawMessage `json:"config"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
			}
			if req.Revision != "rev1" || len(req.Config) != 1 || req.Config["users"] != nil || !strings.Contains(string(req.Config["portBindings"]), "28443") || !strings.Contains(string(req.Config["portBindings"]), "1234") {
				t.Errorf("unsafe config patch: %+v", req)
			}
		case "/v1/status":
			_, _ = w.Write([]byte(`{"mita":{"proxy_running":false}}`))
			return
		}
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	tokenFile := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tokenFile, []byte("test-token"), 0600); err != nil {
		t.Fatal(err)
	}
	script := strings.ReplaceAll(mieruProvisionScript, "/etc/avari-server-gate/token", tokenFile)
	script = strings.ReplaceAll(script, "http://127.0.0.1:9081", server.URL)
	script = strings.ReplaceAll(script, "except Exception:\n        raise SystemExit(", "except Exception as e:\n        print(repr(e))\n        raise SystemExit(")
	cmd := exec.Command("python3", "-c", script)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("provision: %v: %s", err, out)
	}
	if strings.Join(paths, ",") != "POST /v1/installation,GET /v1/config,PUT /v1/config,GET /v1/status,POST /v1/service" {
		t.Fatalf("unexpected calls: %v", paths)
	}
}

func runMieruProvisionScript(t *testing.T, statusCode int, statusBody string, users any) ([]string, string, error) {
	t.Helper()
	var paths []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.Method+" "+r.URL.Path)
		switch r.URL.Path {
		case "/v1/config":
			_, _ = w.Write([]byte(fmt.Sprintf(`{"revision":"rev1","portBindings":[{"port":28443,"protocol":"TCP"}],"users":%s}`, mustJSON(t, users))))
		case "/v1/status":
			w.WriteHeader(statusCode)
			_, _ = w.Write([]byte(statusBody))
		default:
			_, _ = w.Write([]byte(`{}`))
		}
	}))
	defer server.Close()
	tokenFile := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tokenFile, []byte("test-token"), 0600); err != nil {
		t.Fatal(err)
	}
	script := strings.ReplaceAll(mieruProvisionScript, "/etc/avari-server-gate/token", tokenFile)
	script = strings.ReplaceAll(script, "http://127.0.0.1:9081", server.URL)
	cmd := exec.Command("python3", "-c", script)
	out, err := cmd.CombinedOutput()
	return paths, string(out), err
}

func TestMieruProvisionUsesNestedStatusAndFailsClosed(t *testing.T) {
	registeredUsers := []map[string]string{{"name": "registered"}}
	tests := []struct {
		name          string
		statusCode    int
		statusBody    string
		users         any
		wantService   bool
		wantPending   bool
		wantErr       bool
		wantErrorText string
	}{
		{name: "active is not restarted", statusCode: http.StatusOK, statusBody: `{"mita":{"proxy_running":true}}`, wantErr: false},
		{name: "stopped starts with registered user", statusCode: http.StatusOK, statusBody: `{"mita":{"proxy_running":false}}`, users: registeredUsers, wantService: true},
		{name: "stopped without user awaits the first Master key", statusCode: http.StatusOK, statusBody: `{"mita":{"proxy_running":false}}`, users: []map[string]string{}, wantPending: true},
		{name: "Gate null users DTO is empty and awaits the first Master key", statusCode: http.StatusOK, statusBody: `{"mita":{"proxy_running":false}}`, wantPending: true},
		{name: "stopped with malformed users fails closed", statusCode: http.StatusOK, statusBody: `{"mita":{"proxy_running":false}}`, users: "unexpected", wantErr: true, wantErrorText: "refusing Mieru cold start"},
		{name: "legacy top level field rejected", statusCode: http.StatusOK, statusBody: `{"proxy_running":true}`, wantErr: true, wantErrorText: "mita.proxy_running"},
		{name: "malformed nested field rejected", statusCode: http.StatusOK, statusBody: `{"mita":{"proxy_running":"true"}}`, wantErr: true, wantErrorText: "mita.proxy_running"},
		{name: "unavailable status rejected", statusCode: http.StatusServiceUnavailable, statusBody: `{"error":"unavailable"}`, wantErr: true, wantErrorText: "GET /status failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			paths, output, err := runMieruProvisionScript(t, tt.statusCode, tt.statusBody, tt.users)
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, output=%s", err, output)
			}
			if tt.wantErrorText != "" && !strings.Contains(output, tt.wantErrorText) {
				t.Fatalf("output %q does not contain %q", output, tt.wantErrorText)
			}
			gotService := strings.Contains(strings.Join(paths, ","), "POST /v1/service")
			if gotService != tt.wantService {
				t.Fatalf("service call = %t, paths = %v", gotService, paths)
			}
			if gotPending := strings.Contains(output, "mieru_awaiting_first_user"); gotPending != tt.wantPending {
				t.Fatalf("pending output = %t, output=%s", gotPending, output)
			}
		})
	}
}

func TestMieruProvisionDoesNotFollowRedirectsWithGateToken(t *testing.T) {
	var redirected atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/config" {
			http.Redirect(w, r, "/v1/redirected", http.StatusTemporaryRedirect)
			return
		}
		if r.URL.Path == "/v1/redirected" {
			redirected.Store(true)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer server.Close()
	tokenFile := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(tokenFile, []byte("test-token"), 0600); err != nil {
		t.Fatal(err)
	}
	script := strings.ReplaceAll(mieruProvisionScript, "/etc/avari-server-gate/token", tokenFile)
	script = strings.ReplaceAll(script, "http://127.0.0.1:9081", server.URL)
	cmd := exec.Command("python3", "-c", script)
	if out, err := cmd.CombinedOutput(); err == nil {
		t.Fatalf("redirected authenticated request must fail, output=%s", out)
	}
	if redirected.Load() {
		t.Fatal("Gate token was forwarded to a redirect target")
	}
}

type mieruPendingExecutor struct {
	*protocolHealthExecutor
	provisionOutput string
	envInputs       [][]byte
}

func (e *mieruPendingExecutor) RunWithInput(ctx context.Context, command string, input []byte) (string, error) {
	e.commands = append(e.commands, command)
	switch {
	case command == "python3 -":
		return e.provisionOutput, nil
	case strings.Contains(command, "cat > /etc/avari-keys/slave.env"):
		e.envInputs = append(e.envInputs, append([]byte(nil), input...))
	}
	return "", ctx.Err()
}

func (e *mieruPendingExecutor) slaveEnv() string {
	if len(e.envInputs) == 0 {
		return ""
	}
	return string(e.envInputs[len(e.envInputs)-1])
}

func writeMieruBootstrapInputs(t *testing.T, managedStart bool) string {
	t.Helper()
	dir := t.TempDir()
	archivePath := filepath.Join(dir, "gate.tar.gz")
	archive := []byte("test server gate archive")
	if err := os.WriteFile(archivePath, archive, 0600); err != nil {
		t.Fatal(err)
	}
	archiveHash := sha256.Sum256(archive)
	t.Setenv("AVARI_SERVER_GATE_SHA256", hex.EncodeToString(archiveHash[:]))
	slavePath := filepath.Join(dir, "slave")
	slave := make([]byte, 64)
	copy(slave, []byte{0x7f, 'E', 'L', 'F', 2, 1, 1})
	binary.LittleEndian.PutUint16(slave[16:], 2)
	binary.LittleEndian.PutUint16(slave[18:], 62)
	binary.LittleEndian.PutUint32(slave[20:], 1)
	binary.LittleEndian.PutUint16(slave[52:], 64)
	slave = append(slave, []byte("SLAVE_HOST")...)
	if managedStart {
		slave = append(slave, []byte("MIERU_MANAGED_START")...)
	}
	if err := os.WriteFile(slavePath, slave, 0600); err != nil {
		t.Fatal(err)
	}
	slaveHash := sha256.Sum256(slave)
	t.Setenv("AVARI_SLAVE_BINARY", slavePath)
	t.Setenv("AVARI_SLAVE_SHA256", hex.EncodeToString(slaveHash[:]))
	return archivePath
}

func TestMieruAwaitingFirstUserRegistersConfiguredCapability(t *testing.T) {
	archivePath := writeMieruBootstrapInputs(t, true)
	e := &mieruPendingExecutor{protocolHealthExecutor: &protocolHealthExecutor{}, provisionOutput: "mieru_awaiting_first_user\n"}
	var registered masterclient.RegisterNodePayload
	master := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut && r.URL.Path == "/api/v1/admin/nodes/bootstrap" {
			if err := json.NewDecoder(r.Body).Decode(&registered); err != nil {
				t.Error(err)
			}
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"id":42}`))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer master.Close()

	previousFactory := masterClientFactory
	masterClientFactory = func(baseURL, token string) *masterclient.Client {
		c := masterclient.NewClient(baseURL, token)
		c.HTTPClient = master.Client()
		return c
	}
	defer func() { masterClientFactory = previousFactory }()

	o := NewOrchestrator(Config{
		Host: "disposable-node.example.test", Name: "test-node", Type: "direct",
		Protocols: []string{"mieru"}, ServerGateArchivePath: archivePath,
		RegisterWithMaster: true, MasterAPIURL: master.URL,
	})
	o.executorFactory = func(Config) (Executor, error) { return e, nil }
	result := o.Execute(context.Background(), nil)
	if !result.Success || result.RegisteredID != "42" {
		t.Fatalf("pending Mieru bootstrap must register the node: %+v", result)
	}
	if !registered.HasMieru || registered.HasHysteria || registered.HasVLESS {
		t.Fatalf("registered capabilities must describe only configured Mieru: %+v", registered)
	}
	if !strings.Contains(e.slaveEnv(), "MIERU_MANAGED_START=true") {
		t.Fatalf("Slave must be told to manage the first Mieru start: %q", e.slaveEnv())
	}
	for _, command := range e.commands {
		if strings.Contains(command, "protocols not healthy") {
			t.Fatalf("idle Mieru must not be probed as healthy before its first key: %q", command)
		}
	}
}

func TestMieruAwaitingFirstUserRequiresManagedStartSupport(t *testing.T) {
	archivePath := writeMieruBootstrapInputs(t, false)
	e := &mieruPendingExecutor{protocolHealthExecutor: &protocolHealthExecutor{}, provisionOutput: "mieru_awaiting_first_user"}
	o := NewOrchestrator(Config{
		Host: "disposable-node.example.test", Name: "test-node", Type: "direct",
		Protocols: []string{"mieru"}, ServerGateArchivePath: archivePath,
	})
	o.executorFactory = func(Config) (Executor, error) { return e, nil }
	result := o.Execute(context.Background(), nil)
	if result.Success || !strings.Contains(result.ErrorMessage, "MIERU_MANAGED_START") {
		t.Fatalf("an idle Mieru without managed-start support must fail closed: %+v", result)
	}
	if len(e.envInputs) != 0 {
		t.Fatal("Slave must not be configured when managed-start support is missing")
	}
}

func mustJSON(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestConfiguredSlaveKeyReachesMaster(t *testing.T) {
	key := strings.Repeat("a", 64)
	cfg := Config{Host: "node.example.test", Name: "node", PortProfile: "classic_awg", Protocols: []string{"mieru"}}
	e := &recordingExecutor{}
	if err := configureSlaveService(context.Background(), e, cfg, key); err != nil {
		t.Fatal(err)
	}
	var installed string
	for _, line := range strings.Split(string(e.input), "\n") {
		if strings.HasPrefix(line, "SLAVE_API_KEY=") {
			installed = strings.TrimPrefix(line, "SLAVE_API_KEY=")
		}
	}
	if !strings.Contains(string(e.input), "SLAVE_HOST=127.0.0.1\n") || !strings.Contains(e.command, "ss -H -ltn") {
		t.Fatal("loopback bind and verification missing")
	}
	var received masterclient.RegisterNodePayload
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/api/v1/admin/nodes/bootstrap" {
			t.Errorf("unexpected request")
			w.WriteHeader(404)
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&received); err != nil {
			t.Error(err)
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte(`{"id":42}`))
	}))
	defer server.Close()
	o := NewOrchestrator(cfg)
	o.apiKey = key
	payload, err := o.registrationPayload()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := masterclient.NewClient(server.URL, "token").RegisterNode(context.Background(), payload); err != nil {
		t.Fatal(err)
	}
	if received.APIKey != installed || received.APIURL != "https://node.example.test" || received.AWGPort != 443 || received.HysteriaPort != 8443 {
		t.Fatal("Slave configuration and Master registration differ")
	}
}

func TestAWGInstallerIsVerifiedAndNeverReboots(t *testing.T) {
	e := &recordingExecutor{}
	if err := provisionAWG(context.Background(), e, []byte("installer"), "classic_awg"); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{awgInstallerSHA, "sha256sum -c", "--no-reboot", "--no-tweaks", "--allow-ipv6", "--port=443", "AWG_REBOOT_REQUIRED"} {
		if !strings.Contains(e.command, want) {
			t.Errorf("missing %s", want)
		}
	}
	e.err = errors.New("exit status 75")
	e.inputOutput = "AWG_REBOOT_REQUIRED"
	err := provisionAWG(context.Background(), e, []byte("installer"), "stealth_quic")
	if err == nil || !strings.Contains(err.Error(), "manual reboot") {
		t.Fatalf("exit 75 should report the required manual reboot, got %v", err)
	}
	e.inputOutput = ""
	if err := provisionAWG(context.Background(), e, []byte("installer"), "stealth_quic"); err == nil || strings.Contains(err.Error(), "manual reboot") {
		t.Fatalf("ordinary installer failures must stay distinct from exit 75, got %v", err)
	}
}
func TestLocalSlaveBinaryVerification(t *testing.T) {
	path := os.Getenv("TEST_LOCAL_SLAVE_BINARY")
	if path == "" {
		t.Skip("no locally built Slave supplied")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(data)
	t.Setenv("AVARI_SLAVE_BINARY", path)
	t.Setenv("AVARI_SLAVE_SHA256", hex.EncodeToString(digest[:]))
	got, err := loadSlaveBinary(context.Background())
	if err != nil || !strings.Contains(string(got), "SLAVE_HOST") {
		t.Fatalf("compatible local Slave rejected: %v", err)
	}
	t.Setenv("AVARI_SLAVE_SHA256", strings.Repeat("0", 64))
	if _, err := loadSlaveBinary(context.Background()); err == nil {
		t.Fatal("wrong digest accepted")
	}
}

func TestEmbeddedCertificateAssetsMatchDeploymentFiles(t *testing.T) {
	for _, name := range []string{"avari-hysteria-cert.path.in", "avari-hysteria-cert.service", "avari-hysteria-cert-reload"} {
		bundled, err := certificateAssets.ReadFile("assets/" + name)
		if err != nil {
			t.Fatal(err)
		}
		source, err := os.ReadFile(filepath.Join("..", "..", "..", "systemd", name))
		if err != nil {
			t.Fatal(err)
		}
		if string(bundled) != string(source) {
			t.Fatalf("embedded %s differs from deployment source", name)
		}
	}
}
func TestConfigureUpdateNotificationEnvironment(t *testing.T) {
	dir := t.TempDir()
	envPath := filepath.Join(dir, "slave.env")
	systemctl := filepath.Join(dir, "systemctl")
	logPath := filepath.Join(dir, "calls")
	if err := os.WriteFile(envPath, []byte("SLAVE_API_KEY=secret\nUPDATE_NODE_ID=2\nOTHER=value\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(systemctl, []byte(`#!/bin/sh
echo "$*" >> "$SYSTEMCTL_LOG"
`), 0755); err != nil {
		t.Fatal(err)
	}
	script := strings.ReplaceAll(updateConfigScript, "/etc/avari-keys/slave.env", envPath)
	cmd := exec.Command("python3", "-c", script)
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "SYSTEMCTL_LOG="+logPath)
	cmd.Stdin = strings.NewReader(`{"url":"https://master.example.test","id":42}`)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("update setup: %v %s", err, out)
	}
	contents, _ := os.ReadFile(envPath)
	for _, want := range []string{"SLAVE_API_KEY=secret\n", "OTHER=value\n", "UPDATE_NODE_ID=42\n", "UPDATE_MASTER_URL=https://master.example.test\n"} {
		if !strings.Contains(string(contents), want) {
			t.Fatalf("missing %q", want)
		}
	}
	if strings.Contains(string(contents), "UPDATE_NODE_ID=2\n") {
		t.Fatal("stale node id retained")
	}
	fi, _ := os.Stat(envPath)
	if fi.Mode().Perm() != 0600 {
		t.Fatal("env permissions")
	}
	calls, _ := os.ReadFile(logPath)
	if !strings.Contains(string(calls), "restart avari-slave") {
		t.Fatal("Slave not restarted")
	}
	for _, url := range []string{"http://master.example.test", "https://user:pass@master.example.test", "https://master.example.test/?token=1", "https://master.example.test/\nEVIL=1"} {
		if validMasterNotificationURL(url) {
			t.Errorf("accepted %q", url)
		}
	}
}
func TestCertificateHookInstallsGatePaths(t *testing.T) {
	dir := t.TempDir()
	cert := filepath.Join(dir, "server.crt")
	key := filepath.Join(dir, "server.key")
	token := filepath.Join(dir, "token")
	logPath := filepath.Join(dir, "calls")
	for _, p := range []string{cert, key, token} {
		if err := os.WriteFile(p, []byte("dummy"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer dummy" {
			t.Error("bad token")
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"cert_path": cert, "key_path": key, "password": "not-to-be-written"})
	}))
	defer srv.Close()
	systemctl := filepath.Join(dir, "systemctl")
	if err := os.WriteFile(systemctl, []byte(`#!/bin/sh
echo "$*" >> "$SYSTEMCTL_LOG"
`), 0755); err != nil {
		t.Fatal(err)
	}
	script := strings.ReplaceAll(certificateHookScript, "/etc/avari-server-gate/token", token)
	script = strings.ReplaceAll(script, "http://127.0.0.1:9081", srv.URL)
	script = strings.ReplaceAll(script, "/usr/local/libexec/", dir+"/libexec/")
	script = strings.ReplaceAll(script, "/etc/systemd/system/", dir+"/systemd/")
	script = strings.ReplaceAll(script, "/etc/avari-keys/", dir+"/keys/")
	e := &recordingExecutor{}
	if err := configureCertificateHook(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("python3", "-c", script)
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "SYSTEMCTL_LOG="+logPath)
	cmd.Stdin = strings.NewReader(string(e.input))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("hook: %v %s", err, out)
	}
	pathUnit, _ := os.ReadFile(filepath.Join(dir, "systemd", "avari-hysteria-cert.path"))
	for _, p := range []string{cert, key} {
		if !strings.Contains(string(pathUnit), "PathChanged="+p) {
			t.Fatalf("missing path %s", p)
		}
	}
	envPath := filepath.Join(dir, "keys", "hysteria-certificate.env")
	env, _ := os.ReadFile(envPath)
	if strings.Contains(string(env), "not-to-be-written") || !strings.Contains(string(env), "KEY_PATH="+key) {
		t.Fatal("invalid env")
	}
	info, _ := os.Stat(envPath)
	if info.Mode().Perm() != 0600 {
		t.Fatal("env permissions")
	}
	calls, _ := os.ReadFile(logPath)
	if !strings.Contains(string(calls), "restart avari-hysteria-cert.path") {
		t.Fatal("path watcher not restarted")
	}
	cert = filepath.Join(dir, "invalid path.crt")
	cmd = exec.Command("python3", "-c", script)
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "SYSTEMCTL_LOG="+logPath)
	cmd.Stdin = strings.NewReader(string(e.input))
	if out, err := cmd.CombinedOutput(); err == nil || strings.Contains(string(out), "not-to-be-written") {
		t.Fatalf("unsafe certificate path accepted or leaked: %s", out)
	}
	after, _ := os.ReadFile(filepath.Join(dir, "systemd", "avari-hysteria-cert.path"))
	if string(after) != string(pathUnit) {
		t.Fatal("invalid path changed watcher")
	}
}

func TestHysteriaProvisionChecksGateAndPreservesLegacy(t *testing.T) {
	dir := t.TempDir()
	token := filepath.Join(dir, "token")
	cert := filepath.Join(dir, "cert")
	key := filepath.Join(dir, "key")
	for _, path := range []string{token, cert, key} {
		if err := os.WriteFile(path, []byte("dummy"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var configured, hasHook, compatible atomic.Bool
	compatible.Store(true)
	var writes atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer dummy" {
			t.Error("missing Gate token")
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/v1/capabilities":
			if !compatible.Load() {
				w.WriteHeader(404)
				return
			}
			_, _ = w.Write([]byte(`{"hysteria_http_auth":1}`))
		case "/v1/status":
			_ = json.NewEncoder(w).Encode(map[string]any{"hysteria": map[string]bool{"installed": true, "configured": configured.Load()}})
		case "/v1/hysteria/config":
			if r.Method == http.MethodGet {
				if hasHook.Load() {
					_, _ = w.Write([]byte(`{"auth_type":"http","auth_url":"http://127.0.0.1:8081/api/v1/hysteria/auth","port":443}`))
				} else {
					_, _ = w.Write([]byte(`{"auth_type":"password","port":443}`))
				}
				return
			}
			writes.Add(1)
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["auth_type"] != "http" || body["auth_url"] != "http://127.0.0.1:8081/api/v1/hysteria/auth" || body["cert_path"] != cert || body["key_path"] != key {
				t.Errorf("bad config payload: %v", body)
			}
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	script := strings.ReplaceAll(hysteriaProvisionScript, "/etc/avari-server-gate/token", token)
	script = strings.ReplaceAll(script, "http://127.0.0.1:9081", srv.URL)
	input, _ := json.Marshal(map[string]any{"cert": cert, "key": key, "port": 443})
	run := func() error {
		cmd := exec.Command("python3", "-c", script)
		cmd.Stdin = strings.NewReader(string(input))
		_, err := cmd.CombinedOutput()
		return err
	}
	if err := run(); err != nil || writes.Load() != 1 {
		t.Fatalf("fresh provision: %v writes %d", err, writes.Load())
	}
	configured.Store(true)
	if err := run(); err == nil || writes.Load() != 1 {
		t.Fatal("existing static auth must not be overwritten")
	}
	hasHook.Store(true)
	if err := run(); err != nil || writes.Load() != 1 {
		t.Fatal("compatible existing auth should be preserved")
	}
	configured.Store(false)
	compatible.Store(false)
	if err := run(); err == nil || writes.Load() != 1 {
		t.Fatal("old Gate must be rejected")
	}
}
func TestLocalGateArchiveRequiresMatchingDigest(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gate.tar.gz")
	data := []byte("local archive")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(data)
	t.Setenv("AVARI_SERVER_GATE_ARCHIVE", path)
	t.Setenv("AVARI_SERVER_GATE_SHA256", hex.EncodeToString(digest[:]))
	if _, err := loadServerGateArchive(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	t.Setenv("AVARI_SERVER_GATE_SHA256", strings.Repeat("0", 64))
	if _, err := loadServerGateArchive(context.Background(), ""); err == nil {
		t.Fatal("invalid hash accepted")
	}
}

func TestVlessGateCompatibilityRequiresCapabilitiesAndNoLegacy(t *testing.T) {
	dir := t.TempDir()
	token := filepath.Join(dir, "token")
	legacy := filepath.Join(dir, "legacy.json")
	if err := os.WriteFile(token, []byte("dummy"), 0600); err != nil {
		t.Fatal(err)
	}
	var compatible atomic.Bool
	compatible.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer dummy" {
			t.Error("missing token")
			w.WriteHeader(401)
			return
		}
		switch r.URL.Path {
		case "/v1/capabilities":
			if !compatible.Load() {
				w.WriteHeader(404)
				return
			}
			_, _ = w.Write([]byte(`{"vless_clients":1}`))
		case "/v1/vless/status":
			_, _ = w.Write([]byte(`{"installed":true,"configured":true,"systemd_active":true}`))
		case "/v1/vless/clients":
			_, _ = w.Write([]byte(`{"clients":[]}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	script := strings.ReplaceAll(verifyVlessProvisionScript, "/etc/avari-server-gate/token", token)
	script = strings.ReplaceAll(script, "/etc/avari-vless/config.json", legacy)
	script = strings.ReplaceAll(script, "http://127.0.0.1:9081", srv.URL)
	run := func() error {
		cmd := exec.Command("python3", "-c", script)
		cmd.Stdin = strings.NewReader(`{}`)
		_, err := cmd.CombinedOutput()
		return err
	}
	if err := run(); err != nil {
		t.Fatalf("compatible Gate rejected: %v", err)
	}
	compatible.Store(false)
	if err := run(); err == nil {
		t.Fatal("unsupported Gate accepted")
	}
	compatible.Store(true)
	if err := os.WriteFile(legacy, []byte("legacy"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := run(); err == nil {
		t.Fatal("legacy configuration ignored")
	}
	if err := os.Remove(legacy); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "missing-config"), legacy); err != nil {
		t.Fatal(err)
	}
	if err := run(); err == nil {
		t.Fatal("dangling legacy config symlink must prevent Gate provisioning")
	}
}

func TestNewVlessGateConfigRequiresDigestAndCreatesNoCredential(t *testing.T) {
	dir := t.TempDir()
	token := filepath.Join(dir, "token")
	binary := filepath.Join(dir, "xray")
	legacy := filepath.Join(dir, "legacy")
	if err := os.WriteFile(token, []byte("dummy"), 0600); err != nil {
		t.Fatal(err)
	}
	data := []byte("xray fixture")
	if err := os.WriteFile(binary, data, 0700); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(data)
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	_ = listener.Close()
	var configured atomic.Bool
	var writes atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/capabilities":
			_, _ = w.Write([]byte(`{"vless_clients":1,"vless_empty_clients":1}`))
		case "/v1/vless/status":
			_ = json.NewEncoder(w).Encode(map[string]any{"installed": true, "configured": configured.Load(), "systemd_active": configured.Load(), "binary_path": binary})
		case "/v1/vless/config":
			writes.Add(1)
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["empty_clients"] != true || body["uuid"] != nil || body["sni"] != "www.example.test" {
				t.Errorf("invalid creation %v", body)
			}
			configured.Store(true)
			_, _ = w.Write([]byte(`{}`))
		case "/v1/vless/clients":
			_, _ = w.Write([]byte(`{"clients":[]}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	script := strings.ReplaceAll(verifyVlessProvisionScript, "/etc/avari-server-gate/token", token)
	script = strings.ReplaceAll(script, "/etc/avari-vless/config.json", legacy)
	script = strings.ReplaceAll(script, "/usr/local/bin/xray", binary)
	script = strings.ReplaceAll(script, "http://127.0.0.1:9081", server.URL)
	run := func(hash string) error {
		input, _ := json.Marshal(map[string]any{"port": port, "sni": "www.example.test", "sha256": hash})
		cmd := exec.Command("python3", "-c", script)
		cmd.Stdin = strings.NewReader(string(input))
		_, err := cmd.CombinedOutput()
		return err
	}
	if err := run(strings.Repeat("0", 64)); err == nil || writes.Load() != 0 {
		t.Fatal("wrong digest accepted")
	}
	if err := run(hex.EncodeToString(digest[:])); err != nil || writes.Load() != 1 {
		t.Fatalf("valid config rejected: %v", err)
	}
}

func TestSSHHostKeyKnownUnknownAndChangedLoopback(t *testing.T) {
	makeSigner := func(t *testing.T) ssh.Signer {
		t.Helper()
		_, private, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		signer, err := ssh.NewSignerFromKey(private)
		if err != nil {
			t.Fatal(err)
		}
		return signer
	}

	tests := []struct {
		name        string
		knownKey    string
		wantConnect bool
		wantCommand int32
	}{
		{name: "known", knownKey: "actual", wantConnect: true, wantCommand: 1},
		{name: "unknown", knownKey: "", wantConnect: false, wantCommand: 0},
		{name: "changed", knownKey: "other", wantConnect: false, wantCommand: 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			actualKey := makeSigner(t)
			otherKey := makeSigner(t)
			var remoteCommands atomic.Int32
			port := startLoopbackSSHHost(t, actualKey, &remoteCommands)

			home := t.TempDir()
			sshDir := filepath.Join(home, ".ssh")
			if err := os.MkdirAll(sshDir, 0700); err != nil {
				t.Fatal(err)
			}
			knownHosts := filepath.Join(sshDir, "known_hosts")
			var content string
			switch tt.knownKey {
			case "actual":
				content = knownhosts.Line([]string{fmt.Sprintf("[127.0.0.1]:%d", port)}, actualKey.PublicKey()) + "\n"
			case "other":
				content = knownhosts.Line([]string{fmt.Sprintf("[127.0.0.1]:%d", port)}, otherKey.PublicKey()) + "\n"
			}
			if err := os.WriteFile(knownHosts, []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("HOME", home)

			executor, err := newSSHExecutor(&Config{
				Host:     "127.0.0.1",
				SSHPort:  port,
				User:     "smoke-user",
				Password: "test-only-password",
			})
			if !tt.wantConnect {
				if err == nil {
					_ = executor.Close()
					t.Fatal("SSH connection accepted an unknown or changed host key")
				}
				if got := remoteCommands.Load(); got != 0 {
					t.Fatalf("remote command ran after host-key rejection: count=%d", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("known loopback host key rejected: %v", err)
			}
			defer executor.Close()
			output, err := executor.Run(context.Background(), "record-only-test-command")
			if err != nil {
				t.Fatalf("known-host remote command failed: %v", err)
			}
			if output != "loopback-command-ok" {
				t.Fatalf("unexpected loopback command output %q", output)
			}
			if got := remoteCommands.Load(); got != tt.wantCommand {
				t.Fatalf("unexpected remote command count: got=%d want=%d", got, tt.wantCommand)
			}
		})
	}
}

func startLoopbackSSHHost(t *testing.T, hostKey ssh.Signer, remoteCommands *atomic.Int32) int {
	t.Helper()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	config := &ssh.ServerConfig{
		PasswordCallback: func(conn ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
			if conn.User() != "smoke-user" || string(password) != "test-only-password" {
				return nil, fmt.Errorf("test authentication rejected")
			}
			return nil, nil
		},
	}
	config.AddHostKey(hostKey)
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		serverConn, channels, requests, err := ssh.NewServerConn(conn, config)
		if err != nil {
			return
		}
		go ssh.DiscardRequests(requests)
		for newChannel := range channels {
			if newChannel.ChannelType() != "session" {
				_ = newChannel.Reject(ssh.UnknownChannelType, "only session channels are supported")
				continue
			}
			channel, channelRequests, err := newChannel.Accept()
			if err != nil {
				continue
			}
			go func() {
				defer channel.Close()
				for request := range channelRequests {
					if request.Type != "exec" {
						_ = request.Reply(false, nil)
						continue
					}
					remoteCommands.Add(1)
					_ = request.Reply(true, nil)
					_, _ = channel.Write([]byte("loopback-command-ok\n"))
					_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{Status: 0}))
					return
				}
			}()
		}
		_ = serverConn.Close()
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		<-done
	})
	return listener.Addr().(*net.TCPAddr).Port
}
