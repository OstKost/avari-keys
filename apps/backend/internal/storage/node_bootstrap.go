package storage

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
)

var ErrNodeBootstrapConflict = errors.New("node identity conflicts with existing registration")

// BootstrapNode serializes bootstrap registrations across processes using SQLite's write lock.
// A matching name is updated only when its existing API key matches, preserving its identity.
func (s *Storage) BootstrapNode(ctx context.Context, req models.AddNodeRequest) (*models.Node, error) {
	conn, err := s.db.Conn(ctx)
	if err != nil {
		return nil, err
	}
	defer conn.Close()
	if _, err = conn.ExecContext(ctx, "PRAGMA busy_timeout=5000"); err != nil {
		return nil, err
	}
	if _, err = conn.ExecContext(ctx, "BEGIN IMMEDIATE"); err != nil {
		return nil, err
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.Background(), "ROLLBACK")
		}
	}()
	rows, err := conn.QueryContext(ctx, `SELECT id, name, api_url, api_key FROM nodes WHERE name = ? OR api_url = ?`, req.Name, req.APIURL)
	if err != nil {
		return nil, err
	}
	var id int64
	for rows.Next() {
		var existingID int64
		var name, url, key string
		if err := rows.Scan(&existingID, &name, &url, &key); err != nil {
			rows.Close()
			return nil, err
		}
		if name != req.Name || id != 0 || subtle.ConstantTimeCompare([]byte(key), []byte(req.APIKey)) != 1 {
			rows.Close()
			return nil, ErrNodeBootstrapConflict
		}
		id = existingID
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	profile := strings.TrimSpace(req.PortProfile)
	if profile == "" {
		profile = "classic_awg"
	}
	awg, hy2 := req.AWGPort, req.HysteriaPort
	if awg == 0 {
		if profile == "classic_awg" {
			awg = 443
		} else {
			awg = 51820
		}
	}
	if hy2 == 0 {
		if profile == "stealth_quic" {
			hy2 = 443
		} else {
			hy2 = 8443
		}
	}
	args := []any{req.Type, req.CountryCode, req.ProviderURL, req.APIURL, req.APIKey, req.IsMobileOptimized, req.IsBackup, req.HasHysteria, req.HasMieru, req.HasVless && req.Type == "direct", profile, awg, hy2}
	if id == 0 {
		var result sql.Result
		result, err = conn.ExecContext(ctx, `INSERT INTO nodes (name, type, country_code, provider_url, api_url, api_key, is_mobile_optimized, is_backup, has_hysteria, has_mieru, has_vless, port_profile, awg_port, hysteria_port, is_active) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1)`, append([]any{req.Name}, args...)...)
		if err == nil {
			id, err = result.LastInsertId()
		}
	} else {
		_, err = conn.ExecContext(ctx, `UPDATE nodes SET type=?, country_code=?, provider_url=?, api_url=?, api_key=?, is_mobile_optimized=?, is_backup=?, has_hysteria=?, has_mieru=?, has_vless=?, port_profile=?, awg_port=?, hysteria_port=? WHERE id=?`, append(args, id)...)
	}
	if err != nil {
		return nil, fmt.Errorf("bootstrap node: %w", err)
	}
	if _, err = conn.ExecContext(ctx, "COMMIT"); err != nil {
		return nil, err
	}
	committed = true
	return s.GetNodeByID(ctx, id)
}
