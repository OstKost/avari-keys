package monitor

import (
	"context"
	"fmt"
	"log"
	"sync"
	"time"

	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/client"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/models"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/netprobe"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/storage"
	"github.com/OstKost/avari-keys-mvp/apps/backend/internal/telegram"
)

type rawCounters struct {
	rx int64
	tx int64
}

type frozenAlertState struct {
	alerted   bool      // Currently notified as frozen
	lastAlert time.Time // When the alert was sent
}

// HealthChecker periodically verifies node availability, collects telemetry deltas, and updates in-memory metrics.
type HealthChecker struct {
	storage          *storage.Storage
	bot              *telegram.Bot
	interval         time.Duration
	nodeTimeout      time.Duration
	failureThreshold int
	fastRetryDelay   time.Duration
	unblockInterval  time.Duration
	logActivity      func(category models.AuditLogCategory, action string, details string)

	serverStatuses  map[int64]models.StatusDetail
	apiStatuses     map[int64]models.SlaveAPIStatus
	networkProbes   map[int64][]models.NetworkProbe
	nodeStates      map[int64]bool         // nodeID -> isOnline
	nodeLatencies   map[int64]int64        // nodeID -> latencyMs
	nodeFailures    map[int64]int          // nodeID -> consecutive failure count
	prevPeerRaw     map[string]rawCounters // "nodeID:pubkey/name" -> raw counters
	prevNodeRaw     map[int64]rawCounters  // nodeID -> raw counters
	cachedDashboard *models.DashboardStatsResponse

	failoverFailures map[int64]int               // nodeID -> consecutive egress failure count
	failoverCooldown map[int64]time.Time         // nodeID -> cooldown expiration
	frozenAlerts     map[string]frozenAlertState // "nodeID:iface" -> alert state

	mu          sync.RWMutex
	alertMu     sync.Mutex
	alerts      map[string]func()
	alertWorker bool
	running     bool
	telemetryMu sync.Mutex
	pollScanMu  sync.Mutex
	pollMu      sync.Mutex
	unblockMu   sync.Mutex
	polling     map[int64]bool
	stopChan    chan struct{}
	wg          sync.WaitGroup
}

// Config for HealthChecker.
type Config struct {
	Storage          *storage.Storage
	Bot              *telegram.Bot
	Interval         time.Duration
	Timeout          time.Duration
	FailureThreshold int
	FastRetryDelay   time.Duration
	UnblockInterval  time.Duration
	LogActivity      func(category models.AuditLogCategory, action string, details string)
}

// NewHealthChecker creates a new background node monitor and telemetry collector.
func NewHealthChecker(cfg Config) *HealthChecker {
	interval := cfg.Interval
	if interval <= 0 {
		interval = 180 * time.Second
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	failThreshold := cfg.FailureThreshold
	if failThreshold <= 0 {
		failThreshold = 2
	}
	fastRetry := cfg.FastRetryDelay
	if fastRetry <= 0 {
		fastRetry = 15 * time.Second
	}
	unblockInterval := cfg.UnblockInterval
	if unblockInterval <= 0 {
		unblockInterval = 15 * time.Minute
	}

	return &HealthChecker{
		storage:          cfg.Storage,
		bot:              cfg.Bot,
		interval:         interval,
		nodeTimeout:      timeout,
		failureThreshold: failThreshold,
		fastRetryDelay:   fastRetry,
		unblockInterval:  unblockInterval,
		logActivity:      cfg.LogActivity,
		nodeStates:       make(map[int64]bool),
		serverStatuses:   make(map[int64]models.StatusDetail),
		apiStatuses:      make(map[int64]models.SlaveAPIStatus),
		networkProbes:    make(map[int64][]models.NetworkProbe),
		nodeLatencies:    make(map[int64]int64),
		nodeFailures:     make(map[int64]int),
		prevPeerRaw:      make(map[string]rawCounters),
		prevNodeRaw:      make(map[int64]rawCounters),
		failoverFailures: make(map[int64]int),
		failoverCooldown: make(map[int64]time.Time),
		frozenAlerts:     make(map[string]frozenAlertState),
		stopChan:         make(chan struct{}),
		polling:          make(map[int64]bool),
	}
}

// Start runs the background monitoring loop.
func (h *HealthChecker) Start(ctx context.Context) {
	h.mu.Lock()
	h.running = true
	h.mu.Unlock()
	h.wg.Add(1)
	go h.run(ctx)
	log.Printf("[MONITOR] HealthChecker & Telemetry Collector started (interval: %v, timeout: %v)", h.interval, h.nodeTimeout)
}

// Stop stops the HealthChecker.
func (h *HealthChecker) Stop() {
	close(h.stopChan)
	h.wg.Wait()
	h.mu.Lock()
	h.running = false
	h.mu.Unlock()
	log.Println("[MONITOR] HealthChecker stopped")
}

func (h *HealthChecker) run(ctx context.Context) {
	defer h.wg.Done()
	defer func() { h.mu.Lock(); h.running = false; h.mu.Unlock() }()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	// Initial check on startup after short delay
	select {
	case <-time.After(1 * time.Second):
		h.startPoll(ctx, true)
		h.startTelemetry(ctx)
	case <-h.stopChan:
		return
	case <-ctx.Done():
		return
	}

	ticker := time.NewTicker(h.interval)
	defer ticker.Stop()

	// Periodic unblock check for blocked servers (every 15 minutes by default)
	unblockTicker := time.NewTicker(h.unblockInterval)
	defer unblockTicker.Stop()

	// Periodic billing reminder check (every 12 hours)
	billingTicker := time.NewTicker(12 * time.Hour)
	defer billingTicker.Stop()

	for {
		select {
		case <-h.stopChan:
			return
		case <-ctx.Done():
			return
		case <-ticker.C:
			h.startPoll(ctx, false)
			h.startTelemetry(ctx)
		case <-unblockTicker.C:
			if h.unblockMu.TryLock() {
				h.wg.Add(1)
				go func() { defer h.wg.Done(); defer h.unblockMu.Unlock(); h.ProbeBlockedNodes(ctx) }()
			}
		case <-billingTicker.C:
			if h.bot != nil {
				h.enqueueAlert("billing", func() { _ = h.bot.BroadcastBillingReminders(ctx) })
			}
		}
	}
}

// CollectTelemetry manually triggers an immediate telemetry collection cycle.
func (h *HealthChecker) CollectTelemetry(ctx context.Context) {
	h.telemetryMu.Lock()
	defer h.telemetryMu.Unlock()
	h.mu.RLock()
	publish := !h.running
	h.mu.RUnlock()
	h.collectTelemetryAndHealth(ctx, false, publish)
}

// startTelemetry skips overlapping collections so counters are processed in order.
func (h *HealthChecker) startTelemetry(ctx context.Context) {
	if !h.telemetryMu.TryLock() {
		return
	}
	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		defer h.telemetryMu.Unlock()
		h.collectTelemetryAndHealth(ctx, false, false)
	}()
}

// startPoll starts independent per-node checks, without waiting for any node.
func (h *HealthChecker) startPoll(ctx context.Context, initial bool) {
	if !h.pollScanMu.TryLock() {
		return
	}
	h.wg.Add(1)
	go func() {
		defer h.wg.Done()
		defer h.pollScanMu.Unlock()
		if h.storage == nil {
			return
		}
		nodes, err := h.storage.ListNodes(ctx)
		if err != nil {
			return
		}
		for _, n := range nodes {
			if !n.IsActive {
				continue
			}
			if n.IsBlocked {
				h.publishHealth(n, false, 0, nil, nil, initial)
				continue
			}
			h.pollMu.Lock()
			if h.polling[n.ID] {
				h.pollMu.Unlock()
				continue
			}
			h.polling[n.ID] = true
			h.pollMu.Unlock()
			h.wg.Add(1)
			go func(n models.Node) {
				defer h.wg.Done()
				defer func() { h.pollMu.Lock(); delete(h.polling, n.ID); h.pollMu.Unlock() }()
				probeCtx, cancel := context.WithTimeout(ctx, h.nodeTimeout)
				start := time.Now()
				health, err := client.NewSlaveClient(n.APIURL, n.APIKey).CheckHealth(probeCtx)
				latency := time.Since(start).Milliseconds()
				cancel()
				if ctx.Err() != nil {
					return
				}
				h.publishHealth(n, err == nil && health != nil && health.Status == "ok", latency, health, err, initial)
			}(n)
		}
	}()
}

func (h *HealthChecker) collectTelemetryAndHealth(ctx context.Context, isInitial, publish bool) {
	if h.storage == nil {
		return
	}

	nodes, err := h.storage.ListNodes(ctx)
	if err != nil {
		log.Printf("[MONITOR] Failed to list nodes: %v", err)
		return
	}

	allConfigs, err := h.storage.ListAllClientConfigs(ctx)
	if err != nil {
		allConfigs = []models.ClientConfig{}
	}

	// Index configs by "nodeID:pubkey" and "nodeID:clientName"
	configByPubKey := make(map[string]models.ClientConfig)
	configByName := make(map[string]models.ClientConfig)
	for _, cfg := range allConfigs {
		if cfg.Protocol == "vless" {
			continue
		}
		if cfg.PublicKey != "" {
			configByPubKey[fmt.Sprintf("%d:%s", cfg.NodeID, cfg.PublicKey)] = cfg
		}
		if cfg.ClientName != "" {
			configByName[fmt.Sprintf("%d:%s", cfg.NodeID, cfg.ClientName)] = cfg
		}
	}

	var wg sync.WaitGroup
	type nodeResult struct {
		activeEgress  string
		node          models.Node
		online        bool
		latencyMs     int64
		stats         *models.StatsSummaryResponse
		currentOnline bool
	}

	resultsChan := make(chan nodeResult, len(nodes))

	for _, node := range nodes {
		if !node.IsActive {
			continue
		}

		if node.IsBlocked {
			if publish {
				h.publishHealth(node, false, 0, nil, nil, isInitial)
			}
			resultsChan <- nodeResult{
				node:      node,
				online:    false,
				latencyMs: 0,
			}
			continue
		}

		wg.Add(1)
		go func(n models.Node) {
			defer wg.Done()

			slaveCli := client.NewSlaveClient(n.APIURL, n.APIKey)

			// One budget covers the primary and optional backup route.
			pingCtx, cancel := context.WithTimeout(ctx, h.nodeTimeout)
			start := time.Now()
			health, hErr := slaveCli.CheckHealth(pingCtx)
			latency := time.Since(start).Milliseconds()
			cancel()
			isOnline := hErr == nil && health != nil && health.Status == "ok"
			var currentOnline bool
			if publish {
				currentOnline = h.publishHealth(n, isOnline, latency, health, hErr, isInitial)
			} else {
				h.mu.RLock()
				currentOnline = h.nodeStates[n.ID]
				h.mu.RUnlock()
			}

			var statsResp *models.StatsSummaryResponse
			if isOnline {
				statsCtx, statsCancel := context.WithTimeout(ctx, h.nodeTimeout)
				statsResp, _ = slaveCli.GetStats(statsCtx)
				statsCancel()
			}

			activeEgress := ""
			if isOnline && n.Type == "cascade" {
				egressCtx, cancel := context.WithTimeout(ctx, h.nodeTimeout)
				status, err := slaveCli.GetCascadeEgress(egressCtx)
				cancel()
				if err == nil && status != nil {
					var activeTarget *models.EgressTarget
					for i := range status.Targets {
						if status.Targets[i].Interface == status.ActiveInterface {
							activeTarget = &status.Targets[i]
							activeEgress = status.Targets[i].Label
							if activeEgress == "" {
								activeEgress = status.Targets[i].Node
							}
							break
						}
					}

					// Check for frozen WireGuard egress sessions and alert admin
					for _, target := range status.Targets {
						alertKey := fmt.Sprintf("%d:%s", n.ID, target.Interface)
						isActive := target.Interface == status.ActiveInterface
						if target.IsFrozen {
							h.mu.Lock()
							state := h.frozenAlerts[alertKey]
							// Anti-flapping:
							// If not currently alerted: wait at least 15m since last alert before alerting again.
							// If already alerted: send a reminder every 2h.
							cooldown := 2 * time.Hour
							if !state.alerted {
								cooldown = 15 * time.Minute
							}
							shouldAlert := (!state.alerted && (state.lastAlert.IsZero() || time.Since(state.lastAlert) > cooldown)) ||
								(state.alerted && time.Since(state.lastAlert) > cooldown)
							if shouldAlert {
								h.frozenAlerts[alertKey] = frozenAlertState{
									alerted:   true,
									lastAlert: time.Now(),
								}
							}
							h.mu.Unlock()

							if shouldAlert {
								log.Printf("[MONITOR] ❄️ Cascade egress %s (%s) on node #%d is frozen (handshake age: %ds, active=%v). Alerting admin.",
									target.Interface, target.Label, n.ID, target.HandshakeAgeSec, isActive)
								if h.logActivity != nil {
									roleStr := "резервный"
									if isActive {
										roleStr = "активный"
									}
									h.logActivity(models.CategorySystem, "cascade_egress_frozen",
										fmt.Sprintf("Зависла сессия шлюза выхода %s (%s, %s) на узле «%s» (#%d)",
											target.Interface, target.Label, roleStr, n.Name, n.ID))
								}
								if h.bot != nil {
									h.enqueueAlert(fmt.Sprintf("frozen:%d:%s", n.ID, target.Interface), func() { h.bot.NotifyCascadeEgressFrozen(n, target, isActive) })
								}
							}
						} else {
							h.mu.Lock()
							state, exists := h.frozenAlerts[alertKey]
							shouldNotifyRecover := exists && state.alerted
							if shouldNotifyRecover {
								// Mark as recovered, keep lastAlert for anti-flapping debounce
								h.frozenAlerts[alertKey] = frozenAlertState{
									alerted:   false,
									lastAlert: state.lastAlert,
								}
							}
							h.mu.Unlock()

							if shouldNotifyRecover {
								log.Printf("[MONITOR] ✅ Cascade egress %s (%s) on node #%d recovered (active=%v). Alerting admin.",
									target.Interface, target.Label, n.ID, isActive)
								if h.logActivity != nil {
									roleStr := "резервный"
									if isActive {
										roleStr = "активный"
									}
									h.logActivity(models.CategorySystem, "cascade_egress_recovered",
										fmt.Sprintf("Шлюз выхода %s (%s, %s) на узле «%s» (#%d) восстановил работу",
											target.Interface, target.Label, roleStr, n.Name, n.ID))
								}
								if h.bot != nil {
									h.enqueueAlert(fmt.Sprintf("frozen:%d:%s", n.ID, target.Interface), func() { h.bot.NotifyCascadeEgressRecovered(n, target, isActive) })
								}
							}
						}
					}

					// Auto-Failover & Watchdog for cascade nodes
					if n.AutoFailoverEnabled {
						if activeTarget != nil && (!activeTarget.Available || activeTarget.IsFrozen) {
							h.mu.Lock()
							h.failoverFailures[n.ID]++
							fails := h.failoverFailures[n.ID]
							cooldownUntil, hasCooldown := h.failoverCooldown[n.ID]
							inCooldown := hasCooldown && time.Now().Before(cooldownUntil)
							h.mu.Unlock()

							reason := activeTarget.Reason
							if activeTarget.IsFrozen {
								reason = fmt.Sprintf("WireGuard frozen: %s", activeTarget.Recommendation)
							}

							log.Printf("[MONITOR] ⚠️ Cascade egress %s on node #%d (%s) is down/frozen: %s (consecutive fails: %d/2, in_cooldown: %v)",
								status.ActiveInterface, n.ID, n.Name, reason, fails, inCooldown)

							// Watchdog auto-restart attempt on first frozen detection
							if fails == 1 && activeTarget.IsFrozen && !inCooldown {
								log.Printf("[MONITOR] 🔄 Watchdog attempting auto-restart of frozen egress %s on node #%d", activeTarget.Interface, n.ID)
								_ = slaveCli.RestartCascadeEgress(ctx, activeTarget.Interface)
							}

							// Fast Confirmation Retry:
							// When initial failure occurs (fails == 1) and not in cooldown,
							// don't wait for the next 3-minute ticker! Trigger a fast confirmation check in 15 seconds.
							if fails == 1 && !inCooldown {
								go func(nid int64) {
									select {
									case <-time.After(h.fastRetryDelay):
										h.CollectTelemetry(ctx)
									case <-h.stopChan:
									case <-ctx.Done():
									}
								}(n.ID)
							}

							if fails >= 2 && !inCooldown {
								// Find the best healthy target
								var candidate *models.EgressTarget

								// 1. Check configured FailoverPriority
								if len(n.FailoverPriority) > 0 {
									for _, prefIf := range n.FailoverPriority {
										if prefIf == status.ActiveInterface {
											continue
										}
										for i := range status.Targets {
											if status.Targets[i].Interface == prefIf && status.Targets[i].Available {
												candidate = &status.Targets[i]
												break
											}
										}
										if candidate != nil {
											break
										}
									}
								}

								// 2. Fallback to any other available target
								if candidate == nil {
									for i := range status.Targets {
										if status.Targets[i].Interface != status.ActiveInterface && status.Targets[i].Available {
											candidate = &status.Targets[i]
											break
										}
									}
								}

								if candidate != nil {
									log.Printf("[MONITOR] 🔄 Auto-Failover switching egress on node #%d (%s): %s -> %s",
										n.ID, n.Name, status.ActiveInterface, candidate.Interface)

									switchCtx, switchCancel := context.WithTimeout(ctx, 45*time.Second)
									swErr := slaveCli.SwitchCascadeEgress(switchCtx, candidate.Interface)
									switchCancel()

									if swErr != nil {
										log.Printf("[MONITOR] ❌ Auto-failover failed for node #%d: %v", n.ID, swErr)
									} else {
										h.mu.Lock()
										h.failoverFailures[n.ID] = 0
										h.failoverCooldown[n.ID] = time.Now().Add(5 * time.Minute)
										h.mu.Unlock()

										oldLabel := activeTarget.Label
										if oldLabel == "" {
											oldLabel = activeTarget.Node
										}
										newLabel := candidate.Label
										if newLabel == "" {
											newLabel = candidate.Node
										}

										activeEgress = newLabel

										log.Printf("[MONITOR] ✅ Auto-failover SUCCESS on node #%d: %s (%s) -> %s (%s)",
											n.ID, oldLabel, status.ActiveInterface, newLabel, candidate.Interface)

										if h.logActivity != nil {
											h.logActivity(models.CategoryAdmin, "admin_cascade_auto_failover",
												fmt.Sprintf("Автопереключение каскада «%s» (#%d): %s (%s) -> %s (%s). Причина сбоя: %s",
													n.Name, n.ID, oldLabel, status.ActiveInterface, newLabel, candidate.Interface, activeTarget.Reason))
										}

										if h.bot != nil {
											from, to, reason := status.ActiveInterface, candidate.Interface, activeTarget.Reason
											h.enqueueAlert(fmt.Sprintf("failover:%d", n.ID), func() { h.bot.NotifyCascadeFailover(n, from, to, oldLabel, newLabel, reason) })
										}
									}
								} else {
									log.Printf("[MONITOR] ⚠️ Auto-failover for node #%d: no healthy candidate available among %d targets",
										n.ID, len(status.Targets))
								}
							}
						} else if activeTarget != nil && activeTarget.Available {
							h.mu.Lock()
							h.failoverFailures[n.ID] = 0
							h.mu.Unlock()
						}
					}
				}
			}
			resultsChan <- nodeResult{
				activeEgress:  activeEgress,
				node:          n,
				online:        isOnline,
				latencyMs:     latency,
				stats:         statsResp,
				currentOnline: currentOnline,
			}
		}(node)
	}

	go func() {
		wg.Wait()
		close(resultsChan)
	}()

	// Process results & compute telemetry deltas
	onlineNodesCount := 0
	var totalLatencySum int64
	var latencyCount int64

	nodeDashboardList := []models.NodeDashboardInfo{}
	var totalNetworkTrafficBytes int64
	var monthNetworkTrafficBytes int64
	var cascadeTrafficBytes int64
	var directTrafficBytes int64
	activeDevicesOnline := 0

	monthStr := time.Now().UTC().Format("2006-01")
	nodeMonthMap, _ := h.storage.GetNodeMonthTrafficMap(ctx, monthStr)

	for res := range resultsChan {
		n := res.node
		isOnline := res.online
		latency := res.latencyMs

		if res.currentOnline {
			onlineNodesCount++
			totalLatencySum += latency
			latencyCount++
		}

		// Telemetry Delta Processing
		var nodePeerCount int
		var nodeTrafficTotal int64

		if res.stats != nil {
			nodePeerCount = len(res.stats.Peers)

			// 1. Process peers
			for _, peer := range res.stats.Peers {
				peerKey := peer.PublicKey
				if peerKey == "" {
					peerKey = peer.ClientName
				}
				mapKey := fmt.Sprintf("%d:%s", n.ID, peerKey)

				currRx := peer.RxBytes
				currTx := peer.TxBytes

				h.mu.Lock()
				prev, hasPrev := h.prevPeerRaw[mapKey]
				var rxDelta, txDelta int64
				if hasPrev {
					if currRx >= prev.rx {
						rxDelta = currRx - prev.rx
					} else {
						// Reset after reboot / service reload
						rxDelta = currRx
					}
					if currTx >= prev.tx {
						txDelta = currTx - prev.tx
					} else {
						txDelta = currTx
					}
				}
				h.prevPeerRaw[mapKey] = rawCounters{rx: currRx, tx: currTx}
				h.mu.Unlock()

				// Find matching config in DB
				var matchedCfg *models.ClientConfig
				if peer.PublicKey != "" {
					if cfg, ok := configByPubKey[fmt.Sprintf("%d:%s", n.ID, peer.PublicKey)]; ok {
						matchedCfg = &cfg
					}
				}
				if matchedCfg == nil && peer.ClientName != "" {
					if cfg, ok := configByName[fmt.Sprintf("%d:%s", n.ID, peer.ClientName)]; ok {
						matchedCfg = &cfg
					}
				}

				if matchedCfg != nil {
					// Update telemetry in SQLite
					_ = h.storage.RecordPeerTelemetry(ctx, matchedCfg.ID, rxDelta, txDelta, peer.LastHandshakeEpoch, peer.IsOnline)

					// Auto-fill missing PublicKey or IP
					if matchedCfg.PublicKey == "" && peer.PublicKey != "" {
						_ = h.storage.UpdateClientConfigPublicKey(ctx, matchedCfg.ID, peer.PublicKey, peer.AllowedIPs)
					}
				}

				if peer.IsOnline || (peer.LastHandshakeEpoch > 0 && (time.Now().Unix()-peer.LastHandshakeEpoch) <= 180) {
					activeDevicesOnline++
				}
			}

			// 2. Process node aggregate traffic
			currNodeRx := res.stats.TotalRx
			currNodeTx := res.stats.TotalTx
			h.mu.Lock()
			prevNode, hasNodePrev := h.prevNodeRaw[n.ID]
			var nodeRxDelta, nodeTxDelta int64
			if hasNodePrev {
				if currNodeRx >= prevNode.rx {
					nodeRxDelta = currNodeRx - prevNode.rx
				} else {
					nodeRxDelta = currNodeRx
				}
				if currNodeTx >= prevNode.tx {
					nodeTxDelta = currNodeTx - prevNode.tx
				} else {
					nodeTxDelta = currNodeTx
				}
			}
			h.prevNodeRaw[n.ID] = rawCounters{rx: currNodeRx, tx: currNodeTx}
			h.mu.Unlock()

			if nodeRxDelta > 0 || nodeTxDelta > 0 {
				_ = h.storage.RecordNodeTelemetry(ctx, n.ID, nodeRxDelta, nodeTxDelta)
			}

			nodeTrafficTotal = currNodeRx + currNodeTx
			if nodeTrafficTotal == 0 && (res.stats.TotalRx+res.stats.TotalTx > 0) {
				nodeTrafficTotal = res.stats.TotalRx + res.stats.TotalTx
			}
		}

		if mBytes, ok := nodeMonthMap[n.ID]; ok && mBytes > 0 {
			monthNetworkTrafficBytes += mBytes
		} else {
			monthNetworkTrafficBytes += nodeTrafficTotal
		}
		totalNetworkTrafficBytes += nodeTrafficTotal

		if n.Type == "cascade" {
			cascadeTrafficBytes += nodeTrafficTotal
		} else {
			directTrafficBytes += nodeTrafficTotal
		}

		nodeDashboardList = append(nodeDashboardList, models.NodeDashboardInfo{
			ActiveEgress:          res.activeEgress,
			ID:                    n.ID,
			Name:                  n.Name,
			Type:                  n.Type,
			CountryCode:           n.CountryCode,
			IsBackup:              n.IsBackup,
			IsBlocked:             n.IsBlocked,
			Online:                isOnline,
			LatencyMs:             latency,
			PeerCount:             nodePeerCount,
			TotalTrafficFormatted: formatBytes(nodeTrafficTotal),
		})
	}

	h.refreshPublicNetwork(ctx, nodes)

	var avgLatencyMs int64
	if latencyCount > 0 {
		avgLatencyMs = totalLatencySum / latencyCount
	}

	// Calculate topology breakdown
	cascadePct := 50
	directPct := 50
	combinedTraffic := cascadeTrafficBytes + directTrafficBytes
	if combinedTraffic > 0 {
		cascadePct = int((cascadeTrafficBytes * 100) / combinedTraffic)
		directPct = 100 - cascadePct
	}

	// System health status
	systemStatus := "operational"
	if len(nodes) > 0 {
		if onlineNodesCount == 0 {
			systemStatus = "degraded"
		} else if onlineNodesCount < len(nodes) {
			systemStatus = "degraded"
		}
	}

	// User count stats
	users, _ := h.storage.ListUsers(ctx)
	totalUsers := len(users)
	activeUsers := 0
	pendingUsers := 0
	for _, u := range users {
		if u.IsActive {
			activeUsers++
		} else {
			pendingUsers++
		}
	}

	// Total keys
	totalKeys := len(allConfigs)

	newDashboard := &models.DashboardStatsResponse{
		TotalUsers:            totalUsers,
		ActiveUsers:           activeUsers,
		PendingUsers:          pendingUsers,
		TotalKeys:             totalKeys,
		ActiveDevicesOnline:   activeDevicesOnline,
		TotalTrafficBytes:     totalNetworkTrafficBytes,
		MonthTrafficBytes:     monthNetworkTrafficBytes,
		TotalTrafficFormatted: formatBytes(totalNetworkTrafficBytes),
		MonthTrafficFormatted: formatBytes(monthNetworkTrafficBytes),
		TotalNodes:            len(nodes),
		OnlineNodes:           onlineNodesCount,
		AvgLatencyMs:          avgLatencyMs,
		SystemStatus:          systemStatus,
		TopologyBreakdown: models.TopologyTrafficBreakdown{
			CascadeTrafficBytes:     cascadeTrafficBytes,
			DirectTrafficBytes:      directTrafficBytes,
			CascadeTrafficFormatted: formatBytes(cascadeTrafficBytes),
			DirectTrafficFormatted:  formatBytes(directTrafficBytes),
			CascadePercentage:       cascadePct,
			DirectPercentage:        directPct,
		},
		Nodes:       nodeDashboardList,
		GeneratedAt: time.Now().UTC(),
	}

	h.mu.Lock()
	h.cachedDashboard = newDashboard
	h.mu.Unlock()
}

// GetLatestDashboardStats returns the latest telemetry snapshot (cached or generated).
// publishHealth updates the API status before telemetry or diagnostics can block.
func (h *HealthChecker) publishHealth(n models.Node, online bool, latency int64, health *models.HealthResponse, probeErr error, initial bool) bool {
	status := models.StatusDetail{State: "green", CheckedAt: time.Now().UTC()}
	if n.IsBlocked {
		status.State, status.Reason = "blocked", n.BlockedReason
		if status.Reason == "" {
			status.Reason = "Прямой доступ к узлу заблокирован из РФ"
		}
	} else if !online {
		status.State, status.Reason = "red", "API ноды недоступен; работа сервера не подтверждена"
	} else if health != nil && (!health.AWGAvailable || (n.HasHysteria && !health.HysteriaAvailable) || (n.HasMieru && !health.MieruAvailable) || (n.HasVless && !health.VlessAvailable)) {
		status.State, status.Reason = "yellow", "API отвечает, но настроенная VPN-служба недоступна"
	}
	h.mu.Lock()
	h.serverStatuses[n.ID] = status
	h.apiStatuses[n.ID] = makeAPIStatus(n.IsBlocked, online, health, probeErr)
	wasOnline, existed := h.nodeStates[n.ID]
	current, down, recovered := false, false, false
	switch {
	case n.IsBlocked:
		h.nodeStates[n.ID], h.nodeLatencies[n.ID], h.nodeFailures[n.ID] = false, 0, 0
	case online:
		h.nodeStates[n.ID], h.nodeLatencies[n.ID], h.nodeFailures[n.ID] = true, latency, 0
		current, recovered = true, existed && !wasOnline
	default:
		h.nodeFailures[n.ID]++
		h.nodeLatencies[n.ID] = 0
		if h.nodeFailures[n.ID] >= h.failureThreshold {
			h.nodeStates[n.ID] = false
			down = (existed && wasOnline) || (!existed && !initial)
		} else if existed {
			current = wasOnline
		} else {
			h.nodeStates[n.ID] = false
		}
	}
	h.mu.Unlock()
	// Use a fixed message: network errors may contain URLs or credentials.
	if down {
		reason := "API ноды недоступен"
		log.Printf("[MONITOR] Node DOWN: #%d %s", n.ID, n.Name)
		if h.logActivity != nil {
			h.logActivity(models.CategorySystem, "node_down", fmt.Sprintf("Сервер «%s» (#%d) стал недоступен: %s", n.Name, n.ID, reason))
		}
		if h.bot != nil && h.bot.IsEnabled() {
			h.enqueueAlert(fmt.Sprintf("node:%d", n.ID), func() { h.bot.NotifyNodeDown(n, reason) })
		}
	} else if recovered {
		log.Printf("[MONITOR] Node RECOVERED: #%d %s", n.ID, n.Name)
		if h.logActivity != nil {
			h.logActivity(models.CategorySystem, "node_recovered", fmt.Sprintf("Сервер «%s» (#%d) восстановил работу (пинг: %d ms)", n.Name, n.ID, latency))
		}
		if h.bot != nil && h.bot.IsEnabled() {
			h.enqueueAlert(fmt.Sprintf("node:%d", n.ID), func() { h.bot.NotifyNodeRecovered(n, latency) })
		}
	}
	return current
}

func makeAPIStatus(blocked, online bool, health *models.HealthResponse, err error) models.SlaveAPIStatus {
	s := models.SlaveAPIStatus{State: "available", CheckedAt: time.Now().UTC()}
	switch {
	case blocked:
		s.State = "blocked"
	case !online:
		s.State = "unavailable"
		s.Category = client.HealthFailureCategory(err)
		if s.Category == "" {
			s.Category = "invalid_response"
		}
	case health != nil && health.ViaBackup:
		s.State = "backup"
	}
	return s
}

func (h *HealthChecker) apiStatus(node models.Node) models.SlaveAPIStatus {
	h.mu.RLock()
	status, exists := h.apiStatuses[node.ID]
	h.mu.RUnlock()
	if node.IsBlocked {
		return models.SlaveAPIStatus{State: "blocked", CheckedAt: status.CheckedAt}
	}
	if !exists || time.Since(status.CheckedAt) > 3*h.interval {
		return models.SlaveAPIStatus{State: "unknown", CheckedAt: status.CheckedAt}
	}
	return status
}

// enqueueAlert bounds queued work and coalesces pending notifications per key.
func (h *HealthChecker) enqueueAlert(id string, send func()) {
	h.alertMu.Lock()
	if h.alerts == nil {
		h.alerts = make(map[string]func())
	}
	if _, exists := h.alerts[id]; !exists && len(h.alerts) >= 64 {
		h.alertMu.Unlock()
		return
	}
	h.alerts[id] = send
	if h.alertWorker {
		h.alertMu.Unlock()
		return
	}
	h.alertWorker = true
	h.alertMu.Unlock()
	go func() {
		for {
			h.alertMu.Lock()
			var send func()
			for id, next := range h.alerts {
				send = next
				delete(h.alerts, id)
				break
			}
			if send == nil {
				h.alertWorker = false
				h.alertMu.Unlock()
				return
			}
			h.alertMu.Unlock()
			send()
		}
	}()
}

func (h *HealthChecker) GetLatestDashboardStats(ctx context.Context) *models.DashboardStatsResponse {
	h.mu.RLock()
	cached := h.cachedDashboard
	h.mu.RUnlock()

	if cached != nil {
		return cached
	}

	h.CollectTelemetry(ctx)

	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.cachedDashboard
}

// CheckAllNodes returns cached status without waiting for unprobed nodes.
func (h *HealthChecker) CheckAllNodes(ctx context.Context) ([]models.NodeWithStatus, error) {
	if h.storage == nil {
		return nil, fmt.Errorf("storage is not initialized")
	}

	nodes, err := h.storage.ListNodes(ctx)
	if err != nil {
		return nil, err
	}

	res := make([]models.NodeWithStatus, len(nodes))
	var wg sync.WaitGroup

	for i, n := range nodes {
		wg.Add(1)
		go func(idx int, node models.Node) {
			defer wg.Done()

			h.mu.RLock()
			isOnline := h.nodeStates[node.ID]
			latency := h.nodeLatencies[node.ID]
			status, hasStatus := h.serverStatuses[node.ID]
			probes := append([]models.NetworkProbe{}, h.networkProbes[node.ID]...)
			h.mu.RUnlock()
			if node.IsBlocked {
				status = models.StatusDetail{
					State:     "blocked",
					CheckedAt: time.Now().UTC(),
					Reason:    node.BlockedReason,
				}
				if status.Reason == "" {
					status.Reason = "Прямой доступ к узлу заблокирован из РФ"
				}
				isOnline = false
				latency = 0
			} else if !hasStatus {
				status = models.StatusDetail{State: "unknown", Reason: "Нет результатов фоновой проверки сервера"}
			} else if time.Since(status.CheckedAt) > 3*h.interval {
				status.State = "yellow"
				status.Reason = "Результат проверки сервера устарел"
			}

			res[idx] = models.NodeWithStatus{
				Node:          node,
				APIStatus:     h.apiStatus(node),
				Online:        isOnline,
				LatencyMs:     latency,
				ServerStatus:  status,
				NetworkStatus: netprobe.Aggregate(probes, time.Now()),
				NetworkProbes: probes,
			}
		}(i, n)
	}

	wg.Wait()
	return res, nil
}

// GetNodeRuntimeStatus returns the last cached API and service status for a
// node. The boolean result is false until the background checker has produced
// at least one server sample.
func (h *HealthChecker) GetNodeRuntimeStatus(id int64) (online bool, latencyMs int64, status models.StatusDetail, ok bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	online = h.nodeStates[id]
	latencyMs = h.nodeLatencies[id]
	status, ok = h.serverStatuses[id]
	return
}

// GetNodeDetail returns complete runtime diagnostics, stats, egress and peers for a single node.
func (h *HealthChecker) GetNodeDetail(ctx context.Context, id int64) (*models.NodeDetailResponse, error) {
	if h.storage == nil {
		return nil, fmt.Errorf("storage is not initialized")
	}

	node, err := h.storage.GetNodeByID(ctx, id)
	if err != nil {
		return nil, err
	}

	h.mu.RLock()
	isOnline, exists := h.nodeStates[node.ID]
	latency := h.nodeLatencies[node.ID]
	status, hasStatus := h.serverStatuses[node.ID]
	probes := append([]models.NetworkProbe{}, h.networkProbes[node.ID]...)
	h.mu.RUnlock()

	if !hasStatus {
		status = models.StatusDetail{State: "unknown", Reason: "Нет результатов фоновой проверки сервера"}
	} else if time.Since(status.CheckedAt) > 3*h.interval {
		status.State = "yellow"
		status.Reason = "Результат проверки сервера устарел"
	}

	slaveCli := client.NewSlaveClient(node.APIURL, node.APIKey)

	// If never checked before, do an initial live ping
	if !exists {
		pingCtx, cancel := context.WithTimeout(ctx, h.nodeTimeout)
		start := time.Now()
		health, hErr := slaveCli.CheckHealth(pingCtx)
		latency = time.Since(start).Milliseconds()
		cancel()
		isOnline = hErr == nil && health != nil && health.Status == "ok"
		if !isOnline {
			latency = 0
		}
	}

	var health *models.HealthResponse
	var stats *models.StatsSummaryResponse
	var egress *models.EgressStatusResponse

	if isOnline {
		cctx, cancel := context.WithTimeout(ctx, h.nodeTimeout)
		health, _ = slaveCli.CheckHealth(cctx)
		cancel()

		sctx, scancel := context.WithTimeout(ctx, h.nodeTimeout)
		stats, _ = slaveCli.GetStats(sctx)
		scancel()

		if node.Type == "cascade" {
			ectx, ecancel := context.WithTimeout(ctx, h.nodeTimeout)
			egress, _ = slaveCli.GetCascadeEgress(ectx)
			ecancel()
		}
	}

	clientKeys, _ := h.storage.ListClientConfigsByNodeID(ctx, id)

	var failover *models.FailoverRuntimeStatus
	if node.Type == "cascade" {
		failover = h.GetFailoverStatus(node.ID)
	}

	return &models.NodeDetailResponse{
		NodeWithStatus: models.NodeWithStatus{
			Node:          *node,
			APIStatus:     h.apiStatus(*node),
			Online:        isOnline,
			LatencyMs:     latency,
			ServerStatus:  status,
			NetworkStatus: netprobe.Aggregate(probes, time.Now()),
			NetworkProbes: probes,
		},
		Health:     health,
		Stats:      stats,
		Egress:     egress,
		Failover:   failover,
		ClientKeys: clientKeys,
	}, nil
}

// DiagnoseNode runs a live diagnostic probe, latency check, and refreshes the node's cached status.
func (h *HealthChecker) DiagnoseNode(ctx context.Context, id int64) (*models.NodeDetailResponse, error) {
	if h.storage == nil {
		return nil, fmt.Errorf("storage is not initialized")
	}

	node, err := h.storage.GetNodeByID(ctx, id)
	if err != nil {
		return nil, err
	}

	slaveCli := client.NewSlaveClient(node.APIURL, node.APIKey)

	pingCtx, cancel := context.WithTimeout(ctx, h.nodeTimeout)
	start := time.Now()
	health, hErr := slaveCli.CheckHealth(pingCtx)
	latency := time.Since(start).Milliseconds()
	cancel()

	isOnline := hErr == nil && health != nil && health.Status == "ok"
	if !isOnline {
		latency = 0
	}

	if isOnline && node.IsBlocked {
		_ = h.UnblockNode(ctx, node.ID, latency)
		if updated, uErr := h.storage.GetNodeByID(ctx, id); uErr == nil && updated != nil {
			node = updated
		}
	}

	var status models.StatusDetail
	if isOnline {
		status = models.StatusDetail{
			State:     "green",
			CheckedAt: time.Now().UTC(),
			Reason:    fmt.Sprintf("Служба активна, время отклика API %d ms", latency),
		}
	} else if node.IsBlocked {
		errMsg := "нет ответа по прямому маршруту из РФ"
		status = models.StatusDetail{
			State:     "blocked",
			CheckedAt: time.Now().UTC(),
			Reason:    fmt.Sprintf("Узел заблокирован: %s (%s)", node.BlockedReason, errMsg),
		}
	} else {
		errMsg := "Сервер не отвечает на запросы Slave API"
		status = models.StatusDetail{
			State:     "red",
			CheckedAt: time.Now().UTC(),
			Reason:    errMsg,
		}
	}
	h.mu.Lock()
	h.nodeStates[node.ID] = isOnline
	h.nodeLatencies[node.ID] = latency
	h.serverStatuses[node.ID] = status
	h.apiStatuses[node.ID] = makeAPIStatus(node.IsBlocked, isOnline, health, hErr)
	h.mu.Unlock()

	var stats *models.StatsSummaryResponse
	var egress *models.EgressStatusResponse
	var remoteProbes []models.NetworkProbe

	if isOnline {
		sctx, scancel := context.WithTimeout(ctx, h.nodeTimeout)
		stats, _ = slaveCli.GetStats(sctx)
		scancel()

		if node.Type == "cascade" {
			ectx, ecancel := context.WithTimeout(ctx, h.nodeTimeout)
			egress, _ = slaveCli.GetCascadeEgress(ectx)
			ecancel()

			pctx, pcancel := context.WithTimeout(ctx, h.nodeTimeout)
			remoteProbes, _ = slaveCli.NetworkProbes(pctx)
			pcancel()
		}
	}

	// Run netprobe checks if configured
	targets := netprobe.TargetsFromEnv()
	var matchedTargets []netprobe.Target
	for _, t := range targets {
		if t.NodeID == node.ID {
			matchedTargets = append(matchedTargets, t)
		}
	}

	var localProbes []models.NetworkProbe
	if len(matchedTargets) > 0 {
		localProbes = netprobe.Run(ctx, "M0", matchedTargets)
	}

	for _, rp := range remoteProbes {
		rp.Source = "S0"
		localProbes = append(localProbes, rp)
	}

	h.mu.Lock()
	if len(localProbes) > 0 {
		h.networkProbes[node.ID] = localProbes
	}
	allProbes := append([]models.NetworkProbe{}, h.networkProbes[node.ID]...)
	h.mu.Unlock()

	clientKeys, _ := h.storage.ListClientConfigsByNodeID(ctx, id)

	var failover *models.FailoverRuntimeStatus
	if node.Type == "cascade" {
		failover = h.GetFailoverStatus(node.ID)
	}

	return &models.NodeDetailResponse{
		NodeWithStatus: models.NodeWithStatus{
			Node:          *node,
			APIStatus:     h.apiStatus(*node),
			Online:        isOnline,
			LatencyMs:     latency,
			ServerStatus:  status,
			NetworkStatus: netprobe.Aggregate(allProbes, time.Now()),
			NetworkProbes: allProbes,
		},
		Health:     health,
		Stats:      stats,
		Egress:     egress,
		Failover:   failover,
		ClientKeys: clientKeys,
	}, nil
}

// GetFailoverStatus returns the live auto-failover tracking state for a given node.
func (h *HealthChecker) GetFailoverStatus(nodeID int64) *models.FailoverRuntimeStatus {
	h.mu.RLock()
	defer h.mu.RUnlock()
	fails := h.failoverFailures[nodeID]
	cooldown, hasCooldown := h.failoverCooldown[nodeID]
	inCooldown := hasCooldown && time.Now().Before(cooldown)
	var cooldownPtr *time.Time
	if inCooldown {
		c := cooldown.UTC()
		cooldownPtr = &c
	}
	return &models.FailoverRuntimeStatus{
		InCooldown:          inCooldown,
		CooldownUntil:       cooldownPtr,
		ConsecutiveFailures: fails,
		FailureThreshold:    2,
	}
}

// ResetFailover resets the failure counter and sets a 5-minute cooldown period (e.g. after manual switch).
func (h *HealthChecker) ResetFailover(nodeID int64) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.failoverFailures[nodeID] = 0
	h.failoverCooldown[nodeID] = time.Now().Add(5 * time.Minute)
}

func formatBytes(bytes int64) string {
	if bytes < 1024 {
		return fmt.Sprintf("%d B", bytes)
	} else if bytes < 1024*1024 {
		return fmt.Sprintf("%.2f KB", float64(bytes)/1024)
	} else if bytes < 1024*1024*1024 {
		return fmt.Sprintf("%.2f MB", float64(bytes)/(1024*1024))
	} else if bytes < 1024*1024*1024*1024 {
		return fmt.Sprintf("%.2f GB", float64(bytes)/(1024*1024*1024))
	}
	return fmt.Sprintf("%.2f TB", float64(bytes)/(1024*1024*1024*1024))
}

// refreshPublicNetwork is called by the telemetry loop, never by the node list endpoint.
func (h *HealthChecker) refreshPublicNetwork(ctx context.Context, nodes []models.Node) {
	targets := netprobe.TargetsFromEnv()
	if len(targets) == 0 {
		return
	}
	samples := netprobe.Run(ctx, "M0", targets)
	for _, n := range nodes {
		if n.Type != "cascade" || !n.IsActive {
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, h.nodeTimeout)
		remote, err := client.NewSlaveClient(n.APIURL, n.APIKey).NetworkProbes(cctx)
		cancel()
		if err != nil || len(remote) == 0 {
			for _, t := range targets {
				samples = append(samples, models.NetworkProbe{NodeID: t.NodeID, Source: "S0", StatusDetail: models.StatusDetail{State: "unknown", CheckedAt: time.Now().UTC(), Reason: "Источник проверок S0 недоступен"}, Checks: []models.ProbeCheck{}})
			}
		} else {
			for _, p := range remote {
				p.Source = "S0"
				samples = append(samples, p)
			}
		}
		break
	}
	grouped := make(map[int64][]models.NetworkProbe)
	for _, p := range samples {
		grouped[p.NodeID] = append(grouped[p.NodeID], p)
	}
	h.mu.Lock()
	h.networkProbes = grouped
	h.mu.Unlock()
}

// BlockNode manually or automatically transitions a node into Blocked state.
func (h *HealthChecker) BlockNode(ctx context.Context, id int64, reason string) error {
	if reason == "" {
		reason = "Прямой доступ к узлу заблокирован из РФ"
	}
	if err := h.storage.SetNodeBlockedStatus(ctx, id, true, reason); err != nil {
		return err
	}
	node, err := h.storage.GetNodeByID(ctx, id)
	if err != nil {
		return err
	}

	h.mu.Lock()
	h.nodeStates[id] = false
	h.nodeLatencies[id] = 0
	h.nodeFailures[id] = 0
	h.serverStatuses[id] = models.StatusDetail{
		State:     "blocked",
		CheckedAt: time.Now().UTC(),
		Reason:    reason,
	}
	h.apiStatuses[id] = models.SlaveAPIStatus{State: "blocked", CheckedAt: time.Now().UTC()}
	h.mu.Unlock()

	// Auto-publish incident announcement (anti-spam: check if already active)
	existingNews, _ := h.storage.FindActiveIncidentNewsForNode(ctx, node.Name)
	if existingNews == nil {
		_, _ = h.storage.CreateNews(ctx, &models.NewsItem{
			Title:      fmt.Sprintf("⚠️ [Ограничение доступа] Сервер «%s» временно заблокирован", node.Name),
			Content:    fmt.Sprintf("Зафиксировано ограничение прямого доступа к серверу «%s» из сетей РФ. Другие узлы кластера и каскадные маршруты работают в штатном режиме. Система выполняет автоматическую проверку доступности каждые 15 минут.", node.Name),
			Category:   models.NewsCategoryIncident,
			IsPinned:   true,
			AuthorName: "System Sentinel",
		})
	}

	if h.logActivity != nil {
		h.logActivity(models.CategorySystem, "node_blocked", fmt.Sprintf("Узел «%s» (#%d) переведен в статус «Заблокирован»: %s", node.Name, node.ID, reason))
	}
	if h.bot != nil && h.bot.IsEnabled() {
		h.enqueueAlert(fmt.Sprintf("block:%d", node.ID), func() { h.bot.NotifyNodeBlocked(*node, reason) })
	}

	return nil
}

// UnblockNode transitions a node out of Blocked state and restores normal healthcheck.
func (h *HealthChecker) UnblockNode(ctx context.Context, id int64, latencyMs int64) error {
	if err := h.storage.SetNodeBlockedStatus(ctx, id, false, ""); err != nil {
		return err
	}
	node, err := h.storage.GetNodeByID(ctx, id)
	if err != nil {
		return err
	}

	h.mu.Lock()
	h.nodeStates[id] = true
	h.nodeLatencies[id] = latencyMs
	h.nodeFailures[id] = 0
	h.serverStatuses[id] = models.StatusDetail{
		State:     "green",
		CheckedAt: time.Now().UTC(),
		Reason:    fmt.Sprintf("Связь восстановлена, отклик API %d ms", latencyMs),
	}
	delete(h.apiStatuses, id)
	h.mu.Unlock()

	// Auto-remove incident announcement for this node
	_ = h.storage.RemoveIncidentNewsForNode(ctx, node.Name)

	if h.logActivity != nil {
		h.logActivity(models.CategorySystem, "node_unblocked", fmt.Sprintf("Снята блокировка узла «%s» (#%d). Сервер возвращен в штатный мониторинг", node.Name, node.ID))
	}
	if h.bot != nil && h.bot.IsEnabled() {
		h.enqueueAlert(fmt.Sprintf("block:%d", node.ID), func() { h.bot.NotifyNodeUnblocked(*node, latencyMs) })
	}

	return nil
}

// CheckNodeUnblockNow runs an immediate lightweight probe to check if a blocked node has become reachable.
func (h *HealthChecker) CheckNodeUnblockNow(ctx context.Context, id int64) (*models.CheckUnblockResponse, error) {
	node, err := h.storage.GetNodeByID(ctx, id)
	if err != nil {
		return nil, err
	}

	slaveCli := client.NewSlaveClient(node.APIURL, node.APIKey)
	probeCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	start := time.Now()
	health, hErr := slaveCli.CheckHealth(probeCtx)
	latency := time.Since(start).Milliseconds()
	cancel()

	if hErr == nil && health != nil && health.Status == "ok" {
		_ = h.UnblockNode(ctx, id, latency)
		return &models.CheckUnblockResponse{
			Unblocked: true,
			Message:   fmt.Sprintf("Узел «%s» успешно ответил на проверочный запрос (%d ms). Блокировка снята!", node.Name, latency),
			LatencyMs: latency,
		}, nil
	}

	_ = h.storage.UpdateNodeUnblockCheckTime(ctx, id)
	errMsg := "нет отклика по прямому маршруту из РФ"
	return &models.CheckUnblockResponse{
		Unblocked: false,
		Message:   fmt.Sprintf("Узел «%s» по-прежнему недоступен: %s", node.Name, errMsg),
	}, nil
}

// ProbeBlockedNodes is the background worker called periodically to check for unblocked servers.
func (h *HealthChecker) ProbeBlockedNodes(ctx context.Context) {
	if h.storage == nil {
		return
	}
	nodes, err := h.storage.ListNodes(ctx)
	if err != nil {
		return
	}

	for _, n := range nodes {
		if !n.IsActive || !n.IsBlocked {
			continue
		}

		slaveCli := client.NewSlaveClient(n.APIURL, n.APIKey)
		probeCtx1, cancel1 := context.WithTimeout(ctx, 3*time.Second)
		health1, err1 := slaveCli.CheckHealth(probeCtx1)
		cancel1()

		if err1 == nil && health1 != nil && health1.Status == "ok" {
			// Anti-flapping: 3-second debounce check before declaring unblocked
			select {
			case <-time.After(3 * time.Second):
			case <-h.stopChan:
				return
			case <-ctx.Done():
				return
			}

			probeCtx2, cancel2 := context.WithTimeout(ctx, 3*time.Second)
			start := time.Now()
			health2, err2 := slaveCli.CheckHealth(probeCtx2)
			latency := time.Since(start).Milliseconds()
			cancel2()

			if err2 == nil && health2 != nil && health2.Status == "ok" {
				log.Printf("[MONITOR] ✅ Blocked node #%d (%s) is reachable again! Unblocking...", n.ID, n.Name)
				_ = h.UnblockNode(ctx, n.ID, latency)
				continue
			}
		}

		_ = h.storage.UpdateNodeUnblockCheckTime(ctx, n.ID)
	}
}
