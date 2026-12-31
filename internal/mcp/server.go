package mcp

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"tempodesk/internal/types"
)

const (
	DefaultPort          = 28491
	DefaultSessionTTL    = 30 * time.Minute
	supportedProtocolVer = "2025-03-26"
	serverName           = "workdeck"
	serverVersion        = "1.0.0"
)

type ToolHandler func(ctx context.Context, args map[string]any) (any, error)

type ToolAnnotations struct {
	ReadOnlyHint    bool `json:"readOnlyHint"`
	DestructiveHint bool `json:"destructiveHint"`
	IdempotentHint  bool `json:"idempotentHint"`
	OpenWorldHint   bool `json:"openWorldHint"`
}

type ToolDef struct {
	Name        string           `json:"name"`
	Description string           `json:"description"`
	InputSchema map[string]any   `json:"inputSchema"`
	Annotations *ToolAnnotations `json:"annotations,omitempty"`
	Handler     ToolHandler      `json:"-"`
}

type activeSession struct {
	id          string
	displayName string
	rawName     string
	version     string
	connectedAt time.Time
	lastSeenAt  time.Time
}

type Manager struct {
	mu               sync.Mutex
	enabled          bool
	running          bool
	port             int
	lastErr          string
	synced           []types.MCPClientSyncResult
	sessions         map[string]*activeSession
	sessionTTL       time.Duration
	nowFn            func() time.Time
	onClientsChanged func()
	listener         net.Listener
	httpSrv          *http.Server
	tools            []ToolDef
	toolMap          map[string]ToolDef
	syncFn           func(enabled bool, endpoint string) []types.MCPClientSyncResult
}

func NewManager(tools []ToolDef) *Manager {
	tm := make(map[string]ToolDef, len(tools))
	for _, t := range tools {
		tm[t.Name] = t
	}
	return &Manager{
		port:       DefaultPort,
		tools:      tools,
		toolMap:    tm,
		sessions:   make(map[string]*activeSession),
		sessionTTL: DefaultSessionTTL,
		nowFn:      time.Now,
		syncFn:     SyncAIClients,
	}
}

func (m *Manager) SetOnClientsChanged(fn func()) {
	m.mu.Lock()
	m.onClientsChanged = fn
	m.mu.Unlock()
}

func (m *Manager) now() time.Time {
	if m.nowFn != nil {
		return m.nowFn()
	}
	return time.Now()
}

func (m *Manager) pruneSessionsLocked(now time.Time) bool {
	if len(m.sessions) == 0 {
		return false
	}
	ttl := m.sessionTTL
	if ttl <= 0 {
		ttl = DefaultSessionTTL
	}
	removed := false
	for id, s := range m.sessions {
		if now.Sub(s.lastSeenAt) > ttl {
			delete(m.sessions, id)
			removed = true
		}
	}
	return removed
}

func (m *Manager) notifyClientsChanged(cb func()) {
	if cb != nil {
		go cb()
	}
}

func normalizeMCPClientName(rawName, userAgent string) string {
	candidate := strings.TrimSpace(rawName)
	check := strings.ToLower(candidate)
	if check == "" {
		check = strings.ToLower(strings.TrimSpace(userAgent))
	}
	switch {
	case strings.Contains(check, "antigravity") || strings.Contains(check, "agy"):
		return "Antigravity"
	case strings.Contains(check, "codex"):
		return "Codex"
	case strings.Contains(check, "opencode"):
		return "OpenCode"
	case strings.Contains(check, "copilot") || strings.Contains(check, "vscode") || strings.Contains(check, "visual studio code"):
		return "Copilot"
	case strings.Contains(check, "claude"):
		return "Claude Code"
	case strings.Contains(check, "cursor"):
		return "Cursor"
	}
	if candidate != "" {
		return candidate
	}
	ua := strings.TrimSpace(userAgent)
	if ua != "" {
		if idx := strings.IndexAny(ua, " /"); idx > 0 {
			ua = ua[:idx]
		}
		if ua != "" {
			return ua
		}
	}
	return "MCP Client"
}

func EndpointForPort(port int) string {
	if port <= 0 {
		port = DefaultPort
	}
	return fmt.Sprintf("http://127.0.0.1:%d/mcp", port)
}

func (m *Manager) Status() types.MCPStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pruneSessionsLocked(m.now())

	copied := make([]types.MCPClientSyncResult, len(m.synced))
	copy(copied, m.synced)

	var connected []types.MCPConnectedClient
	if len(m.sessions) > 0 {
		type agg struct {
			item      types.MCPConnectedClient
			firstConn time.Time
			lastSeen  time.Time
		}
		byName := make(map[string]*agg)
		for _, s := range m.sessions {
			a, ok := byName[s.displayName]
			if !ok {
				a = &agg{
					item: types.MCPConnectedClient{
						Name:    s.displayName,
						RawName: s.rawName,
						Version: s.version,
					},
					firstConn: s.connectedAt,
					lastSeen:  s.lastSeenAt,
				}
				byName[s.displayName] = a
			}
			a.item.Sessions++
			if s.connectedAt.Before(a.firstConn) {
				a.firstConn = s.connectedAt
			}
			if s.lastSeenAt.After(a.lastSeen) {
				a.lastSeen = s.lastSeenAt
				if s.rawName != "" {
					a.item.RawName = s.rawName
				}
				if s.version != "" {
					a.item.Version = s.version
				}
			}
		}
		connected = make([]types.MCPConnectedClient, 0, len(byName))
		for _, a := range byName {
			a.item.ConnectedAt = a.firstConn.UTC().Format(time.RFC3339)
			a.item.LastSeenAt = a.lastSeen.UTC().Format(time.RFC3339)
			connected = append(connected, a.item)
		}
		sort.Slice(connected, func(i, j int) bool {
			return strings.ToLower(connected[i].Name) < strings.ToLower(connected[j].Name)
		})
	}

	return types.MCPStatus{
		Enabled:          m.enabled,
		Running:          m.running,
		Port:             m.port,
		Endpoint:         EndpointForPort(m.port),
		Error:            m.lastErr,
		SyncedClients:    copied,
		ConnectedClients: connected,
	}
}

func (m *Manager) SetEnabled(enabled bool, port int) types.MCPStatus {
	if port < 1024 || port > 65535 {
		port = DefaultPort
	}
	if enabled {
		_ = m.start(port)
	} else {
		_ = m.stop()
		m.mu.Lock()
		m.enabled = false
		m.port = port
		m.lastErr = ""
		m.mu.Unlock()
	}

	endpoint := EndpointForPort(port)
	var synced []types.MCPClientSyncResult
	if m.syncFn != nil {
		// Only auto-sync on enable if server started cleanly; always remove on disable.
		if !enabled || m.Status().Running {
			synced = m.syncFn(enabled, endpoint)
		}
	}
	m.mu.Lock()
	m.synced = synced
	m.mu.Unlock()
	return m.Status()
}

func (m *Manager) ResyncClients() types.MCPStatus {
	st := m.Status()
	var synced []types.MCPClientSyncResult
	if m.syncFn != nil {
		synced = m.syncFn(st.Enabled && st.Running, st.Endpoint)
	}
	m.mu.Lock()
	m.synced = synced
	m.mu.Unlock()
	return m.Status()
}

func (m *Manager) Stop() error {
	return m.stop()
}

func (m *Manager) start(port int) error {
	m.mu.Lock()
	if m.running && m.port == port {
		m.enabled = true
		m.lastErr = ""
		m.mu.Unlock()
		return nil
	}
	oldSrv := m.httpSrv
	m.httpSrv = nil
	m.listener = nil
	m.running = false
	m.mu.Unlock()

	if oldSrv != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = oldSrv.Shutdown(ctx)
		cancel()
	}

	addr := fmt.Sprintf("127.0.0.1:%d", port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		m.mu.Lock()
		m.enabled = true
		m.running = false
		m.port = port
		m.lastErr = fmt.Sprintf("端口 %d 已被占用：%s", port, err.Error())
		m.mu.Unlock()
		return err
	}

	srv := &http.Server{
		Handler:           m.handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	m.mu.Lock()
	m.enabled = true
	m.running = true
	m.port = port
	m.lastErr = ""
	m.listener = ln
	m.httpSrv = srv
	m.mu.Unlock()

	go func() {
		if serveErr := srv.Serve(ln); serveErr != nil && serveErr != http.ErrServerClosed {
			m.mu.Lock()
			if m.httpSrv == srv {
				m.running = false
				m.lastErr = serveErr.Error()
			}
			m.mu.Unlock()
		}
	}()
	return nil
}

func (m *Manager) stop() error {
	m.mu.Lock()
	srv := m.httpSrv
	m.httpSrv = nil
	m.listener = nil
	m.running = false
	hadSessions := len(m.sessions) > 0
	if hadSessions {
		m.sessions = make(map[string]*activeSession)
	}
	cb := m.onClientsChanged
	m.mu.Unlock()
	if hadSessions {
		m.notifyClientsChanged(cb)
	}
	if srv == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return srv.Shutdown(ctx)
}

func isAllowedOrigin(origin string) bool {
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "127.0.0.1" || host == "localhost" || host == "::1"
}

func newSessionID() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (m *Manager) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "name": serverName, "version": serverVersion})
	})
	mux.HandleFunc("/mcp", m.handleMCP)
	return mux
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func writeRPCJSON(w http.ResponseWriter, status int, resp any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(resp)
}

func (m *Manager) handleMCP(w http.ResponseWriter, r *http.Request) {
	if !isAllowedOrigin(r.Header.Get("Origin")) {
		http.Error(w, "forbidden origin", http.StatusForbidden)
		return
	}

	switch r.Method {
	case http.MethodDelete:
		sid := strings.TrimSpace(r.Header.Get("Mcp-Session-Id"))
		var cb func()
		removed := false
		if sid != "" {
			m.mu.Lock()
			if _, ok := m.sessions[sid]; ok {
				delete(m.sessions, sid)
				removed = true
				cb = m.onClientsChanged
			}
			m.mu.Unlock()
		}
		if removed {
			m.notifyClientsChanged(cb)
		}
		w.WriteHeader(http.StatusNoContent)
		return
	case http.MethodGet:
		w.Header().Set("Allow", "POST, DELETE")
		http.Error(w, "SSE stream not supported; use POST", http.StatusMethodNotAllowed)
		return
	case http.MethodPost:
	default:
		w.Header().Set("Allow", "POST, DELETE")
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var req rpcRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&req); err != nil {
		writeRPCJSON(w, http.StatusBadRequest, rpcResponse{
			JSONRPC: "2.0",
			ID:      json.RawMessage("null"),
			Error:   &rpcError{Code: -32700, Message: "Parse error"},
		})
		return
	}

	// Touch existing session and prune expired ones on every POST
	if req.Method != "initialize" {
		sid := strings.TrimSpace(r.Header.Get("Mcp-Session-Id"))
		now := m.now()
		m.mu.Lock()
		pruned := m.pruneSessionsLocked(now)
		if sid != "" {
			if sess, ok := m.sessions[sid]; ok {
				sess.lastSeenAt = now
			}
		}
		cb := m.onClientsChanged
		m.mu.Unlock()
		if pruned {
			m.notifyClientsChanged(cb)
		}
	}

	// Notification (no ID)
	if len(req.ID) == 0 || string(req.ID) == "null" {
		if strings.HasPrefix(req.Method, "notifications/") {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.WriteHeader(http.StatusAccepted)
		return
	}

	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
			ClientInfo      struct {
				Name    string `json:"name"`
				Version string `json:"version"`
			} `json:"clientInfo"`
		}
		_ = json.Unmarshal(req.Params, &params)
		ver := supportedProtocolVer
		if params.ProtocolVersion != "" {
			switch params.ProtocolVersion {
			case "2024-11-05", "2025-03-26", "2025-06-18":
				ver = params.ProtocolVersion
			}
		}
		sid := newSessionID()
		now := m.now()
		displayName := normalizeMCPClientName(params.ClientInfo.Name, r.UserAgent())
		m.mu.Lock()
		m.pruneSessionsLocked(now)
		m.sessions[sid] = &activeSession{
			id:          sid,
			displayName: displayName,
			rawName:     strings.TrimSpace(params.ClientInfo.Name),
			version:     strings.TrimSpace(params.ClientInfo.Version),
			connectedAt: now,
			lastSeenAt:  now,
		}
		cb := m.onClientsChanged
		m.mu.Unlock()
		m.notifyClientsChanged(cb)

		w.Header().Set("Mcp-Session-Id", sid)
		writeRPCJSON(w, http.StatusOK, rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": ver,
				"capabilities": map[string]any{
					"tools": map[string]any{"listChanged": false},
				},
				"serverInfo": map[string]any{
					"name":    serverName,
					"version": serverVersion,
				},
			},
		})

	case "ping":
		writeRPCJSON(w, http.StatusOK, rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{},
		})

	case "tools/list":
		list := make([]map[string]any, 0, len(m.tools))
		for _, t := range m.tools {
			item := map[string]any{
				"name":        t.Name,
				"description": t.Description,
				"inputSchema": t.InputSchema,
			}
			if t.Annotations != nil {
				item["annotations"] = t.Annotations
			}
			list = append(list, item)
		}
		writeRPCJSON(w, http.StatusOK, rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result:  map[string]any{"tools": list},
		})

	case "tools/call":
		var params struct {
			Name      string         `json:"name"`
			Arguments map[string]any `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &params); err != nil {
			writeRPCJSON(w, http.StatusOK, rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &rpcError{Code: -32602, Message: "Invalid params"},
			})
			return
		}
		tool, ok := m.toolMap[params.Name]
		if !ok {
			writeRPCJSON(w, http.StatusOK, rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Error:   &rpcError{Code: -32602, Message: fmt.Sprintf("Unknown tool: %s", params.Name)},
			})
			return
		}
		args := params.Arguments
		if args == nil {
			args = map[string]any{}
		}
		res, err := tool.Handler(r.Context(), args)
		if err != nil {
			writeRPCJSON(w, http.StatusOK, rpcResponse{
				JSONRPC: "2.0",
				ID:      req.ID,
				Result: map[string]any{
					"isError": true,
					"content": []map[string]any{
						{"type": "text", "text": err.Error()},
					},
				},
			})
			return
		}
		text := formatToolOutput(res)
		writeRPCJSON(w, http.StatusOK, rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"content": []map[string]any{
					{"type": "text", "text": text},
				},
			},
		})

	default:
		writeRPCJSON(w, http.StatusOK, rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Error:   &rpcError{Code: -32601, Message: fmt.Sprintf("Method not found: %s", req.Method)},
		})
	}
}

func formatToolOutput(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Sprintf("%v", v)
	}
	return string(b)
}
