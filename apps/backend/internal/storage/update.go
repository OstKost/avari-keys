package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
)

func (s *Storage) GetUpdateMode(ctx context.Context) (models.UpdateMode, error) {
	var value string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM app_settings WHERE key = 'update_mode'`).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return models.UpdateOff, nil
	}
	if err != nil {
		return "", err
	}
	mode := models.UpdateMode(value)
	if !mode.Valid() {
		return "", fmt.Errorf("invalid stored update mode %q", value)
	}
	return mode, nil
}
func (s *Storage) SetUpdateMode(ctx context.Context, mode models.UpdateMode) error {
	if !mode.Valid() {
		return fmt.Errorf("invalid update mode %q", mode)
	}
	_, err := s.db.ExecContext(ctx, `INSERT INTO app_settings (key,value,updated_at) VALUES ('update_mode',?,CURRENT_TIMESTAMP) ON CONFLICT(key) DO UPDATE SET value=excluded.value,updated_at=CURRENT_TIMESTAMP`, string(mode))
	return err
}
