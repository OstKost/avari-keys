package slave

import (
	"encoding/json"
	"net/http"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
)

func (s *Server) handleUpdateMode(w http.ResponseWriter, r *http.Request) {
	if s.cfg.Updater == nil {
		s.writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "updater unavailable"})
		return
	}
	if r.Method == http.MethodPost {
		var req models.UpdateModeRequest
		r.Body = http.MaxBytesReader(w, r.Body, 4096)
		if json.NewDecoder(r.Body).Decode(&req) != nil || !req.Mode.Valid() {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid update mode"})
			return
		}
		if err := s.cfg.Updater.SetMode(req.Mode); err != nil {
			s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not persist update mode"})
			return
		}
	}
	s.writeJSON(w, http.StatusOK, models.UpdateModeResponse{Mode: s.cfg.Updater.Mode(), Status: s.cfg.Updater.Status()})
}
