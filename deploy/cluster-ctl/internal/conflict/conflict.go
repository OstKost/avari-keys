package conflict

import (
	"fmt"
	"strings"

	"github.com/OstKost/avari-keys-mvp/deploy/cluster-ctl/internal/probe"
)

// Severity level of a detected collision
type Severity string

const (
	SeverityError   Severity = "ERROR"   // Critical clash preventing service start
	SeverityWarning Severity = "WARNING" // Performance or protocol degradation
	SeverityInfo    Severity = "INFO"    // Informational observation
)

// Issue represents a diagnosed conflict or sanity violation
type Issue struct {
	Code            string   `json:"code"`
	Severity        Severity `json:"severity"`
	Title           string   `json:"title"`
	Description     string   `json:"description"`
	Recommendation  string   `json:"recommendation"`
	AutoFixCommand  string   `json:"auto_fix_command,omitempty"`
	CanAutoFix      bool     `json:"can_auto_fix"`
	AffectedPort    int      `json:"affected_port,omitempty"`
	AffectedProto   string   `json:"affected_proto,omitempty"`
	AffectedService string   `json:"affected_service,omitempty"`
}

// AnalysisReport contains the synthesized results of conflict analysis
type AnalysisReport struct {
	OverallStatus string             `json:"overall_status"` // "HEALTHY", "WARNINGS", "CRITICAL_COLLISIONS"
	TotalIssues   int                `json:"total_issues"`
	ErrorCount    int                `json:"error_count"`
	WarningCount  int                `json:"warning_count"`
	Issues        []Issue            `json:"issues"`
	RawProbe      *probe.ProbeResult `json:"raw_probe"`
}

// Engine evaluates probe telemetry against cluster invariants
type Engine struct {
	ExpectedProtocols []string // e.g. ["awg", "hysteria2", "mieru", "vless"]
	NodeRole          string   // "master" | "slave" | "ingress_m0"
	PortProfile       string   // "stealth_quic" | "classic_awg" | "custom"
}

// NewEngine creates a new conflict evaluation engine
func NewEngine(role, portProfile string, protocols []string) *Engine {
	if len(protocols) == 0 {
		protocols = []string{"awg", "hysteria2"}
	}
	if portProfile == "" {
		portProfile = "stealth_quic"
	}
	return &Engine{
		ExpectedProtocols: protocols,
		NodeRole:          role,
		PortProfile:       portProfile,
	}
}

// Analyze inspects the ProbeResult and returns all detected conflicts
func (e *Engine) Analyze(res *probe.ProbeResult) *AnalysisReport {
	report := &AnalysisReport{
		OverallStatus: "HEALTHY",
		Issues:        make([]Issue, 0),
		RawProbe:      res,
	}

	if res == nil {
		return report
	}

	// 1. Port Collisions Analysis
	for _, p := range res.Ports {
		// Rule A: Port 443/UDP (Hysteria 2 vs Caddy QUIC HTTP/3)
		if p.Port == 443 && p.Protocol == "udp" && p.InUse {
			proc := strings.ToLower(p.ProcessName)
			if strings.Contains(proc, "caddy") {
				report.Issues = append(report.Issues, Issue{
					Code:            "caddy_quic_port_clash",
					Severity:        SeverityWarning,
					Title:           "Конфликт порта 443/UDP (QUIC Caddy vs Hysteria 2)",
					Description:     "Caddy слушает порт 443/UDP для HTTP/3. Это блокирует запуск высокоскоростного UDP-туннеля Hysteria 2 на 443 порту.",
					Recommendation:  "Настройте Caddy с директивой 'protocols h1 h2' в /etc/caddy/Caddyfile для освобождения 443/UDP для Hysteria 2.",
					AutoFixCommand:  "sed -i 's/protocols .*/protocols h1 h2/' /etc/caddy/Caddyfile && systemctl restart caddy",
					CanAutoFix:      true,
					AffectedPort:    443,
					AffectedProto:   "udp",
					AffectedService: "hysteria-server",
				})
			}
		}

		// Rule B: Port 443/TCP (VLESS+Reality vs Nginx/Apache)
		if p.Port == 443 && p.Protocol == "tcp" && p.InUse {
			proc := strings.ToLower(p.ProcessName)
			if strings.Contains(proc, "nginx") || strings.Contains(proc, "apache") {
				report.Issues = append(report.Issues, Issue{
					Code:            "vless_tcp_port_clash",
					Severity:        SeverityError,
					Title:           "Занят порт 443/TCP (Nginx/Apache)",
					Description:     fmt.Sprintf("Процесс «%s» занимает 443/TCP, препятствуя привязке Xray VLESS+Reality.", proc),
					Recommendation:  "Перенесите сторонний веб-сервер на альтернативный порт (например 8443) или настройте fallback в Xray.",
					CanAutoFix:      false,
					AffectedPort:    443,
					AffectedProto:   "tcp",
					AffectedService: "xray",
				})
			}
		}

		// Rule C: Port 51820/UDP (Standard WireGuard vs AmneziaWG)
		if p.Port == 51820 && p.Protocol == "udp" && p.InUse {
			proc := strings.ToLower(p.ProcessName)
			if strings.Contains(proc, "wireguard") || strings.Contains(proc, "wg") {
				report.Issues = append(report.Issues, Issue{
					Code:            "wireguard_port_clash",
					Severity:        SeverityError,
					Title:           "Конфликт AmneziaWG и стандартного WireGuard на 51820/UDP",
					Description:     "Стандартный модуль ядра WireGuard слушает порт 51820/UDP, конфликтуя с обфусцированным AmneziaWG.",
					Recommendation:  "Остановите устаревшую службу wg-quick: systemctl stop wg-quick@wg0 && systemctl disable wg-quick@wg0",
					AutoFixCommand:  "systemctl stop wg-quick@wg0 2>/dev/null; systemctl disable wg-quick@wg0 2>/dev/null",
					CanAutoFix:      true,
					AffectedPort:    51820,
					AffectedProto:   "udp",
					AffectedService: "awg-quick@awg0",
				})
			}
		}

		// Rule D: Port 28443 (Mieru Port)
		if p.Port == 28443 && p.InUse {
			proc := strings.ToLower(p.ProcessName)
			if !strings.Contains(proc, "mieru") && !strings.Contains(proc, "mita") && proc != "unknown" {
				report.Issues = append(report.Issues, Issue{
					Code:            "mieru_port_clash",
					Severity:        SeverityWarning,
					Title:           "Порт Mieru (28443) занят сторонним процессом",
					Description:     fmt.Sprintf("Порт 28443 занят процессом «%s».", proc),
					Recommendation:  "Освободите порт 28443 для службы Mieru / Avari Gate.",
					CanAutoFix:      false,
					AffectedPort:    28443,
					AffectedService: "mieru",
				})
			}
		}
	}

	// 2. Subnet Collision Analysis
	for _, sc := range res.Subnets {
		if sc.HasCollision {
			report.Issues = append(report.Issues, Issue{
				Code:           "subnet_collision",
				Severity:       SeverityError,
				Title:          fmt.Sprintf("Коллизия подсети VPN (%s)", sc.RequestedCIDR),
				Description:    fmt.Sprintf("Подсеть VPN %s пересекается с локальной подсетью хостинга %s.", sc.RequestedCIDR, sc.CollidesWith),
				Recommendation: "Измените подсеть VPN в настройках узла на непересекающийся диапазон (например 10.14.0.0/24).",
				CanAutoFix:     false,
			})
		}
	}

	// 3. Cascade Split Verification (for M0)
	if e.NodeRole == "ingress_m0" || strings.Contains(strings.ToLower(res.NodeID), "m0") {
		if !res.HasCascadeSplit || res.RUSubnetsCount == 0 {
			report.Issues = append(report.Issues, Issue{
				Code:           "cascade_split_inactive",
				Severity:       SeverityWarning,
				Title:          "Серверный сплит-туннель M0 не активен",
				Description:    "На каскадном узле M0 база подсетей РФ (ipset ru_subnets) пуста или не создана. Российские сервисы могут идти через европейский каскад.",
				Recommendation: "Запустите скрипт настройки сплита: sudo ./scripts/setup_cascade_split.sh",
				AutoFixCommand: "./scripts/setup_cascade_split.sh",
				CanAutoFix:     true,
			})
		}
	}

	// 4. Failed Services. Management transports are reported separately below
	// with a more actionable explanation.
	for _, svc := range res.Services {
		if svc.Status == "failed" && svc.Name != "avari-s0-transport" && svc.Name != "avari-s1-transport" {
			report.Issues = append(report.Issues, Issue{
				Code:            "service_failed",
				Severity:        SeverityError,
				Title:           fmt.Sprintf("Служба %s находится в состоянии FAILED", svc.Name),
				Description:     fmt.Sprintf("Системный демон %s завершился с ошибкой. Проверьте journalctl -u %s", svc.Name, svc.Name),
				Recommendation:  fmt.Sprintf("Перезапустите сервис: systemctl restart %s", svc.Name),
				AutoFixCommand:  fmt.Sprintf("systemctl restart %s", svc.Name),
				CanAutoFix:      true,
				AffectedService: svc.Name,
			})
		}
	}

	// 5. Management transports on the Master must stay alive. A failed SSH
	// forward silently breaks key operations and traffic policy fanout.
	serviceStatus := make(map[string]probe.ServiceCheck, len(res.Services))
	for _, svc := range res.Services {
		serviceStatus[svc.Name] = svc
	}
	if e.NodeRole == "master" || e.NodeRole == "ingress_m0" {
		for _, name := range []string{"avari-s0-transport", "avari-s1-transport"} {
			svc, found := serviceStatus[name]
			if !found || svc.Status == "not_installed" {
				continue
			}
			if !svc.Active {
				report.Issues = append(report.Issues, Issue{
					Code:            "management_transport_down",
					Severity:        SeverityWarning,
					Title:           fmt.Sprintf("Management-транспорт %s не работает", name),
					Description:     fmt.Sprintf("Служба %s установлена, но не активна (%s). Master может потерять управление Slave API.", name, svc.Status),
					Recommendation:  fmt.Sprintf("Проверьте SSH-форвард и выполните systemctl restart %s; затем проверьте /health через локальный порт.", name),
					AutoFixCommand:  fmt.Sprintf("systemctl restart %s", name),
					CanAutoFix:      true,
					AffectedService: name,
				})
			}
		}
	}

	// 6. Requested protocol services must be installed and running on slave nodes.
	if e.NodeRole != "master" {
		protocolServices := map[string][]string{
			"awg":           {"awg-quick@awg0"},
			"hysteria2":     {"hysteria-server"},
			"hy2":           {"hysteria-server"},
			"hysteria":      {"hysteria-server"},
			"mieru":         {"mita"},
			"vless":         {"avari-vless"},
			"vless+reality": {"avari-vless"},
		}
		seen := make(map[string]bool)
		for _, protocol := range e.ExpectedProtocols {
			protocol = strings.ToLower(strings.TrimSpace(protocol))
			services := protocolServices[protocol]
			for _, service := range services {
				if seen[service] {
					continue
				}
				seen[service] = true
				svc, found := serviceStatus[service]
				if found && (svc.Active || svc.Status == "running") {
					continue
				}
				state := "не установлена или не запущена"
				if found && svc.Status != "" {
					state = svc.Status
				}
				report.Issues = append(report.Issues, Issue{
					Code:            "protocol_service_not_running",
					Severity:        SeverityError,
					Title:           fmt.Sprintf("Протокол %s не готов", protocol),
					Description:     fmt.Sprintf("Служба %s %s.", service, state),
					Recommendation:  fmt.Sprintf("Установите и запустите службу %s, затем повторите диагностику.", service),
					AffectedService: service,
				})
			}
		}
	}

	// Calculate aggregates
	report.TotalIssues = len(report.Issues)
	for _, is := range report.Issues {
		if is.Severity == SeverityError {
			report.ErrorCount++
		} else if is.Severity == SeverityWarning {
			report.WarningCount++
		}
	}

	if report.ErrorCount > 0 {
		report.OverallStatus = "CRITICAL_COLLISIONS"
	} else if report.WarningCount > 0 {
		report.OverallStatus = "WARNINGS"
	} else {
		report.OverallStatus = "HEALTHY"
	}

	return report
}
