package update

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
)

// MasterNotifier sends the node's existing shared API key only over TLS.
func MasterNotifier(base, key string, nodeID int64) (func(context.Context, string, string) error, error) {
	u, err := url.Parse(base)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || key == "" || nodeID <= 0 {
		return nil, errors.New("invalid master notification configuration")
	}
	endpoint := strings.TrimRight(base, "/") + "/api/v1/update/notify"
	cli := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return func(ctx context.Context, current, latest string) error {
		body, err := json.Marshal(models.UpdateNotification{NodeID: nodeID, CurrentVersion: current, LatestVersion: latest})
		if err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-API-Key", key)
		resp, err := cli.Do(req)
		if err != nil {
			return errors.New("master notification request failed")
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("master notification returned HTTP %d", resp.StatusCode)
		}
		return nil
	}, nil
}
