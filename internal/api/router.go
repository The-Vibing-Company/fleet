package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"fleet/internal/auth"
	"fleet/internal/desktop"
	"fleet/internal/hub"
	"fleet/internal/mcp"
	"fleet/internal/mcu"
	"fleet/internal/sshclient"
	"fleet/internal/store"
	"fleet/internal/tunnel"
	"github.com/gorilla/websocket"
	"github.com/hashicorp/yamux"
)

var wsUpgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
}

var noVNCUpgrader = websocket.Upgrader{
	CheckOrigin:  func(r *http.Request) bool { return true },
	Subprotocols: []string{"binary"},
}

// Server holds all dependencies for the Fleet HTTP/WS control plane.
type Server struct {
	Store     *store.Store
	Hub       *hub.Hub
	Broker    *mcu.StreamBroker
	MCU       *mcu.Handler
	MCP       *mcp.Server
	Auth      *auth.Middleware
	MasterKey []byte
	DataDir   string
	WebFS     fs.FS
	PublicURL string
	HAAddon   bool
}

// Router builds the complete stdlib HTTP ServeMux.
func (s *Server) Router() http.Handler {
	mux := http.NewServeMux()

	op := s.Auth.Authenticate(auth.ScopeAdmin, auth.ScopeOperator)
	adm := s.Auth.Authenticate(auth.ScopeAdmin)
	dev := s.Auth.Authenticate(auth.ScopeAdmin, auth.ScopeOperator, auth.ScopeDevice)

	wrap := func(mw func(http.Handler) http.Handler, fn http.HandlerFunc) http.Handler {
		return mw(fn)
	}

	// Health, session discovery & Self-hosted one-liner agent installers
	mux.HandleFunc("GET /api/v1/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "time": time.Now().UTC()})
	})
	mux.HandleFunc("GET /api/v1/session", s.handleSession)
	mux.HandleFunc("GET /downloads/{filename}", s.handleDownloadBinary)
	mux.HandleFunc("GET /install-agent.sh", s.handleInstallAgentSH)
	mux.HandleFunc("GET /install-agent.ps1", s.handleInstallAgentPS1)

	// MCP Streamable HTTP endpoint (Origin + Bearer auth protected)
	mux.Handle("/mcp", s.Auth.ValidateOrigin(op(s.MCP)))

	// Real-time event stream
	mux.Handle("GET /api/v1/events", wrap(op, s.handleEventsWS))

	// Nodes CRUD
	mux.Handle("GET /api/v1/nodes", wrap(op, s.handleListNodes))
	mux.Handle("POST /api/v1/nodes", wrap(op, s.handleCreateNode))
	mux.Handle("GET /api/v1/nodes/{id}", wrap(op, s.handleGetNode))
	mux.Handle("PATCH /api/v1/nodes/{id}", wrap(op, s.handleUpdateNode))
	mux.Handle("DELETE /api/v1/nodes/{id}", wrap(op, s.handleDeleteNode))

	// Computer Exec, Terminal, Files
	mux.Handle("POST /api/v1/nodes/{id}/exec", wrap(op, s.handleExec))
	mux.Handle("GET /api/v1/nodes/{id}/terminal", wrap(op, s.handleTerminalWS))
	mux.Handle("GET /api/v1/nodes/{id}/files", wrap(op, s.handleFilesGet))
	mux.Handle("PUT /api/v1/nodes/{id}/files", wrap(op, s.handleFilesPut))

	// Headless Desktop
	mux.Handle("POST /api/v1/nodes/{id}/desktop/ensure", wrap(op, s.handleDesktopEnsure))
	mux.Handle("GET /api/v1/nodes/{id}/desktop/ws", wrap(op, s.handleDesktopWS))
	mux.Handle("GET /api/v1/nodes/{id}/desktop/screenshot", wrap(op, s.handleDesktopScreenshot))
	mux.Handle("POST /api/v1/nodes/{id}/desktop/input", wrap(op, s.handleDesktopInput))

	// MCU actions, streams & recordings
	mux.Handle("POST /api/v1/nodes/{id}/invoke", wrap(op, s.handleMCUInvoke))
	mux.Handle("GET /api/v1/nodes/{id}/streams/{stream}/live", wrap(op, s.handleStreamLive))
	mux.Handle("GET /api/v1/nodes/{id}/streams/{stream}/snapshot.jpg", wrap(op, s.handleStreamSnapshot))
	mux.Handle("POST /api/v1/nodes/{id}/streams/{stream}/record/start", wrap(op, s.handleRecordStart))
	mux.Handle("POST /api/v1/nodes/{id}/streams/{stream}/record/stop", wrap(op, s.handleRecordStop))

	mux.Handle("GET /api/v1/recordings", wrap(op, s.handleListRecordings))
	mux.Handle("GET /api/v1/recordings/{id}/stream", wrap(op, s.handleRecordingStream))
	mux.Handle("GET /api/v1/recordings/{id}/download", wrap(op, s.handleRecordingDownload))
	mux.Handle("DELETE /api/v1/recordings/{id}", wrap(op, s.handleDeleteRecording))

	// API Keys
	mux.Handle("GET /api/v1/keys", wrap(adm, s.handleListKeys))
	mux.Handle("POST /api/v1/keys", wrap(adm, s.handleCreateKey))
	mux.Handle("DELETE /api/v1/keys/{id}", wrap(adm, s.handleDeleteKey))

	// Agent & MCU ingress endpoints (device/operator/admin tokens allowed)
	mux.Handle("GET /api/v1/agent/connect", wrap(dev, s.handleAgentConnect))
	mux.Handle("GET /api/v1/mcu/connect", wrap(dev, s.MCU.HandleMCUWS))
	mux.Handle("POST /api/v1/mcu/{id}/ping", wrap(dev, s.MCU.HandleMCUPing))
	mux.Handle("POST /api/v1/mcu/{id}/result", wrap(dev, s.MCU.HandleMCUResult))
	mux.Handle("POST /api/v1/mcu/{id}/stream/{stream}", wrap(dev, s.MCU.HandleStreamIngest))

	// Embedded Web UI (SPA fallback)
	if s.WebFS != nil {
		mux.Handle("/", s.handleSPA())
	}

	return mux
}

func sanitizeIngressBase(raw string) string {
	p := strings.TrimSpace(raw)
	if p == "" {
		return ""
	}
	// Keep path clean and strictly relative-rooted.
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	p = path.Clean(p)
	if p == "/" {
		return "/"
	}
	return strings.TrimRight(p, "/") + "/"
}

func (s *Server) handleSPA() http.Handler {
	fileServer := http.FileServer(http.FS(s.WebFS))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/mcp" {
			http.NotFound(w, r)
			return
		}
		clean := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if clean == "" || clean == "." {
			clean = "index.html"
		}
		serveIndex := clean == "index.html"
		if !serveIndex {
			if f, err := s.WebFS.Open(clean); err == nil {
				_ = f.Close()
				fileServer.ServeHTTP(w, r)
				return
			}
			serveIndex = true
		}
		if serveIndex {
			ingressBase := sanitizeIngressBase(r.Header.Get("X-Ingress-Path"))
			if ingressBase != "" {
				if raw, err := fs.ReadFile(s.WebFS, "index.html"); err == nil {
					metaTag := fmt.Sprintf(`    <meta name="fleet-base" content="%s" />`+"\n  </head>", html.EscapeString(ingressBase))
					body := strings.Replace(string(raw), "</head>", metaTag, 1)
					w.Header().Set("Content-Type", "text/html; charset=utf-8")
					w.Header().Set("Cache-Control", "no-store")
					_, _ = io.WriteString(w, body)
					return
				}
			}
			r2 := r.Clone(r.Context())
			r2.URL.Path = "/"
			fileServer.ServeHTTP(w, r2)
		}
	})
}

func (s *Server) handleSession(w http.ResponseWriter, r *http.Request) {
	authenticated := false
	via := "none"
	scope := ""

	if k := auth.KeyFromContext(r.Context()); k != nil {
		authenticated = true
		scope = k.Scope
		if auth.IsIngress(r.Context()) {
			via = "ingress"
		} else {
			via = "token"
		}
	} else if tok := auth.ExtractToken(r); tok != "" && s.Store != nil {
		if k, err := s.Store.LookupAPIKeyByHash(auth.HashToken(tok)); err == nil {
			authenticated = true
			via = "token"
			scope = k.Scope
		}
	}

	haAddon := s.HAAddon || auth.IsIngress(r.Context())
	suggested := s.suggestedServerURLs(r, haAddon)
	downloads := s.listAgentDownloads()

	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated":   authenticated,
		"via":             via,
		"scope":           scope,
		"ha_addon":        haAddon,
		"public_url":      s.PublicURL,
		"suggested_urls":  suggested,
		"agent_downloads": downloads,
	})
}

func (s *Server) suggestedServerURLs(r *http.Request, haAddon bool) []string {
	seen := map[string]bool{}
	var out []string
	add := func(u string) {
		u = strings.TrimRight(strings.TrimSpace(u), "/")
		if u == "" || seen[u] {
			return
		}
		seen[u] = true
		out = append(out, u)
	}

	if s.PublicURL != "" {
		add(s.PublicURL)
	}
	if haAddon {
		add("http://homeassistant.local:8080")
	}

	// Determine port from Host header or default 8080 when running under Ingress.
	port := "8080"
	if _, p, err := net.SplitHostPort(r.Host); err == nil && p != "" && !auth.IsIngress(r.Context()) {
		port = p
	}
	if !auth.IsIngress(r.Context()) && r.Host != "" {
		scheme := "http"
		if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			scheme = "https"
		}
		add(scheme + "://" + r.Host)
	}

	if ifaces, err := net.Interfaces(); err == nil {
		for _, iface := range ifaces {
			if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
				continue
			}
			addrs, err := iface.Addrs()
			if err != nil {
				continue
			}
			for _, addr := range addrs {
				var ip net.IP
				switch v := addr.(type) {
				case *net.IPNet:
					ip = v.IP
				case *net.IPAddr:
					ip = v.IP
				}
				ip4 := ip.To4()
				if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() {
					continue
				}
				add(fmt.Sprintf("http://%s:%s", ip4.String(), port))
			}
		}
	}
	return out
}

func (s *Server) listAgentDownloads() []string {
	if s.DataDir == "" {
		return []string{}
	}
	entries, err := os.ReadDir(filepath.Join(s.DataDir, "downloads"))
	if err != nil {
		return []string{}
	}
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		if !e.IsDir() {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out
}

func (s *Server) handleEventsWS(w http.ResponseWriter, r *http.Request) {
	ws, err := wsUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer ws.Close()

	ch, cancel := s.Hub.Subscribe()
	defer cancel()

	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			if _, _, err := ws.ReadMessage(); err != nil {
				return
			}
		}
	}()

	for {
		select {
		case <-done:
			return
		case <-r.Context().Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			if err := ws.WriteJSON(ev); err != nil {
				return
			}
		}
	}
}

func (s *Server) handleAgentConnect(w http.ResponseWriter, r *http.Request) {
	ws, err := wsUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer ws.Close()

	var hello tunnel.AgentHello
	if err := ws.ReadJSON(&hello); err != nil {
		return
	}
	if hello.NodeID == "" {
		_ = ws.WriteJSON(tunnel.AgentAck{OK: false, Error: "node_id is required"})
		return
	}
	if k := auth.KeyFromContext(r.Context()); k != nil && k.NodeID != "" && k.NodeID != hello.NodeID {
		_ = ws.WriteJSON(tunnel.AgentAck{OK: false, Error: "token locked to another node_id"})
		return
	}

	name := hello.Name
	if name == "" {
		name = hello.Hostname
	}
	if name == "" {
		name = hello.NodeID
	}
	now := time.Now().UTC()
	meta, _ := json.Marshal(map[string]any{
		"os":       hello.OS,
		"arch":     hello.Arch,
		"hostname": hello.Hostname,
	})
	caps, _ := json.Marshal(map[string]any{
		"exec":     true,
		"terminal": true,
		"files":    true,
		"headless": hello.OS == "linux",
	})
	_ = s.Store.UpsertNode(&store.Node{
		ID:             hello.NodeID,
		Name:           name,
		Kind:           store.KindComputer,
		ConnectionMode: store.ModeAgent,
		SSHPort:        hello.SSHPort,
		VNCPort:        hello.VNCPort,
		Capabilities:   caps,
		Metadata:       meta,
		Status:         store.StatusOnline,
		LastSeenAt:     &now,
	})

	if err := ws.WriteJSON(tunnel.AgentAck{OK: true, NodeID: hello.NodeID}); err != nil {
		return
	}

	sess, err := yamux.Server(tunnel.NewWSNetConn(ws), nil)
	if err != nil {
		return
	}
	s.Hub.RegisterAgent(hello.NodeID, hello, sess)
	s.Hub.Publish(hub.Event{Type: "node.online", NodeID: hello.NodeID})

	// Poll lightweight telemetry periodically while connected
	go func() {
		ticker := time.NewTicker(15 * time.Second)
		defer ticker.Stop()
		pullTel := func() {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if raw, err := s.Hub.CallAgentRPC(ctx, hello.NodeID, "system_info", nil); err == nil {
				_ = s.Store.UpdateNodeTelemetry(hello.NodeID, raw)
				s.Hub.Publish(hub.Event{Type: "node.telemetry", NodeID: hello.NodeID, Payload: raw})
			}
		}
		pullTel()
		for {
			select {
			case <-sess.CloseChan():
				return
			case <-ticker.C:
				pullTel()
			}
		}
	}()

	<-sess.CloseChan()
	if s.Hub.UnregisterAgent(hello.NodeID, sess) {
		_ = s.Store.SetNodeStatus(hello.NodeID, store.StatusOffline, nil)
		s.Hub.Publish(hub.Event{Type: "node.offline", NodeID: hello.NodeID})
	}
}

func (s *Server) handleListNodes(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	nodes, total, err := s.Store.ListNodes(store.NodeFilter{
		Kind:   q.Get("kind"),
		Status: q.Get("status"),
		Tag:    q.Get("tag"),
		Limit:  200,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if nodes == nil {
		nodes = []*store.Node{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": nodes, "total": total})
}

func (s *Server) handleCreateNode(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ID             string          `json:"id"`
		Name           string          `json:"name"`
		Kind           string          `json:"kind"`
		ConnectionMode string          `json:"connection_mode"`
		Host           string          `json:"host"`
		SSHPort        int             `json:"ssh_port"`
		SSHUser        string          `json:"ssh_user"`
		SSHAuthType    string          `json:"ssh_auth_type"`
		SSHSecret      string          `json:"ssh_secret"`
		VNCHost        string          `json:"vnc_host"`
		VNCPort        int             `json:"vnc_port"`
		VNCPassword    string          `json:"vnc_password"`
		Tags           []string        `json:"tags"`
		Capabilities   json.RawMessage `json:"capabilities"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 512*1024)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Name == "" {
		writeErr(w, http.StatusBadRequest, "name is required")
		return
	}
	if req.Kind == "" {
		req.Kind = store.KindComputer
	}
	if req.ConnectionMode == "" {
		req.ConnectionMode = store.ModeDirect
	}

	sshEnc, err := store.Encrypt(s.MasterKey, []byte(req.SSHSecret))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	vncEnc, err := store.Encrypt(s.MasterKey, []byte(req.VNCPassword))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	n := &store.Node{
		ID:             req.ID,
		Name:           req.Name,
		Kind:           req.Kind,
		ConnectionMode: req.ConnectionMode,
		Host:           req.Host,
		SSHPort:        req.SSHPort,
		SSHUser:        req.SSHUser,
		SSHAuthType:    req.SSHAuthType,
		SSHSecretEnc:   sshEnc,
		VNCHost:        req.VNCHost,
		VNCPort:        req.VNCPort,
		VNCPasswordEnc: vncEnc,
		Tags:           req.Tags,
		Capabilities:   req.Capabilities,
		Status:         store.StatusOffline,
	}
	if err := s.Store.CreateNode(n); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	created, _ := s.Store.GetNode(n.ID)
	s.Hub.Publish(hub.Event{Type: "node.updated", NodeID: n.ID})
	writeJSON(w, http.StatusCreated, created)
}

func (s *Server) handleGetNode(w http.ResponseWriter, r *http.Request) {
	n, err := s.Store.GetNode(r.PathValue("id"))
	if err != nil {
		writeNodeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, n)
}

func (s *Server) handleUpdateNode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	existing, err := s.Store.GetNode(id)
	if err != nil {
		writeNodeErr(w, err)
		return
	}
	var req struct {
		Name        *string  `json:"name"`
		Host        *string  `json:"host"`
		SSHPort     *int     `json:"ssh_port"`
		SSHUser     *string  `json:"ssh_user"`
		SSHAuthType *string  `json:"ssh_auth_type"`
		SSHSecret   *string  `json:"ssh_secret"`
		VNCHost     *string  `json:"vnc_host"`
		VNCPort     *int     `json:"vnc_port"`
		VNCPassword *string  `json:"vnc_password"`
		Tags        []string `json:"tags"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 512*1024)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Name != nil {
		existing.Name = *req.Name
	}
	if req.Host != nil {
		existing.Host = *req.Host
	}
	if req.SSHPort != nil {
		existing.SSHPort = *req.SSHPort
	}
	if req.SSHUser != nil {
		existing.SSHUser = *req.SSHUser
	}
	if req.SSHAuthType != nil {
		existing.SSHAuthType = *req.SSHAuthType
	}
	if req.SSHSecret != nil && *req.SSHSecret != "" {
		existing.SSHSecretEnc, _ = store.Encrypt(s.MasterKey, []byte(*req.SSHSecret))
	}
	if req.VNCHost != nil {
		existing.VNCHost = *req.VNCHost
	}
	if req.VNCPort != nil {
		existing.VNCPort = *req.VNCPort
	}
	if req.VNCPassword != nil && *req.VNCPassword != "" {
		existing.VNCPasswordEnc, _ = store.Encrypt(s.MasterKey, []byte(*req.VNCPassword))
	}
	if req.Tags != nil {
		existing.Tags = req.Tags
	}
	if err := s.Store.UpsertNode(existing); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	updated, _ := s.Store.GetNode(id)
	s.Hub.Publish(hub.Event{Type: "node.updated", NodeID: id})
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) handleDeleteNode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.Store.DeleteNode(id); err != nil {
		writeNodeErr(w, err)
		return
	}
	s.Hub.Publish(hub.Event{Type: "node.updated", NodeID: id})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleExec(w http.ResponseWriter, r *http.Request) {
	n, err := s.Store.GetNode(r.PathValue("id"))
	if err != nil {
		writeNodeErr(w, err)
		return
	}
	var req struct {
		Command        string `json:"command"`
		TimeoutSeconds int    `json:"timeout_seconds"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 128*1024)).Decode(&req); err != nil || req.Command == "" {
		writeErr(w, http.StatusBadRequest, "command is required")
		return
	}
	timeout := time.Duration(req.TimeoutSeconds) * time.Second
	res, err := sshclient.Exec(r.Context(), n, s.Hub, s.MasterKey, req.Command, timeout)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleTerminalWS(w http.ResponseWriter, r *http.Request) {
	n, err := s.Store.GetNode(r.PathValue("id"))
	if err != nil {
		writeNodeErr(w, err)
		return
	}
	ws, err := wsUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer ws.Close()
	if err := sshclient.AttachTerminalWS(r.Context(), n, s.Hub, s.MasterKey, ws); err != nil {
		_ = ws.WriteMessage(websocket.TextMessage, []byte("\r\n[fleet terminal error: "+err.Error()+"]\r\n"))
	}
}

func (s *Server) handleFilesGet(w http.ResponseWriter, r *http.Request) {
	n, err := s.Store.GetNode(r.PathValue("id"))
	if err != nil {
		writeNodeErr(w, err)
		return
	}
	p := r.URL.Query().Get("path")
	action := r.URL.Query().Get("action")
	if action == "read" {
		data, err := sshclient.ReadFile(r.Context(), n, s.Hub, s.MasterKey, p, 512*1024)
		if err != nil {
			writeErr(w, http.StatusBadGateway, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"path": p, "content": string(data)})
		return
	}
	entries, err := sshclient.ListDir(r.Context(), n, s.Hub, s.MasterKey, p)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"path": p, "entries": entries})
}

func (s *Server) handleFilesPut(w http.ResponseWriter, r *http.Request) {
	n, err := s.Store.GetNode(r.PathValue("id"))
	if err != nil {
		writeNodeErr(w, err)
		return
	}
	var req struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 2*1024*1024)).Decode(&req); err != nil || req.Path == "" {
		writeErr(w, http.StatusBadRequest, "path and content are required")
		return
	}
	if err := sshclient.WriteFile(r.Context(), n, s.Hub, s.MasterKey, req.Path, []byte(req.Content)); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleDesktopEnsure(w http.ResponseWriter, r *http.Request) {
	n, err := s.Store.GetNode(r.PathValue("id"))
	if err != nil {
		writeNodeErr(w, err)
		return
	}
	var req struct {
		Width  int `json:"width"`
		Height int `json:"height"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&req)
	info, err := desktop.EnsureHeadlessDisplay(r.Context(), n, s.Hub, s.MasterKey, req.Width, req.Height)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, info)
}

func (s *Server) handleDesktopWS(w http.ResponseWriter, r *http.Request) {
	n, err := s.Store.GetNode(r.PathValue("id"))
	if err != nil {
		writeNodeErr(w, err)
		return
	}
	ws, err := noVNCUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer ws.Close()
	_ = desktop.ProxyNoVNC(r.Context(), n, s.Hub, s.MasterKey, ws)
}

func (s *Server) handleDesktopScreenshot(w http.ResponseWriter, r *http.Request) {
	n, err := s.Store.GetNode(r.PathValue("id"))
	if err != nil {
		writeNodeErr(w, err)
		return
	}
	pngData, _, _, err := desktop.CaptureScreenshot(r.Context(), n, s.Hub, s.MasterKey)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(pngData)
}

func (s *Server) handleDesktopInput(w http.ResponseWriter, r *http.Request) {
	n, err := s.Store.GetNode(r.PathValue("id"))
	if err != nil {
		writeNodeErr(w, err)
		return
	}
	var act desktop.InputAction
	if err := json.NewDecoder(io.LimitReader(r.Body, 32*1024)).Decode(&act); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if err := desktop.SendInput(r.Context(), n, s.Hub, s.MasterKey, act); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleMCUInvoke(w http.ResponseWriter, r *http.Request) {
	n, err := s.Store.GetNode(r.PathValue("id"))
	if err != nil {
		writeNodeErr(w, err)
		return
	}
	var req struct {
		Action         string          `json:"action"`
		Params         json.RawMessage `json:"params"`
		TimeoutSeconds int             `json:"timeout_seconds"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 128*1024)).Decode(&req); err != nil || req.Action == "" {
		writeErr(w, http.StatusBadRequest, "action is required")
		return
	}
	timeout := 10 * time.Second
	if req.TimeoutSeconds > 0 {
		timeout = time.Duration(req.TimeoutSeconds) * time.Second
	}
	ctx, cancel := context.WithTimeout(r.Context(), timeout)
	defer cancel()
	res, err := s.Hub.SendMCUCommand(ctx, n.ID, n.ConnectionMode, req.Action, req.Params)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleStreamLive(w http.ResponseWriter, r *http.Request) {
	s.Broker.ServeLiveMJPEG(w, r, r.PathValue("id"), r.PathValue("stream"))
}

func (s *Server) handleStreamSnapshot(w http.ResponseWriter, r *http.Request) {
	jpg, _, err := s.Broker.GetSnapshot(r.PathValue("id"), r.PathValue("stream"))
	if err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(jpg)
}

func (s *Server) handleRecordStart(w http.ResponseWriter, r *http.Request) {
	rec, err := s.Broker.StartRecording(r.PathValue("id"), r.PathValue("stream"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleRecordStop(w http.ResponseWriter, r *http.Request) {
	rec, err := s.Broker.StopRecording(r.PathValue("id"), r.PathValue("stream"))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rec)
}

func (s *Server) handleListRecordings(w http.ResponseWriter, r *http.Request) {
	nodeID := r.URL.Query().Get("node_id")
	recs, err := s.Store.ListRecordings(nodeID, 100)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if recs == nil {
		recs = []*store.Recording{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": recs})
}

func (s *Server) handleRecordingStream(w http.ResponseWriter, r *http.Request) {
	rec, err := s.Store.GetRecording(r.PathValue("id"))
	if err != nil {
		writeNodeErr(w, err)
		return
	}
	if rec.Format == "mp4" {
		w.Header().Set("Content-Type", "video/mp4")
		http.ServeFile(w, r, rec.FilePath)
		return
	}
	if err := mcu.ServeMJPEGFile(w, r, rec.FilePath); err != nil {
		writeErr(w, http.StatusNotFound, err.Error())
	}
}

func (s *Server) handleRecordingDownload(w http.ResponseWriter, r *http.Request) {
	rec, err := s.Store.GetRecording(r.PathValue("id"))
	if err != nil {
		writeNodeErr(w, err)
		return
	}
	ext := filepath.Ext(rec.FilePath)
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s%s"`, rec.ID, ext))
	http.ServeFile(w, r, rec.FilePath)
}

func (s *Server) handleDeleteRecording(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	rec, err := s.Store.GetRecording(id)
	if err != nil {
		writeNodeErr(w, err)
		return
	}
	_ = os.Remove(rec.FilePath)
	if err := s.Store.DeleteRecording(id); err != nil {
		writeNodeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleListKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := s.Store.ListAPIKeys()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if keys == nil {
		keys = []*store.APIKey{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": keys})
}

func (s *Server) handleCreateKey(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name   string `json:"name"`
		Scope  string `json:"scope"`
		NodeID string `json:"node_id"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 16*1024)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Name == "" {
		req.Name = "api-key"
	}
	if req.Scope == "" {
		req.Scope = auth.ScopeOperator
	}
	raw, prefix, hash, err := auth.GenerateKey(req.Scope)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	k := &store.APIKey{
		Name:    req.Name,
		Prefix:  prefix,
		KeyHash: hash,
		Scope:   req.Scope,
		NodeID:  req.NodeID,
	}
	if err := s.Store.CreateAPIKey(k); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"key":    k,
		"secret": raw,
	})
}

func (s *Server) handleDeleteKey(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.DeleteAPIKey(r.PathValue("id")); err != nil {
		writeNodeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func writeNodeErr(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	writeErr(w, http.StatusInternalServerError, err.Error())
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
