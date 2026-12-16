package master

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/auth"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/client"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/runner"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/storage"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/vless"
)

func (s *Server) handleListUserKeys(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.GetUserFromContext(r.Context())

	keys, err := s.storage.ListClientConfigsByUser(r.Context(), claims.UserID)
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	s.writeJSON(w, http.StatusOK, keys)
}

func (s *Server) handleCreateKey(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.GetUserFromContext(r.Context())

	var req models.CreateKeyRequest
	if !s.decodeJSON(w, r, &req) {
		return
	}
	if req.Protocol != "" && req.Protocol != "awg" && (len(req.RoutePresets) > 0 || req.RouteBlockedResources) {
		s.writeJSON(w, 400, map[string]string{"error": "Client routes are supported only for AWG"})
		return
	}
	routes, routeErr := normalizeCIDRs(req.RoutePresets)
	if routeErr != nil {
		s.writeJSON(w, 400, map[string]string{"error": routeErr.Error()})
		return
	}

	req.DeviceName = strings.TrimSpace(req.DeviceName)
	if req.DeviceName == "" {
		req.DeviceName = "device"
	}
	if utf8.RuneCountInString(req.DeviceName) > 64 {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Название устройства должно быть не длиннее 64 символов"})
		return
	}

	node, err := s.storage.GetNodeByID(r.Context(), req.NodeID)
	if err != nil || !node.IsActive {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Selected node is unavailable"})
		return
	}
	if node.IsBlocked {
		s.writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Сервер временно недоступен для новых подключений. Выберите другой сервер."})
		return
	}
	if s.healthChecker != nil {
		online, _, _, ok := s.healthChecker.GetNodeRuntimeStatus(node.ID)
		if ok && !online {
			s.writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Сервер сейчас недоступен. Выберите другой сервер или повторите позже."})
			return
		}
	}

	user, err := s.storage.GetUserByID(r.Context(), claims.UserID)
	if err != nil {
		s.writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "User not found"})
		return
	}
	if !user.IsActive {
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "Учётная запись не активирована"})
		return
	}

	if node.IsBackup && !user.IsPro && user.Role != models.RoleAdmin {
		s.writeJSON(w, http.StatusForbidden, map[string]string{
			"error": "Данный сервер является запасным и доступен только для пользователей с тарифом PRO. Обратитесь к администратору для подключения.",
		})
		return
	}

	const nameTaken = "У вас уже есть ключ с таким именем. Выберите другое имя."
	proto := strings.ToLower(strings.TrimSpace(req.Protocol))
	// Serialize issuance for the account before mutating Slave. SQLite also checks
	// the name atomically when saving it.
	lock := &s.keyCreateMu[claims.UserID%int64(len(s.keyCreateMu))]
	lock.Lock()
	defer lock.Unlock()

	taken, err := s.storage.ClientConfigNameTaken(r.Context(), claims.UserID, req.DeviceName)
	if err != nil {
		slog.Warn("key creation failed", "stage", "check_name", "node_id", node.ID)
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Не удалось проверить имя ключа"})
		return
	}
	if taken {
		s.writeJSON(w, http.StatusConflict, map[string]string{"error": nameTaken})
		return
	}

	slaveCli := client.NewSlaveClient(node.APIURL, node.APIKey)
	if proto == "vless" {
		req.PSK = false
		if !node.HasVless || node.Type != "direct" {
			s.writeJSON(w, 403, map[string]string{"error": "VLESS недоступен"})
			return
		}
	} else if proto == "hysteria2" {
		if !node.HasHysteria {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{
				"error": "Выбранный сервер не поддерживает протокол Hysteria 2",
			})
			return
		}
	} else if proto == "mieru" {
		if !node.HasMieru {
			s.writeJSON(w, http.StatusBadRequest, map[string]string{
				"error": "Выбранный сервер не поддерживает протокол Mieru",
			})
			return
		}
	} else {
		proto = "awg"
	}

	// Fail fast when the API is unreachable or only the backup route answers.
	// Mutations are never replayed to the backup (see TASK-095), so a health
	// sample via backup cannot guarantee that CreateClient will succeed.
	healthCtx, cancelHealth := context.WithTimeout(r.Context(), 5*time.Second)
	health, healthErr := slaveCli.CheckHealth(healthCtx)
	cancelHealth()
	if healthErr != nil || health == nil || (health.Status != "" && health.Status != "ok") || health.ViaBackup {
		reason := "unavailable"
		if healthErr != nil {
			reason = client.HealthFailureCategory(healthErr)
		}
		slog.Warn("key creation failed", "stage", "preflight_health", "node_id", node.ID, "protocol", proto, "reason", reason)
		s.writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "Сервер сейчас недоступен. Выберите другой сервер или повторите позже."})
		return
	}
	if proto == "vless" {
		if reason := vlessFailureReason(health, healthErr); reason != "" {
			slog.Warn("key creation failed", "stage", "protocol_health", "node_id", node.ID, "protocol", proto, "reason", reason)
			s.writeJSON(w, http.StatusServiceUnavailable, map[string]string{
				"error":  "VLESS недоступен на ноде. Выберите другой сервер или обратитесь к администратору.",
				"reason": string(reason),
			})
			return
		}
	}

	ref, err := vless.NewUUID()
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Не удалось создать идентификатор ключа"})
		return
	}
	clientName := "vless_" + ref
	if proto != "vless" {
		base := fmt.Sprintf("u%d_%s", claims.UserID, SanitizeDeviceNameForClient(req.DeviceName))
		suffix := "_" + strings.ReplaceAll(ref, "-", "")[:20]
		clientName = base[:min(len(base), runner.MaxClientNameLength-len(suffix))] + suffix
	}

	slaveResp, err := slaveCli.CreateClient(r.Context(), clientName, req.PSK, proto)
	if err != nil {
		slog.Warn("key creation failed", "stage", "slave_create", "node_id", node.ID, "protocol", proto,
			"reason", client.HealthFailureCategory(err), "upstream_status", client.ResponseStatus(err))
		s.writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Сервер не смог создать ключ"})
		return
	}

	// A successful Slave response means the profile already exists. Finish saving
	// or revoking it even if the caller disconnects.
	resultContext := context.WithoutCancel(r.Context())
	revokeNewClient := func() {
		if err := slaveCli.DeleteClient(resultContext, clientName, proto); err != nil {
			slog.Warn("key creation cleanup failed", "node_id", node.ID, "protocol", proto, "operation_id", ref)
		}
	}
	if proto == "vless" {
		if slaveResp.Protocol != "vless" || !strings.HasPrefix(slaveResp.VPNURI, "vless://") {
			revokeNewClient()
			s.writeJSON(w, 502, map[string]string{"error": "Invalid VLESS response"})
			return
		}
		slaveResp.PublicKey = ""
		w.Header().Set("Cache-Control", "no-store")
	}
	// Extract allocated IP from config
	allocIP := ""
	for _, l := range strings.Split(slaveResp.Config, "\n") {
		l = strings.TrimSpace(l)
		if strings.HasPrefix(l, "Address") {
			parts := strings.SplitN(l, "=", 2)
			if len(parts) == 2 {
				ips := strings.Split(parts[1], ",")
				if len(ips) > 0 {
					allocIP = strings.TrimSpace(strings.Split(strings.TrimSpace(ips[0]), "/")[0])
				}
			}
			break
		}
	}

	saveContext, cancelSave := context.WithTimeout(resultContext, 10*time.Second)
	keyRecord, err := s.storage.CreateClientConfig(saveContext, claims.UserID, node.ID, clientName, req.DeviceName, slaveResp.PublicKey, allocIP, proto)
	cancelSave()
	if err != nil {
		revokeNewClient()
		if errors.Is(err, storage.ErrClientConfigNameTaken) {
			s.writeJSON(w, http.StatusConflict, map[string]string{"error": nameTaken})
			return
		}
		slog.Warn("key creation failed", "stage", "save_metadata", "node_id", node.ID, "protocol", proto, "operation_id", ref)
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Не удалось сохранить ключ"})
		return
	}
	if req.RouteBlockedResources {
		if proto != "awg" {
			revokeNewClient()
			_ = s.storage.DeleteClientConfig(resultContext, keyRecord.ID)
			s.writeJSON(w, 400, map[string]string{"error": "Client routes are supported only for AWG"})
			return
		}
		if err := s.storage.UpdateClientRouteBlockedResources(resultContext, keyRecord.ID, true); err != nil {
			revokeNewClient()
			_ = s.storage.DeleteClientConfig(resultContext, keyRecord.ID)
			s.writeJSON(w, 500, map[string]string{"error": "Не удалось сохранить настройку маршрутов"})
			return
		}
		keyRecord.RouteBlockedResources = true
	} else if len(routes) > 0 {
		encoded, _ := json.Marshal(routes)
		if err := s.storage.UpdateClientConfigRoutePresets(resultContext, keyRecord.ID, string(encoded)); err != nil {
			revokeNewClient()
			_ = s.storage.DeleteClientConfig(resultContext, keyRecord.ID)
			s.writeJSON(w, 500, map[string]string{"error": "Не удалось сохранить маршруты профиля"})
			return
		}
		keyRecord.RoutePresets = string(encoded)
	}

	pskDetails := ""
	if proto == "vless" {
		pskDetails = " [VLESS+Reality]"
	}
	if req.PSK {
		pskDetails = " [PSK / Shadowrocket]"
	}
	if proto == "hysteria2" {
		pskDetails += " [Hysteria 2]"
	} else if proto == "mieru" {
		pskDetails += " [Mieru]"
	}
	s.logActivity(r, &claims.UserID, claims.Username, models.CategoryKeys, "key_create", fmt.Sprintf("Создан VPN-ключ «%s» (%s)%s на сервере «%s»", req.DeviceName, clientName, pskDetails, node.Name))

	if proto == "awg" {
		cleanConfig := runner.SanitizeAWGConfig(slaveResp.Config)
		if cleanConfig != "" {
			slaveResp.Config = cleanConfig
		}
		if req.RouteBlockedResources {
			feed, _, _, e := s.storage.GetBlockedResourceRoutes(resultContext)
			if e != nil {
				s.writeJSON(w, 503, map[string]string{"error": "Список маршрутов пока недоступен. Повторите позже."})
				return
			}
			cidrs, _ := normalizeCIDRs(strings.Split(feed, "\n"))
			slaveResp.Config = applyBlockedResourceRoutes(slaveResp.Config, cidrs)
		} else if len(routes) > 0 {
			slaveResp.Config = applyClientAllowedIPs(slaveResp.Config, routes)
		}
		if len(routes) > 0 {
			slaveResp.QRCode = ""
			slaveResp.VPNQRCode = ""
			slaveResp.VPNURI = ""
		}
	}

	s.invalidateDashboardCache()

	s.writeJSON(w, http.StatusCreated, map[string]any{
		"id":                      keyRecord.ID,
		"client_name":             clientName,
		"device_name":             keyRecord.DeviceName,
		"node_id":                 node.ID,
		"node_name":               node.Name,
		"node_type":               node.Type,
		"node_country_code":       node.CountryCode,
		"protocol":                keyRecord.Protocol,
		"route_presets":           keyRecord.RoutePresets,
		"route_blocked_resources": req.RouteBlockedResources,
		"config":                  slaveResp.Config,
		"qr_code":                 slaveResp.QRCode,
		"vpn_uri":                 slaveResp.VPNURI,
		"vpn_qr_code":             slaveResp.VPNQRCode,
		"created_at":              keyRecord.CreatedAt,
	})
}

func (s *Server) handleGetKey(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.GetUserFromContext(r.Context())
	idStr := r.PathValue("id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid key ID"})
		return
	}

	keyRecord, err := s.storage.GetClientConfigByID(r.Context(), id)
	if err != nil {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "Key not found"})
		return
	}

	// Verify ownership unless admin
	if keyRecord.UserID != claims.UserID && claims.Role != models.RoleAdmin {
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "Access denied"})
		return
	}

	node, err := s.storage.GetNodeByID(r.Context(), keyRecord.NodeID)
	if err != nil {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "Node not found"})
		return
	}

	slaveCli := client.NewSlaveClient(node.APIURL, node.APIKey)
	slaveResp, err := slaveCli.GetClient(r.Context(), keyRecord.ClientName, keyRecord.Protocol)
	if err != nil {
		s.writeJSON(w, http.StatusBadGateway, map[string]string{"error": fmt.Sprintf("Failed to retrieve config from slave: %v", err)})
		return
	}

	if keyRecord.Protocol == "vless" {
		if slaveResp.Protocol != "vless" || !strings.HasPrefix(slaveResp.VPNURI, "vless://") {
			s.writeJSON(w, 502, map[string]string{"error": "Invalid VLESS response"})
			return
		}
		w.Header().Set("Cache-Control", "no-store")
	}
	if keyRecord.Protocol == "" || keyRecord.Protocol == "awg" {
		cleanKeyConfig := runner.SanitizeAWGConfig(slaveResp.Config)
		if cleanKeyConfig != "" {
			slaveResp.Config = cleanKeyConfig
		}
		var routes []string
		_ = json.Unmarshal([]byte(keyRecord.RoutePresets), &routes)
		routes, _ = normalizeCIDRs(routes)
		if keyRecord.RouteBlockedResources {
			feed, _, _, e := s.storage.GetBlockedResourceRoutes(r.Context())
			if e != nil {
				s.writeJSON(w, 503, map[string]string{"error": "Список маршрутов пока недоступен"})
				return
			}
			cidrs, _ := normalizeCIDRs(strings.Split(feed, "\n"))
			slaveResp.Config = applyBlockedResourceRoutes(slaveResp.Config, cidrs)
		} else if keyRecord.RoutePresets != "" && keyRecord.RoutePresets != "[]" {
			slaveResp.Config = applyClientAllowedIPs(slaveResp.Config, routes)
		}
		if len(routes) > 0 {
			slaveResp.QRCode = ""
			slaveResp.VPNQRCode = ""
			slaveResp.VPNURI = ""
		}
	}

	s.logActivity(r, &claims.UserID, claims.Username, models.CategoryKeys, "key_view", fmt.Sprintf("Просмотр конфигурации / QR-кода ключа «%s» (%s)", keyRecord.DeviceName, keyRecord.ClientName))

	s.writeJSON(w, http.StatusOK, map[string]any{
		"id":                      keyRecord.ID,
		"client_name":             keyRecord.ClientName,
		"device_name":             keyRecord.DeviceName,
		"node_id":                 node.ID,
		"node_name":               node.Name,
		"node_type":               node.Type,
		"node_country_code":       node.CountryCode,
		"protocol":                keyRecord.Protocol,
		"route_presets":           keyRecord.RoutePresets,
		"route_blocked_resources": keyRecord.RouteBlockedResources,
		"config":                  slaveResp.Config,
		"qr_code":                 slaveResp.QRCode,
		"vpn_uri":                 slaveResp.VPNURI,
		"vpn_qr_code":             slaveResp.VPNQRCode,
		"created_at":              keyRecord.CreatedAt,
	})
}

func (s *Server) handleUpdateKeyRoutes(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.GetUserFromContext(r.Context())
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		s.writeJSON(w, 400, map[string]string{"error": "Invalid key ID"})
		return
	}
	key, err := s.storage.GetClientConfigByID(r.Context(), id)
	if err != nil {
		s.writeJSON(w, 404, map[string]string{"error": "Key not found"})
		return
	}
	if key.UserID != claims.UserID && claims.Role != models.RoleAdmin {
		s.writeJSON(w, 403, map[string]string{"error": "Access denied"})
		return
	}
	if key.Protocol != "" && key.Protocol != "awg" {
		s.writeJSON(w, 400, map[string]string{"error": "Client routes are supported only for AWG"})
		return
	}
	var req models.UpdateKeyRoutesRequest
	if !s.decodeJSON(w, r, &req) {
		return
	}
	if req.RouteBlockedResources {
		if _, _, _, e := s.storage.GetBlockedResourceRoutes(r.Context()); e != nil {
			s.writeJSON(w, 503, map[string]string{"error": "Список маршрутов пока недоступен"})
			return
		}
	}
	if err = s.storage.UpdateClientRouteBlockedResources(r.Context(), id, req.RouteBlockedResources); err != nil {
		s.writeJSON(w, 500, map[string]string{"error": "Failed to save client routes"})
		return
	}
	s.writeJSON(w, 200, map[string]any{"success": true, "route_blocked_resources": req.RouteBlockedResources})
}

func (s *Server) handleDeleteKey(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.GetUserFromContext(r.Context())
	idStr := r.PathValue("id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid key ID"})
		return
	}

	keyRecord, err := s.storage.GetClientConfigByID(r.Context(), id)
	if err != nil {
		s.writeJSON(w, http.StatusNotFound, map[string]string{"error": "Key not found"})
		return
	}

	if keyRecord.UserID != claims.UserID && claims.Role != models.RoleAdmin {
		s.writeJSON(w, http.StatusForbidden, map[string]string{"error": "Access denied"})
		return
	}

	// Delete from Slave. A failed revoke must never remove the local record:
	// otherwise the user sees a deleted key while the profile is still active.
	force := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("force")), "true") && claims.Role == models.RoleAdmin

	var revokeErr error
	node, nodeErr := s.storage.GetNodeByID(r.Context(), keyRecord.NodeID)
	if nodeErr != nil {
		revokeErr = fmt.Errorf("node lookup failed: %w", nodeErr)
	} else {
		slaveCli := client.NewSlaveClient(node.APIURL, node.APIKey)
		revokeErr = slaveCli.DeleteClient(r.Context(), keyRecord.ClientName, keyRecord.Protocol)
	}

	if revokeErr != nil && !force {
		slog.Warn("key revoke failed", "key_id", id, "node_id", keyRecord.NodeID, "protocol", keyRecord.Protocol, "error", revokeErr)
		s.writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Не удалось отозвать ключ на сервере. Повторите позже."})
		return
	}
	if revokeErr != nil {
		slog.Warn("key force delete without remote revoke", "key_id", id, "node_id", keyRecord.NodeID, "protocol", keyRecord.Protocol, "error", revokeErr)
	}

	if err := s.storage.DeleteClientConfig(r.Context(), id); err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	message := "Key successfully deleted"
	if force && revokeErr != nil {
		s.logActivity(r, &claims.UserID, claims.Username, models.CategoryKeys, "key_force_delete", fmt.Sprintf("Принудительно удалена локальная запись ключа «%s» (%s); профиль на сервере мог остаться", keyRecord.DeviceName, keyRecord.ClientName))
		message = "Локальная запись удалена. Профиль на сервере мог остаться."
	} else {
		s.logActivity(r, &claims.UserID, claims.Username, models.CategoryKeys, "key_delete", fmt.Sprintf("Отозван и удален VPN-ключ «%s» (%s)", keyRecord.DeviceName, keyRecord.ClientName))
	}

	s.invalidateDashboardCache()

	s.writeJSON(w, http.StatusOK, models.GenericSuccessResponse{
		Success: true,
		Message: message,
	})
}

func (s *Server) handleAdminListAllKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := s.storage.ListAllClientConfigs(r.Context())
	if err != nil {
		s.writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}

	// Filter all matching keys before pagination.
	activity := r.URL.Query().Get("activity")
	switch activity {
	case "", "all", "online", "active_week", "zombies", "never":
	default:
		s.writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid activity filter"})
		return
	}
	now := time.Now().Unix()
	search := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("search")))
	nodeIDStr := strings.TrimSpace(r.URL.Query().Get("node_id"))
	var filterNodeID int64
	if nodeIDStr != "" {
		filterNodeID, _ = strconv.ParseInt(nodeIDStr, 10, 64)
	}

	var filtered []models.ClientConfig
	for _, k := range keys {
		if !matchesKeyActivity(k.LastHandshakeEpoch, activity, now) {
			continue
		}
		if filterNodeID > 0 && k.NodeID != filterNodeID {
			continue
		}
		if search != "" {
			matchDevice := strings.Contains(strings.ToLower(k.DeviceName), search)
			matchClient := strings.Contains(strings.ToLower(k.ClientName), search)
			matchNode := strings.Contains(strings.ToLower(k.NodeName), search)
			matchUser := strings.Contains(strings.ToLower(k.Username), search)
			if !matchDevice && !matchClient && !matchNode && !matchUser {
				continue
			}
		}
		filtered = append(filtered, k)
	}

	// Guarantee reverse sort by ID (newest keys first)
	sort.SliceStable(filtered, func(i, j int) bool {
		return filtered[i].ID > filtered[j].ID
	})

	// Pagination
	page := 1
	limit := 10
	if pStr := r.URL.Query().Get("page"); pStr != "" {
		if p, pErr := strconv.Atoi(pStr); pErr == nil && p > 0 {
			page = p
		}
	}
	if lStr := r.URL.Query().Get("limit"); lStr != "" {
		if l, lErr := strconv.Atoi(lStr); lErr == nil && l > 0 {
			limit = l
		}
	}

	totalCount := len(filtered)
	totalPages := (totalCount + limit - 1) / limit
	if totalPages == 0 {
		totalPages = 1
	}

	startIndex := (page - 1) * limit
	var pagedKeys []models.ClientConfig
	if startIndex < totalCount {
		endIndex := startIndex + limit
		if endIndex > totalCount {
			endIndex = totalCount
		}
		pagedKeys = filtered[startIndex:endIndex]
	} else {
		pagedKeys = []models.ClientConfig{}
	}

	s.writeJSON(w, http.StatusOK, models.PaginatedKeysResponse{
		Keys:       pagedKeys,
		TotalCount: totalCount,
		Page:       page,
		Limit:      limit,
		TotalPages: totalPages,
	})
}

// matchesKeyActivity uses the persisted handshake timestamp, independent of display text.
func matchesKeyActivity(epoch int64, activity string, now int64) bool {
	switch activity {
	case "online":
		return epoch > 0 && epoch > now-15*60
	case "active_week":
		return epoch > 0 && epoch >= now-7*24*60*60
	case "zombies":
		return epoch <= 0 || epoch < now-30*24*60*60
	case "never":
		return epoch <= 0
	default:
		return true
	}
}
