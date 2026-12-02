package master

import (
	"errors"
	"net/http"
	"strings"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/auth"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/storage"
)

func (s *Server) handleAdminBootstrapNode(w http.ResponseWriter, r *http.Request) {
	var req models.AddNodeRequest
	if !s.decodeJSON(w, r, &req) {
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.APIURL = strings.TrimSpace(req.APIURL)
	req.APIKey = strings.TrimSpace(req.APIKey)
	req.CountryCode = strings.ToUpper(strings.TrimSpace(req.CountryCode))
	req.ProviderURL = strings.TrimSpace(req.ProviderURL)
	if req.Name == "" || req.APIURL == "" || req.APIKey == "" {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Name, API URL and API key required"})
		return
	}
	if req.Type != "direct" && req.Type != "cascade" {
		req.Type = "direct"
	}
	node, err := s.storage.BootstrapNode(r.Context(), req)
	if errors.Is(err, storage.ErrNodeBootstrapConflict) {
		s.writeJSON(w, http.StatusConflict, map[string]string{"error": "Node identity conflict"})
		return
	}
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Node bootstrap failed"})
		return
	}
	claims, _ := auth.GetUserFromContext(r.Context())
	s.logActivity(r, &claims.UserID, claims.Username, models.CategoryAdmin, "admin_node_bootstrap", "Bootstrap node: "+node.Name)
	s.invalidateDashboardCache()
	s.writeJSON(w, http.StatusOK, node)
}
