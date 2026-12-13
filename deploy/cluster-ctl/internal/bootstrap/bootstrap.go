package bootstrap

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"debug/elf"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/OstKost/avari-keys-mvp/deploy/cluster-ctl/internal/masterclient"
	"github.com/OstKost/avari-keys-mvp/deploy/cluster-ctl/internal/probe"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"
)

// masterClientFactory is replaced in tests that need a trusted test TLS server.
var masterClientFactory = masterclient.NewClient

// Config defines options for bootstrapping a node.
type Config struct {
	Host                  string   `json:"host"`
	SSHPort               int      `json:"ssh_port"`
	User                  string   `json:"user"`
	Password              string   `json:"password,omitempty"`
	SSHKeyPath            string   `json:"ssh_key_path,omitempty"`
	Name                  string   `json:"name"`
	Domain                string   `json:"domain,omitempty"`
	Type                  string   `json:"type"` // "master" or "slave"
	CountryCode           string   `json:"country_code"`
	Protocols             []string `json:"protocols"`    // "awg", "hysteria2", "mieru", "vless"
	PortProfile           string   `json:"port_profile"` // "stealth_quic" or "classic_awg"
	ProviderURL           string   `json:"provider_url"`
	APIURL                string   `json:"api_url"`
	IsMobileOptimized     bool     `json:"is_mobile_optimized"`
	IsBackup              bool     `json:"is_backup"`
	RegisterWithMaster    bool     `json:"register_with_master"`
	MasterAPIURL          string   `json:"master_api_url"`
	MasterAdminToken      string   `json:"master_admin_token"`
	MasterUser            string   `json:"master_user,omitempty"`
	MasterPassword        string   `json:"master_password,omitempty"`
	ServerGateArchivePath string   `json:"server_gate_archive_path,omitempty"`
	HysteriaCertPath      string   `json:"hysteria_cert_path,omitempty"`
	HysteriaKeyPath       string   `json:"hysteria_key_path,omitempty"`
	VlessPort             int      `json:"vless_port,omitempty"`
	VlessSNI              string   `json:"vless_sni,omitempty"`
	VlessXraySHA256       string   `json:"vless_xray_sha256,omitempty"`
	HysteriaSHA256        string   `json:"hysteria_sha256,omitempty"`
	managedMieru          bool
}

// StepProgress records the execution status of an individual step.
type StepProgress struct {
	Name    string        `json:"name"`
	Status  string        `json:"status"` // "pending", "running", "success", "failed", "skipped"
	Details string        `json:"details,omitempty"`
	Elapsed time.Duration `json:"elapsed"`
}

// Result contains full output of node bootstrapping.
type Result struct {
	Success      bool                `json:"success"`
	NodeName     string              `json:"node_name"`
	Host         string              `json:"host"`
	RegisteredID string              `json:"registered_id,omitempty"`
	Steps        []StepProgress      `json:"steps"`
	Logs         []string            `json:"logs"`
	Warnings     []probe.DoctorCheck `json:"warnings,omitempty"`
	ErrorMessage string              `json:"error_message,omitempty"`
}

// Executor abstracts remote SSH and local command execution.
type Executor interface {
	Run(ctx context.Context, cmd string) (string, error)
	RunWithInput(ctx context.Context, cmd string, input []byte) (string, error)
	Close() error
}

type localExecutor struct{}

func (e *localExecutor) Run(ctx context.Context, cmdStr string) (string, error) {
	cmd := exec.CommandContext(ctx, "sh", "-c", cmdStr)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (e *localExecutor) RunWithInput(ctx context.Context, cmdStr string, input []byte) (string, error) {
	cmd := exec.CommandContext(ctx, "sh", "-c", cmdStr)
	cmd.Stdin = bytes.NewReader(input)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (e *localExecutor) Close() error {
	return nil
}

type sshExecutor struct {
	client *ssh.Client
}

func newSSHExecutor(cfg *Config) (*sshExecutor, error) {
	sshPort := cfg.SSHPort
	if sshPort <= 0 {
		sshPort = 22
	}
	user := cfg.User
	if user == "" {
		user = "root"
	}

	var authMethods []ssh.AuthMethod
	if cfg.Password != "" {
		authMethods = append(authMethods, ssh.Password(cfg.Password))
	}
	if cfg.SSHKeyPath != "" {
		keyBytes, err := os.ReadFile(cfg.SSHKeyPath)
		if err == nil {
			signer, err := ssh.ParsePrivateKey(keyBytes)
			if err == nil {
				authMethods = append(authMethods, ssh.PublicKeys(signer))
			}
		}
	}
	if len(authMethods) == 0 {
		// Try default ~/.ssh/id_ed25519 and id_rsa
		home, _ := os.UserHomeDir()
		if home != "" {
			for _, keyName := range []string{".ssh/id_ed25519", ".ssh/id_rsa"} {
				p := fmt.Sprintf("%s/%s", home, keyName)
				if b, err := os.ReadFile(p); err == nil {
					if signer, err := ssh.ParsePrivateKey(b); err == nil {
						authMethods = append(authMethods, ssh.PublicKeys(signer))
						break
					}
				}
			}
		}
	}

	if len(authMethods) == 0 {
		return nil, fmt.Errorf("no valid SSH authentication method provided")
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("locate known_hosts: %w", err)
	}
	hostKeyCallback, err := knownhosts.New(home + "/.ssh/known_hosts")
	if err != nil {
		return nil, fmt.Errorf("load SSH known_hosts: %w", err)
	}

	clientConfig := &ssh.ClientConfig{
		User:            user,
		Auth:            authMethods,
		HostKeyCallback: hostKeyCallback,
		Timeout:         10 * time.Second,
	}

	addr := net.JoinHostPort(cfg.Host, fmt.Sprintf("%d", sshPort))
	client, err := ssh.Dial("tcp", addr, clientConfig)
	if err != nil {
		return nil, fmt.Errorf("ssh dial failed: %w", err)
	}

	return &sshExecutor{client: client}, nil
}

func (e *sshExecutor) Run(ctx context.Context, cmdStr string) (string, error) {
	return e.run(ctx, cmdStr, nil)
}

func (e *sshExecutor) RunWithInput(ctx context.Context, cmdStr string, input []byte) (string, error) {
	return e.run(ctx, cmdStr, bytes.NewReader(input))
}

func (e *sshExecutor) run(ctx context.Context, cmdStr string, input io.Reader) (string, error) {
	session, err := e.client.NewSession()
	if err != nil {
		return "", err
	}
	defer session.Close()

	var stdoutBuf, stderrBuf bytes.Buffer
	session.Stdout = &stdoutBuf
	session.Stderr = &stderrBuf
	session.Stdin = input

	done := make(chan error, 1)
	go func() {
		done <- session.Run(cmdStr)
	}()

	select {
	case <-ctx.Done():
		session.Signal(ssh.SIGKILL)
		return "", ctx.Err()
	case err := <-done:
		out := stdoutBuf.String()
		if stderrBuf.Len() > 0 {
			out += "\n" + stderrBuf.String()
		}
		return strings.TrimSpace(out), err
	}
}

func (e *sshExecutor) Close() error {
	if e.client != nil {
		return e.client.Close()
	}
	return nil
}

// Orchestrator executes bootstrapping workflow.
type Orchestrator struct {
	cfg             Config
	apiKey          string
	executorFactory func(Config) (Executor, error)
}

const (
	serverGateReleaseTag  = "v1.1.0"
	serverGateReleaseRepo = "OstKost/avari-server-gate"
	serverGateAsset       = "avari-server-gate-linux-amd64.tar.gz"
	serverGateSHA256      = "5fac69e2e393eef9357b43be98634fda75d4936d2913ae6096c866d7a7c8e660"
	avariKeysReleaseTag   = "v1.18.3"
	avariKeysReleaseRepo  = "OstKost/avari-keys"
	avariSlaveAsset       = "avari-slave-amd64"
	avariSlaveSHA256      = "ffe52c9ef66d02103679d6747be1af4e8f19edc31ae19da789ad5b151709b04d"
)

func loadPinnedAsset(ctx context.Context, path, envName, repo, tag, assetName, expectedSHA string) ([]byte, error) {
	if path == "" && envName != "" {
		path = os.Getenv(envName)
	}
	tempPath := ""
	if path == "" {
		f, err := os.CreateTemp("", "avari-server-gate-*.tar.gz")
		if err != nil {
			return nil, fmt.Errorf("create temporary download file: %w", err)
		}
		tempPath = f.Name()
		if err := f.Close(); err != nil {
			_ = os.Remove(tempPath)
			return nil, fmt.Errorf("close temporary download file: %w", err)
		}
		defer os.Remove(tempPath)
		cmd := exec.CommandContext(ctx, "gh", "release", "download", tag, "--repo", repo, "--pattern", assetName, "--output", tempPath)
		if out, err := cmd.CombinedOutput(); err != nil {
			return nil, fmt.Errorf("download %s release %s with authenticated GitHub CLI (gh): %w (%s)", repo, tag, err, strings.TrimSpace(string(out)))
		}
		path = tempPath
	}
	archive, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read Avari Server Gate archive: %w", err)
	}
	digest := sha256.Sum256(archive)
	if got := hex.EncodeToString(digest[:]); got != expectedSHA {
		return nil, fmt.Errorf("%s checksum mismatch: expected %s, got %s", assetName, expectedSHA, got)
	}
	return archive, nil
}

func loadServerGateArchive(ctx context.Context, path string) ([]byte, error) {
	if path == "" {
		path = os.Getenv("AVARI_SERVER_GATE_ARCHIVE")
	}
	expected := os.Getenv("AVARI_SERVER_GATE_SHA256")
	if expected != "" && path == "" {
		return nil, fmt.Errorf("AVARI_SERVER_GATE_SHA256 requires a local archive")
	}
	if expected == "" {
		expected = serverGateSHA256
	}
	if len(expected) != 64 {
		return nil, fmt.Errorf("AVARI_SERVER_GATE_SHA256 must be a SHA-256 digest")
	}
	if _, err := hex.DecodeString(expected); err != nil {
		return nil, fmt.Errorf("AVARI_SERVER_GATE_SHA256 must be a SHA-256 digest")
	}
	return loadPinnedAsset(ctx, path, "", serverGateReleaseRepo, serverGateReleaseTag, serverGateAsset, strings.ToLower(expected))
}

func loadSlaveBinary(ctx context.Context) ([]byte, error) {
	path, expected := os.Getenv("AVARI_SLAVE_BINARY"), os.Getenv("AVARI_SLAVE_SHA256")
	if expected != "" && path == "" {
		return nil, fmt.Errorf("AVARI_SLAVE_SHA256 requires AVARI_SLAVE_BINARY")
	}
	if expected == "" {
		expected = avariSlaveSHA256
	}
	if len(expected) != 64 {
		return nil, fmt.Errorf("AVARI_SLAVE_SHA256 must be a SHA-256 hex digest")
	}
	if _, err := hex.DecodeString(expected); err != nil {
		return nil, fmt.Errorf("AVARI_SLAVE_SHA256 must be a SHA-256 hex digest")
	}
	binary, err := loadPinnedAsset(ctx, path, "", avariKeysReleaseRepo, avariKeysReleaseTag, avariSlaveAsset, strings.ToLower(expected))
	if err != nil {
		return nil, err
	}
	f, err := elf.NewFile(bytes.NewReader(binary))
	if err != nil {
		return nil, fmt.Errorf("Slave binary is not ELF: %w", err)
	}
	defer f.Close()
	if f.Machine != elf.EM_X86_64 || f.Class != elf.ELFCLASS64 {
		return nil, fmt.Errorf("Slave binary must be Linux amd64 ELF")
	}
	return binary, nil
}

func installServerGate(ctx context.Context, e Executor, archive []byte) error {
	if len(archive) == 0 {
		return fmt.Errorf("Avari Server Gate archive is empty")
	}
	digest := sha256.Sum256(archive)
	cmd := `set -eu
if [ "$(id -u)" -ne 0 ]; then echo "Avari Server Gate setup requires SSH as root" >&2; exit 1; fi
tmp_dir=$(mktemp -d)
trap 'rm -rf "$tmp_dir"' EXIT
cat > "$tmp_dir/avari-server-gate.tar.gz"
printf '%s  %s\n' '` + hex.EncodeToString(digest[:]) + `' "$tmp_dir/avari-server-gate.tar.gz" | sha256sum -c -
tar -xzf "$tmp_dir/avari-server-gate.tar.gz" -C "$tmp_dir"
"$tmp_dir/avari-server-gate" setup --no-tui
systemctl is-active --quiet avari-server-gate`
	out, err := e.RunWithInput(ctx, cmd, archive)
	if err != nil {
		return fmt.Errorf("Avari Server Gate setup failed: %w (%s)", err, strings.TrimSpace(out))
	}
	return nil
}

func newSlaveAPIKey() (string, error) {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return "", fmt.Errorf("generate Slave API key: %w", err)
	}
	return hex.EncodeToString(key), nil
}

// reuseSlaveAPIKey preserves existing Master connectivity during a repeated bootstrap.
func reuseSlaveAPIKey(ctx context.Context, e Executor) (string, error) {
	out, err := e.Run(ctx, `if [ -f /etc/avari-keys/slave.env ]; then sed -n "s/^SLAVE_API_KEY=//p" /etc/avari-keys/slave.env; fi`)
	if err != nil {
		return "", fmt.Errorf("read existing Slave API key: %w", err)
	}
	key := strings.TrimSpace(out)
	if key == "" {
		return newSlaveAPIKey()
	}
	if len(key) != 64 {
		return "", fmt.Errorf("existing Slave API key is not a 256-bit hex key; refusing to replace it")
	}
	if _, err := hex.DecodeString(key); err != nil {
		return "", fmt.Errorf("existing Slave API key is not a 256-bit hex key; refusing to replace it")
	}
	return key, nil
}

func installSlaveBinary(ctx context.Context, e Executor, binary []byte) error {
	if len(binary) == 0 {
		return fmt.Errorf("avari-slave binary is empty")
	}
	digest := sha256.Sum256(binary)
	cmd := `set -eu
tmp_dir=$(mktemp -d)
trap 'rm -rf "$tmp_dir"' EXIT
cat > "$tmp_dir/avari-slave"
printf '%s  %s\n' '` + hex.EncodeToString(digest[:]) + `' "$tmp_dir/avari-slave" | sha256sum -c -
install -m 0755 "$tmp_dir/avari-slave" /usr/local/bin/avari-slave
cat > /etc/systemd/system/avari-slave.service <<'UNIT'
[Unit]
Description=Avari Keys Slave API Service
After=network.target

[Service]
Type=simple
User=root
WorkingDirectory=/opt/avari-keys
EnvironmentFile=/etc/avari-keys/slave.env
ExecStartPre=/bin/mkdir -p /etc/avari-keys /opt/avari-keys
ExecStart=/usr/local/bin/avari-slave
Restart=always
RestartSec=5s
LimitNOFILE=65535

[Install]
WantedBy=multi-user.target
UNIT
install -d -m 0755 /etc/avari-keys /opt/avari-keys
systemctl daemon-reload
systemctl enable avari-slave`
	out, err := e.RunWithInput(ctx, cmd, binary)
	if err != nil {
		return fmt.Errorf("install avari-slave failed: %w (%s)", err, strings.TrimSpace(out))
	}
	return nil
}

const slaveStartupReadinessScript = `wait_for_slave_ready() {
  attempt=0
  last_error="Slave loopback listener did not become ready"
  while [ "$attempt" -lt 20 ]; do
    attempt=$((attempt + 1))
    if ! listener_output=$(ss -H -ltn 2>&1); then
      systemctl stop avari-slave || true
      printf 'could not inspect Slave listener: %s\n' "$listener_output" >&2
      return 1
    fi
	if ! listeners=$(printf '%s\n' "$listener_output" | awk '$4 ~ /:8081$/ {print $4}'); then
	  systemctl stop avari-slave || true
	  echo "could not parse Slave listener state" >&2
	  return 1
	fi
    if [ -n "$listeners" ]; then
	  if ! bad_listener=$(printf '%s\n' "$listeners" | awk '$0 != "127.0.0.1:8081" {print; exit}'); then
	    systemctl stop avari-slave || true
	    echo "could not validate Slave listener address" >&2
	    return 1
	  fi
      if [ -n "$bad_listener" ]; then
        systemctl stop avari-slave || true
        printf 'Slave listener must bind only 127.0.0.1:8081; observed %s\n' "$bad_listener" >&2
        return 1
      fi
      if systemctl is-active --quiet avari-slave; then
        if health=$(curl --fail --silent --show-error --connect-timeout 1 --max-time 1 http://127.0.0.1:8081/health 2>&1); then
          if printf '%s' "$health" | python3 -c 'import json,sys; sys.exit(0 if json.load(sys.stdin).get("status") == "ok" else 1)' 2>/dev/null; then
            echo 'Slave loopback listener and health are ready'
            return 0
          fi
          last_error='loopback health response was not valid healthy JSON'
        else
          last_error=$health
        fi
      else
        last_error='avari-slave is not active'
      fi
    fi
    sleep 0.25
  done
  systemctl stop avari-slave || true
  printf 'Slave loopback readiness timed out after %s attempts: %s\n' "$attempt" "$last_error" >&2
  return 1
}`

func stopUnconfirmedSlave(ctx context.Context, e Executor) error {
	stopCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if _, err := e.Run(stopCtx, "systemctl stop avari-slave"); err != nil {
		return fmt.Errorf("stop unconfirmed avari-slave failed: %w", err)
	}
	return nil
}

func configureSlaveService(ctx context.Context, e Executor, cfg Config, apiKey string) error {
	if len(apiKey) != 64 {
		return fmt.Errorf("invalid generated Slave API key length")
	}
	domain := strings.TrimSpace(cfg.Domain)
	if domain == "" {
		domain = strings.TrimSpace(cfg.Host)
	}
	if domain == "" || strings.ContainsAny(domain, "\r\n /\\\"'") {
		return fmt.Errorf("valid node domain or public host is required")
	}
	if net.ParseIP(domain) == nil {
		for _, r := range domain {
			if !(r == '.' || r == '-' || (r >= '0' && r <= '9') || (r >= 'A' && r <= 'Z') || (r >= 'a' && r <= 'z')) {
				return fmt.Errorf("node domain contains invalid characters")
			}
		}
	}
	awgPort, hy2Port := 51820, 443
	if cfg.PortProfile == "classic_awg" {
		awgPort, hy2Port = 443, 8443
	}
	protocolEnabled := func(names ...string) bool {
		for _, protocol := range cfg.Protocols {
			for _, name := range names {
				if strings.EqualFold(strings.TrimSpace(protocol), name) {
					return true
				}
			}
		}
		return false
	}
	boolEnv := func(v bool) string {
		if v {
			return "true"
		}
		return "false"
	}
	envFile := fmt.Sprintf("SLAVE_API_KEY=%s\nSLAVE_HOST=127.0.0.1\nSLAVE_PORT=8081\nNODE_DOMAIN=%s\nHYSTERIA_ENABLED=%s\nHYSTERIA_SERVER=%s\nHYSTERIA_PORT=%d\nMIERU_ENABLED=%s\nMIERU_SERVER=%s\nMIERU_PORT=28443\nMIERU_ADMIN_URL=http://127.0.0.1:9081/v1\nMIERU_TOKEN_PATH=/etc/avari-server-gate/token\nVLESS_ENABLED=%d\nVLESS_BACKEND=gate\nVLESS_SERVER=%s\nAWG_PORT=%d\nPORT_PROFILE=%s\n",
		apiKey, domain, boolEnv(protocolEnabled("hysteria2", "hy2", "hysteria")), domain, hy2Port,
		boolEnv(protocolEnabled("mieru")), domain, boolToInt(protocolEnabled("vless", "vless+reality")), domain,
		awgPort, cfg.PortProfile)
	if cfg.managedMieru {
		envFile += "MIERU_MANAGED_START=true\n"
	}
	cmd := `set -eu
umask 077
cat > /etc/avari-keys/slave.env
systemctl daemon-reload
if ! systemctl enable --now avari-slave; then
  systemctl stop avari-slave || true
  echo "could not start avari-slave" >&2
  exit 1
fi
` + slaveStartupReadinessScript + `
if ! wait_for_slave_ready; then exit 1; fi`
	_, err := e.RunWithInput(ctx, cmd, []byte(envFile))
	if err != nil {
		stopErr := stopUnconfirmedSlave(ctx, e)
		if stopErr != nil {
			return fmt.Errorf("configure Slave API key failed: %w (%v)", err, stopErr)
		}
		return fmt.Errorf("configure Slave API key failed: %w", err)
	}
	return nil
}

func boolToInt(value bool) int {
	if value {
		return 1
	}
	return 0
}

func verifySelectedProtocols(ctx context.Context, e Executor, protocols []string) error {
	fields := make([]string, 0, len(protocols))
	seen := make(map[string]bool)
	for _, protocol := range protocols {
		field := ""
		switch strings.ToLower(strings.TrimSpace(protocol)) {
		case "awg", "amneziawg":
			field = "awg_available"
		case "hysteria2", "hy2", "hysteria":
			field = "hysteria_available"
		case "mieru":
			field = "mieru_available"
		case "vless", "vless+reality":
			field = "vless_available"
		case "":
			continue
		default:
			return fmt.Errorf("unsupported protocol %q", protocol)
		}
		if !seen[field] {
			fields = append(fields, field)
			seen[field] = true
		}
	}
	if len(fields) == 0 {
		return nil
	}
	fieldsJSON, _ := json.Marshal(fields)
	cmd := `set -u
attempt=0
last_error="health endpoint did not become ready"
while [ "$attempt" -lt 20 ]; do
  attempt=$((attempt + 1))
  if health=$(curl --fail --silent --show-error --connect-timeout 1 --max-time 1 http://127.0.0.1:8081/health 2>&1); then
    if detail=$(printf '%s' "$health" | python3 -c 'import json,sys; h=json.load(sys.stdin); required=json.loads(sys.argv[1]); missing=[k for k in required if h.get(k) is not True]; print("protocols not healthy: " + ", ".join(missing) if missing else "selected protocols healthy"); sys.exit(bool(missing))' '` + string(fieldsJSON) + `' 2>&1); then
      printf '%s\n' "$detail"
      exit 0
    fi
    last_error=$detail
  else
    last_error=$health
  fi
  sleep 0.25
done
printf 'selected protocol health verification timed out after %s attempts: %s\n' "$attempt" "$last_error" >&2
exit 1`
	out, err := e.Run(ctx, cmd)
	if err != nil {
		return fmt.Errorf("selected protocol health verification failed after bounded readiness wait: %w (%s)", err, strings.TrimSpace(out))
	}
	return nil
}

const awgInstallerSHA = "c603b0f338bd8565d4bb81c3f09a6a40adc3849ccb0a25ce9aae75b771d45054"

const verifyHysteriaBinaryScript = `import hashlib, hmac, json, re, sys
expected = json.load(sys.stdin).get("sha256", "")
if not isinstance(expected, str) or not re.fullmatch(r"[0-9a-fA-F]{64}", expected):
    raise SystemExit("expected Hysteria SHA-256 is invalid")
try:
    digest = hashlib.sha256()
    with open("/usr/local/bin/hysteria", "rb") as binary:
        for chunk in iter(lambda: binary.read(1048576), b""):
            digest.update(chunk)
except OSError:
    raise SystemExit("preinstalled Hysteria binary is unavailable at /usr/local/bin/hysteria")
if not hmac.compare_digest(digest.hexdigest(), expected.lower()):
    raise SystemExit("Hysteria checksum mismatch")
`

func verifyHysteriaBinary(ctx context.Context, e Executor, expectedSHA string) error {
	if strings.TrimSpace(expectedSHA) == "" {
		return fmt.Errorf("the expected Hysteria SHA-256 is required for the preinstalled /usr/local/bin/hysteria")
	}
	if len(expectedSHA) != 64 {
		return fmt.Errorf("the expected Hysteria SHA-256 must contain 64 hexadecimal characters")
	}
	if _, err := hex.DecodeString(expectedSHA); err != nil {
		return fmt.Errorf("the expected Hysteria SHA-256 must contain 64 hexadecimal characters")
	}
	input, err := json.Marshal(map[string]string{"sha256": expectedSHA})
	if err != nil {
		return err
	}
	out, err := e.RunWithInput(ctx, "python3 -c '"+verifyHysteriaBinaryScript+"'", input)
	if err != nil {
		return fmt.Errorf("Hysteria binary verification failed: %w (%s)", err, strings.TrimSpace(out))
	}
	return nil
}

func provisionAWG(ctx context.Context, e Executor, installer []byte, profile string) error {
	if len(installer) == 0 {
		return fmt.Errorf("empty AWG installer")
	}
	port := 51820
	if profile == "classic_awg" {
		port = 443
	}
	cmd := fmt.Sprintf(`set -eu
if systemctl is-active --quiet awg-quick@awg0 && test -x /root/awg/manage_amneziawg.sh; then exit 0; fi
tmp=$(mktemp)
trap 'rm -f "$tmp"' EXIT
cat > "$tmp"
printf '%%s  %%s\n' '%s' "$tmp" | sha256sum -c - >/dev/null
set +e
bash "$tmp" --yes --no-reboot --no-tweaks --allow-ipv6 --port=%d --route-all >/dev/null 2>&1
rc=$?
set -e
if [ "$rc" -eq 75 ]; then echo AWG_REBOOT_REQUIRED; exit 75; fi
exit "$rc"`, awgInstallerSHA, port)
	out, err := e.RunWithInput(ctx, cmd, installer)
	if err != nil {
		if strings.Contains(out, "AWG_REBOOT_REQUIRED") {
			return fmt.Errorf("AWG installer requires a manual reboot; rerun bootstrap after reboot")
		}
		return fmt.Errorf("AWG installer failed: %w", err)
	}
	return nil
}

// provisionMieru uses the loopback Gate API and a revision-checked patch; users are never sent back.
//
//go:embed testdata/mieru_provision.py
var mieruProvisionScript string

func provisionMieru(ctx context.Context, e Executor) (bool, error) {
	out, err := e.RunWithInput(ctx, "python3 -", []byte(mieruProvisionScript))
	if err != nil {
		return false, fmt.Errorf("Mieru provisioning via Server Gate failed: %w (%s)", err, strings.TrimSpace(out))
	}
	return strings.TrimSpace(out) == "mieru_awaiting_first_user", nil
}

const hysteriaProvisionScript = `import json, os, re, sys, urllib.request
opts = json.load(sys.stdin)
with open("/etc/avari-server-gate/token", encoding="utf-8") as f: token = f.read().strip()
if not token: raise SystemExit("Gate token unavailable")
opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
def call(method, path, body=None):
    data = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request("http://127.0.0.1:9081/v1" + path, data=data, method=method, headers={"Authorization":"Bearer " + token, "Content-Type":"application/json"})
    try:
        with opener.open(req, timeout=30) as response: return json.load(response)
    except Exception: raise SystemExit("Gate request " + method + " " + path + " failed")
cap = call("GET", "/capabilities")
if cap.get("hysteria_http_auth") != 1: raise SystemExit("Gate lacks Hysteria HTTP auth contract")
status = call("GET", "/status").get("hysteria", {})
if not status.get("installed"): raise SystemExit("Install a verified Hysteria binary before bootstrap")
if status.get("configured"):
    cfg = call("GET", "/hysteria/config")
    if cfg.get("auth_type") != "http" or cfg.get("auth_url") != "http://127.0.0.1:8081/api/v1/hysteria/auth":
        raise SystemExit("existing Hysteria auth is incompatible; refusing credential migration")
    if cfg.get("port") != opts["port"]: raise SystemExit("existing Hysteria port differs from requested profile")
else:
    cert, key = opts.get("cert"), opts.get("key")
    for path in (cert, key):
        if not isinstance(path, str) or not re.fullmatch(r"/[A-Za-z0-9_./-]+",path) or not os.path.isfile(path) or not os.access(path, os.R_OK):
            raise SystemExit("existing certificate and key paths are required")
    if cert == key: raise SystemExit("certificate and key must differ")
    call("PUT", "/hysteria/config", {"port":opts["port"], "auth_type":"http", "auth_url":"http://127.0.0.1:8081/api/v1/hysteria/auth", "cert_path":cert, "key_path":key})
`

func provisionHysteria(ctx context.Context, e Executor, cfg Config) error {
	port := 443
	if cfg.PortProfile == "classic_awg" {
		port = 8443
	}
	input, err := json.Marshal(map[string]any{"port": port, "cert": cfg.HysteriaCertPath, "key": cfg.HysteriaKeyPath})
	if err != nil {
		return err
	}
	out, err := e.RunWithInput(ctx, "python3 -c '"+hysteriaProvisionScript+"'", input)
	if err != nil {
		return fmt.Errorf("Hysteria provisioning failed: %w (%s)", err, strings.TrimSpace(out))
	}
	return nil
}

const verifyVlessProvisionScript = `import hashlib, hmac, json, os, re, socket, sys, urllib.request
opts = json.load(sys.stdin)
try:
    os.lstat("/etc/avari-vless/config.json")
except FileNotFoundError:
    pass
except OSError:
    raise SystemExit("legacy VLESS configuration path could not be verified")
else:
    raise SystemExit("legacy VLESS configuration exists; safe migration is required")
with open("/etc/avari-server-gate/token", encoding="utf-8") as f: token = f.read().strip()
if not token: raise SystemExit("Gate token unavailable")
opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
def call(method, path, body=None):
    data = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request("http://127.0.0.1:9081/v1"+path, data=data, method=method, headers={"Authorization":"Bearer "+token, "Content-Type":"application/json"})
    try:
        with opener.open(req, timeout=30) as response: return json.load(response)
    except Exception: raise SystemExit("Gate request " + method + " " + path + " failed")
cap = call("GET", "/capabilities")
if cap.get("vless_clients") != 1: raise SystemExit("Gate lacks VLESS client contract")
status = call("GET", "/vless/status")
if status.get("installed") is not True: raise SystemExit("Install Xray using a verified artifact before bootstrap")
if status.get("configured") is not True:
    if cap.get("vless_empty_clients") != 1: raise SystemExit("Gate lacks empty VLESS configuration contract")
    port, sni, expected = opts.get("port"), opts.get("sni"), opts.get("sha256")
    if not isinstance(port, int) or not 1 <= port <= 65535 or port in (80,443): raise SystemExit("a free VLESS TCP port distinct from 80 and 443 is required")
    if not isinstance(sni, str) or not re.fullmatch(r"[A-Za-z0-9.-]+",sni) or "." not in sni or sni.startswith(".") or sni.endswith(".") or ".." in sni: raise SystemExit("a valid VLESS Reality SNI is required")
    if not isinstance(expected, str) or not re.fullmatch(r"[0-9a-fA-F]{64}",expected): raise SystemExit("the expected Xray SHA-256 is required")
    if status.get("binary_path") != "/usr/local/bin/xray": raise SystemExit("Gate Xray binary path does not match the service binary")
    try:
        digest = hashlib.sha256()
        with open("/usr/local/bin/xray", "rb") as f:
            for chunk in iter(lambda: f.read(1048576), b""): digest.update(chunk)
    except OSError: raise SystemExit("cannot read Xray binary")
    if not hmac.compare_digest(digest.hexdigest(),expected.lower()): raise SystemExit("Xray checksum mismatch")
    probe = socket.socket(socket.AF_INET, socket.SOCK_STREAM)
    try: probe.bind(("0.0.0.0",port))
    except OSError: raise SystemExit("VLESS port is unavailable")
    finally: probe.close()
    call("PUT", "/vless/config", {"port":port, "sni":sni, "empty_clients":True})
    status = call("GET", "/vless/status")
if not all(status.get(k) is True for k in ("installed", "configured", "systemd_active")):
    raise SystemExit("configured and running VLESS is required before bootstrap")
if not isinstance(call("GET", "/vless/clients").get("clients"), list): raise SystemExit("Gate VLESS clients response invalid")
`

func verifyVlessProvision(ctx context.Context, e Executor, cfg Config) error {
	input, err := json.Marshal(map[string]any{"port": cfg.VlessPort, "sni": cfg.VlessSNI, "sha256": cfg.VlessXraySHA256})
	if err != nil {
		return err
	}
	out, err := e.RunWithInput(ctx, "python3 -c '"+verifyVlessProvisionScript+"'", input)
	if err != nil {
		return fmt.Errorf("VLESS compatibility verification failed: %w (%s)", err, strings.TrimSpace(out))
	}
	return nil
}

func (o *Orchestrator) registrationPayload() (masterclient.RegisterNodePayload, error) {
	hasHy2 := false
	hasMieru := false
	hasVless := false
	for _, p := range o.cfg.Protocols {
		switch strings.ToLower(p) {
		case "hysteria2", "hy2", "hysteria":
			hasHy2 = true
		case "mieru":
			hasMieru = true
		case "vless", "vless+reality":
			hasVless = true
		}
	}

	awgPort := 51820
	hy2Port := 443
	if o.cfg.PortProfile == "classic_awg" {
		awgPort, hy2Port = 443, 8443
	}

	nodeType := strings.ToLower(o.cfg.Type)
	if nodeType != "direct" && nodeType != "cascade" {
		nodeType = "cascade"
	}

	apiURL := o.cfg.APIURL
	if apiURL == "" {
		hostAddr := o.cfg.Domain
		if hostAddr == "" {
			hostAddr = o.cfg.Host
		}
		if hostAddr == "" || hostAddr == "localhost" || hostAddr == "127.0.0.1" {
			hostAddr = "127.0.0.1"
		}
		if hostAddr == "127.0.0.1" {
			apiURL = "http://127.0.0.1:8081"
		} else {
			apiURL = fmt.Sprintf("https://%s", hostAddr)
		}
	}

	if o.apiKey == "" {
		return masterclient.RegisterNodePayload{}, fmt.Errorf("Slave API key was not configured on the new node")
	}
	regPayload := masterclient.RegisterNodePayload{
		Name:              o.cfg.Name,
		Type:              nodeType,
		CountryCode:       o.cfg.CountryCode,
		ProviderURL:       o.cfg.ProviderURL,
		APIURL:            apiURL,
		APIKey:            o.apiKey,
		IsMobileOptimized: o.cfg.IsMobileOptimized,
		IsBackup:          o.cfg.IsBackup,
		PortProfile:       o.cfg.PortProfile,
		AWGPort:           awgPort,
		HysteriaPort:      hy2Port,
		HasHysteria:       hasHy2,
		HasMieru:          hasMieru,
		HasVLESS:          hasVless,
	}
	return regPayload, nil
}

//go:embed assets/avari-hysteria-cert.path.in assets/avari-hysteria-cert.service assets/avari-hysteria-cert-reload
var certificateAssets embed.FS

func validMasterNotificationURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.RawQuery == "" && u.Fragment == "" && !strings.ContainsAny(raw, string([]byte{9, 10, 13, 32, 34, 39, 92}))
}

const updateConfigScript = `import json, os, stat, subprocess, sys, tempfile
v = json.load(sys.stdin)
p = "/etc/avari-keys/slave.env"
with open(p, encoding="utf-8") as f:
    lines = f.read().splitlines()
lines = [line for line in lines if not line.startswith(("UPDATE_MASTER_URL=", "UPDATE_NODE_ID="))]
lines += ["UPDATE_MASTER_URL=" + v["url"], "UPDATE_NODE_ID=" + str(v["id"])]
fd, tmp = tempfile.mkstemp(dir=os.path.dirname(p))
try:
    os.fchmod(fd, 0o600)
    with os.fdopen(fd, "w", encoding="utf-8") as f:
        f.write("\n".join(lines) + "\n")
    os.replace(tmp, p)
finally:
    if os.path.exists(tmp): os.unlink(tmp)
subprocess.run(["systemctl", "restart", "avari-slave"], check=True)
subprocess.run(["systemctl", "is-active", "--quiet", "avari-slave"], check=True)
`

func configureUpdateNotifications(ctx context.Context, e Executor, masterURL string, nodeID int64) error {
	if !validMasterNotificationURL(masterURL) || nodeID <= 0 {
		return fmt.Errorf("update notifications require an HTTPS Master URL and positive node ID")
	}
	input, err := json.Marshal(map[string]any{"url": masterURL, "id": nodeID})
	if err != nil {
		return err
	}
	_, err = e.RunWithInput(ctx, "python3 -c '"+updateConfigScript+"'", input)
	if err != nil {
		return fmt.Errorf("configure update notifications failed: %w", err)
	}
	return nil
}

const certificateHookScript = `import json, os, re, subprocess, sys, tempfile, urllib.request
assets = json.load(sys.stdin)
with open("/etc/avari-server-gate/token", encoding="utf-8") as f: token = f.read().strip()
if not token: raise SystemExit("Gate token missing")
req = urllib.request.Request("http://127.0.0.1:9081/v1/hysteria/config", headers={"Authorization": "Bearer " + token})
try:
    opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
    with opener.open(req, timeout=15) as response: cfg = json.load(response)
except Exception: raise SystemExit("cannot read Hysteria configuration from Gate")
cert, key = cfg.get("cert_path"), cfg.get("key_path")
for p in (cert, key):
    if not isinstance(p, str) or not re.fullmatch(r"/[A-Za-z0-9_./-]+", p) or not os.path.isfile(p) or not os.access(p, os.R_OK):
        raise SystemExit("Hysteria certificate path is invalid or unreadable")
if cert == key: raise SystemExit("certificate and key paths must differ")
def write(path, data, mode):
    os.makedirs(os.path.dirname(path), mode=0o755, exist_ok=True)
    fd, tmp = tempfile.mkstemp(dir=os.path.dirname(path))
    try:
        os.fchmod(fd, mode)
        with os.fdopen(fd, "w", encoding="utf-8") as f: f.write(data)
        os.replace(tmp, path)
    finally:
        if os.path.exists(tmp): os.unlink(tmp)
write("/usr/local/libexec/avari-hysteria-cert-reload", assets["reload"], 0o755)
write("/etc/systemd/system/avari-hysteria-cert.service", assets["service"], 0o644)
path_unit = assets["path"].replace("@CERT_PATH@", cert).replace("@KEY_PATH@", key)
write("/etc/systemd/system/avari-hysteria-cert.path", path_unit, 0o644)
write("/etc/avari-keys/hysteria-certificate.env", "CERT_PATH=" + cert + "\nKEY_PATH=" + key + "\n", 0o600)
subprocess.run(["systemctl", "daemon-reload"], check=True)
subprocess.run(["systemctl", "enable", "--now", "avari-hysteria-cert.path"], check=True)
subprocess.run(["systemctl", "restart", "avari-hysteria-cert.path"], check=True)
subprocess.run(["systemctl", "is-active", "--quiet", "avari-hysteria-cert.path"], check=True)
`

func configureCertificateHook(ctx context.Context, e Executor) error {
	files := map[string]string{"reload": "assets/avari-hysteria-cert-reload", "service": "assets/avari-hysteria-cert.service", "path": "assets/avari-hysteria-cert.path.in"}
	values := make(map[string]string, len(files))
	for name, path := range files {
		b, err := certificateAssets.ReadFile(path)
		if err != nil {
			return err
		}
		values[name] = string(b)
	}
	input, err := json.Marshal(values)
	if err != nil {
		return err
	}
	_, err = e.RunWithInput(ctx, "python3 -c '"+certificateHookScript+"'", input)
	if err != nil {
		return fmt.Errorf("configure Hysteria certificate hook failed: %w", err)
	}
	return nil
}

// NewOrchestrator creates a bootstrap orchestrator.
func NewOrchestrator(cfg Config) *Orchestrator {
	return &Orchestrator{cfg: cfg}
}

// Execute runs the complete bootstrapping sequence.
func (o *Orchestrator) Execute(ctx context.Context, progressFn func(step StepProgress)) *Result {
	res := &Result{
		NodeName: o.cfg.Name,
		Host:     o.cfg.Host,
		Steps:    make([]StepProgress, 0),
		Logs:     make([]string, 0),
	}

	logMsg := func(format string, a ...interface{}) {
		msg := fmt.Sprintf(format, a...)
		res.Logs = append(res.Logs, fmt.Sprintf("[%s] %s", time.Now().Format("15:04:05"), msg))
	}

	if o.cfg.RegisterWithMaster && !validMasterNotificationURL(o.cfg.MasterAPIURL) {
		res.ErrorMessage = "update notifications require an HTTPS Master URL"
		return res
	}

	var exec Executor
	var err error

	isLocal := o.cfg.Host == "" || o.cfg.Host == "localhost" || o.cfg.Host == "127.0.0.1"
	if isLocal {
		exec = &localExecutor{}
		logMsg("Using local executor for %s", o.cfg.Name)
	} else if o.executorFactory != nil {
		exec, err = o.executorFactory(o.cfg)
		if err != nil {
			res.Success = false
			res.ErrorMessage = fmt.Sprintf("SSH connection failed: %v", err)
			logMsg("ERROR: %s", res.ErrorMessage)
			return res
		}
		defer exec.Close()
	} else {
		logMsg("Connecting to remote host %s via SSH...", o.cfg.Host)
		exec, err = newSSHExecutor(&o.cfg)
		if err != nil {
			res.Success = false
			res.ErrorMessage = fmt.Sprintf("SSH connection failed: %v", err)
			logMsg("ERROR: %s", res.ErrorMessage)
			return res
		}
		defer exec.Close()
		logMsg("SSH connection established successfully.")
	}

	steps := []struct {
		name string
		fn   func(ctx context.Context, exec Executor) error
	}{
		{
			name: "Pre-flight Environment Check",
			fn: func(ctx context.Context, e Executor) error {
				out, err := e.Run(ctx, "uname -s -m")
				if err != nil {
					return fmt.Errorf("system info check failed: %w (out: %s)", err, out)
				}
				logMsg("System: %s", strings.TrimSpace(out))
				tools, _ := e.Run(ctx, "which ip iptables || true")
				logMsg("Networking tools: %s", strings.TrimSpace(tools))
				return nil
			},
		},
		{
			name: "Port & Collision Sanity Verification",
			fn: func(ctx context.Context, e Executor) error {
				// verify critical ports free
				out, _ := e.Run(ctx, "ss -tulpn || netstat -tulpn || true")
				logMsg("Active ports audit captured (%d bytes)", len(out))
				sshPort := o.cfg.SSHPort
				if sshPort <= 0 {
					sshPort = 22
				}
				auditCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
				defer cancel()
				check := probe.CheckSSHBanScope(auditCtx, sshPort, func(ctx context.Context, name string, args ...string) (string, error) {
					// The checker supplies literal command arguments and restricts
					// the action name to letters, digits, hyphens and underscores.
					output, err := e.Run(ctx, "LC_ALL=C "+name+" "+strings.Join(args, " "))
					return strings.TrimSpace(output), err
				})
				logMsg("%s: %s", check.Stage, check.State)
				if check.State != "ok" {
					res.Warnings = append(res.Warnings, check)
				}
				return nil
			},
		},
		{
			name: "Avari Server Gate Setup",
			fn: func(ctx context.Context, e Executor) error {
				logMsg("Preparing Server Gate for protocols: %s (profile: %s)", strings.Join(o.cfg.Protocols, ", "), o.cfg.PortProfile)
				needsHysteria := false
				for _, protocol := range o.cfg.Protocols {
					switch strings.ToLower(strings.TrimSpace(protocol)) {
					case "hysteria2", "hysteria", "hy2":
						needsHysteria = true
					}
					if needsHysteria {
						break
					}
				}
				if needsHysteria {
					if err := verifyHysteriaBinary(ctx, e, o.cfg.HysteriaSHA256); err != nil {
						return err
					}
				}
				slaveBinary, err := loadSlaveBinary(ctx)
				if err != nil {
					return err
				}
				if !bytes.Contains(slaveBinary, []byte("SLAVE_HOST")) {
					return fmt.Errorf("pinned Slave release lacks SLAVE_HOST; a verified compatible release is required before installation")
				}
				for _, protocol := range o.cfg.Protocols {
					if (strings.EqualFold(strings.TrimSpace(protocol), "vless") || strings.EqualFold(strings.TrimSpace(protocol), "vless+reality")) && !bytes.Contains(slaveBinary, []byte("VLESS_BACKEND")) {
						return fmt.Errorf("Slave binary lacks Gate VLESS backend; a compatible binary is required")
					}
				}
				for _, protocol := range o.cfg.Protocols {
					if strings.EqualFold(strings.TrimSpace(protocol), "awg") || strings.EqualFold(strings.TrimSpace(protocol), "amneziawg") {
						installer, err := loadPinnedAsset(ctx, "", "AVARI_AWG_INSTALLER", "bivlked/amneziawg-installer", "v6.4.0", "install_amneziawg_en.sh", awgInstallerSHA)
						if err != nil {
							return err
						}
						if err := provisionAWG(ctx, e, installer, o.cfg.PortProfile); err != nil {
							return err
						}
						break
					}
				}
				archive, err := loadServerGateArchive(ctx, o.cfg.ServerGateArchivePath)
				if err != nil {
					return err
				}
				if err := installServerGate(ctx, e, archive); err != nil {
					return err
				}
				for _, protocol := range o.cfg.Protocols {
					switch strings.ToLower(strings.TrimSpace(protocol)) {
					case "hysteria2", "hysteria", "hy2":
						if err := provisionHysteria(ctx, e, o.cfg); err != nil {
							return err
						}
					}
				}
				for _, protocol := range o.cfg.Protocols {
					switch strings.ToLower(strings.TrimSpace(protocol)) {
					case "vless", "vless+reality":
						if err := verifyVlessProvision(ctx, e, o.cfg); err != nil {
							return err
						}
					}
				}
				var pendingMieru, managedMieru bool
				for _, protocol := range o.cfg.Protocols {
					if strings.EqualFold(strings.TrimSpace(protocol), "mieru") {
						// The verified binary decides whether an empty Mita may be
						// started later by the first Master-issued key.
						managedMieru = bytes.Contains(slaveBinary, []byte("MIERU_MANAGED_START"))
						pendingMieru, err = provisionMieru(ctx, e)
						if err != nil {
							return err
						}
						if pendingMieru && !managedMieru {
							return fmt.Errorf("Mieru awaiting its first user requires a checksum-verified Slave supporting MIERU_MANAGED_START")
						}
						break
					}
				}
				check, err := configureSSHFail2ban(ctx, e)
				if err != nil {
					return err
				}
				logMsg("%s: %s", check.Stage, check.State)
				switch check.State {
				case "installed", "already_configured":
					// The initial audit ran before provisioning the jail.
					res.Warnings = slices.DeleteFunc(res.Warnings, func(warning probe.DoctorCheck) bool {
						return warning.Stage == "fail2ban_ssh_scope" && warning.State == "unverified"
					})
				case "existing_configuration":
					// Keep the preflight audit of the operator-owned jail.
				default:
					res.Warnings = append(res.Warnings, check)
				}
				if err := installSlaveBinary(ctx, e, slaveBinary); err != nil {
					return err
				}
				o.apiKey, err = reuseSlaveAPIKey(ctx, e)
				if err != nil {
					return err
				}
				slaveConfig := o.cfg
				slaveConfig.managedMieru = managedMieru
				if err := configureSlaveService(ctx, e, slaveConfig, o.apiKey); err != nil {
					return err
				}
				for _, protocol := range o.cfg.Protocols {
					switch strings.ToLower(strings.TrimSpace(protocol)) {
					case "hysteria2", "hy2", "hysteria":
						if err := configureCertificateHook(ctx, e); err != nil {
							return err
						}
					}
				}
				protocols := o.cfg.Protocols
				if pendingMieru {
					logMsg("Mieru configured and awaiting its first key through Master")
					protocols = slices.DeleteFunc(slices.Clone(protocols), func(protocol string) bool {
						return strings.EqualFold(strings.TrimSpace(protocol), "mieru")
					})
				}
				return verifySelectedProtocols(ctx, e, protocols)
			},
		},
		{
			name: "Master API Registration",
			fn: func(ctx context.Context, e Executor) error {
				if !o.cfg.RegisterWithMaster {
					logMsg("Skipping Master API registration (flag not set).")
					return nil
				}
				if o.cfg.MasterAPIURL == "" {
					return fmt.Errorf("master API URL required for registration")
				}

				mClient := masterClientFactory(o.cfg.MasterAPIURL, o.cfg.MasterAdminToken)
				if o.cfg.MasterAdminToken == "" && o.cfg.MasterUser != "" && o.cfg.MasterPassword != "" {
					logMsg("Authenticating with Master as '%s'...", o.cfg.MasterUser)
					if err := mClient.Login(ctx, o.cfg.MasterUser, o.cfg.MasterPassword); err != nil {
						return fmt.Errorf("master login failed: %w", err)
					}
					logMsg("Authentication successful.")
				}
				regPayload, err := o.registrationPayload()
				if err != nil {
					return err
				}

				logMsg("Registering node '%s' with Master at %s...", o.cfg.Name, o.cfg.MasterAPIURL)
				nodeID, err := mClient.RegisterNode(ctx, regPayload)
				if err != nil {
					return fmt.Errorf("master registration failed: %w", err)
				}

				res.RegisteredID = strconv.FormatInt(nodeID, 10)
				if err := configureUpdateNotifications(ctx, e, o.cfg.MasterAPIURL, nodeID); err != nil {
					return err
				}
				logMsg("Successfully registered node in Master API! Name: %s", o.cfg.Name)
				return nil
			},
		},
	}

	for _, s := range steps {
		start := time.Now()
		prog := StepProgress{
			Name:   s.name,
			Status: "running",
		}
		if progressFn != nil {
			progressFn(prog)
		}

		err := s.fn(ctx, exec)
		elapsed := time.Since(start)
		prog.Elapsed = elapsed

		if err != nil {
			prog.Status = "failed"
			prog.Details = err.Error()
			res.Steps = append(res.Steps, prog)
			res.Success = false
			res.ErrorMessage = fmt.Sprintf("Step '%s' failed: %v", s.name, err)
			logMsg("ERROR in %s: %v", s.name, err)
			if progressFn != nil {
				progressFn(prog)
			}
			return res
		}

		prog.Status = "success"
		res.Steps = append(res.Steps, prog)
		if progressFn != nil {
			progressFn(prog)
		}
	}

	res.Success = true
	logMsg("Bootstrapping completed successfully.")
	return res
}
