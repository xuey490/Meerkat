package api

import (
	"crypto/subtle"
	"crypto/tls"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	collectorv1 "monitor-server/api/proto/collector/v1"
	"monitor-server/internal/state"
)

// ScanTrigger 是远程安全扫描下发能力（由 collector.Service 提供）。
type ScanTrigger interface {
	// RequestSecurityScan 向在线 Agent 下发一轮扫描指令（结果异步回传）。
	RequestSecurityScan(agentID string, scanID int64, kinds []string) error
	// RequestChangeSettings 向在线 Agent 下发变更采集设置（幂等，可重发）。
	RequestChangeSettings(agentID string, settings *collectorv1.ChangeSettings) error
	// RequestChangeRestore 向在线 Agent 下发变更回滚指令并等待结果。
	RequestChangeRestore(agentID string, request *collectorv1.ChangeRestoreRequest) (*collectorv1.ChangeRestoreResult, error)
}

type Server struct {
	store *state.Store
	// scans 远程扫描下发通道；nil 时扫描端点返回 503。
	scans ScanTrigger
	// control 主机控制通道桥接（由 collector.Service 同时实现）。
	control ControlBridge
	// adminToken 管理 API 访问令牌（X-Collector-Token）；为空时控制端点仅允许回环访问。
	adminToken string
}

func New(store *state.Store, scans ScanTrigger) *Server {
	server := &Server{store: store, scans: scans}
	if bridge, ok := scans.(ControlBridge); ok {
		server.control = bridge
	}
	return server
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.health)
	mux.HandleFunc("/api/v1/agents", s.agents)
	mux.HandleFunc("/api/v1/agents/heartbeat", s.heartbeat)
	mux.HandleFunc("/api/v1/agents/", s.agentResource)
	mux.HandleFunc("/api/v1/alerts", s.alerts)
	mux.HandleFunc("/api/v1/rules", s.rules)
	mux.HandleFunc("/api/v1/maintenance", s.maintenance)
	mux.HandleFunc("/api/v1/audit", s.audit)
	return s.requireAuth(mux)
}

// requireAuth 是管理 API 的统一鉴权中间件。
//
// /healthz 保持免认证；其余所有 /api/v1/* 路由（包括 agents/rules/audit，
// 以及 /api/v1/agents/{id}/control/*）都必须先通过 apiAuthorized。
// /control/* 在中间件之外仍有更严格的 controlAuthorized 校验，逻辑保持不变。
func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// 同时检查解码路径与转义路径，避免 %2f 等编码变体绕过前缀判断（fail closed）。
		if strings.HasPrefix(r.URL.Path, "/api/v1") || strings.HasPrefix(r.URL.EscapedPath(), "/api/v1") {
			if !s.apiAuthorized(r) {
				writeErrorStatus(w, http.StatusUnauthorized, errors.New(s.unauthorizedReason(r)))
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// apiAuthorized 判断管理 API（/api/v1/*）请求是否已认证。
//
// 配置了 admin_token 时要求请求头 X-Collector-Token 精确匹配（恒定时间比较）；
// 未配置时仅允许回环地址访问，非回环一律 401。
func (s *Server) apiAuthorized(r *http.Request) bool {
	if s.adminToken != "" {
		provided := r.Header.Get("X-Collector-Token")
		return subtle.ConstantTimeCompare([]byte(provided), []byte(s.adminToken)) == 1
	}
	return loopbackAddr(r.RemoteAddr)
}

// unauthorizedReason 返回 401 的错误说明。
func (s *Server) unauthorizedReason(r *http.Request) string {
	if s.adminToken == "" && !loopbackAddr(r.RemoteAddr) {
		return "未授权：必须在配置中设置 admin_token 才能远程访问管理 API"
	}
	return "未授权：X-Collector-Token 缺失或不匹配"
}

// loopbackAddr 判断来源地址（host:port）是否为回环地址。
// 兼容 IPv4-mapped IPv6（如 ::ffff:127.0.0.1）与无端口的裸地址。
func loopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (s *Server) TLSConfig(base *tls.Config) *tls.Config {
	return base.Clone()
}

func (s *Server) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "time": time.Now().UTC()})
}

func (s *Server) agents(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		agents, err := s.store.ListAgents()
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, agents)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var request state.AgentSnapshot
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&request); err != nil {
		writeErrorStatus(w, http.StatusBadRequest, err)
		return
	}
	if request.AgentID == "" {
		writeErrorStatus(w, http.StatusBadRequest, errors.New("agent_id is required"))
		return
	}
	if err := s.store.UpsertAgent(request, time.Now().UTC()); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"agent_id": request.AgentID})
}

func (s *Server) agentResource(w http.ResponseWriter, r *http.Request) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/v1/agents/"), "/")
	if len(parts) == 0 || parts[0] == "" {
		http.NotFound(w, r)
		return
	}
	agentID := parts[0]
	if len(parts) >= 3 && parts[1] == "control" {
		s.handleControl(w, r, agentID, parts[2])
		return
	}
	if agentID == "enroll" && r.Method == http.MethodPost {
		s.agents(w, r)
		return
	}
	if len(parts) == 2 && parts[1] == "config" && r.Method == http.MethodGet {
		document, err := s.store.ActiveConfig(agentID)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, document)
		return
	}
	if len(parts) == 2 && parts[1] == "services" && r.Method == http.MethodGet {
		probes, err := s.store.ListServiceProbes(agentID)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, probes)
		return
	}
	if len(parts) == 2 && parts[1] == "containers" && r.Method == http.MethodGet {
		containers, err := s.store.ListContainers(agentID)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, containers)
		return
	}
	if len(parts) == 2 && parts[1] == "change-settings" && r.Method == http.MethodPost {
		if s.scans == nil {
			http.Error(w, "change settings trigger unavailable", http.StatusServiceUnavailable)
			return
		}
		var settings collectorv1.ChangeSettings
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&settings); err != nil {
			writeErrorStatus(w, http.StatusBadRequest, err)
			return
		}
		if err := s.scans.RequestChangeSettings(agentID, &settings); err != nil {
			writeErrorStatus(w, http.StatusBadGateway, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
		return
	}
	if len(parts) == 2 && parts[1] == "change-restore" && r.Method == http.MethodPost {
		if s.scans == nil {
			http.Error(w, "change restore trigger unavailable", http.StatusServiceUnavailable)
			return
		}
		var request collectorv1.ChangeRestoreRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&request); err != nil {
			writeErrorStatus(w, http.StatusBadRequest, err)
			return
		}
		result, err := s.scans.RequestChangeRestore(agentID, &request)
		if err != nil {
			writeErrorStatus(w, http.StatusBadGateway, err)
			return
		}
		writeJSON(w, http.StatusOK, result)
		return
	}
	if len(parts) == 2 && parts[1] == "security-scan" && r.Method == http.MethodPost {
		if s.scans == nil {
			http.Error(w, "security scan trigger unavailable", http.StatusServiceUnavailable)
			return
		}
		// scanID 由 Collector 生成（纳秒时间戳），Agent 原样回传。
		scanID := time.Now().UnixNano()
		if err := s.scans.RequestSecurityScan(agentID, scanID, []string{"baseline", "threat"}); err != nil {
			writeErrorStatus(w, http.StatusConflict, err)
			return
		}
		writeJSON(w, http.StatusAccepted, map[string]any{"agent_id": agentID, "scan_id": scanID})
		return
	}
	if len(parts) == 1 && r.Method == http.MethodDelete {
		if err := s.store.DeleteAgent(agentID); err != nil {
			writeError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method == http.MethodGet {
		agent, err := s.store.GetAgent(agentID)
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, agent)
		return
	}
	http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
}

type heartbeatRequest struct {
	AgentID         string `json:"agent_id"`
	BootID          string `json:"boot_id"`
	Sequence        uint64 `json:"sequence"`
	QueueBytes      uint64 `json:"queue_bytes"`
	DroppedBatches  uint64 `json:"dropped_metric_batches"`
	TelegrafState   string `json:"telegraf_state"`
	TelegrafVersion string `json:"telegraf_version"`
}

func (s *Server) heartbeat(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var request heartbeatRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&request); err != nil {
		writeErrorStatus(w, http.StatusBadRequest, err)
		return
	}
	if request.AgentID == "" {
		writeErrorStatus(w, http.StatusBadRequest, errors.New("agent_id is required"))
		return
	}
	if err := s.store.UpdateHeartbeat(request.AgentID, request.BootID, request.Sequence,
		request.QueueBytes, request.DroppedBatches, time.Now().UTC()); err != nil {
		writeError(w, err)
		return
	}
	if err := s.store.UpdateTelegrafState(request.AgentID, request.TelegrafState,
		request.TelegrafVersion, time.Time{}); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"config_version": "local-1"})
}

func (s *Server) alerts(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	alerts, err := s.store.ListAlerts()
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, alerts)
}

func (s *Server) rules(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		rules, err := s.store.ListAlertRules()
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, rules)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var rule state.AlertRule
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&rule); err != nil {
		writeErrorStatus(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.CreateAlertRule(&rule); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, rule)
}

func (s *Server) maintenance(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		windows, err := s.store.ListMaintenance(time.Now().UTC())
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, windows)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var window state.MaintenanceWindow
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&window); err != nil {
		writeErrorStatus(w, http.StatusBadRequest, err)
		return
	}
	if err := s.store.CreateMaintenance(&window); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, window)
}

func (s *Server) audit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var record state.AuditRecord
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&record); err != nil {
		writeErrorStatus(w, http.StatusBadRequest, err)
		return
	}
	if record.CreatedAt.IsZero() {
		record.CreatedAt = time.Now().UTC()
	}
	if err := s.store.AddAudit(&record); err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, record)
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, err error) {
	writeErrorStatus(w, http.StatusInternalServerError, err)
}

func writeErrorStatus(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}
