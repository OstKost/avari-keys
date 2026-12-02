package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
	"net/http"
)

func (c *SlaveClient) SetUpdateMode(ctx context.Context, mode models.UpdateMode) error {
	return c.setUpdateMode(ctx, mode)
}

func (c *SlaveClient) setUpdateMode(ctx context.Context, mode models.UpdateMode) error {
	data, err := json.Marshal(models.UpdateModeRequest{Mode: mode})
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/api/v1/update/mode", bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("X-API-Key", c.apiKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("slave update mode: HTTP %d", resp.StatusCode)
	}
	return nil
}
