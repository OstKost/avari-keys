package models

import "time"

// Role represents a user role.
type Role string

const (
	RoleAdmin Role = "admin"
	RoleUser  Role = "user"
)

// User represents a user account in the system.
type User struct {
	ID           int64     `json:"id"`
	Username     string    `json:"username"`
	PasswordHash string    `json:"-"`
	Role         Role      `json:"role"`
	IsActive     bool      `json:"is_active"`
	IsPro        bool      `json:"is_pro"`
	CreatedAt    time.Time `json:"created_at"`
}

// UserMonthTraffic represents user's aggregate traffic for a calendar month.
type UserMonthTraffic struct {
	Month       string `json:"month"`
	RxBytes     int64  `json:"rx_bytes"`
	TxBytes     int64  `json:"tx_bytes"`
	TotalBytes  int64  `json:"total_bytes"`
	Formatted   string `json:"formatted"`
	RxFormatted string `json:"rx_formatted"`
	TxFormatted string `json:"tx_formatted"`
}

// UserPublic represents user data safe for API responses.
type UserPublic struct {
	ID                      int64             `json:"id"`
	Username                string            `json:"username"`
	Role                    Role              `json:"role"`
	IsActive                bool              `json:"is_active"`
	IsPro                   bool              `json:"is_pro"`
	HasPendingPasswordReset bool              `json:"has_pending_password_reset,omitempty"`
	MonthTraffic            *UserMonthTraffic `json:"month_traffic,omitempty"`
	MonthTrafficBytes       int64             `json:"month_traffic_bytes,omitempty"`
	MonthTrafficFormatted   string            `json:"month_traffic_formatted,omitempty"`
	CreatedAt               time.Time         `json:"created_at"`
}

// Node represents a managed Slave API node (Cascade or Direct).
type Node struct {
	ID                  int64      `json:"id"`
	Name                string     `json:"name"`
	Type                string     `json:"type"`         // "cascade" or "direct"
	CountryCode         string     `json:"country_code"` // e.g. "NLD", "DEU", "USA"
	ProviderURL         string     `json:"provider_url"` // e.g. "https://aeza.net"
	APIURL              string     `json:"api_url"`
	APIKey              string     `json:"-"` // Hidden in public responses
	IsMobileOptimized   bool       `json:"is_mobile_optimized"`
	IsBackup            bool       `json:"is_backup"`
	HasHysteria         bool       `json:"has_hysteria"`
	HasMieru            bool       `json:"has_mieru"`
	HasVless            bool       `json:"has_vless"`
	PortProfile         string     `json:"port_profile"`  // "stealth_quic", "classic_awg", "custom"
	AWGPort             int        `json:"awg_port"`      // default 51820 (stealth_quic) or 443 (classic_awg)
	HysteriaPort        int        `json:"hysteria_port"` // default 443 (stealth_quic) or 8443 (classic_awg)
	AutoFailoverEnabled bool       `json:"auto_failover_enabled"`
	FailoverPriority    []string   `json:"failover_priority"`
	IsActive            bool       `json:"is_active"`
	IsDecommissioning   bool       `json:"is_decommissioning"`
	IsBlocked           bool       `json:"is_blocked"`
	BlockedReason       string     `json:"blocked_reason,omitempty"`
	BlockedAt           *time.Time `json:"blocked_at,omitempty"`
	UnblockCheckAt      *time.Time `json:"unblock_check_at,omitempty"`
	CreatedAt           time.Time  `json:"created_at"`
}

// NodePublic represents safe node info for regular users.
type NodePublic struct {
	ID                int64            `json:"id"`
	Name              string           `json:"name"`
	Type              string           `json:"type"`
	CountryCode       string           `json:"country_code"`
	IsMobileOptimized bool             `json:"is_mobile_optimized"`
	IsBackup          bool             `json:"is_backup"`
	HasHysteria       bool             `json:"has_hysteria"`
	HasMieru          bool             `json:"has_mieru"`
	HasVless          bool             `json:"has_vless"`
	PortProfile       string           `json:"port_profile,omitempty"`
	AWGPort           int              `json:"awg_port,omitempty"`
	HysteriaPort      int              `json:"hysteria_port,omitempty"`
	IsActive          bool             `json:"is_active"`
	IsBlocked         bool             `json:"is_blocked"`
	BlockedReason     string           `json:"blocked_reason,omitempty"`
	Online            bool             `json:"online"`
	LatencyMs         int64            `json:"latency_ms"`
	ServerStatus      PublicNodeStatus `json:"server_status"`
	CreatedAt         time.Time        `json:"created_at"`
}

// PublicNodeStatus is a sanitized runtime status for regular users. It never
// contains internal probe errors, API URLs or other infrastructure details.
type PublicNodeStatus struct {
	State     string     `json:"state"` // online, degraded, offline, blocked, unknown
	Reason    string     `json:"reason,omitempty"`
	CheckedAt *time.Time `json:"checked_at,omitempty"`
}

// NodeWithStatus represents node with live connectivity & ping.
type NodeWithStatus struct {
	Node
	Online        bool           `json:"online"`
	LatencyMs     int64          `json:"latency_ms"`
	ServerStatus  StatusDetail   `json:"server_status"`
	APIStatus     SlaveAPIStatus `json:"api_status"`
	NetworkStatus StatusDetail   `json:"network_status"`
	NetworkProbes []NetworkProbe `json:"network_probes"`
}

// SlaveAPIStatus is independent of VPN service and public network health.
type SlaveAPIStatus struct {
	State     string    `json:"state"` // available, backup, unavailable, unknown, blocked
	Category  string    `json:"category,omitempty"`
	CheckedAt time.Time `json:"checked_at,omitempty"`
}

// FailoverRuntimeStatus represents live auto-failover tracking state.
type FailoverRuntimeStatus struct {
	InCooldown          bool       `json:"in_cooldown"`
	CooldownUntil       *time.Time `json:"cooldown_until,omitempty"`
	ConsecutiveFailures int        `json:"consecutive_failures"`
	FailureThreshold    int        `json:"failure_threshold"`
}

// NodeDetailResponse represents full server diagnostics and runtime status.
type NodeDetailResponse struct {
	NodeWithStatus
	Health     *HealthResponse        `json:"health,omitempty"`
	Stats      *StatsSummaryResponse  `json:"stats,omitempty"`
	Egress     *EgressStatusResponse  `json:"egress,omitempty"`
	Failover   *FailoverRuntimeStatus `json:"failover,omitempty"`
	ClientKeys []ClientConfig         `json:"client_keys,omitempty"`
}

// ClientConfig represents a user's VPN key reference in the database and audit logs.
type ClientConfig struct {
	ID                    int64     `json:"id"`
	UserID                int64     `json:"user_id"`
	Username              string    `json:"username,omitempty"`
	NodeID                int64     `json:"node_id"`
	ClientName            string    `json:"client_name"` // e.g. "u1_iphone"
	DeviceName            string    `json:"device_name"` // e.g. "iPhone"
	PublicKey             string    `json:"public_key,omitempty"`
	AllocatedIP           string    `json:"allocated_ip,omitempty"`
	NodeName              string    `json:"node_name,omitempty"`
	NodeType              string    `json:"node_type,omitempty"`
	NodeCountryCode       string    `json:"node_country_code,omitempty"`
	Protocol              string    `json:"protocol,omitempty"` // "awg", "hysteria2", or "mieru"
	RoutePresets          string    `json:"route_presets,omitempty"`
	RouteBlockedResources bool      `json:"route_blocked_resources"`
	LastHandshake         string    `json:"last_handshake,omitempty"`
	LastHandshakeEpoch    int64     `json:"last_handshake_epoch,omitempty"`
	IsOnline              bool      `json:"is_online,omitempty"`
	TotalTrafficBytes     int64     `json:"total_traffic_bytes,omitempty"`
	MonthTrafficBytes     int64     `json:"month_traffic_bytes,omitempty"`
	TotalTrafficFormatted string    `json:"total_traffic_formatted,omitempty"`
	MonthTrafficFormatted string    `json:"month_traffic_formatted,omitempty"`
	CreatedAt             time.Time `json:"created_at"`
}

// PaginatedKeysResponse for Admin key audit list.
type PaginatedKeysResponse struct {
	Keys       []ClientConfig `json:"keys"`
	TotalCount int            `json:"total_count"`
	Page       int            `json:"page"`
	Limit      int            `json:"limit"`
	TotalPages int            `json:"total_pages"`
}

// Auth DTOs
type RegisterRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type ResetPasswordRequestDTO struct {
	Username    string `json:"username"`
	NewPassword string `json:"new_password"`
}

// PasswordResetRequest represents a password reset request awaiting admin approval.
type PasswordResetRequest struct {
	ID              int64     `json:"id"`
	UserID          int64     `json:"user_id"`
	Username        string    `json:"username,omitempty"`
	NewPasswordHash string    `json:"-"`
	Status          string    `json:"status"` // "pending", "approved", "rejected"
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type LoginRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

type LoginResponse struct {
	Token string     `json:"token"`
	User  UserPublic `json:"user"`
}

type CreateKeyRequest struct {
	NodeID                int64    `json:"node_id"`
	DeviceName            string   `json:"device_name"`
	PSK                   bool     `json:"psk,omitempty"`
	Protocol              string   `json:"protocol,omitempty"` // "awg", "hysteria2", or "mieru"
	RoutePresets          []string `json:"route_presets,omitempty"`
	RouteBlockedResources bool     `json:"route_blocked_resources,omitempty"`
}

type UpdateKeyRoutesRequest struct {
	RouteBlockedResources bool `json:"route_blocked_resources"`
}

type AddNodeRequest struct {
	Name                string   `json:"name"`
	Type                string   `json:"type"` // "cascade" or "direct"
	CountryCode         string   `json:"country_code"`
	ProviderURL         string   `json:"provider_url"`
	APIURL              string   `json:"api_url"`
	APIKey              string   `json:"api_key"`
	IsMobileOptimized   bool     `json:"is_mobile_optimized"`
	IsBackup            bool     `json:"is_backup"`
	HasHysteria         bool     `json:"has_hysteria"`
	HasMieru            bool     `json:"has_mieru"`
	HasVless            bool     `json:"has_vless"`
	PortProfile         string   `json:"port_profile,omitempty"`
	AWGPort             int      `json:"awg_port,omitempty"`
	HysteriaPort        int      `json:"hysteria_port,omitempty"`
	AutoFailoverEnabled bool     `json:"auto_failover_enabled"`
	FailoverPriority    []string `json:"failover_priority"`
}

type UpdateNodeRequest struct {
	Name                string   `json:"name"`
	Type                string   `json:"type"`
	CountryCode         string   `json:"country_code"`
	ProviderURL         string   `json:"provider_url"`
	APIURL              string   `json:"api_url"`
	APIKey              string   `json:"api_key,omitempty"` // If empty, keep existing key
	IsMobileOptimized   bool     `json:"is_mobile_optimized"`
	IsBackup            bool     `json:"is_backup"`
	HasHysteria         bool     `json:"has_hysteria"`
	HasMieru            bool     `json:"has_mieru"`
	HasVless            *bool    `json:"has_vless"`
	PortProfile         string   `json:"port_profile,omitempty"`
	AWGPort             int      `json:"awg_port,omitempty"`
	HysteriaPort        int      `json:"hysteria_port,omitempty"`
	AutoFailoverEnabled *bool    `json:"auto_failover_enabled,omitempty"`
	FailoverPriority    []string `json:"failover_priority,omitempty"`
	IsActive            *bool    `json:"is_active,omitempty"`
	IsDecommissioning   *bool    `json:"is_decommissioning,omitempty"`
}

type NodeFailoverSettingsRequest struct {
	AutoFailoverEnabled bool     `json:"auto_failover_enabled"`
	FailoverPriority    []string `json:"failover_priority"`
}

type RestoreNodeRequest struct {
	BackupData string `json:"backup_data"`
}

type BlockNodeRequest struct {
	Reason string `json:"reason,omitempty"`
}

type CheckUnblockResponse struct {
	Unblocked bool   `json:"unblocked"`
	Message   string `json:"message"`
	LatencyMs int64  `json:"latency_ms,omitempty"`
}

type UpdateProfileRequest struct {
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
}

type SetRoleRequest struct {
	Role Role `json:"role"`
}

type SetUserProRequest struct {
	IsPro bool `json:"is_pro"`
}

// AuditLogCategory represents the category of the logged action.
type AuditLogCategory string

const (
	CategoryAuth    AuditLogCategory = "auth"
	CategoryKeys    AuditLogCategory = "keys"
	CategoryProfile AuditLogCategory = "profile"
	CategoryAdmin   AuditLogCategory = "admin"
	CategoryBilling AuditLogCategory = "billing"
	CategorySystem  AuditLogCategory = "system"
)

// BillingRecord represents a recorded payment/dues entry in the system.
type BillingRecord struct {
	ID          int64     `json:"id"`
	UserID      int64     `json:"user_id"`
	Username    string    `json:"username"`
	Amount      float64   `json:"amount"`
	Currency    string    `json:"currency"`
	PeriodMonth string    `json:"period_month"` // e.g. "2026-09"
	Status      string    `json:"status"`       // "confirmed", "pending", "rejected"
	Note        string    `json:"note"`
	CreatedAt   time.Time `json:"created_at"`
}

// BillingStatusResponse represents current user's dues state and reminder countdown.
type BillingStatusResponse struct {
	IsDue             bool              `json:"is_due"`
	IsPro             bool              `json:"is_pro"`
	DaysRemaining     int               `json:"days_remaining"`
	NextDueAt         time.Time         `json:"next_due_at"`
	LastPaidAt        *time.Time        `json:"last_paid_at,omitempty"`
	SnoozedUntil      *time.Time        `json:"snoozed_until,omitempty"`
	Status            string            `json:"status"` // "paid", "due", "snoozed", "pending"
	KeyCount          int               `json:"key_count"`
	RecommendedAmount float64           `json:"recommended_amount"`
	Collection        BillingCollection `json:"collection"`
	History           []BillingRecord   `json:"history"`
}

type BillingCollection struct {
	Month     string  `json:"month"`
	Collected float64 `json:"collected"`
	Target    float64 `json:"target"`
}

type BillingNodeCost struct {
	ID          int64   `json:"id"`
	Name        string  `json:"name"`
	MonthlyCost float64 `json:"monthly_cost"`
}

// PayDuesRequest submits a positive amount for administrator review.
type PayDuesRequest struct {
	Amount float64 `json:"amount"`
	Note   string  `json:"note,omitempty"`
}

// SnoozeDuesRequest DTO for postponing the reminder.
type SnoozeDuesRequest struct {
	Days int `json:"days,omitempty"` // Default 3
}

// AdminBillingSummaryResponse for admin billing overview.
type AdminBillingSummaryResponse struct {
	TotalPayments int               `json:"total_payments"`
	UsersDueCount int               `json:"users_due_count"`
	TotalUsers    int               `json:"total_users"`
	Records       []BillingRecord   `json:"records"`
	NodeCosts     []BillingNodeCost `json:"node_costs"`
}

// AuditLog represents a single action performed in the system.
type AuditLog struct {
	ID        int64            `json:"id"`
	UserID    *int64           `json:"user_id,omitempty"`
	Username  string           `json:"username"`
	Action    string           `json:"action"`
	Category  AuditLogCategory `json:"category"`
	IPAddress string           `json:"ip_address,omitempty"`
	Details   string           `json:"details,omitempty"`
	CreatedAt time.Time        `json:"created_at"`
}

// PaginatedAuditLogsResponse represents paginated audit logs for the admin UI.
type PaginatedAuditLogsResponse struct {
	Logs       []AuditLog `json:"logs"`
	TotalCount int        `json:"total_count"`
	Page       int        `json:"page"`
	Limit      int        `json:"limit"`
	TotalPages int        `json:"total_pages"`
}

// AuditLogFilter contains filter criteria for querying logs.
type AuditLogFilter struct {
	UserID   *int64
	Username string
	Category string
	Action   string
	FromDate string // YYYY-MM-DD or RFC3339
	ToDate   string // YYYY-MM-DD or RFC3339
	Page     int
	Limit    int
}

// CleanupLogsRequest for pruning old logs.
type CleanupLogsRequest struct {
	Days int `json:"days"`
}

// CleanupLogsResponse returns number of deleted logs.
type CleanupLogsResponse struct {
	Success      bool   `json:"success"`
	Message      string `json:"message"`
	DeletedCount int64  `json:"deleted_count"`
}

// TopologyTrafficBreakdown represents traffic share by node type.
type TopologyTrafficBreakdown struct {
	CascadeTrafficBytes     int64  `json:"cascade_traffic_bytes"`
	DirectTrafficBytes      int64  `json:"direct_traffic_bytes"`
	CascadeTrafficFormatted string `json:"cascade_traffic_formatted"`
	DirectTrafficFormatted  string `json:"direct_traffic_formatted"`
	CascadePercentage       int    `json:"cascade_percentage"`
	DirectPercentage        int    `json:"direct_percentage"`
}

// NodeDashboardInfo represents individual node status in the dashboard overview.
type NodeDashboardInfo struct {
	ActiveEgress          string `json:"active_egress,omitempty"`
	ID                    int64  `json:"id"`
	Name                  string `json:"name"`
	Type                  string `json:"type"`
	CountryCode           string `json:"country_code"`
	IsBackup              bool   `json:"is_backup"`
	IsBlocked             bool   `json:"is_blocked"`
	Online                bool   `json:"online"`
	LatencyMs             int64  `json:"latency_ms"`
	PeerCount             int    `json:"peer_count"`
	TotalTrafficFormatted string `json:"total_traffic_formatted"`
}

// DashboardStatsResponse represents aggregated public & admin status metrics.
type DashboardStatsResponse struct {
	TotalUsers            int                      `json:"total_users"`
	ActiveUsers           int                      `json:"active_users"`
	PendingUsers          int                      `json:"pending_users,omitempty"` // Only populated for admin
	TotalKeys             int                      `json:"total_keys"`
	ActiveDevicesOnline   int                      `json:"active_devices_online"`
	TotalTrafficBytes     int64                    `json:"total_traffic_bytes"`
	MonthTrafficBytes     int64                    `json:"month_traffic_bytes"`
	TotalTrafficFormatted string                   `json:"total_traffic_formatted"`
	MonthTrafficFormatted string                   `json:"month_traffic_formatted"`
	TotalNodes            int                      `json:"total_nodes"`
	OnlineNodes           int                      `json:"online_nodes"`
	AvgLatencyMs          int64                    `json:"avg_latency_ms"`
	SystemStatus          string                   `json:"system_status"` // "operational", "degraded", "maintenance"
	TopologyBreakdown     TopologyTrafficBreakdown `json:"topology_breakdown"`
	Nodes                 []NodeDashboardInfo      `json:"nodes"`
	GeneratedAt           time.Time                `json:"generated_at"`
}

// BillingRequisites represents customizable payment details for cooperative dues.
type BillingRequisites struct {
	SBPPhone string `json:"sbp_phone"`
	SBPBank  string `json:"sbp_bank"`
}

// TelegramChat represents a subscribed Telegram chat for admin alerts or user notifications.
type TelegramChat struct {
	ChatID        int64     `json:"chat_id"`
	UserID        *int64    `json:"user_id,omitempty"`
	Username      string    `json:"username"`
	FirstName     string    `json:"first_name"`
	IsAdmin       bool      `json:"is_admin"`
	AlertsEnabled bool      `json:"alerts_enabled"`
	CreatedAt     time.Time `json:"created_at"`
}

// TelegramSettings represents configurable Telegram Bot settings in Master Backend.
type TelegramSettings struct {
	Enabled                  bool   `json:"enabled"`
	BotToken                 string `json:"bot_token"`
	BotUsername              string `json:"bot_username"`
	AdminSecret              string `json:"admin_secret"`
	WebAppURL                string `json:"web_app_url"`
	NotifyOnNodeDown         bool   `json:"notify_on_node_down"`
	NotifyOnNodeRecover      bool   `json:"notify_on_node_recover"`
	NotifyOnNewUser          bool   `json:"notify_on_new_user"`
	NotifyOnBillingReminders bool   `json:"notify_on_billing_reminders"`
}

// TelegramStatusResponse represents the current status of the Telegram bot.
type TelegramStatusResponse struct {
	Enabled          bool              `json:"enabled"`
	BotUsername      string            `json:"bot_username"`
	Settings         *TelegramSettings `json:"settings,omitempty"`
	Subscribers      []TelegramChat    `json:"subscribers"`
	TotalSubscribers int               `json:"total_subscribers"`
}

// TelegramTestAlertRequest for sending a test notification.
type TelegramTestAlertRequest struct {
	Message string `json:"message,omitempty"`
}

// TelegramSubscriberToggleRequest for enabling/disabling subscriber alerts.
type TelegramSubscriberToggleRequest struct {
	AlertsEnabled bool `json:"alerts_enabled"`
}

// UserTelegramStatusResponse represents user-specific Telegram integration status and deep link.
type UserTelegramStatusResponse struct {
	BotUsername      string `json:"bot_username"`
	BotEnabled       bool   `json:"bot_enabled"`
	IsLinked         bool   `json:"is_linked"`
	TelegramChatID   *int64 `json:"telegram_chat_id,omitempty"`
	TelegramUsername string `json:"telegram_username,omitempty"`
	AlertsEnabled    bool   `json:"alerts_enabled"`
	DeepLink         string `json:"deep_link"`
}

// TelegramMiniAppAuthRequest contains Telegram WebApp initData string.
type TelegramMiniAppAuthRequest struct {
	InitData string `json:"init_data"`
}

// TelegramMiniAppAuthResponse represents authentication result for Telegram Mini App.
type TelegramMiniAppAuthResponse struct {
	Token    string     `json:"token"`
	User     UserPublic `json:"user"`
	IsAdmin  bool       `json:"is_admin"`
	IsLinked bool       `json:"is_linked"`
}

// NewsCategory represents category classification for announcements.
type NewsCategory string

const (
	NewsCategoryGeneral     NewsCategory = "general"     // Общее
	NewsCategoryMaintenance NewsCategory = "maintenance" // Техработы
	NewsCategoryIncident    NewsCategory = "incident"    // Сбой / Авария
	NewsCategoryBilling     NewsCategory = "billing"     // Оплата и взносы
	NewsCategoryKeys        NewsCategory = "keys"        // Обновление ключей
)

// NewsItem represents an announcement published in the system.
type NewsItem struct {
	ID             int64        `json:"id"`
	Title          string       `json:"title"`
	Content        string       `json:"content"`
	Category       NewsCategory `json:"category"`
	IsPinned       bool         `json:"is_pinned"`
	AuthorName     string       `json:"author_name"`
	NotifyTelegram bool         `json:"notify_telegram"`
	CreatedAt      time.Time    `json:"created_at"`
	UpdatedAt      time.Time    `json:"updated_at"`
}

// CreateNewsRequest is the payload for creating a new announcement.
type CreateNewsRequest struct {
	Title          string       `json:"title"`
	Content        string       `json:"content"`
	Category       NewsCategory `json:"category"`
	IsPinned       bool         `json:"is_pinned"`
	NotifyTelegram bool         `json:"notify_telegram"`
}

// UpdateNewsRequest is the payload for editing an existing announcement.
type UpdateNewsRequest struct {
	Title    string       `json:"title"`
	Content  string       `json:"content"`
	Category NewsCategory `json:"category"`
	IsPinned bool         `json:"is_pinned"`
}

// StatusDetail is a timestamped independent server or network assessment.
type StatusDetail struct {
	State     string    `json:"state"` // green, yellow, red, unknown
	CheckedAt time.Time `json:"checked_at,omitempty"`
	Reason    string    `json:"reason,omitempty"`
}
type ProbeCheck struct {
	Kind      string `json:"kind"`
	Target    string `json:"target"`
	OK        bool   `json:"ok"`
	LatencyMs int64  `json:"latency_ms"`
	Error     string `json:"error,omitempty"`
}
type NetworkProbe struct {
	NodeID    int64  `json:"node_id"`
	Source    string `json:"source"`
	Interface string `json:"interface,omitempty"`
	StatusDetail
	Checks []ProbeCheck `json:"checks"`
}

// RetentionStats holds the counts of purged records during retention cleanup.
type RetentionStats struct {
	AuditLogsDeleted     int64 `json:"audit_logs_deleted"`
	TelemetryDeleted     int64 `json:"telemetry_deleted"`
	ResetRequestsDeleted int64 `json:"reset_requests_deleted"`
	ExpiredTokensDeleted int64 `json:"expired_tokens_deleted"`
}
