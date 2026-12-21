package master

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/auth"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/storage"
)

func (s *Server) handleGetDashboardStats(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.GetUserFromContext(r.Context())
	isFresh := r.URL.Query().Get("fresh") == "true" || r.URL.Query().Get("force") == "true"

	if isFresh && s.healthChecker != nil {
		s.healthChecker.CollectTelemetry(r.Context())
	}

	var stats *models.DashboardStatsResponse
	if s.healthChecker != nil {
		stats = s.healthChecker.GetLatestDashboardStats(r.Context())
	}

	if stats == nil {
		users, _ := s.storage.ListUsers(r.Context())
		allConfigs, _ := s.storage.ListAllClientConfigs(r.Context())
		nodes, _ := s.storage.ListNodes(r.Context())
		activeUsers := 0
		pendingUsers := 0
		for _, u := range users {
			if u.IsActive {
				activeUsers++
			} else {
				pendingUsers++
			}
		}

		activeNodes := 0
		for _, n := range nodes {
			if n.IsActive {
				activeNodes++
			}
		}

		stats = &models.DashboardStatsResponse{
			TotalUsers:            len(users),
			ActiveUsers:           activeUsers,
			PendingUsers:          pendingUsers,
			TotalKeys:             len(allConfigs),
			TotalNodes:            activeNodes,
			OnlineNodes:           activeNodes,
			SystemStatus:          "operational",
			GeneratedAt:           time.Now().UTC(),
			TotalTrafficFormatted: "0 B",
			MonthTrafficFormatted: "0 B",
		}
	}

	respCopy := *stats
	if claims == nil || claims.Role != models.RoleAdmin {
		respCopy.PendingUsers = 0
	}

	s.writeJSON(w, http.StatusOK, respCopy)
}

func (s *Server) handleGetBillingStatus(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.GetUserFromContext(r.Context())
	status, err := s.storage.GetBillingStatus(r.Context(), claims.UserID)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, status)
}

func (s *Server) handlePayDues(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.GetUserFromContext(r.Context())
	var req models.PayDuesRequest
	if !s.decodeJSON(w, r, &req) {
		return
	}

	rec, err := s.storage.SubmitBillingPayment(r.Context(), claims.UserID, req.Amount, req.Note)
	if err != nil {
		s.writeBillingError(w, err)
		return
	}

	details := fmt.Sprintf("Заявка на подтверждение взноса: период %s", rec.PeriodMonth)
	if req.Note != "" {
		details += fmt.Sprintf(" (%s)", req.Note)
	}
	s.logActivity(r, &claims.UserID, claims.Username, models.CategoryBilling, "payment_recorded", details)

	status, err := s.storage.GetBillingStatus(r.Context(), claims.UserID)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	s.writeJSON(w, http.StatusOK, status)
}

func (s *Server) writeBillingError(w http.ResponseWriter, err error) {
	code := http.StatusInternalServerError
	switch {
	case errors.Is(err, storage.ErrBillingInvalid):
		code = http.StatusBadRequest
	case errors.Is(err, storage.ErrBillingNotPending):
		code = http.StatusConflict
	case errors.Is(err, sql.ErrNoRows):
		code = http.StatusNotFound
	}
	s.writeJSON(w, code, map[string]string{"error": err.Error()})
}

func (s *Server) handleAdminReviewBilling(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		s.writeBillingError(w, storage.ErrBillingInvalid)
		return
	}
	var req struct {
		Action string `json:"action"`
	}
	if !s.decodeJSON(w, r, &req) {
		return
	}
	switch req.Action {
	case "confirm":
		err = s.storage.ConfirmBillingPayment(r.Context(), id)
	case "reject":
		err = s.storage.RejectBillingPayment(r.Context(), id)
	default:
		s.writeBillingError(w, storage.ErrBillingInvalid)
		return
	}
	if err != nil {
		s.writeBillingError(w, err)
		return
	}
	claims, _ := auth.GetUserFromContext(r.Context())
	s.logActivity(r, &claims.UserID, claims.Username, models.CategoryBilling, "payment_"+req.Action, fmt.Sprintf("Заявка на взнос #%d", id))
	s.writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleAdminRecordBilling(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UserID int64   `json:"user_id"`
		Amount float64 `json:"amount"`
		Note   string  `json:"note"`
	}
	if !s.decodeJSON(w, r, &req) {
		return
	}
	rec, err := s.storage.RecordPayment(r.Context(), req.UserID, "", req.Amount, req.Note)
	if err != nil {
		s.writeBillingError(w, err)
		return
	}
	claims, _ := auth.GetUserFromContext(r.Context())
	s.logActivity(r, &claims.UserID, claims.Username, models.CategoryBilling, "payment_recorded_admin", fmt.Sprintf("Взнос #%d за пользователя #%d", rec.ID, req.UserID))
	s.writeJSON(w, http.StatusCreated, rec)
}

func (s *Server) handleAdminBillingNodeCost(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		s.writeBillingError(w, storage.ErrBillingInvalid)
		return
	}
	var req struct {
		MonthlyCost *float64 `json:"monthly_cost"`
	}
	if !s.decodeJSON(w, r, &req) {
		return
	}
	if req.MonthlyCost == nil {
		s.writeBillingError(w, storage.ErrBillingInvalid)
		return
	}
	if err = s.storage.SetBillingNodeCost(r.Context(), id, *req.MonthlyCost); err != nil {
		s.writeBillingError(w, err)
		return
	}
	claims, _ := auth.GetUserFromContext(r.Context())
	s.logActivity(r, &claims.UserID, claims.Username, models.CategoryBilling, "node_cost_updated", fmt.Sprintf("Стоимость сервера #%d: %.2f ₽", id, *req.MonthlyCost))
	s.writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleSnoozeDues(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.GetUserFromContext(r.Context())
	var req models.SnoozeDuesRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.Days <= 0 {
		req.Days = 1
	}

	if err := s.storage.SnoozeBillingReminder(r.Context(), claims.UserID, req.Days); err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	s.logActivity(r, &claims.UserID, claims.Username, models.CategoryBilling, "reminder_snoozed", fmt.Sprintf("Напоминание о взносе отложено на %d дн.", req.Days))

	status, err := s.storage.GetBillingStatus(r.Context(), claims.UserID)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	s.writeJSON(w, http.StatusOK, status)
}

func (s *Server) handleAdminGetBilling(w http.ResponseWriter, r *http.Request) {
	summary, err := s.storage.GetAllBillingRecords(r.Context())
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, summary)
}

func (s *Server) handleGetBillingRequisites(w http.ResponseWriter, r *http.Request) {
	reqs, err := s.storage.GetBillingRequisites(r.Context())
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	s.writeJSON(w, http.StatusOK, reqs)
}

func (s *Server) handleAdminUpdateBillingRequisites(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.GetUserFromContext(r.Context())
	var req models.BillingRequisites
	if !s.decodeJSON(w, r, &req) {
		return
	}

	updated, err := s.storage.UpdateBillingRequisites(r.Context(), req)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	s.logActivity(r, &claims.UserID, claims.Username, models.CategoryAdmin, "billing_requisites_update", fmt.Sprintf("Обновлены платежные реквизиты: СБП %s (%s)", updated.SBPPhone, updated.SBPBank))

	s.writeJSON(w, http.StatusOK, updated)
}
