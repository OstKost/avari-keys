package storage

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
	"golang.org/x/crypto/bcrypt"
	"modernc.org/sqlite"
)

const clientConfigNameExists = `SELECT 1 FROM client_configs WHERE user_id = ? AND device_name = ? COLLATE key_device_name`

var ErrClientConfigNameTaken = errors.New("client config name already exists")

func init() {
	sqlite.MustRegisterCollationUtf8("key_device_name", func(left, right string) int {
		return strings.Compare(strings.ToLower(strings.TrimSpace(left)), strings.ToLower(strings.TrimSpace(right)))
	})
}

// Storage wraps the SQLite database.
type Storage struct {
	db *sql.DB
}

// NewSQLiteStorage initializes the SQLite database at dbPath and runs migrations.
func NewSQLiteStorage(dbPath string) (*Storage, error) {
	if dbPath == "" {
		dbPath = "./data/avari-master.db"
	}

	dir := filepath.Dir(dbPath)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create db directory %s: %w", dir, err)
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open sqlite database: %w", err)
	}

	// Pragmas for performance and concurrency
	if _, err := db.Exec(`
		PRAGMA journal_mode=WAL;
		PRAGMA foreign_keys=ON;
		PRAGMA busy_timeout=5000;
	`); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("failed to set sqlite pragmas: %w", err)
	}

	s := &Storage{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("failed to run migrations: %w", err)
	}

	if err := s.ensureAdminUser(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("failed to ensure admin user: %w", err)
	}

	return s, nil
}

func (s *Storage) Close() error {
	return s.db.Close()
}

// DB returns the underlying sql.DB instance.
func (s *Storage) DB() *sql.DB {
	return s.db
}

// GetMigrationVersion returns the latest applied schema migration version.
func (s *Storage) GetMigrationVersion(ctx context.Context) (int, error) {
	var maxVer sql.NullInt64
	err := s.db.QueryRowContext(ctx, `SELECT MAX(version) FROM schema_migrations`).Scan(&maxVer)
	if err != nil {
		return 0, err
	}
	if !maxVer.Valid {
		return 0, nil
	}
	return int(maxVer.Int64), nil
}

func addColumnIfNotExists(db *sql.DB, table, column, colDef string) error {
	rows, err := db.Query(fmt.Sprintf("PRAGMA table_info(%s)", table))
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dfltValue sql.NullString
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dfltValue, &pk); err == nil {
			if strings.EqualFold(name, column) {
				return nil // already exists
			}
		}
	}
	_, err = db.Exec(fmt.Sprintf("ALTER TABLE %s ADD COLUMN %s %s", table, column, colDef))
	return err
}

func ensureColumns(db *sql.DB) error {
	cols := []struct{ table, col, def string }{
		{"nodes", "is_mobile_optimized", "INTEGER NOT NULL DEFAULT 0"},
		{"nodes", "country_code", "TEXT NOT NULL DEFAULT ''"},
		{"nodes", "provider_url", "TEXT NOT NULL DEFAULT ''"},
		{"nodes", "is_backup", "INTEGER NOT NULL DEFAULT 0"},
		{"nodes", "has_hysteria", "INTEGER NOT NULL DEFAULT 0"},
		{"nodes", "has_mieru", "INTEGER NOT NULL DEFAULT 0"},
		{"nodes", "has_vless", "INTEGER NOT NULL DEFAULT 0"},
		{"nodes", "port_profile", "TEXT NOT NULL DEFAULT 'classic_awg'"},
		{"nodes", "awg_port", "INTEGER NOT NULL DEFAULT 443"},
		{"nodes", "hysteria_port", "INTEGER NOT NULL DEFAULT 8443"},
		{"nodes", "auto_failover_enabled", "INTEGER NOT NULL DEFAULT 0"},
		{"nodes", "failover_priority", "TEXT NOT NULL DEFAULT '[]'"},
		{"nodes", "is_decommissioning", "INTEGER NOT NULL DEFAULT 0"},
		{"nodes", "is_blocked", "INTEGER NOT NULL DEFAULT 0"},
		{"nodes", "blocked_reason", "TEXT NOT NULL DEFAULT ''"},
		{"nodes", "blocked_at", "DATETIME DEFAULT NULL"},
		{"nodes", "unblock_check_at", "DATETIME DEFAULT NULL"},
		{"users", "is_pro", "INTEGER NOT NULL DEFAULT 0"},
		{"users", "billing_snoozed_until", "DATETIME DEFAULT NULL"},
		{"telegram_chats", "user_id", "INTEGER DEFAULT NULL"},
		{"client_configs", "public_key", "TEXT NOT NULL DEFAULT ''"},
		{"client_configs", "allocated_ip", "TEXT NOT NULL DEFAULT ''"},
		{"client_configs", "protocol", "TEXT NOT NULL DEFAULT 'awg'"},
		{"client_configs", "total_rx_bytes", "INTEGER NOT NULL DEFAULT 0"},
		{"client_configs", "total_tx_bytes", "INTEGER NOT NULL DEFAULT 0"},
		{"client_configs", "last_handshake_epoch", "INTEGER NOT NULL DEFAULT 0"},
		{"client_configs", "last_seen_at", "DATETIME DEFAULT NULL"},
	}
	for _, c := range cols {
		if err := addColumnIfNotExists(db, c.table, c.col, c.def); err != nil {
			return fmt.Errorf("add column %s.%s: %w", c.table, c.col, err)
		}
	}
	return nil
}

func (s *Storage) migrate() error {
	if _, err := s.db.Exec(`
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version INTEGER PRIMARY KEY,
			description TEXT NOT NULL,
			applied_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);
	`); err != nil {
		return fmt.Errorf("failed to create schema_migrations table: %w", err)
	}

	migrations := []struct {
		version     int
		description string
		apply       func(db *sql.DB) error
	}{
		{
			version:     1,
			description: "base_tables",
			apply: func(db *sql.DB) error {
				schema := `
	CREATE TABLE IF NOT EXISTS users (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		username TEXT UNIQUE NOT NULL,
		password_hash TEXT NOT NULL,
		role TEXT NOT NULL DEFAULT 'user',
		is_active INTEGER NOT NULL DEFAULT 0,
		is_pro INTEGER NOT NULL DEFAULT 0,
		billing_snoozed_until DATETIME DEFAULT NULL,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS nodes (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		type TEXT NOT NULL,
		country_code TEXT NOT NULL DEFAULT '',
		provider_url TEXT NOT NULL DEFAULT '',
		api_url TEXT NOT NULL,
		api_key TEXT NOT NULL,
		is_mobile_optimized INTEGER NOT NULL DEFAULT 0,
		is_backup INTEGER NOT NULL DEFAULT 0,
		has_hysteria INTEGER NOT NULL DEFAULT 0,
		has_mieru INTEGER NOT NULL DEFAULT 0,
		has_vless INTEGER NOT NULL DEFAULT 0,
		port_profile TEXT NOT NULL DEFAULT 'classic_awg',
		awg_port INTEGER NOT NULL DEFAULT 443,
		hysteria_port INTEGER NOT NULL DEFAULT 8443,
		auto_failover_enabled INTEGER NOT NULL DEFAULT 0,
		failover_priority TEXT NOT NULL DEFAULT '[]',
		is_active INTEGER NOT NULL DEFAULT 1,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS client_configs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		user_id INTEGER NOT NULL,
		node_id INTEGER NOT NULL,
		client_name TEXT NOT NULL,
		device_name TEXT NOT NULL,
		public_key TEXT NOT NULL DEFAULT '',
		allocated_ip TEXT NOT NULL DEFAULT '',
		protocol TEXT NOT NULL DEFAULT 'awg',
		total_rx_bytes INTEGER NOT NULL DEFAULT 0,
		total_tx_bytes INTEGER NOT NULL DEFAULT 0,
		last_handshake_epoch INTEGER NOT NULL DEFAULT 0,
		last_seen_at DATETIME DEFAULT NULL,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE,
		FOREIGN KEY (node_id) REFERENCES nodes(id) ON DELETE CASCADE
	);

	CREATE TABLE IF NOT EXISTS peer_traffic_daily (
		date TEXT NOT NULL,
		client_config_id INTEGER NOT NULL,
		rx_bytes INTEGER NOT NULL DEFAULT 0,
		tx_bytes INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY (date, client_config_id),
		FOREIGN KEY (client_config_id) REFERENCES client_configs(id) ON DELETE CASCADE
	);

	CREATE TABLE IF NOT EXISTS node_traffic_daily (
		date TEXT NOT NULL,
		node_id INTEGER NOT NULL,
		rx_bytes INTEGER NOT NULL DEFAULT 0,
		tx_bytes INTEGER NOT NULL DEFAULT 0,
		PRIMARY KEY (date, node_id),
		FOREIGN KEY (node_id) REFERENCES nodes(id) ON DELETE CASCADE
	);

	CREATE TABLE IF NOT EXISTS audit_logs (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		user_id INTEGER,
		username TEXT NOT NULL,
		action TEXT NOT NULL,
		category TEXT NOT NULL,
		ip_address TEXT,
		details TEXT,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE SET NULL
	);

	CREATE TABLE IF NOT EXISTS billing_records (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		user_id INTEGER NOT NULL,
		username TEXT NOT NULL,
		amount REAL NOT NULL DEFAULT 0,
		currency TEXT NOT NULL DEFAULT 'RUB',
		period_month TEXT NOT NULL,
		status TEXT NOT NULL DEFAULT 'confirmed',
		note TEXT NOT NULL DEFAULT '',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
	);

	CREATE TABLE IF NOT EXISTS app_settings (
		key TEXT PRIMARY KEY,
		value TEXT NOT NULL,
		updated_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS telegram_chats (
		chat_id INTEGER PRIMARY KEY,
		username TEXT NOT NULL DEFAULT '',
		first_name TEXT NOT NULL DEFAULT '',
		is_admin INTEGER NOT NULL DEFAULT 1,
		alerts_enabled INTEGER NOT NULL DEFAULT 1,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS telegram_link_tokens (
		token TEXT PRIMARY KEY,
		user_id INTEGER NOT NULL,
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
	);

	CREATE TABLE IF NOT EXISTS announcements (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		title TEXT NOT NULL,
		content TEXT NOT NULL,
		category TEXT NOT NULL DEFAULT 'general',
		is_pinned INTEGER NOT NULL DEFAULT 0,
		author_name TEXT NOT NULL DEFAULT 'Admin',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
	);

	CREATE TABLE IF NOT EXISTS password_reset_requests (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		user_id INTEGER NOT NULL,
		new_password_hash TEXT NOT NULL,
		status TEXT NOT NULL DEFAULT 'pending',
		created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
		FOREIGN KEY (user_id) REFERENCES users(id) ON DELETE CASCADE
	);
	`
				_, err := db.Exec(schema)
				return err
			},
		},
		{
			version:     2,
			description: "incremental_columns",
			apply: func(db *sql.DB) error {
				return ensureColumns(db)
			},
		},
		{
			version:     3,
			description: "triggers_and_indexes",
			apply: func(db *sql.DB) error {
				indexes := `
	CREATE TRIGGER IF NOT EXISTS validate_vless_owner BEFORE INSERT ON client_configs
	WHEN NEW.protocol='vless' AND NOT EXISTS (
		SELECT 1 FROM nodes JOIN users ON users.id=NEW.user_id
		WHERE nodes.id=NEW.node_id AND nodes.is_active AND nodes.type='direct' AND nodes.has_vless
		  AND users.is_active AND (NOT nodes.is_backup OR users.is_pro OR users.role='admin')
	) BEGIN SELECT RAISE(ABORT, 'VLESS enrollment unavailable'); END;
	CREATE TRIGGER IF NOT EXISTS guard_vless_user BEFORE DELETE ON users
	WHEN EXISTS (SELECT 1 FROM client_configs WHERE user_id=OLD.id AND protocol='vless')
	BEGIN SELECT RAISE(ABORT, 'revoke VLESS keys first'); END;
	CREATE TRIGGER IF NOT EXISTS guard_vless_node BEFORE DELETE ON nodes
	WHEN EXISTS (SELECT 1 FROM client_configs WHERE node_id=OLD.id AND protocol='vless')
	BEGIN SELECT RAISE(ABORT, 'revoke VLESS keys first'); END;

	CREATE INDEX IF NOT EXISTS idx_client_configs_pubkey ON client_configs(public_key);
	CREATE INDEX IF NOT EXISTS idx_client_configs_node_id ON client_configs(node_id);
	CREATE INDEX IF NOT EXISTS idx_peer_traffic_daily_date ON peer_traffic_daily(date);
	CREATE INDEX IF NOT EXISTS idx_node_traffic_daily_date ON node_traffic_daily(date);
	CREATE INDEX IF NOT EXISTS idx_audit_logs_user_id ON audit_logs(user_id);
	CREATE INDEX IF NOT EXISTS idx_audit_logs_created_at ON audit_logs(created_at);
	CREATE INDEX IF NOT EXISTS idx_audit_logs_category ON audit_logs(category);
	CREATE INDEX IF NOT EXISTS idx_billing_records_user_id ON billing_records(user_id);
	CREATE INDEX IF NOT EXISTS idx_billing_records_created_at ON billing_records(created_at);
	CREATE INDEX IF NOT EXISTS idx_telegram_link_tokens_user_id ON telegram_link_tokens(user_id);
	CREATE INDEX IF NOT EXISTS idx_announcements_created_at ON announcements(created_at);
	CREATE INDEX IF NOT EXISTS idx_announcements_is_pinned ON announcements(is_pinned);
	CREATE INDEX IF NOT EXISTS idx_pwd_reset_user_id ON password_reset_requests(user_id);
	CREATE INDEX IF NOT EXISTS idx_pwd_reset_status ON password_reset_requests(status);
	`
				_, err := db.Exec(indexes)
				return err
			},
		},
		{
			version:     4,
			description: "torrent_blocklist",
			apply: func(db *sql.DB) error {
				schema := `
CREATE TABLE IF NOT EXISTS torrent_blocklist (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    domain TEXT UNIQUE NOT NULL,
    added_by TEXT NOT NULL DEFAULT 'system',
    created_at DATETIME DEFAULT CURRENT_TIMESTAMP
);
`
				if _, err := db.Exec(schema); err != nil {
					return err
				}

				// Seed default public trackers and DHT bootstrap nodes (editable later).
				defaults := defaultTorrentDomains
				for _, d := range defaults {
					if _, err := db.Exec(`INSERT OR IGNORE INTO torrent_blocklist (domain, added_by) VALUES (?, 'system')`, d); err != nil {
						return err
					}
				}
				return nil
			},
		},
		{
			version:     5,
			description: "node_blocked_state",
			apply: func(db *sql.DB) error {
				cols := []struct{ table, col, def string }{
					{"nodes", "is_blocked", "INTEGER NOT NULL DEFAULT 0"},
					{"nodes", "blocked_reason", "TEXT NOT NULL DEFAULT ''"},
					{"nodes", "blocked_at", "DATETIME DEFAULT NULL"},
					{"nodes", "unblock_check_at", "DATETIME DEFAULT NULL"},
				}
				for _, c := range cols {
					if err := addColumnIfNotExists(db, c.table, c.col, c.def); err != nil {
						return err
					}
				}
				return nil
			},
		},
		{
			version:     8,
			description: "client_awg_route_presets",
			apply: func(db *sql.DB) error {
				return addColumnIfNotExists(db, "client_configs", "route_presets", "TEXT NOT NULL DEFAULT '[]'")
			},
		},
		{
			version:     9,
			description: "blocked_resource_routes",
			apply: func(db *sql.DB) error {
				if err := addColumnIfNotExists(db, "client_configs", "route_blocked_resources", "INTEGER NOT NULL DEFAULT 0"); err != nil {
					return err
				}
				_, err := db.Exec(`CREATE TABLE IF NOT EXISTS blocked_resource_routes_snapshot (id INTEGER PRIMARY KEY CHECK(id=1), cidrs TEXT NOT NULL, sha256 TEXT NOT NULL, updated_at DATETIME NOT NULL);`)
				return err
			},
		},
	}

	for _, m := range migrations {
		var exists int
		err := s.db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, m.version).Scan(&exists)
		if err != nil {
			return fmt.Errorf("check migration %d: %w", m.version, err)
		}
		if exists > 0 {
			continue
		}

		if err := m.apply(s.db); err != nil {
			return fmt.Errorf("apply migration %d (%s): %w", m.version, m.description, err)
		}

		if _, err := s.db.Exec(`INSERT INTO schema_migrations (version, description) VALUES (?, ?)`, m.version, m.description); err != nil {
			return fmt.Errorf("record migration %d: %w", m.version, err)
		}
	}

	// Always ensure column integrity for legacy compatibility
	if err := ensureColumns(s.db); err != nil {
		return err
	}
	if err := s.migrateCommunityBilling(); err != nil {
		return fmt.Errorf("community billing migration: %w", err)
	}

	return nil
}

func (s *Storage) UpdateClientConfigRoutePresets(ctx context.Context, id int64, presets string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE client_configs SET route_presets = ? WHERE id = ?`, presets, id)
	return err
}

func (s *Storage) UpdateClientRouteBlockedResources(ctx context.Context, id int64, enabled bool) error {
	_, err := s.db.ExecContext(ctx, `UPDATE client_configs SET route_blocked_resources=? WHERE id=?`, enabled, id)
	return err
}
func (s *Storage) SaveBlockedResourceRoutes(ctx context.Context, cidrs, sha string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO blocked_resource_routes_snapshot(id,cidrs,sha256,updated_at) VALUES(1,?,?,CURRENT_TIMESTAMP) ON CONFLICT(id) DO UPDATE SET cidrs=excluded.cidrs,sha256=excluded.sha256,updated_at=excluded.updated_at`, cidrs, sha)
	return err
}
func (s *Storage) GetBlockedResourceRoutes(ctx context.Context) (cidrs, sha, updated string, err error) {
	err = s.db.QueryRowContext(ctx, `SELECT cidrs,sha256,updated_at FROM blocked_resource_routes_snapshot WHERE id=1`).Scan(&cidrs, &sha, &updated)
	return
}

func (s *Storage) ensureAdminUser() error {
	var count int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM users WHERE role = 'admin'`).Scan(&count)
	if err != nil {
		return err
	}

	if count > 0 {
		return nil
	}

	adminUsername := os.Getenv("ADMIN_USER")
	if adminUsername == "" {
		adminUsername = "Forve"
	}

	adminPassword := os.Getenv("ADMIN_PASSWORD")
	if adminPassword == "" {
		adminPassword = generateRandomPassword(16)
		log.Printf("\n======================================================\n"+
			"[MASTER AUTH] Default Admin Account Created!\n"+
			"Username: %s\n"+
			"Password: %s\n"+
			"Save this password in a secure place.\n"+
			"======================================================\n", adminUsername, adminPassword)
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(adminPassword), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("failed to hash admin password: %w", err)
	}

	_, err = s.db.Exec(`
		INSERT INTO users (username, password_hash, role, is_active)
		VALUES (?, ?, ?, 1)
	`, adminUsername, string(hash), string(models.RoleAdmin))

	return err
}

func generateRandomPassword(length int) string {
	const charset = "abcdefghijkmnopqrstuvwxyzABCDEFGHJKLMNPQRSTUVWXYZ23456789!@#$%^&*"
	res := make([]byte, length)
	for i := range res {
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(charset))))
		res[i] = charset[n.Int64()]
	}
	return string(res)
}

// User methods
func (s *Storage) CreateUser(ctx context.Context, username, password string) (*models.User, error) {
	username = strings.TrimSpace(username)
	if len(username) < 3 {
		return nil, errors.New("username must be at least 3 characters")
	}
	if len(password) < 6 {
		return nil, errors.New("password must be at least 6 characters")
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}

	res, err := s.db.ExecContext(ctx, `
		INSERT INTO users (username, password_hash, role, is_active, is_pro)
		VALUES (?, ?, 'user', 0, 0)
	`, username, string(hash))
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return nil, errors.New("username already exists")
		}
		return nil, err
	}

	id, _ := res.LastInsertId()
	return s.GetUserByID(ctx, id)
}

func (s *Storage) GetUserByID(ctx context.Context, id int64) (*models.User, error) {
	var u models.User
	var role string
	var isActive, isPro int
	err := s.db.QueryRowContext(ctx, `
		SELECT id, username, password_hash, role, is_active, is_pro, created_at
		FROM users WHERE id = ?
	`, id).Scan(&u.ID, &u.Username, &u.PasswordHash, &role, &isActive, &isPro, &u.CreatedAt)
	if err != nil {
		return nil, err
	}
	u.Role = models.Role(role)
	u.IsActive = isActive == 1
	u.IsPro = isPro == 1
	return &u, nil
}

func (s *Storage) GetUserByUsername(ctx context.Context, username string) (*models.User, error) {
	var u models.User
	var role string
	var isActive, isPro int
	err := s.db.QueryRowContext(ctx, `
		SELECT id, username, password_hash, role, is_active, is_pro, created_at
		FROM users WHERE username = ?
	`, strings.TrimSpace(username)).Scan(&u.ID, &u.Username, &u.PasswordHash, &role, &isActive, &isPro, &u.CreatedAt)
	if err != nil {
		return nil, err
	}
	u.Role = models.Role(role)
	u.IsActive = isActive == 1
	u.IsPro = isPro == 1
	return &u, nil
}

func (s *Storage) ListUsers(ctx context.Context) ([]models.UserPublic, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT u.id, u.username, u.role, u.is_active, u.is_pro, u.created_at,
			CASE WHEN p.id IS NOT NULL THEN 1 ELSE 0 END AS has_pending_reset
		FROM users u
		LEFT JOIN password_reset_requests p ON p.user_id = u.id AND p.status = 'pending'
		ORDER BY u.id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	monthTrafficMap, _ := s.GetUsersMonthTrafficMap(ctx, time.Now().UTC().Format("2006-01"))

	list := []models.UserPublic{}
	for rows.Next() {
		var u models.UserPublic
		var role string
		var isActive, isPro, hasPendingReset int
		if err := rows.Scan(&u.ID, &u.Username, &role, &isActive, &isPro, &u.CreatedAt, &hasPendingReset); err != nil {
			return nil, err
		}
		u.Role = models.Role(role)
		u.IsActive = isActive == 1
		u.IsPro = isPro == 1
		u.HasPendingPasswordReset = hasPendingReset == 1
		if tb, ok := monthTrafficMap[u.ID]; ok {
			u.MonthTrafficBytes = tb
		} else {
			u.MonthTrafficBytes = 0
		}
		u.MonthTrafficFormatted = formatBytes(u.MonthTrafficBytes)
		list = append(list, u)
	}
	return list, nil
}

func (s *Storage) SetUserActive(ctx context.Context, id int64, active bool) error {
	isActiveVal := 0
	if active {
		isActiveVal = 1
	}
	res, err := s.db.ExecContext(ctx, `UPDATE users SET is_active = ? WHERE id = ?`, isActiveVal, id)
	if err != nil {
		return err
	}
	rows, _ := res.RowsAffected()
	if rows == 0 {
		return errors.New("user not found")
	}
	return nil
}

func (s *Storage) SetUserPro(ctx context.Context, id int64, isPro bool) error {
	isProVal := 0
	if isPro {
		isProVal = 1
	}
	res, err := s.db.ExecContext(ctx, `UPDATE users SET is_pro = ? WHERE id = ?`, isProVal, id)
	if err != nil {
		return err
	}
	rows, _ := res.RowsAffected()
	if rows == 0 {
		return errors.New("user not found")
	}
	return nil
}

func (s *Storage) SetUserRole(ctx context.Context, id int64, role models.Role) error {
	if role != models.RoleAdmin && role != models.RoleUser {
		return errors.New("invalid role")
	}
	res, err := s.db.ExecContext(ctx, `UPDATE users SET role = ? WHERE id = ?`, string(role), id)
	if err != nil {
		return err
	}
	rows, _ := res.RowsAffected()
	if rows == 0 {
		return errors.New("user not found")
	}
	return nil
}

func (s *Storage) UpdateUserProfile(ctx context.Context, id int64, username, password string) (*models.User, error) {
	u, err := s.GetUserByID(ctx, id)
	if err != nil {
		return nil, err
	}

	username = strings.TrimSpace(username)
	if username != "" {
		if len(username) < 3 {
			return nil, errors.New("username must be at least 3 characters")
		}
		u.Username = username
	}

	if strings.TrimSpace(password) != "" {
		if len(password) < 6 {
			return nil, errors.New("password must be at least 6 characters")
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
		if err != nil {
			return nil, err
		}
		u.PasswordHash = string(hash)
	}

	_, err = s.db.ExecContext(ctx, `
		UPDATE users SET username = ?, password_hash = ? WHERE id = ?
	`, u.Username, u.PasswordHash, id)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return nil, errors.New("username already exists")
		}
		return nil, err
	}

	return u, nil
}

func (s *Storage) DeleteUser(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id)
	if err != nil {
		return err
	}
	rows, _ := res.RowsAffected()
	if rows == 0 {
		return errors.New("user not found")
	}
	return nil
}

// Password Reset methods

func (s *Storage) CreatePasswordResetRequest(ctx context.Context, username, newPassword string) (*models.PasswordResetRequest, *models.User, error) {
	username = strings.TrimSpace(username)
	if username == "" {
		return nil, nil, errors.New("username cannot be empty")
	}
	if len(newPassword) < 6 {
		return nil, nil, errors.New("password must be at least 6 characters")
	}

	user, err := s.GetUserByUsername(ctx, username)
	if err != nil {
		return nil, nil, errors.New("user not found")
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return nil, nil, err
	}

	// Remove any older pending requests for this user
	_, err = s.db.ExecContext(ctx, `DELETE FROM password_reset_requests WHERE user_id = ? AND status = 'pending'`, user.ID)
	if err != nil {
		return nil, nil, err
	}

	res, err := s.db.ExecContext(ctx, `
		INSERT INTO password_reset_requests (user_id, new_password_hash, status)
		VALUES (?, ?, 'pending')
	`, user.ID, string(hash))
	if err != nil {
		return nil, nil, err
	}

	id, _ := res.LastInsertId()
	req := &models.PasswordResetRequest{
		ID:              id,
		UserID:          user.ID,
		Username:        user.Username,
		NewPasswordHash: string(hash),
		Status:          "pending",
		CreatedAt:       time.Now(),
		UpdatedAt:       time.Now(),
	}

	return req, user, nil
}

func (s *Storage) GetPasswordResetRequestByID(ctx context.Context, id int64) (*models.PasswordResetRequest, error) {
	var req models.PasswordResetRequest
	err := s.db.QueryRowContext(ctx, `
		SELECT p.id, p.user_id, u.username, p.new_password_hash, p.status, p.created_at, p.updated_at
		FROM password_reset_requests p
		JOIN users u ON u.id = p.user_id
		WHERE p.id = ?
	`, id).Scan(&req.ID, &req.UserID, &req.Username, &req.NewPasswordHash, &req.Status, &req.CreatedAt, &req.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &req, nil
}

func (s *Storage) GetPendingPasswordResetRequestByUserID(ctx context.Context, userID int64) (*models.PasswordResetRequest, error) {
	var req models.PasswordResetRequest
	err := s.db.QueryRowContext(ctx, `
		SELECT p.id, p.user_id, u.username, p.new_password_hash, p.status, p.created_at, p.updated_at
		FROM password_reset_requests p
		JOIN users u ON u.id = p.user_id
		WHERE p.user_id = ? AND p.status = 'pending'
		ORDER BY p.id DESC LIMIT 1
	`, userID).Scan(&req.ID, &req.UserID, &req.Username, &req.NewPasswordHash, &req.Status, &req.CreatedAt, &req.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &req, nil
}

func (s *Storage) ApprovePasswordReset(ctx context.Context, reqID int64) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var userID int64
	var newPasswordHash, status string
	err = tx.QueryRowContext(ctx, `
		SELECT user_id, new_password_hash, status
		FROM password_reset_requests
		WHERE id = ?
	`, reqID).Scan(&userID, &newPasswordHash, &status)
	if err != nil {
		return errors.New("password reset request not found")
	}

	if status != "pending" {
		return fmt.Errorf("request already processed (status: %s)", status)
	}

	// Update user password
	_, err = tx.ExecContext(ctx, `UPDATE users SET password_hash = ? WHERE id = ?`, newPasswordHash, userID)
	if err != nil {
		return err
	}

	// Update request status
	_, err = tx.ExecContext(ctx, `UPDATE password_reset_requests SET status = 'approved', updated_at = CURRENT_TIMESTAMP WHERE id = ?`, reqID)
	if err != nil {
		return err
	}

	return tx.Commit()
}

func (s *Storage) ApprovePasswordResetByUserID(ctx context.Context, userID int64) error {
	req, err := s.GetPendingPasswordResetRequestByUserID(ctx, userID)
	if err != nil {
		return errors.New("no pending password reset request found for user")
	}
	return s.ApprovePasswordReset(ctx, req.ID)
}

func (s *Storage) RejectPasswordReset(ctx context.Context, reqID int64) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE password_reset_requests 
		SET status = 'rejected', updated_at = CURRENT_TIMESTAMP 
		WHERE id = ? AND status = 'pending'
	`, reqID)
	if err != nil {
		return err
	}
	rows, _ := res.RowsAffected()
	if rows == 0 {
		return errors.New("no pending password reset request found")
	}
	return nil
}

func (s *Storage) RejectPasswordResetByUserID(ctx context.Context, userID int64) error {
	req, err := s.GetPendingPasswordResetRequestByUserID(ctx, userID)
	if err != nil {
		return errors.New("no pending password reset request found for user")
	}
	return s.RejectPasswordReset(ctx, req.ID)
}

// Node methods
func (s *Storage) CreateNode(ctx context.Context, name, nodeType, countryCode, providerURL, apiURL, apiKey string, isMobileOptimized, isBackup, hasHysteria bool, protocolFlags ...bool) (*models.Node, error) {
	isMobileVal := 0
	if isMobileOptimized {
		isMobileVal = 1
	}
	isBackupVal := 0
	if isBackup {
		isBackupVal = 1
	}
	hasHysteriaVal := 0
	if hasHysteria {
		hasHysteriaVal = 1
	}
	hasMieruVal := 0
	if len(protocolFlags) > 0 && protocolFlags[0] {
		hasMieruVal = 1
	}
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO nodes (name, type, country_code, provider_url, api_url, api_key, is_mobile_optimized, is_backup, has_hysteria, has_mieru, has_vless, is_active)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1)
	`, strings.TrimSpace(name), strings.TrimSpace(nodeType), strings.ToUpper(strings.TrimSpace(countryCode)), strings.TrimSpace(providerURL), strings.TrimSpace(apiURL), strings.TrimSpace(apiKey), isMobileVal, isBackupVal, hasHysteriaVal, hasMieruVal, len(protocolFlags) > 1 && protocolFlags[1] && nodeType == "direct")
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return s.GetNodeByID(ctx, id)
}

func (s *Storage) UpdateNode(ctx context.Context, id int64, name, nodeType, countryCode, providerURL, apiURL, apiKey string, isMobileOptimized, isBackup, hasHysteria bool, protocolFlags ...bool) (*models.Node, error) {
	isMobileVal := 0
	if isMobileOptimized {
		isMobileVal = 1
	}
	isBackupVal := 0
	if isBackup {
		isBackupVal = 1
	}
	hasHysteriaVal := 0
	if hasHysteria {
		hasHysteriaVal = 1
	}
	hasMieruVal := 0
	if len(protocolFlags) > 0 && protocolFlags[0] {
		hasMieruVal = 1
	}

	name = strings.TrimSpace(name)
	nodeType = strings.TrimSpace(nodeType)
	countryCode = strings.ToUpper(strings.TrimSpace(countryCode))
	providerURL = strings.TrimSpace(providerURL)
	apiURL = strings.TrimSpace(apiURL)
	apiKey = strings.TrimSpace(apiKey)

	var enabledVless *bool
	if nodeType != "direct" || len(protocolFlags) > 1 {
		enabled := nodeType == "direct" && protocolFlags[1]
		enabledVless = &enabled
	}
	var err error
	if apiKey != "" {
		_, err = s.db.ExecContext(ctx, `
			UPDATE nodes
			SET name = ?, type = ?, country_code = ?, provider_url = ?, api_url = ?, api_key = ?, is_mobile_optimized = ?, is_backup = ?, has_hysteria = ?, has_mieru = ?, has_vless = COALESCE(?, has_vless)
			WHERE id = ?
		`, name, nodeType, countryCode, providerURL, apiURL, apiKey, isMobileVal, isBackupVal, hasHysteriaVal, hasMieruVal, enabledVless, id)
	} else {
		_, err = s.db.ExecContext(ctx, `
			UPDATE nodes
			SET name = ?, type = ?, country_code = ?, provider_url = ?, api_url = ?, is_mobile_optimized = ?, is_backup = ?, has_hysteria = ?, has_mieru = ?, has_vless = COALESCE(?, has_vless)
			WHERE id = ?
		`, name, nodeType, countryCode, providerURL, apiURL, isMobileVal, isBackupVal, hasHysteriaVal, hasMieruVal, enabledVless, id)
	}

	if err != nil {
		return nil, err
	}
	return s.GetNodeByID(ctx, id)
}

func (s *Storage) UpdateNodePorts(ctx context.Context, id int64, portProfile string, awgPort, hysteriaPort int) error {
	portProfile = strings.TrimSpace(portProfile)
	if portProfile == "" {
		portProfile = "classic_awg"
	}
	if portProfile == "stealth_quic" {
		if awgPort == 0 {
			awgPort = 51820
		}
		if hysteriaPort == 0 {
			hysteriaPort = 443
		}
	} else if portProfile == "classic_awg" {
		if awgPort == 0 {
			awgPort = 443
		}
		if hysteriaPort == 0 {
			hysteriaPort = 8443
		}
	} else {
		if awgPort == 0 {
			awgPort = 51820
		}
		if hysteriaPort == 0 {
			hysteriaPort = 8443
		}
	}

	_, err := s.db.ExecContext(ctx, `
		UPDATE nodes
		SET port_profile = ?, awg_port = ?, hysteria_port = ?
		WHERE id = ?
	`, portProfile, awgPort, hysteriaPort, id)
	return err
}

func (s *Storage) SetNodeActive(ctx context.Context, id int64, active bool) error {
	activeVal := 0
	if active {
		activeVal = 1
	}
	_, err := s.db.ExecContext(ctx, `UPDATE nodes SET is_active = ? WHERE id = ?`, activeVal, id)
	return err
}

func (s *Storage) SetNodeDecommissioning(ctx context.Context, id int64, decommissioning bool) error {
	val := 0
	if decommissioning {
		val = 1
	}
	_, err := s.db.ExecContext(ctx, `UPDATE nodes SET is_decommissioning = ? WHERE id = ?`, val, id)
	return err
}

func (s *Storage) GetNodeByID(ctx context.Context, id int64) (*models.Node, error) {
	var n models.Node
	var isActive, isDecommissioning, isMobile, isBackup, hasHysteria, hasMieru, autoFailover, isBlocked int
	var failoverPriorityRaw, blockedReason string
	var blockedAt, unblockCheckAt sql.NullTime
	var portProfile sql.NullString
	var awgPort, hysteriaPort sql.NullInt64
	err := s.db.QueryRowContext(ctx, `
		SELECT id, name, type, country_code, provider_url, api_url, api_key, is_mobile_optimized, is_backup, has_hysteria, has_mieru, has_vless, auto_failover_enabled, failover_priority, is_active, is_decommissioning, is_blocked, blocked_reason, blocked_at, unblock_check_at, port_profile, awg_port, hysteria_port, created_at
		FROM nodes WHERE id = ?
	`, id).Scan(&n.ID, &n.Name, &n.Type, &n.CountryCode, &n.ProviderURL, &n.APIURL, &n.APIKey, &isMobile, &isBackup, &hasHysteria, &hasMieru, &n.HasVless, &autoFailover, &failoverPriorityRaw, &isActive, &isDecommissioning, &isBlocked, &blockedReason, &blockedAt, &unblockCheckAt, &portProfile, &awgPort, &hysteriaPort, &n.CreatedAt)
	if err != nil {
		return nil, err
	}
	n.IsMobileOptimized = isMobile == 1
	n.IsBackup = isBackup == 1
	n.HasHysteria = hasHysteria == 1
	n.HasMieru = hasMieru == 1
	n.AutoFailoverEnabled = autoFailover == 1
	n.FailoverPriority = []string{}
	if failoverPriorityRaw != "" {
		_ = json.Unmarshal([]byte(failoverPriorityRaw), &n.FailoverPriority)
	}
	n.IsActive = isActive == 1
	n.IsDecommissioning = isDecommissioning == 1
	n.IsBlocked = isBlocked == 1
	n.BlockedReason = blockedReason
	if blockedAt.Valid {
		n.BlockedAt = &blockedAt.Time
	}
	if unblockCheckAt.Valid {
		n.UnblockCheckAt = &unblockCheckAt.Time
	}
	n.PortProfile = "classic_awg"
	if portProfile.Valid && strings.TrimSpace(portProfile.String) != "" {
		n.PortProfile = strings.TrimSpace(portProfile.String)
	}
	n.AWGPort = 443
	if awgPort.Valid && awgPort.Int64 > 0 {
		n.AWGPort = int(awgPort.Int64)
	} else if n.PortProfile == "stealth_quic" {
		n.AWGPort = 51820
	}
	n.HysteriaPort = 8443
	if hysteriaPort.Valid && hysteriaPort.Int64 > 0 {
		n.HysteriaPort = int(hysteriaPort.Int64)
	} else if n.PortProfile == "stealth_quic" {
		n.HysteriaPort = 443
	}
	return &n, nil
}

func (s *Storage) ListNodes(ctx context.Context) ([]models.Node, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, type, country_code, provider_url, api_url, api_key, is_mobile_optimized, is_backup, has_hysteria, has_mieru, has_vless, auto_failover_enabled, failover_priority, is_active, is_decommissioning, is_blocked, blocked_reason, blocked_at, unblock_check_at, port_profile, awg_port, hysteria_port, created_at
		FROM nodes ORDER BY id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := []models.Node{}
	for rows.Next() {
		var n models.Node
		var isActive, isDecommissioning, isMobile, isBackup, hasHysteria, hasMieru, autoFailover, isBlocked int
		var failoverPriorityRaw, blockedReason string
		var blockedAt, unblockCheckAt sql.NullTime
		var portProfile sql.NullString
		var awgPort, hysteriaPort sql.NullInt64
		if err := rows.Scan(&n.ID, &n.Name, &n.Type, &n.CountryCode, &n.ProviderURL, &n.APIURL, &n.APIKey, &isMobile, &isBackup, &hasHysteria, &hasMieru, &n.HasVless, &autoFailover, &failoverPriorityRaw, &isActive, &isDecommissioning, &isBlocked, &blockedReason, &blockedAt, &unblockCheckAt, &portProfile, &awgPort, &hysteriaPort, &n.CreatedAt); err != nil {
			return nil, err
		}
		n.IsMobileOptimized = isMobile == 1
		n.IsBackup = isBackup == 1
		n.HasHysteria = hasHysteria == 1
		n.HasMieru = hasMieru == 1
		n.AutoFailoverEnabled = autoFailover == 1
		n.FailoverPriority = []string{}
		if failoverPriorityRaw != "" {
			_ = json.Unmarshal([]byte(failoverPriorityRaw), &n.FailoverPriority)
		}
		n.IsActive = isActive == 1
		n.IsDecommissioning = isDecommissioning == 1
		n.IsBlocked = isBlocked == 1
		n.BlockedReason = blockedReason
		if blockedAt.Valid {
			n.BlockedAt = &blockedAt.Time
		}
		if unblockCheckAt.Valid {
			n.UnblockCheckAt = &unblockCheckAt.Time
		}
		n.PortProfile = "classic_awg"
		if portProfile.Valid && strings.TrimSpace(portProfile.String) != "" {
			n.PortProfile = strings.TrimSpace(portProfile.String)
		}
		n.AWGPort = 443
		if awgPort.Valid && awgPort.Int64 > 0 {
			n.AWGPort = int(awgPort.Int64)
		} else if n.PortProfile == "stealth_quic" {
			n.AWGPort = 51820
		}
		n.HysteriaPort = 8443
		if hysteriaPort.Valid && hysteriaPort.Int64 > 0 {
			n.HysteriaPort = int(hysteriaPort.Int64)
		} else if n.PortProfile == "stealth_quic" {
			n.HysteriaPort = 443
		}
		list = append(list, n)
	}
	return list, nil
}

func (s *Storage) UpdateNodeFailoverSettings(ctx context.Context, id int64, enabled bool, priority []string) (*models.Node, error) {
	enabledVal := 0
	if enabled {
		enabledVal = 1
	}
	if priority == nil {
		priority = []string{}
	}
	raw, _ := json.Marshal(priority)
	_, err := s.db.ExecContext(ctx, `
		UPDATE nodes
		SET auto_failover_enabled = ?, failover_priority = ?
		WHERE id = ?
	`, enabledVal, string(raw), id)
	if err != nil {
		return nil, err
	}
	return s.GetNodeByID(ctx, id)
}

func (s *Storage) SetNodeBlockedStatus(ctx context.Context, id int64, isBlocked bool, reason string) error {
	isBlockedVal := 0
	var blockedAt *string
	if isBlocked {
		isBlockedVal = 1
		nowStr := time.Now().UTC().Format(time.RFC3339)
		blockedAt = &nowStr
	}
	_, err := s.db.ExecContext(ctx, `
		UPDATE nodes
		SET is_blocked = ?, blocked_reason = ?, blocked_at = ?, unblock_check_at = CASE WHEN ? = 1 THEN CURRENT_TIMESTAMP ELSE NULL END
		WHERE id = ?
	`, isBlockedVal, reason, blockedAt, isBlockedVal, id)
	return err
}

func (s *Storage) UpdateNodeUnblockCheckTime(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE nodes
		SET unblock_check_at = CURRENT_TIMESTAMP
		WHERE id = ?
	`, id)
	return err
}

func (s *Storage) ListActiveNodesPublic(ctx context.Context) ([]models.NodePublic, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, name, type, country_code, is_mobile_optimized, is_backup, has_hysteria, has_mieru, has_vless, is_active, is_blocked, blocked_reason, port_profile, awg_port, hysteria_port, created_at
		FROM nodes WHERE is_active = 1 ORDER BY id ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	list := []models.NodePublic{}
	for rows.Next() {
		var n models.NodePublic
		var isActive, isMobile, isBackup, hasHysteria, hasMieru, isBlocked int
		var blockedReason string
		var portProfile sql.NullString
		var awgPort, hysteriaPort sql.NullInt64
		if err := rows.Scan(&n.ID, &n.Name, &n.Type, &n.CountryCode, &isMobile, &isBackup, &hasHysteria, &hasMieru, &n.HasVless, &isActive, &isBlocked, &blockedReason, &portProfile, &awgPort, &hysteriaPort, &n.CreatedAt); err != nil {
			return nil, err
		}
		n.IsMobileOptimized = isMobile == 1
		n.IsBackup = isBackup == 1
		n.HasHysteria = hasHysteria == 1
		n.HasMieru = hasMieru == 1
		n.IsActive = isActive == 1
		n.IsBlocked = isBlocked == 1
		n.BlockedReason = blockedReason
		n.PortProfile = "classic_awg"
		if portProfile.Valid && strings.TrimSpace(portProfile.String) != "" {
			n.PortProfile = strings.TrimSpace(portProfile.String)
		}
		n.AWGPort = 443
		if awgPort.Valid && awgPort.Int64 > 0 {
			n.AWGPort = int(awgPort.Int64)
		} else if n.PortProfile == "stealth_quic" {
			n.AWGPort = 51820
		}
		n.HysteriaPort = 8443
		if hysteriaPort.Valid && hysteriaPort.Int64 > 0 {
			n.HysteriaPort = int(hysteriaPort.Int64)
		} else if n.PortProfile == "stealth_quic" {
			n.HysteriaPort = 443
		}
		list = append(list, n)
	}
	return list, nil
}

func (s *Storage) DeleteNode(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM nodes WHERE id = ?`, id)
	if err != nil {
		return err
	}
	rows, _ := res.RowsAffected()
	if rows == 0 {
		return errors.New("node not found")
	}
	return nil
}

// ClientConfig methods
func (s *Storage) ClientConfigNameTaken(ctx context.Context, userID int64, deviceName string) (bool, error) {
	var exists bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (`+clientConfigNameExists+`)`, userID, deviceName).Scan(&exists)
	return exists, err
}

func (s *Storage) CreateClientConfig(ctx context.Context, userID, nodeID int64, clientName, deviceName string, extra ...string) (*models.ClientConfig, error) {
	pubKey := ""
	allocIP := ""
	proto := "awg"
	if len(extra) > 0 {
		pubKey = strings.TrimSpace(extra[0])
	}
	if len(extra) > 1 {
		allocIP = strings.TrimSpace(extra[1])
	}
	if len(extra) > 2 && strings.TrimSpace(extra[2]) != "" {
		proto = strings.TrimSpace(extra[2])
	}

	config := models.ClientConfig{
		UserID: userID, NodeID: nodeID, ClientName: clientName, DeviceName: deviceName,
		PublicKey: pubKey, AllocatedIP: allocIP, Protocol: proto,
	}
	err := s.db.QueryRowContext(ctx, `
		INSERT INTO client_configs (user_id, node_id, client_name, device_name, public_key, allocated_ip, protocol)
		SELECT ?, ?, ?, ?, ?, ?, ?
		WHERE NOT EXISTS (`+clientConfigNameExists+`)
		RETURNING id, created_at
	`, userID, nodeID, clientName, deviceName, pubKey, allocIP, proto, userID, deviceName).Scan(&config.ID, &config.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrClientConfigNameTaken
	}
	if err != nil {
		return nil, err
	}
	return &config, nil
}

func (s *Storage) UpdateClientConfigPublicKey(ctx context.Context, id int64, publicKey, allocatedIP string) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE client_configs
		SET public_key = ?, allocated_ip = ?
		WHERE id = ?
	`, strings.TrimSpace(publicKey), strings.TrimSpace(allocatedIP), id)
	return err
}

func (s *Storage) RecordPeerTelemetry(ctx context.Context, clientConfigID int64, rxDelta, txDelta, handshakeEpoch int64, isOnline bool) error {
	if clientConfigID <= 0 {
		return nil
	}

	// 1. Update cumulative totals on client_configs
	_, err := s.db.ExecContext(ctx, `
		UPDATE client_configs
		SET total_rx_bytes = total_rx_bytes + ?,
		    total_tx_bytes = total_tx_bytes + ?,
		    last_handshake_epoch = CASE WHEN ? > last_handshake_epoch THEN ? ELSE last_handshake_epoch END,
		    last_seen_at = CASE WHEN ? THEN CURRENT_TIMESTAMP ELSE last_seen_at END
		WHERE id = ?
	`, rxDelta, txDelta, handshakeEpoch, handshakeEpoch, isOnline, clientConfigID)
	if err != nil {
		return err
	}

	// 2. Upsert into peer_traffic_daily
	if rxDelta > 0 || txDelta > 0 {
		today := time.Now().UTC().Format("2006-01-02")
		_, err = s.db.ExecContext(ctx, `
			INSERT INTO peer_traffic_daily (date, client_config_id, rx_bytes, tx_bytes)
			VALUES (?, ?, ?, ?)
			ON CONFLICT(date, client_config_id) DO UPDATE SET
				rx_bytes = rx_bytes + excluded.rx_bytes,
				tx_bytes = tx_bytes + excluded.tx_bytes
		`, today, clientConfigID, rxDelta, txDelta)
		if err != nil {
			return err
		}
	}

	return nil
}

func (s *Storage) RecordNodeTelemetry(ctx context.Context, nodeID int64, rxDelta, txDelta int64) error {
	if nodeID <= 0 || (rxDelta <= 0 && txDelta <= 0) {
		return nil
	}

	today := time.Now().UTC().Format("2006-01-02")
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO node_traffic_daily (date, node_id, rx_bytes, tx_bytes)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(date, node_id) DO UPDATE SET
			rx_bytes = rx_bytes + excluded.rx_bytes,
			tx_bytes = tx_bytes + excluded.tx_bytes
	`, today, nodeID, rxDelta, txDelta)
	return err
}

func (s *Storage) GetMonthTrafficMap(ctx context.Context, yearMonth string) (map[int64]int64, error) {
	if yearMonth == "" {
		yearMonth = time.Now().UTC().Format("2006-01")
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT client_config_id, COALESCE(SUM(rx_bytes + tx_bytes), 0)
		FROM peer_traffic_daily
		WHERE date LIKE ?
		GROUP BY client_config_id
	`, yearMonth+"%")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	res := make(map[int64]int64)
	for rows.Next() {
		var id, total int64
		if err := rows.Scan(&id, &total); err == nil {
			res[id] = total
		}
	}
	return res, nil
}

func (s *Storage) GetNodeMonthTrafficMap(ctx context.Context, yearMonth string) (map[int64]int64, error) {
	if yearMonth == "" {
		yearMonth = time.Now().UTC().Format("2006-01")
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT node_id, COALESCE(SUM(rx_bytes + tx_bytes), 0)
		FROM node_traffic_daily
		WHERE date LIKE ?
		GROUP BY node_id
	`, yearMonth+"%")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	res := make(map[int64]int64)
	for rows.Next() {
		var id, total int64
		if err := rows.Scan(&id, &total); err == nil {
			res[id] = total
		}
	}
	return res, nil
}

func (s *Storage) GetUserMonthTraffic(ctx context.Context, userID int64, yearMonth string) (*models.UserMonthTraffic, error) {
	if yearMonth == "" {
		yearMonth = time.Now().UTC().Format("2006-01")
	}

	var rx, tx int64
	err := s.db.QueryRowContext(ctx, `
		SELECT COALESCE(SUM(p.rx_bytes), 0), COALESCE(SUM(p.tx_bytes), 0)
		FROM peer_traffic_daily p
		JOIN client_configs c ON c.id = p.client_config_id
		WHERE c.user_id = ? AND p.date LIKE ?
	`, userID, yearMonth+"%").Scan(&rx, &tx)
	if err != nil {
		return nil, err
	}

	total := rx + tx
	return &models.UserMonthTraffic{
		Month:       yearMonth,
		RxBytes:     rx,
		TxBytes:     tx,
		TotalBytes:  total,
		Formatted:   formatBytes(total),
		RxFormatted: formatBytes(rx),
		TxFormatted: formatBytes(tx),
	}, nil
}

func (s *Storage) GetUsersMonthTrafficMap(ctx context.Context, yearMonth string) (map[int64]int64, error) {
	if yearMonth == "" {
		yearMonth = time.Now().UTC().Format("2006-01")
	}

	rows, err := s.db.QueryContext(ctx, `
		SELECT c.user_id, COALESCE(SUM(p.rx_bytes + p.tx_bytes), 0)
		FROM peer_traffic_daily p
		JOIN client_configs c ON c.id = p.client_config_id
		WHERE p.date LIKE ?
		GROUP BY c.user_id
	`, yearMonth+"%")
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	res := make(map[int64]int64)
	for rows.Next() {
		var uid, total int64
		if err := rows.Scan(&uid, &total); err == nil {
			res[uid] = total
		}
	}
	return res, nil
}

func (s *Storage) GetClientConfigByID(ctx context.Context, id int64) (*models.ClientConfig, error) {
	var c models.ClientConfig
	var totalRx, totalTx, handshakeEpoch int64
	err := s.db.QueryRowContext(ctx, `
		SELECT c.id, c.user_id, COALESCE(u.username, ''), c.node_id, c.client_name, c.device_name,
		       COALESCE(c.public_key, ''), COALESCE(c.allocated_ip, ''), COALESCE(c.protocol, 'awg'), COALESCE(c.route_presets, '[]'), COALESCE(c.route_blocked_resources, 0),
		       c.total_rx_bytes, c.total_tx_bytes, c.last_handshake_epoch, c.created_at,
		       COALESCE(n.name, ''), COALESCE(n.type, 'direct'), COALESCE(n.country_code, '')
		FROM client_configs c
		LEFT JOIN nodes n ON c.node_id = n.id
		LEFT JOIN users u ON c.user_id = u.id
		WHERE c.id = ?
	`, id).Scan(&c.ID, &c.UserID, &c.Username, &c.NodeID, &c.ClientName, &c.DeviceName,
		&c.PublicKey, &c.AllocatedIP, &c.Protocol, &c.RoutePresets, &c.RouteBlockedResources, &totalRx, &totalTx, &handshakeEpoch, &c.CreatedAt,
		&c.NodeName, &c.NodeType, &c.NodeCountryCode)
	if err != nil {
		return nil, err
	}

	c.LastHandshakeEpoch = handshakeEpoch
	c.LastHandshake, c.IsOnline = formatHandshakeTime(handshakeEpoch)
	c.TotalTrafficBytes = totalRx + totalTx
	c.TotalTrafficFormatted = formatBytes(c.TotalTrafficBytes)

	monthMap, _ := s.GetMonthTrafficMap(ctx, time.Now().UTC().Format("2006-01"))
	if mBytes, ok := monthMap[c.ID]; ok {
		c.MonthTrafficBytes = mBytes
	} else {
		c.MonthTrafficBytes = 0
	}
	c.MonthTrafficFormatted = formatBytes(c.MonthTrafficBytes)

	return &c, nil
}

func (s *Storage) ListClientConfigsByUser(ctx context.Context, userID int64) ([]models.ClientConfig, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT c.id, c.user_id, COALESCE(u.username, ''), c.node_id, c.client_name, c.device_name,
		       COALESCE(c.public_key, ''), COALESCE(c.allocated_ip, ''), COALESCE(c.protocol, 'awg'), COALESCE(c.route_presets, '[]'), COALESCE(c.route_blocked_resources, 0),
		       c.total_rx_bytes, c.total_tx_bytes, c.last_handshake_epoch, c.created_at,
		       COALESCE(n.name, ''), COALESCE(n.type, 'direct'), COALESCE(n.country_code, '')
		FROM client_configs c
		LEFT JOIN nodes n ON c.node_id = n.id
		LEFT JOIN users u ON c.user_id = u.id
		WHERE c.user_id = ?
		ORDER BY c.id DESC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	monthMap, _ := s.GetMonthTrafficMap(ctx, time.Now().UTC().Format("2006-01"))

	list := []models.ClientConfig{}
	for rows.Next() {
		var c models.ClientConfig
		var totalRx, totalTx, handshakeEpoch int64
		if err := rows.Scan(&c.ID, &c.UserID, &c.Username, &c.NodeID, &c.ClientName, &c.DeviceName,
			&c.PublicKey, &c.AllocatedIP, &c.Protocol, &c.RoutePresets, &c.RouteBlockedResources, &totalRx, &totalTx, &handshakeEpoch, &c.CreatedAt,
			&c.NodeName, &c.NodeType, &c.NodeCountryCode); err != nil {
			return nil, err
		}
		c.LastHandshakeEpoch = handshakeEpoch
		c.LastHandshake, c.IsOnline = formatHandshakeTime(handshakeEpoch)
		c.TotalTrafficBytes = totalRx + totalTx
		c.TotalTrafficFormatted = formatBytes(c.TotalTrafficBytes)

		if mBytes, ok := monthMap[c.ID]; ok {
			c.MonthTrafficBytes = mBytes
		} else {
			c.MonthTrafficBytes = 0
		}
		c.MonthTrafficFormatted = formatBytes(c.MonthTrafficBytes)

		list = append(list, c)
	}
	return list, nil
}

func (s *Storage) ListAllClientConfigs(ctx context.Context) ([]models.ClientConfig, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT c.id, c.user_id, COALESCE(u.username, ''), c.node_id, c.client_name, c.device_name,
		       COALESCE(c.public_key, ''), COALESCE(c.allocated_ip, ''), COALESCE(c.protocol, 'awg'),
		       c.total_rx_bytes, c.total_tx_bytes, c.last_handshake_epoch, c.created_at,
		       COALESCE(n.name, ''), COALESCE(n.type, 'direct'), COALESCE(n.country_code, '')
		FROM client_configs c
		LEFT JOIN nodes n ON c.node_id = n.id
		LEFT JOIN users u ON c.user_id = u.id
		ORDER BY c.id DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	monthMap, _ := s.GetMonthTrafficMap(ctx, time.Now().UTC().Format("2006-01"))

	list := []models.ClientConfig{}
	for rows.Next() {
		var c models.ClientConfig
		var totalRx, totalTx, handshakeEpoch int64
		if err := rows.Scan(&c.ID, &c.UserID, &c.Username, &c.NodeID, &c.ClientName, &c.DeviceName,
			&c.PublicKey, &c.AllocatedIP, &c.Protocol, &totalRx, &totalTx, &handshakeEpoch, &c.CreatedAt,
			&c.NodeName, &c.NodeType, &c.NodeCountryCode); err != nil {
			return nil, err
		}
		c.LastHandshakeEpoch = handshakeEpoch
		c.LastHandshake, c.IsOnline = formatHandshakeTime(handshakeEpoch)
		c.TotalTrafficBytes = totalRx + totalTx
		c.TotalTrafficFormatted = formatBytes(c.TotalTrafficBytes)

		if mBytes, ok := monthMap[c.ID]; ok {
			c.MonthTrafficBytes = mBytes
		} else {
			c.MonthTrafficBytes = 0
		}
		c.MonthTrafficFormatted = formatBytes(c.MonthTrafficBytes)

		list = append(list, c)
	}
	return list, nil
}

// ListNodeKeyOwners returns the users with at least one key on the node.
func (s *Storage) ListNodeKeyOwners(ctx context.Context, nodeID int64) ([]int64, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT user_id FROM client_configs WHERE node_id = ?`, nodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var owners []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		owners = append(owners, id)
	}
	return owners, rows.Err()
}

func (s *Storage) ListClientConfigsByNodeID(ctx context.Context, nodeID int64) ([]models.ClientConfig, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT c.id, c.user_id, COALESCE(u.username, ''), c.node_id, c.client_name, c.device_name,
		       COALESCE(c.public_key, ''), COALESCE(c.allocated_ip, ''), COALESCE(c.protocol, 'awg'),
		       c.total_rx_bytes, c.total_tx_bytes, c.last_handshake_epoch, c.created_at,
		       COALESCE(n.name, ''), COALESCE(n.type, 'direct'), COALESCE(n.country_code, '')
		FROM client_configs c
		LEFT JOIN nodes n ON c.node_id = n.id
		LEFT JOIN users u ON c.user_id = u.id
		WHERE c.node_id = ?
		ORDER BY c.id DESC
	`, nodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	monthMap, _ := s.GetMonthTrafficMap(ctx, time.Now().UTC().Format("2006-01"))

	list := []models.ClientConfig{}
	for rows.Next() {
		var c models.ClientConfig
		var totalRx, totalTx, handshakeEpoch int64
		if err := rows.Scan(&c.ID, &c.UserID, &c.Username, &c.NodeID, &c.ClientName, &c.DeviceName,
			&c.PublicKey, &c.AllocatedIP, &c.Protocol, &totalRx, &totalTx, &handshakeEpoch, &c.CreatedAt,
			&c.NodeName, &c.NodeType, &c.NodeCountryCode); err != nil {
			return nil, err
		}
		c.LastHandshakeEpoch = handshakeEpoch
		c.LastHandshake, c.IsOnline = formatHandshakeTime(handshakeEpoch)
		c.TotalTrafficBytes = totalRx + totalTx
		c.TotalTrafficFormatted = formatBytes(c.TotalTrafficBytes)

		if mBytes, ok := monthMap[c.ID]; ok {
			c.MonthTrafficBytes = mBytes
		} else {
			c.MonthTrafficBytes = 0
		}
		c.MonthTrafficFormatted = formatBytes(c.MonthTrafficBytes)

		list = append(list, c)
	}
	return list, nil
}

func (s *Storage) DeleteClientConfig(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM client_configs WHERE id = ?`, id)
	if err != nil {
		return err
	}
	rows, _ := res.RowsAffected()
	if rows == 0 {
		return errors.New("client config not found")
	}
	return nil
}

// AuditLog methods
func (s *Storage) CreateAuditLog(ctx context.Context, log *models.AuditLog) error {
	if log.Username == "" {
		log.Username = "anonymous"
	}
	if log.Category == "" {
		log.Category = models.CategoryAuth
	}

	res, err := s.db.ExecContext(ctx, `
		INSERT INTO audit_logs (user_id, username, action, category, ip_address, details)
		VALUES (?, ?, ?, ?, ?, ?)
	`, log.UserID, log.Username, log.Action, string(log.Category), log.IPAddress, log.Details)
	if err != nil {
		return err
	}
	id, err := res.LastInsertId()
	if err == nil {
		log.ID = id
	}
	return nil
}

func (s *Storage) ListAuditLogs(ctx context.Context, filter models.AuditLogFilter) ([]models.AuditLog, int, error) {
	var whereClauses []string
	var args []any

	if filter.UserID != nil && *filter.UserID > 0 {
		whereClauses = append(whereClauses, "user_id = ?")
		args = append(args, *filter.UserID)
	}

	if filter.Username != "" {
		whereClauses = append(whereClauses, "username LIKE ?")
		args = append(args, "%"+filter.Username+"%")
	}

	if filter.Category != "" {
		whereClauses = append(whereClauses, "category = ?")
		args = append(args, filter.Category)
	}

	if filter.Action != "" {
		whereClauses = append(whereClauses, "action = ?")
		args = append(args, filter.Action)
	}

	if filter.FromDate != "" {
		// Expecting YYYY-MM-DD or full timestamp
		fromVal := filter.FromDate
		if len(fromVal) == 10 {
			fromVal += " 00:00:00"
		}
		whereClauses = append(whereClauses, "created_at >= ?")
		args = append(args, fromVal)
	}

	if filter.ToDate != "" {
		toVal := filter.ToDate
		if len(toVal) == 10 {
			toVal += " 23:59:59"
		}
		whereClauses = append(whereClauses, "created_at <= ?")
		args = append(args, toVal)
	}

	whereSQL := ""
	if len(whereClauses) > 0 {
		whereSQL = " WHERE " + strings.Join(whereClauses, " AND ")
	}

	// Count total
	countQuery := "SELECT COUNT(*) FROM audit_logs" + whereSQL
	var totalCount int
	err := s.db.QueryRowContext(ctx, countQuery, args...).Scan(&totalCount)
	if err != nil {
		return nil, 0, err
	}

	page := filter.Page
	if page < 1 {
		page = 1
	}
	limit := filter.Limit
	if limit < 1 {
		limit = 50
	}
	offset := (page - 1) * limit

	query := `
		SELECT id, user_id, username, action, category, ip_address, details, created_at
		FROM audit_logs
	` + whereSQL + " ORDER BY id DESC LIMIT ? OFFSET ?"

	queryArgs := append(args, limit, offset)
	rows, err := s.db.QueryContext(ctx, query, queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var logs []models.AuditLog
	for rows.Next() {
		var l models.AuditLog
		var categoryStr string
		var rawUserID sql.NullInt64
		var rawIP, rawDetails sql.NullString

		if err := rows.Scan(
			&l.ID,
			&rawUserID,
			&l.Username,
			&l.Action,
			&categoryStr,
			&rawIP,
			&rawDetails,
			&l.CreatedAt,
		); err != nil {
			return nil, 0, err
		}

		if rawUserID.Valid {
			uid := rawUserID.Int64
			l.UserID = &uid
		}
		if rawIP.Valid {
			l.IPAddress = rawIP.String
		}
		if rawDetails.Valid {
			l.Details = rawDetails.String
		}
		l.Category = models.AuditLogCategory(categoryStr)
		logs = append(logs, l)
	}

	if logs == nil {
		logs = []models.AuditLog{}
	}

	return logs, totalCount, nil
}

func (s *Storage) PurgeAuditLogsOlderThan(ctx context.Context, days int) (int64, error) {
	if days <= 0 {
		days = 30
	}

	query := fmt.Sprintf("DELETE FROM audit_logs WHERE created_at < datetime('now', '-%d days')", days)
	res, err := s.db.ExecContext(ctx, query)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// PurgeTelemetryOlderThan removes daily peer and node traffic records older than the specified days.
func (s *Storage) PurgeTelemetryOlderThan(ctx context.Context, days int) (int64, error) {
	if days <= 0 {
		days = 90
	}

	peerRes, err := s.db.ExecContext(ctx, fmt.Sprintf("DELETE FROM peer_traffic_daily WHERE date < date('now', '-%d days')", days))
	if err != nil {
		return 0, fmt.Errorf("failed to purge peer_traffic_daily: %w", err)
	}
	peerDeleted, _ := peerRes.RowsAffected()

	nodeRes, err := s.db.ExecContext(ctx, fmt.Sprintf("DELETE FROM node_traffic_daily WHERE date < date('now', '-%d days')", days))
	if err != nil {
		return peerDeleted, fmt.Errorf("failed to purge node_traffic_daily: %w", err)
	}
	nodeDeleted, _ := nodeRes.RowsAffected()

	return peerDeleted + nodeDeleted, nil
}

// PurgeExpiredResetRequests removes completed or rejected password reset requests older than the specified days.
func (s *Storage) PurgeExpiredResetRequests(ctx context.Context, days int) (int64, error) {
	if days <= 0 {
		days = 14
	}

	query := fmt.Sprintf("DELETE FROM password_reset_requests WHERE status != 'pending' AND created_at < datetime('now', '-%d days')", days)
	res, err := s.db.ExecContext(ctx, query)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// PurgeExpiredTelegramTokens removes Telegram link tokens older than 7 days.
func (s *Storage) PurgeExpiredTelegramTokens(ctx context.Context) (int64, error) {
	res, err := s.db.ExecContext(ctx, "DELETE FROM telegram_link_tokens WHERE created_at < datetime('now', '-7 days')")
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// RunRetention performs a complete retention cycle for audit logs, telemetry, reset requests, and link tokens.
func (s *Storage) RunRetention(ctx context.Context, auditDays, telemetryDays int) (models.RetentionStats, error) {
	var stats models.RetentionStats

	auditDeleted, err := s.PurgeAuditLogsOlderThan(ctx, auditDays)
	if err != nil {
		return stats, fmt.Errorf("audit logs purge error: %w", err)
	}
	stats.AuditLogsDeleted = auditDeleted

	telemetryDeleted, err := s.PurgeTelemetryOlderThan(ctx, telemetryDays)
	if err != nil {
		return stats, fmt.Errorf("telemetry purge error: %w", err)
	}
	stats.TelemetryDeleted = telemetryDeleted

	resetDeleted, err := s.PurgeExpiredResetRequests(ctx, 14)
	if err != nil {
		return stats, fmt.Errorf("reset requests purge error: %w", err)
	}
	stats.ResetRequestsDeleted = resetDeleted

	tokensDeleted, err := s.PurgeExpiredTelegramTokens(ctx)
	if err != nil {
		return stats, fmt.Errorf("telegram tokens purge error: %w", err)
	}
	stats.ExpiredTokensDeleted = tokensDeleted

	return stats, nil
}

// Billing Methods

// SnoozeBillingReminder postpones the 30-day dues reminder for a given number of days.
func (s *Storage) SnoozeBillingReminder(ctx context.Context, userID int64, days int) error {
	if days <= 0 {
		days = 1
	}

	query := fmt.Sprintf("UPDATE users SET billing_snoozed_until = datetime('now', '+%d days') WHERE id = ?", days)
	_, err := s.db.ExecContext(ctx, query, userID)
	if err != nil {
		return fmt.Errorf("failed to snooze billing reminder: %w", err)
	}
	return nil
}

// GetBillingRecords returns all billing records for a specific user.
func (s *Storage) GetBillingRecords(ctx context.Context, userID int64) ([]models.BillingRecord, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, user_id, username, amount, currency, period_month, status, note, created_at
		FROM billing_records WHERE user_id = ? ORDER BY id DESC
	`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var records []models.BillingRecord
	for rows.Next() {
		var r models.BillingRecord
		if err := rows.Scan(
			&r.ID,
			&r.UserID,
			&r.Username,
			&r.Amount,
			&r.Currency,
			&r.PeriodMonth,
			&r.Status,
			&r.Note,
			&r.CreatedAt,
		); err != nil {
			return nil, err
		}
		records = append(records, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if records == nil {
		records = []models.BillingRecord{}
	}

	return records, nil
}

// GetBillingStatus calculates user's dues status, next due date (every 30 days) and history.
func (s *Storage) GetBillingStatus(ctx context.Context, userID int64) (*models.BillingStatusResponse, error) {
	var userCreatedAt time.Time
	var rawSnoozed sql.NullTime
	var paidUntil sql.NullTime
	var isProInt int

	err := s.db.QueryRowContext(ctx, `
		SELECT u.created_at, u.billing_snoozed_until, u.is_pro, p.paid_until
		FROM users u LEFT JOIN billing_paid_until p ON p.user_id=u.id WHERE u.id = ?
	`, userID).Scan(&userCreatedAt, &rawSnoozed, &isProInt, &paidUntil)
	if err != nil {
		return nil, fmt.Errorf("user not found: %w", err)
	}
	isPro := isProInt == 1

	history, err := s.GetBillingRecords(ctx, userID)
	if err != nil {
		return nil, err
	}

	now := time.Now()
	var lastPaidAt *time.Time
	var nextDueAt time.Time

	nextDueAt = userCreatedAt.Add(30 * 24 * time.Hour)
	if paidUntil.Valid {
		nextDueAt = paidUntil.Time
	}
	hasPending := false
	for _, record := range history {
		if record.Status == "pending" {
			hasPending = true
		}
		if record.Status == "confirmed" && lastPaidAt == nil {
			t := record.CreatedAt
			lastPaidAt = &t
		}
	}

	daysRemaining := int(math.Ceil(time.Until(nextDueAt).Hours() / 24.0))

	var snoozedUntil *time.Time
	if rawSnoozed.Valid {
		st := rawSnoozed.Time
		snoozedUntil = &st
	}

	isDue := false
	status := "paid"

	if now.After(nextDueAt) || daysRemaining <= 0 {
		if snoozedUntil != nil && now.Before(*snoozedUntil) {
			isDue = false
			status = "snoozed"
		} else {
			isDue = true
			status = "due"
		}
	} else {
		isDue = false
		status = "paid"
	}
	if hasPending {
		isDue = false
		status = "pending"
	}

	var keyCount int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM client_configs WHERE user_id = ?`, userID).Scan(&keyCount); err != nil {
		return nil, err
	}

	recommendedAmount := float64(billingRecommendedCents(isPro, keyCount)) / 100

	collection, err := s.GetBillingCollection(ctx, now)
	if err != nil {
		return nil, err
	}
	return &models.BillingStatusResponse{
		IsDue:             isDue,
		IsPro:             isPro,
		DaysRemaining:     daysRemaining,
		NextDueAt:         nextDueAt,
		LastPaidAt:        lastPaidAt,
		SnoozedUntil:      snoozedUntil,
		Status:            status,
		KeyCount:          keyCount,
		RecommendedAmount: recommendedAmount,
		Collection:        collection,
		History:           history,
	}, nil
}

// GetAllBillingRecords returns billing overview for administrators.
func (s *Storage) GetAllBillingRecords(ctx context.Context) (*models.AdminBillingSummaryResponse, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, user_id, username, amount, currency, period_month, status, note, created_at
		FROM billing_records ORDER BY id DESC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var records []models.BillingRecord
	for rows.Next() {
		var r models.BillingRecord
		if err := rows.Scan(
			&r.ID,
			&r.UserID,
			&r.Username,
			&r.Amount,
			&r.Currency,
			&r.PeriodMonth,
			&r.Status,
			&r.Note,
			&r.CreatedAt,
		); err != nil {
			return nil, err
		}
		records = append(records, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	if records == nil {
		records = []models.BillingRecord{}
	}

	// Calculate due users count
	users, err := s.ListUsers(ctx)
	if err != nil {
		return nil, err
	}

	dueCount := 0
	for _, u := range users {
		if !u.IsActive {
			continue
		}
		st, err := s.GetBillingStatus(ctx, u.ID)
		if err == nil && st.IsDue {
			dueCount++
		}
	}

	costs, err := s.GetBillingNodeCosts(ctx)
	if err != nil {
		return nil, err
	}
	confirmed := 0
	for _, record := range records {
		if record.Status == "confirmed" {
			confirmed++
		}
	}
	return &models.AdminBillingSummaryResponse{
		TotalPayments: confirmed,
		UsersDueCount: dueCount,
		TotalUsers:    len(users),
		Records:       records,
		NodeCosts:     costs,
	}, nil
}

func (s *Storage) GetBillingRequisites(ctx context.Context) (*models.BillingRequisites, error) {
	var val string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM app_settings WHERE key = 'billing_requisites'`).Scan(&val)
	if err != nil {
		// Default fallback
		return &models.BillingRequisites{
			SBPPhone: "+7 (999) 000-00-00",
			SBPBank:  "Т-Банк / Сбербанк",
		}, nil
	}

	var req models.BillingRequisites
	if err := json.Unmarshal([]byte(val), &req); err != nil {
		return &models.BillingRequisites{
			SBPPhone: "+7 (999) 000-00-00",
			SBPBank:  "Т-Банк / Сбербанк",
		}, nil
	}
	return &req, nil
}

func (s *Storage) UpdateBillingRequisites(ctx context.Context, req models.BillingRequisites) (*models.BillingRequisites, error) {
	data, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO app_settings (key, value, updated_at)
		VALUES ('billing_requisites', ?, CURRENT_TIMESTAMP)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = CURRENT_TIMESTAMP
	`, string(data))
	if err != nil {
		return nil, err
	}
	return &req, nil
}

// Telegram Chat Subscribers
func (s *Storage) SaveTelegramChat(ctx context.Context, chat models.TelegramChat) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO telegram_chats (chat_id, user_id, username, first_name, is_admin, alerts_enabled, created_at)
		VALUES (?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(chat_id) DO UPDATE SET
			user_id = COALESCE(excluded.user_id, telegram_chats.user_id),
			username = excluded.username,
			first_name = excluded.first_name,
			is_admin = excluded.is_admin,
			alerts_enabled = excluded.alerts_enabled
	`, chat.ChatID, chat.UserID, chat.Username, chat.FirstName, chat.IsAdmin, chat.AlertsEnabled)
	return err
}

func (s *Storage) ListTelegramChats(ctx context.Context) ([]models.TelegramChat, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT chat_id, user_id, username, first_name, is_admin, alerts_enabled, created_at
		FROM telegram_chats
		ORDER BY created_at ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var chats []models.TelegramChat
	for rows.Next() {
		var c models.TelegramChat
		var uid sql.NullInt64
		if err := rows.Scan(&c.ChatID, &uid, &c.Username, &c.FirstName, &c.IsAdmin, &c.AlertsEnabled, &c.CreatedAt); err != nil {
			return nil, err
		}
		if uid.Valid {
			c.UserID = &uid.Int64
		}
		chats = append(chats, c)
	}
	if chats == nil {
		chats = []models.TelegramChat{}
	}
	return chats, nil
}

func (s *Storage) GetTelegramChatByUserID(ctx context.Context, userID int64) (*models.TelegramChat, error) {
	var c models.TelegramChat
	var uid sql.NullInt64
	err := s.db.QueryRowContext(ctx, `
		SELECT chat_id, user_id, username, first_name, is_admin, alerts_enabled, created_at
		FROM telegram_chats
		WHERE user_id = ? AND alerts_enabled = 1
		LIMIT 1
	`, userID).Scan(&c.ChatID, &uid, &c.Username, &c.FirstName, &c.IsAdmin, &c.AlertsEnabled, &c.CreatedAt)
	if err != nil {
		return nil, err
	}
	if uid.Valid {
		c.UserID = &uid.Int64
	}
	return &c, nil
}

func (s *Storage) DeleteTelegramChat(ctx context.Context, chatID int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM telegram_chats WHERE chat_id = ?`, chatID)
	return err
}

func (s *Storage) SetTelegramAlertsEnabled(ctx context.Context, chatID int64, enabled bool) error {
	_, err := s.db.ExecContext(ctx, `UPDATE telegram_chats SET alerts_enabled = ? WHERE chat_id = ?`, enabled, chatID)
	return err
}

func (s *Storage) GetTelegramSettings(ctx context.Context) (*models.TelegramSettings, error) {
	var val string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM app_settings WHERE key = 'telegram_settings'`).Scan(&val)
	if err != nil {
		// Fallback to environment variables or defaults
		token := os.Getenv("TELEGRAM_BOT_TOKEN")
		username := os.Getenv("TELEGRAM_BOT_USERNAME")
		secret := os.Getenv("TELEGRAM_ADMIN_SECRET")
		webAppURL := os.Getenv("TELEGRAM_WEBAPP_URL")

		enabled := token != ""

		return &models.TelegramSettings{
			Enabled:             enabled,
			BotToken:            token,
			BotUsername:         username,
			AdminSecret:         secret,
			WebAppURL:           webAppURL,
			NotifyOnNodeDown:    true,
			NotifyOnNodeRecover: true,
			NotifyOnNewUser:     true,
		}, nil
	}

	var settings models.TelegramSettings
	if err := json.Unmarshal([]byte(val), &settings); err != nil {
		return nil, fmt.Errorf("failed to unmarshal telegram settings: %w", err)
	}
	return &settings, nil
}

func (s *Storage) UpdateTelegramSettings(ctx context.Context, settings models.TelegramSettings) (*models.TelegramSettings, error) {
	data, err := json.Marshal(settings)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal telegram settings: %w", err)
	}

	_, err = s.db.ExecContext(ctx, `
		INSERT INTO app_settings (key, value, updated_at)
		VALUES ('telegram_settings', ?, CURRENT_TIMESTAMP)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = CURRENT_TIMESTAMP
	`, string(data))
	if err != nil {
		return nil, fmt.Errorf("failed to save telegram settings: %w", err)
	}

	return &settings, nil
}

// GetOrCreateTelegramLinkToken retrieves an existing link token for a user or generates a new one.
func (s *Storage) GetOrCreateTelegramLinkToken(ctx context.Context, userID int64) (string, error) {
	var token string
	err := s.db.QueryRowContext(ctx, `
		SELECT token FROM telegram_link_tokens
		WHERE user_id = ?
		ORDER BY created_at DESC LIMIT 1
	`, userID).Scan(&token)
	if err == nil && token != "" {
		return token, nil
	}

	return s.GenerateTelegramLinkToken(ctx, userID)
}

// GenerateTelegramLinkToken creates a new unique link token for a user.
func (s *Storage) GenerateTelegramLinkToken(ctx context.Context, userID int64) (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("failed to generate random token: %w", err)
	}
	token := hex.EncodeToString(b)

	// Clean any previous tokens for this user
	_, _ = s.db.ExecContext(ctx, `DELETE FROM telegram_link_tokens WHERE user_id = ?`, userID)

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO telegram_link_tokens (token, user_id, created_at)
		VALUES (?, ?, CURRENT_TIMESTAMP)
	`, token, userID)
	if err != nil {
		return "", fmt.Errorf("failed to save telegram link token: %w", err)
	}

	return token, nil
}

// GetUserByTelegramLinkToken finds an active user by telegram link token.
func (s *Storage) GetUserByTelegramLinkToken(ctx context.Context, token string) (*models.User, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return nil, errors.New("empty token")
	}

	var u models.User
	err := s.db.QueryRowContext(ctx, `
		SELECT u.id, u.username, u.password_hash, u.role, u.is_active, u.created_at
		FROM telegram_link_tokens t
		JOIN users u ON u.id = t.user_id
		WHERE t.token = ? AND u.is_active = 1
		LIMIT 1
	`, token).Scan(&u.ID, &u.Username, &u.PasswordHash, &u.Role, &u.IsActive, &u.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// ConsumeTelegramLinkToken deletes a used link token.
func (s *Storage) ConsumeTelegramLinkToken(ctx context.Context, token string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM telegram_link_tokens WHERE token = ?`, strings.TrimSpace(token))
	return err
}

// GetTelegramChatByChatID retrieves a chat by its Telegram chat ID.
func (s *Storage) GetTelegramChatByChatID(ctx context.Context, chatID int64) (*models.TelegramChat, error) {
	var c models.TelegramChat
	var uid sql.NullInt64
	err := s.db.QueryRowContext(ctx, `
		SELECT chat_id, user_id, username, first_name, is_admin, alerts_enabled, created_at
		FROM telegram_chats
		WHERE chat_id = ?
		LIMIT 1
	`, chatID).Scan(&c.ChatID, &uid, &c.Username, &c.FirstName, &c.IsAdmin, &c.AlertsEnabled, &c.CreatedAt)
	if err != nil {
		return nil, err
	}
	if uid.Valid {
		c.UserID = &uid.Int64
	}
	return &c, nil
}

func formatBytes(bytes int64) string {
	if bytes < 1024 {
		return fmt.Sprintf("%d B", bytes)
	} else if bytes < 1024*1024 {
		return fmt.Sprintf("%.2f KB", float64(bytes)/1024)
	} else if bytes < 1024*1024*1024 {
		return fmt.Sprintf("%.2f MB", float64(bytes)/(1024*1024))
	} else if bytes < 1024*1024*1024*1024 {
		return fmt.Sprintf("%.2f GB", float64(bytes)/(1024*1024*1024))
	}
	return fmt.Sprintf("%.2f TB", float64(bytes)/(1024*1024*1024*1024))
}

func formatHandshakeTime(epoch int64) (string, bool) {
	if epoch <= 0 {
		return "Никогда", false
	}
	now := time.Now().Unix()
	diff := now - epoch
	if diff < 0 {
		diff = 0
	}
	isOnline := diff <= 180
	if isOnline {
		if diff <= 10 {
			return "только что", true
		}
		if diff < 60 {
			return fmt.Sprintf("%d сек назад", diff), true
		}
		return fmt.Sprintf("%d мин назад", diff/60), true
	}
	if diff < 3600 {
		return fmt.Sprintf("%d мин назад", diff/60), false
	}
	if diff < 86400 {
		return fmt.Sprintf("%d ч назад", diff/3600), false
	}
	return fmt.Sprintf("%d дн назад", diff/86400), false
}

// ListNews returns all announcements ordered by pinned status first, then by creation date descending.
func (s *Storage) ListNews(ctx context.Context) ([]models.NewsItem, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, title, content, category, is_pinned, author_name, created_at, updated_at
		FROM announcements
		ORDER BY is_pinned DESC, created_at DESC
	`)
	if err != nil {
		return nil, fmt.Errorf("failed to query announcements: %w", err)
	}
	defer rows.Close()

	var news []models.NewsItem
	for rows.Next() {
		var item models.NewsItem
		var pinned int
		if err := rows.Scan(
			&item.ID,
			&item.Title,
			&item.Content,
			&item.Category,
			&pinned,
			&item.AuthorName,
			&item.CreatedAt,
			&item.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("failed to scan announcement: %w", err)
		}
		item.IsPinned = pinned == 1
		news = append(news, item)
	}

	if news == nil {
		news = []models.NewsItem{}
	}

	return news, nil
}

// GetNewsByID retrieves a single announcement by its ID.
func (s *Storage) GetNewsByID(ctx context.Context, id int64) (*models.NewsItem, error) {
	var item models.NewsItem
	var pinned int
	err := s.db.QueryRowContext(ctx, `
		SELECT id, title, content, category, is_pinned, author_name, created_at, updated_at
		FROM announcements
		WHERE id = ?
		LIMIT 1
	`, id).Scan(
		&item.ID,
		&item.Title,
		&item.Content,
		&item.Category,
		&pinned,
		&item.AuthorName,
		&item.CreatedAt,
		&item.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to get announcement by id: %w", err)
	}
	item.IsPinned = pinned == 1
	return &item, nil
}

// CreateNews inserts a new announcement.
func (s *Storage) CreateNews(ctx context.Context, item *models.NewsItem) (*models.NewsItem, error) {
	pinned := 0
	if item.IsPinned {
		pinned = 1
	}

	author := item.AuthorName
	if author == "" {
		author = "Admin"
	}

	res, err := s.db.ExecContext(ctx, `
		INSERT INTO announcements (title, content, category, is_pinned, author_name, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
	`, item.Title, item.Content, string(item.Category), pinned, author)
	if err != nil {
		return nil, fmt.Errorf("failed to insert announcement: %w", err)
	}

	id, err := res.LastInsertId()
	if err != nil {
		return nil, fmt.Errorf("failed to get last inserted announcement id: %w", err)
	}

	return s.GetNewsByID(ctx, id)
}

// UpdateNews updates an existing announcement.
func (s *Storage) UpdateNews(ctx context.Context, id int64, req models.UpdateNewsRequest) (*models.NewsItem, error) {
	pinned := 0
	if req.IsPinned {
		pinned = 1
	}

	res, err := s.db.ExecContext(ctx, `
		UPDATE announcements
		SET title = ?, content = ?, category = ?, is_pinned = ?, updated_at = CURRENT_TIMESTAMP
		WHERE id = ?
	`, req.Title, req.Content, string(req.Category), pinned, id)
	if err != nil {
		return nil, fmt.Errorf("failed to update announcement: %w", err)
	}

	rows, err := res.RowsAffected()
	if err != nil {
		return nil, err
	}
	if rows == 0 {
		return nil, errors.New("announcement not found")
	}

	return s.GetNewsByID(ctx, id)
}

// DeleteNews removes an announcement by ID.
func (s *Storage) DeleteNews(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM announcements WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("failed to delete announcement: %w", err)
	}
	rows, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if rows == 0 {
		return errors.New("announcement not found")
	}
	return nil
}

// EnsureDefaultAnnouncements populates initial announcements if the table is empty.
func (s *Storage) EnsureDefaultAnnouncements(ctx context.Context) error {
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM announcements`).Scan(&count)
	if err != nil {
		return err
	}
	if count > 0 {
		return nil
	}

	news := []struct {
		title      string
		content    string
		category   string
		pinned     int
		authorName string
	}{
		{
			title:      "Горячее переключение каскада: выбор выходного узла на лету",
			content:    "Реализовали гибкое управление выходом каскадных туннелей M0! Теперь администраторы могут на лету переключать зарубежный шлюз выхода (S1, S2, S3, S4) прямо из панели управления в ручном режиме. Клиентам не нужно перевыпускать конфигурации или менять настройки на устройствах — переключение происходит бесшовно. Автоматический failover уже в разработке.",
			category:   "general",
			pinned:     1,
			authorName: "Forve",
		},
		{
			title:      "Забыли пароль? Запущена функция быстрого сброса",
			content:    "На экране входа появилась кнопка «Забыли пароль?». Теперь при утере доступа не нужно писать в ЛС: укажите логин и желаемый пароль — администратор мгновенно получит уведомление в Telegram с кнопками быстрого подтверждения. Ваши VPN-ключи и профиль остаются в полной сохранности.",
			category:   "keys",
			pinned:     0,
			authorName: "Forve",
		},
		{
			title:      "Возвращение легенды: сервер VDSina добавлен в кластер как S4",
			content:    "Восстановили и вернули в строй наш проверенный временем сервер VDSina. Он интегрирован в архитектуру кластера под номером S4 и работает как дополнительный стабильный шлюз. Узел полностью готов к работе и доступен для прямого подключения и каскадных маршрутов.",
			category:   "general",
			pinned:     0,
			authorName: "Forve",
		},
		{
			title:      "Сбой серверов S1 и S2: блокировка IP и подготовка к замене",
			content:    "Серверы S1 и S2 в настоящий момент остаются недоступными из-за блокировки на уровне IP-адресов. Мы уже занимаемся подбором альтернативных площадок и в ближайшее время заменим эти серверы на новые узлы. Рекомендуем пока переключиться на доступные локации (S3 / S4).",
			category:   "incident",
			pinned:     0,
			authorName: "Forve",
		},
	}

	for _, n := range news {
		_, err := s.db.ExecContext(ctx, `
			INSERT INTO announcements (title, content, category, is_pinned, author_name, created_at, updated_at)
			VALUES (?, ?, ?, ?, ?, CURRENT_TIMESTAMP, CURRENT_TIMESTAMP)
		`, n.title, n.content, n.category, n.pinned, n.authorName)
		if err != nil {
			return err
		}
	}

	return nil
}

// ---- Torrent Traffic Policy ----

const appSettingTorrentPolicy = "torrent_policy"

var defaultTorrentDomains = []string{"openbittorrent.com", "tracker.opentrackr.org", "thetracker.org", "tracker.leechers-paradise.org", "router.bittorrent.com", "router.utorrent.com", "dht.transmissionbt.com", "dht.libtorrent.org"}

// ResetTorrentBlocklist replaces the list atomically with the original defaults.
func (s *Storage) ResetTorrentBlocklist(ctx context.Context) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `DELETE FROM torrent_blocklist`); err != nil {
		return err
	}
	for _, domain := range defaultTorrentDomains {
		if _, err = tx.ExecContext(ctx, `INSERT INTO torrent_blocklist (domain, added_by) VALUES (?, 'system')`, domain); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// GetTrafficPolicy returns the global torrent filtering mode (defaults to "off").
func (s *Storage) GetTrafficPolicy(ctx context.Context) (models.TrafficPolicy, error) {
	var val string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM app_settings WHERE key = ?`, appSettingTorrentPolicy).Scan(&val)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return models.PolicyOff, nil
		}
		return models.PolicyOff, err
	}
	mode := models.TrafficPolicy(val)
	if !mode.Valid() {
		return models.PolicyOff, fmt.Errorf("unknown traffic policy %q", val)
	}
	return mode, nil
}

// SetTrafficPolicy persists the global torrent filtering mode.
func (s *Storage) SetTrafficPolicy(ctx context.Context, mode models.TrafficPolicy) error {
	if !mode.Valid() {
		return fmt.Errorf("unknown traffic policy %q", mode)
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO app_settings (key, value, updated_at)
		VALUES (?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = CURRENT_TIMESTAMP
	`, appSettingTorrentPolicy, string(mode))
	return err
}

// ListTorrentBlocklist returns all torrent tracker/DHT domains in the blocklist.
func (s *Storage) ListTorrentBlocklist(ctx context.Context) ([]models.TorrentBlocklistEntry, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, domain, added_by, created_at
		FROM torrent_blocklist
		ORDER BY domain ASC
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	entries := []models.TorrentBlocklistEntry{}
	for rows.Next() {
		var e models.TorrentBlocklistEntry
		if err := rows.Scan(&e.ID, &e.Domain, &e.AddedBy, &e.CreatedAt); err != nil {
			return nil, err
		}
		entries = append(entries, e)
	}
	return entries, rows.Err()
}

// AddTorrentBlocklistDomain adds a domain to the blocklist (idempotent).
func (s *Storage) AddTorrentBlocklistDomain(ctx context.Context, domain, addedBy string) (*models.TorrentBlocklistEntry, error) {
	domain = strings.ToLower(strings.TrimSpace(domain))
	if domain == "" {
		return nil, fmt.Errorf("domain is required")
	}
	if addedBy == "" {
		addedBy = "admin"
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO torrent_blocklist (domain, added_by, created_at)
		VALUES (?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(domain) DO UPDATE SET added_by = excluded.added_by
	`, domain, addedBy)
	if err != nil {
		return nil, err
	}

	var e models.TorrentBlocklistEntry
	err = s.db.QueryRowContext(ctx, `
		SELECT id, domain, added_by, created_at
		FROM torrent_blocklist
		WHERE domain = ?
	`, domain).Scan(&e.ID, &e.Domain, &e.AddedBy, &e.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &e, nil
}

// DeleteTorrentBlocklistDomain removes a domain from the blocklist by ID.
func (s *Storage) DeleteTorrentBlocklistDomain(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM torrent_blocklist WHERE id = ?`, id)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// FindActiveIncidentNewsForNode checks if an active incident announcement exists for the given node.
func (s *Storage) FindActiveIncidentNewsForNode(ctx context.Context, nodeName string) (*models.NewsItem, error) {
	needle := fmt.Sprintf("%%%s%%", nodeName)
	var item models.NewsItem
	var isPinned int
	var categoryStr string
	err := s.db.QueryRowContext(ctx, `
		SELECT id, title, content, category, is_pinned, author_name, created_at, updated_at
		FROM announcements
		WHERE category = 'incident' AND is_pinned = 1 AND title LIKE ?
		ORDER BY id DESC LIMIT 1
	`, needle).Scan(
		&item.ID, &item.Title, &item.Content, &categoryStr, &isPinned, &item.AuthorName, &item.CreatedAt, &item.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	item.Category = models.NewsCategory(categoryStr)
	item.IsPinned = isPinned == 1
	return &item, nil
}

// RemoveIncidentNewsForNode unpins/deletes active incident announcements for a node when access is restored.
func (s *Storage) RemoveIncidentNewsForNode(ctx context.Context, nodeName string) error {
	needle := fmt.Sprintf("%%%s%%", nodeName)
	_, err := s.db.ExecContext(ctx, `
		DELETE FROM announcements
		WHERE category = 'incident' AND is_pinned = 1 AND title LIKE ?
	`, needle)
	return err
}
