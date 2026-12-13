package master

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/auth"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/client"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
)

// Admin: Torrent Traffic Policy & Blocklist

// handleAdminGetTrafficPolicy returns the current policy and blocklist.
func (s *Server) handleAdminGetTrafficPolicy(w http.ResponseWriter, r *http.Request) {
	mode, err := s.storage.GetTrafficPolicy(r.Context())
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	blocklist, err := s.storage.ListTorrentBlocklist(r.Context())
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, models.TrafficPolicyView{
		Mode:      mode,
		Blocklist: blocklist,
	})
}

// handleAdminUpdateTrafficPolicy persists a new mode and fans it out to all active nodes.
func (s *Server) handleAdminUpdateTrafficPolicy(w http.ResponseWriter, r *http.Request) {
	s.trafficMu.Lock()
	defer s.trafficMu.Unlock()
	claims, _ := auth.GetUserFromContext(r.Context())

	var req models.TrafficPolicyRequest
	if !s.decodeJSON(w, r, &req) {
		return
	}
	if !req.Mode.Valid() {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": fmt.Sprintf("invalid traffic policy %q", req.Mode)})
		return
	}
	if req.Mode == models.PolicyStrict {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "strict policy is not implemented yet"})
		return
	}

	if err := s.storage.SetTrafficPolicy(r.Context(), req.Mode); err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	applied, failed, errs := s.fanoutTrafficPolicy(r.Context(), req.Mode)

	if claims != nil {
		s.logActivity(r, &claims.UserID, claims.Username, models.CategoryAdmin, "admin_traffic_policy", fmt.Sprintf("Установлена политика фильтрации торрентов: %s (нод применено: %d, ошибок: %d)", req.Mode, applied, failed))
	}

	s.writeJSON(w, http.StatusOK, models.TrafficPolicyFanoutResponse{
		Mode:         req.Mode,
		AppliedNodes: applied,
		FailedNodes:  failed,
		Errors:       errs,
	})
}

// handleAdminListTorrentBlocklist returns the editable domain blocklist.
func (s *Server) handleAdminListTorrentBlocklist(w http.ResponseWriter, r *http.Request) {
	entries, err := s.storage.ListTorrentBlocklist(r.Context())
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, entries)
}

// handleAdminAddTorrentBlocklist adds a domain and re-fans the list out to nodes.
func (s *Server) handleAdminAddTorrentBlocklist(w http.ResponseWriter, r *http.Request) {
	s.trafficMu.Lock()
	defer s.trafficMu.Unlock()
	claims, _ := auth.GetUserFromContext(r.Context())

	var req models.TorrentBlocklistRequest
	if !s.decodeJSON(w, r, &req) {
		return
	}
	if req.Domain == "" {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "domain is required"})
		return
	}

	entry, err := s.storage.AddTorrentBlocklistDomain(r.Context(), req.Domain, claims.Username)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	if claims != nil {
		s.logActivity(r, &claims.UserID, claims.Username, models.CategoryAdmin, "admin_torrent_blocklist_add", fmt.Sprintf("Добавлен домен «%s» в блок-лист торрентов", entry.Domain))
	}
	if err := s.refreshBlocklistOnNodes(r.Context()); err != nil {
		s.writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Изменение сохранено, но синхронизация не завершена: " + err.Error()})
		return
	}

	s.writeJSON(w, http.StatusCreated, entry)
}

// handleAdminDeleteTorrentBlocklist removes a domain and re-fans the list out to nodes.
func (s *Server) handleAdminDeleteTorrentBlocklist(w http.ResponseWriter, r *http.Request) {
	s.trafficMu.Lock()
	defer s.trafficMu.Unlock()
	claims, _ := auth.GetUserFromContext(r.Context())

	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid blocklist entry ID"})
		return
	}

	if err := s.storage.DeleteTorrentBlocklistDomain(r.Context(), id); err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, sql.ErrNoRows) {
			status = http.StatusNotFound
		}
		s.writeJSON(w, status, map[string]string{"error": err.Error()})
		return
	}

	if claims != nil {
		s.logActivity(r, &claims.UserID, claims.Username, models.CategoryAdmin, "admin_torrent_blocklist_delete", fmt.Sprintf("Удалён домен из блок-листа торрентов (ID #%d)", id))
	}
	if err := s.refreshBlocklistOnNodes(r.Context()); err != nil {
		s.writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Изменение сохранено, но синхронизация не завершена: " + err.Error()})
		return
	}

	s.writeJSON(w, http.StatusOK, models.GenericSuccessResponse{Success: true, Message: "Blocklist entry removed"})
}

// Traffic fanout is bounded so one unreachable node cannot hold the admin
// mutex for the full per-request timeout.
const (
	trafficSyncBudget  = 12 * time.Second
	trafficNodeTimeout = 6 * time.Second
)

// nodeSyncSkipReason avoids waiting for a node that the background checker
// already knows is blocked or unreachable.
func (s *Server) nodeSyncSkipReason(n models.Node) string {
	if n.IsBlocked {
		return "узел заблокирован"
	}
	if s.healthChecker != nil {
		online, _, _, ok := s.healthChecker.GetNodeRuntimeStatus(n.ID)
		if ok && !online {
			return "узел недоступен"
		}
	}
	return ""
}

// fanoutTrafficPolicy applies the policy and current blocklist to every active node.
func (s *Server) fanoutTrafficPolicy(ctx context.Context, mode models.TrafficPolicy) (applied, failed int, errs []string) {
	domains, err := s.blocklistDomains(ctx)
	if err != nil {
		return 0, 1, []string{err.Error()}
	}

	nodes, err := s.storage.ListNodes(ctx)
	if err != nil {
		return 0, 1, []string{err.Error()}
	}

	syncCtx, cancel := context.WithTimeout(ctx, trafficSyncBudget)
	defer cancel()

	for _, n := range nodes {
		if !n.IsActive {
			continue
		}
		if reason := s.nodeSyncSkipReason(n); reason != "" {
			failed++
			errs = append(errs, fmt.Sprintf("%s: %s, синхронизация отложена", n.Name, reason))
			continue
		}
		if syncCtx.Err() != nil {
			failed++
			errs = append(errs, "общий бюджет синхронизации исчерпан")
			break
		}

		nodeCtx, cancelNode := context.WithTimeout(syncCtx, trafficNodeTimeout)
		slaveCli := client.NewSlaveClient(n.APIURL, n.APIKey)
		firewallErr := slaveCli.ApplyFirewall(nodeCtx, mode)
		var blocklistErr error
		if firewallErr == nil {
			blocklistErr = slaveCli.ApplyFirewallBlocklist(nodeCtx, domains)
		}
		cancelNode()
		if firewallErr != nil {
			failed++
			errs = append(errs, fmt.Sprintf("%s: %v", n.Name, firewallErr))
			continue
		}
		if blocklistErr != nil {
			failed++
			errs = append(errs, fmt.Sprintf("%s: %v", n.Name, blocklistErr))
			continue
		}
		applied++
	}
	return applied, failed, errs
}

// refreshBlocklistOnNodes re-pushes the blocklist and reports all failures.
func (s *Server) refreshBlocklistOnNodes(ctx context.Context) error {
	domains, err := s.blocklistDomains(ctx)
	if err != nil {
		return err
	}
	nodes, err := s.storage.ListNodes(ctx)
	if err != nil {
		return err
	}
	syncCtx, cancel := context.WithTimeout(ctx, trafficSyncBudget)
	defer cancel()
	var failures []string
	for _, n := range nodes {
		if !n.IsActive {
			continue
		}
		if reason := s.nodeSyncSkipReason(n); reason != "" {
			failures = append(failures, fmt.Sprintf("%s: %s, синхронизация отложена", n.Name, reason))
			continue
		}
		if syncCtx.Err() != nil {
			failures = append(failures, "общий бюджет синхронизации исчерпан")
			break
		}
		nodeCtx, cancelNode := context.WithTimeout(syncCtx, trafficNodeTimeout)
		err := client.NewSlaveClient(n.APIURL, n.APIKey).ApplyFirewallBlocklist(nodeCtx, domains)
		cancelNode()
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", n.Name, err))
		}
	}
	if len(failures) > 0 {
		return errors.New(strings.Join(failures, "; "))
	}
	return nil
}

func (s *Server) blocklistDomains(ctx context.Context) ([]string, error) {
	entries, err := s.storage.ListTorrentBlocklist(ctx)
	if err != nil {
		return nil, err
	}
	domains := make([]string, 0, len(entries))
	for _, e := range entries {
		domains = append(domains, e.Domain)
	}
	return domains, nil
}

func (s *Server) handleAdminResetTorrentBlocklist(w http.ResponseWriter, r *http.Request) {
	s.trafficMu.Lock()
	defer s.trafficMu.Unlock()
	if err := s.storage.ResetTorrentBlocklist(r.Context()); err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	claims, _ := auth.GetUserFromContext(r.Context())
	if claims != nil {
		s.logActivity(r, &claims.UserID, claims.Username, models.CategoryAdmin, "admin_torrent_blocklist_reset", "Восстановлен стандартный блок-лист торрентов")
	}
	if err := s.refreshBlocklistOnNodes(r.Context()); err != nil {
		s.writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Список восстановлен, но синхронизация не завершена: " + err.Error()})
		return
	}
	entries, err := s.storage.ListTorrentBlocklist(r.Context())
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, entries)
}

// Sync serializes with admin writes so an old policy cannot overwrite a new one.
func (s *Server) syncTrafficPolicy(ctx context.Context) {
	s.trafficMu.Lock()
	defer s.trafficMu.Unlock()
	mode, err := s.storage.GetTrafficPolicy(ctx)
	if err != nil {
		slog.Warn("traffic policy sync failed", "error", err)
		return
	}
	_, _, failures := s.fanoutTrafficPolicy(ctx, mode)
	// Deferred synchronizations are already visible as a node outage in the
	// monitor; do not repeat the same warning every 15 minutes.
	hardFailures := make([]string, 0, len(failures))
	for _, failure := range failures {
		if strings.Contains(failure, "синхронизация отложена") {
			continue
		}
		hardFailures = append(hardFailures, failure)
	}
	if len(hardFailures) > 0 {
		slog.Warn("traffic policy sync failed", "errors", hardFailures)
	}
}

func (s *Server) startTrafficSync(ctx context.Context) {
	s.startTrafficSyncInterval(ctx, 15*time.Minute)
}
func (s *Server) startTrafficSyncInterval(ctx context.Context, interval time.Duration) {
	ctx, s.trafficCancel = context.WithCancel(ctx)
	s.trafficDone = make(chan struct{})
	go func() {
		defer close(s.trafficDone)
		s.syncTrafficPolicy(ctx)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.syncTrafficPolicy(ctx)
			}
		}
	}()
}
