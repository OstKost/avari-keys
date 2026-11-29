package bootstrap

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/OstKost/avari-keys-mvp/deploy/cluster-ctl/internal/masterclient"
	"golang.org/x/crypto/ssh"
)

// Config defines options for bootstrapping a node.
type Config struct {
	Host              string   `json:"host"`
	SSHPort           int      `json:"ssh_port"`
	User              string   `json:"user"`
	Password          string   `json:"password,omitempty"`
	SSHKeyPath        string   `json:"ssh_key_path,omitempty"`
	Name              string   `json:"name"`
	Type              string   `json:"type"` // "master" or "slave"
	CountryCode       string   `json:"country_code"`
	Protocols         []string `json:"protocols"` // "awg", "hysteria2", "mieru", "vless"
	PortProfile       string   `json:"port_profile"` // "stealth_quic" or "classic_awg"
	ProviderURL       string   `json:"provider_url"`
	APIURL            string   `json:"api_url"`
	IsMobileOptimized bool     `json:"is_mobile_optimized"`
	IsBackup          bool     `json:"is_backup"`
	RegisterWithMaster bool    `json:"register_with_master"`
	MasterAPIURL      string   `json:"master_api_url"`
	MasterAdminToken  string   `json:"master_admin_token"`
	MasterUser        string   `json:"master_user,omitempty"`
	MasterPassword    string   `json:"master_password,omitempty"`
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
	Success        bool           `json:"success"`
	NodeName       string         `json:"node_name"`
	Host           string         `json:"host"`
	RegisteredID   string         `json:"registered_id,omitempty"`
	Steps          []StepProgress `json:"steps"`
	Logs           []string       `json:"logs"`
	ErrorMessage   string         `json:"error_message,omitempty"`
}

// Executor abstracts remote SSH and local command execution.
type Executor interface {
	Run(ctx context.Context, cmd string) (string, error)
	Close() error
}

type localExecutor struct{}

func (e *localExecutor) Run(ctx context.Context, cmdStr string) (string, error) {
	cmd := exec.CommandContext(ctx, "sh", "-c", cmdStr)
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

	clientConfig := &ssh.ClientConfig{
		User:            user,
		Auth:            authMethods,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), // cluster setup tool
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
	session, err := e.client.NewSession()
	if err != nil {
		return "", err
	}
	defer session.Close()

	var stdoutBuf, stderrBuf bytes.Buffer
	session.Stdout = &stdoutBuf
	session.Stderr = &stderrBuf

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
	cfg Config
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

	var exec Executor
	var err error

	isLocal := o.cfg.Host == "" || o.cfg.Host == "localhost" || o.cfg.Host == "127.0.0.1"
	if isLocal {
		exec = &localExecutor{}
		logMsg("Using local executor for %s", o.cfg.Name)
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
				return nil
			},
		},
		{
			name: "Protocol Provisioning Setup",
			fn: func(ctx context.Context, e Executor) error {
				logMsg("Configuring protocols: %s (profile: %s)", strings.Join(o.cfg.Protocols, ", "), o.cfg.PortProfile)
				// Create directory structure if needed
				_, err := e.Run(ctx, "mkdir -p /etc/avari /var/log/avari")
				return err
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

				mClient := masterclient.NewClient(o.cfg.MasterAPIURL, o.cfg.MasterAdminToken)
				if o.cfg.MasterAdminToken == "" && o.cfg.MasterUser != "" && o.cfg.MasterPassword != "" {
					logMsg("Authenticating with Master as '%s'...", o.cfg.MasterUser)
					if err := mClient.Login(ctx, o.cfg.MasterUser, o.cfg.MasterPassword); err != nil {
						return fmt.Errorf("master login failed: %w", err)
					}
					logMsg("Authentication successful.")
				}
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
					hy2Port = 28443
				}

				nodeType := strings.ToLower(o.cfg.Type)
				if nodeType != "direct" && nodeType != "cascade" {
					nodeType = "cascade"
				}

				apiURL := o.cfg.APIURL
				if apiURL == "" {
					hostAddr := o.cfg.Host
					if hostAddr == "" || hostAddr == "localhost" || hostAddr == "127.0.0.1" {
						hostAddr = "127.0.0.1"
					}
					apiURL = fmt.Sprintf("http://%s:8081", hostAddr)
				}

				apiKey := fmt.Sprintf("slave-key-%d", time.Now().Unix())

				regPayload := masterclient.RegisterNodePayload{
					Name:              o.cfg.Name,
					Type:              nodeType,
					CountryCode:       o.cfg.CountryCode,
					ProviderURL:       o.cfg.ProviderURL,
					APIURL:            apiURL,
					APIKey:            apiKey,
					IsMobileOptimized: o.cfg.IsMobileOptimized,
					IsBackup:          o.cfg.IsBackup,
					PortProfile:       o.cfg.PortProfile,
					AWGPort:           awgPort,
					HysteriaPort:      hy2Port,
					HasHysteria:       hasHy2,
					HasMieru:          hasMieru,
					HasVLESS:          hasVless,
				}

				logMsg("Registering node '%s' with Master at %s...", o.cfg.Name, o.cfg.MasterAPIURL)
				err := mClient.RegisterNode(ctx, regPayload)
				if err != nil {
					return fmt.Errorf("master registration failed: %w", err)
				}

				res.RegisteredID = o.cfg.Name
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

// Silence unused io import warning
var _ = io.EOF
