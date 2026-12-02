package master

import (
	"crypto/subtle"
	"fmt"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/auth"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/client"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/update"
	"net/http"
)

// handleUpdateNotification authenticates each node using its existing API key.
func (s *Server) handleUpdateNotification(w http.ResponseWriter, r *http.Request) {
	var req models.UpdateNotification
	if !s.decodeJSON(w, r, &req) {
		return
	}
	node, err := s.storage.GetNodeByID(r.Context(), req.NodeID)
	key := r.Header.Get("X-API-Key")
	if err != nil || node == nil || !node.IsActive || node.APIKey == "" || key == "" || subtle.ConstantTimeCompare([]byte(node.APIKey), []byte(key)) != 1 {
		s.writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return
	}
	cmp, err := update.CompareVersions(req.LatestVersion, req.CurrentVersion)
	if err != nil || cmp <= 0 {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid versions"})
		return
	}
	if err := s.telegramBot.NotifyUpdate(*node, req.CurrentVersion, req.LatestVersion); err != nil {
		s.writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "notification unavailable"})
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleGetUpdateMode(w http.ResponseWriter, r *http.Request) {
	mode, err := s.storage.GetUpdateMode(r.Context())
	if err != nil {
		s.writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	s.writeJSON(w, 200, models.UpdateModeResponse{Mode: mode})
}
func (s *Server) handleSetUpdateMode(w http.ResponseWriter, r *http.Request) {
	s.updateMu.Lock()
	defer s.updateMu.Unlock()
	var req models.UpdateModeRequest
	if !s.decodeJSON(w, r, &req) {
		return
	}
	if !req.Mode.Valid() {
		s.writeJSON(w, 400, map[string]string{"error": "invalid update mode"})
		return
	}
	if err := s.storage.SetUpdateMode(r.Context(), req.Mode); err != nil {
		s.writeJSON(w, 500, map[string]string{"error": err.Error()})
		return
	}
	claims, _ := auth.GetUserFromContext(r.Context())
	if claims != nil {
		s.logActivity(r, &claims.UserID, claims.Username, models.CategoryAdmin, "admin_update_mode", fmt.Sprintf("Режим обновлений: %s", req.Mode))
	}
	result := models.UpdateModeResponse{Mode: req.Mode}
	nodes, err := s.storage.ListNodes(r.Context())
	if err != nil {
		s.writeJSON(w, 500, map[string]string{"error": "Режим сохранён, но список нод недоступен: " + err.Error()})
		return
	}
	for _, n := range nodes {
		if !n.IsActive {
			continue
		}
		if err := client.NewSlaveClient(n.APIURL, n.APIKey).SetUpdateMode(r.Context(), req.Mode); err != nil {
			result.FailedNodes++
			result.Errors = append(result.Errors, fmt.Sprintf("%s: %v", n.Name, err))
		} else {
			result.AppliedNodes++
		}
	}
	s.writeJSON(w, 200, result)
}
