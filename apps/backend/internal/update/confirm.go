package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
)

// ConfirmStartup promotes a pending update only after this process serves its
// target version over the listener it owns. A failure leaves it pending.
func (w *Worker) ConfirmStartup(ctx context.Context, address net.Addr) error {
	status := w.Status()
	if status == nil || status.State != "pending" {
		return nil
	}
	if status.TargetVersion != w.current {
		return errors.New("running version differs from pending update")
	}
	tcp, ok := address.(*net.TCPAddr)
	if !ok || tcp.Port <= 0 {
		return errors.New("invalid listener address")
	}
	ip := tcp.IP
	if ip == nil || ip.IsUnspecified() {
		if ip.To4() != nil || ip == nil {
			ip = net.ParseIP("127.0.0.1")
		} else {
			ip = net.ParseIP("::1")
		}
	}
	endpoint := "http://" + net.JoinHostPort(ip.String(), fmt.Sprint(tcp.Port)) + "/health"
	cli := &http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}, Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer cli.CloseIdleConnections()
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return err
		}
		resp, err := cli.Do(req)
		if err == nil {
			var health models.HealthResponse
			decodeErr := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&health)
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK && decodeErr == nil && health.Status == "ok" && health.Service == "avari-slave" && health.Version == status.TargetVersion {
				lock, lockErr := acquireRecoveryLock(w.statePath)
				if lockErr != nil {
					return lockErr
				}
				defer releaseRecoveryLock(lock)
				w.mu.Lock()
				defer w.mu.Unlock()
				if w.status == nil || w.status.State != "pending" || w.status.TargetVersion != status.TargetVersion {
					return errors.New("pending update changed during confirmation")
				}
				confirmed := *w.status
				confirmed.State = "confirmed"
				if err := w.saveStatusLocked(confirmed); err != nil {
					return err
				}
				if err := os.Remove(w.backupPath()); err != nil && !errors.Is(err, os.ErrNotExist) {
					return err
				}
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("startup health confirmation: %w", ctx.Err())
		case <-time.After(250 * time.Millisecond):
		}
	}
}
