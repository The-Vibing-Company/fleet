package mcu

import (
	"context"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"strings"
	"time"

	"fleet/internal/hub"
	"fleet/internal/store"
	"github.com/gorilla/websocket"
)

var wsUpgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
}

// Handler handles microcontroller WebSocket, HTTP-polling, and camera stream ingest endpoints.
type Handler struct {
	Store  *store.Store
	Hub    *hub.Hub
	Broker *StreamBroker
}

type wsEnvelope struct {
	Type         string          `json:"type"`
	NodeID       string          `json:"node_id"`
	Name         string          `json:"name"`
	Hardware     string          `json:"hardware"`
	Tags         []string        `json:"tags"`
	Capabilities json.RawMessage `json:"capabilities"`
	Data         json.RawMessage `json:"data"`
	ReqID        string          `json:"req_id"`
	OK           bool            `json:"ok"`
	Error        string          `json:"error"`
	Stream       string          `json:"stream"`
}

// HandleMCUWS handles WS /api/v1/mcu/connect for real-time microcontrollers.
func (h *Handler) HandleMCUWS(w http.ResponseWriter, r *http.Request) {
	ws, err := wsUpgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer ws.Close()

	var nodeID string
	defaultStream := "camera"

	for {
		msgType, data, err := ws.ReadMessage()
		if err != nil {
			break
		}
		if msgType == websocket.BinaryMessage {
			if nodeID != "" {
				_ = h.Broker.PublishFrame(nodeID, defaultStream, data)
			}
			continue
		}
		var env wsEnvelope
		if err := json.Unmarshal(data, &env); err != nil {
			continue
		}

		switch env.Type {
		case "hello":
			if env.NodeID == "" {
				continue
			}
			nodeID = env.NodeID
			name := env.Name
			if name == "" {
				name = nodeID
			}
			now := time.Now().UTC()
			meta, _ := json.Marshal(map[string]string{"hardware": env.Hardware})
			_ = h.Store.UpsertNode(&store.Node{
				ID:             nodeID,
				Name:           name,
				Kind:           store.KindMCU,
				ConnectionMode: store.ModeMCUWS,
				Tags:           env.Tags,
				Capabilities:   env.Capabilities,
				Metadata:       meta,
				Status:         store.StatusOnline,
				LastSeenAt:     &now,
			})
			h.Hub.RegisterMCUWS(nodeID, ws)
			_ = ws.WriteJSON(map[string]any{"type": "ack", "ok": true, "node_id": nodeID})
			h.Hub.Publish(hub.Event{Type: "node.online", NodeID: nodeID})

		case "telemetry":
			target := env.NodeID
			if target == "" {
				target = nodeID
			}
			if target == "" || len(env.Data) == 0 {
				continue
			}
			_ = h.Store.UpdateNodeTelemetry(target, env.Data)
			h.Hub.Publish(hub.Event{Type: "node.telemetry", NodeID: target, Payload: env.Data})

		case "result":
			if env.ReqID != "" {
				h.Hub.ResolveMCUResult(env.ReqID, hub.MCUCmdResult{
					OK:    env.OK,
					Error: env.Error,
					Data:  env.Data,
				})
			}
		}
	}

	if nodeID != "" {
		if h.Hub.UnregisterMCUWS(nodeID, ws) {
			_ = h.Store.SetNodeStatus(nodeID, store.StatusOffline, nil)
			h.Hub.Publish(hub.Event{Type: "node.offline", NodeID: nodeID})
		}
	}
}

// HandleMCUPing handles POST /api/v1/mcu/{id}/ping for HTTP-polling microcontrollers.
func (h *Handler) HandleMCUPing(w http.ResponseWriter, r *http.Request) {
	nodeID := r.PathValue("id")
	if nodeID == "" {
		http.Error(w, "missing node id", http.StatusBadRequest)
		return
	}
	var req struct {
		Name         string          `json:"name"`
		Hardware     string          `json:"hardware"`
		Tags         []string        `json:"tags"`
		Capabilities json.RawMessage `json:"capabilities"`
		Telemetry    json.RawMessage `json:"telemetry"`
	}
	_ = json.NewDecoder(io.LimitReader(r.Body, 256*1024)).Decode(&req)

	now := time.Now().UTC()
	var meta json.RawMessage
	if req.Hardware != "" {
		meta, _ = json.Marshal(map[string]string{"hardware": req.Hardware})
	}
	existing, err := h.Store.GetNode(nodeID)
	wasOffline := err != nil || existing.Status != store.StatusOnline

	_ = h.Store.UpsertNode(&store.Node{
		ID:             nodeID,
		Name:           req.Name,
		Kind:           store.KindMCU,
		ConnectionMode: store.ModeMCUPoll,
		Tags:           req.Tags,
		Capabilities:   req.Capabilities,
		Telemetry:      req.Telemetry,
		Metadata:       meta,
		Status:         store.StatusOnline,
		LastSeenAt:     &now,
	})
	if wasOffline {
		h.Hub.Publish(hub.Event{Type: "node.online", NodeID: nodeID})
	}
	if len(req.Telemetry) > 0 {
		h.Hub.Publish(hub.Event{Type: "node.telemetry", NodeID: nodeID, Payload: req.Telemetry})
	}

	cmds := h.Hub.DequeuePollCommands(nodeID)
	if cmds == nil {
		cmds = []hub.PollCommand{}
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{
		"ok":       true,
		"commands": cmds,
	})
}

// HandleMCUResult handles POST /api/v1/mcu/{id}/result for HTTP-polling microcontrollers.
func (h *Handler) HandleMCUResult(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ReqID string          `json:"req_id"`
		OK    bool            `json:"ok"`
		Error string          `json:"error"`
		Data  json.RawMessage `json:"data"`
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 256*1024)).Decode(&req); err != nil {
		http.Error(w, "invalid json", http.StatusBadRequest)
		return
	}
	matched := h.Hub.ResolveMCUResult(req.ReqID, hub.MCUCmdResult{
		OK:    req.OK,
		Error: req.Error,
		Data:  req.Data,
	})
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": matched})
}

// HandleStreamIngest accepts single image/jpeg frames or continuous multipart/x-mixed-replace MJPEG pushes.
func (h *Handler) HandleStreamIngest(w http.ResponseWriter, r *http.Request) {
	nodeID := r.PathValue("id")
	streamName := r.PathValue("stream")
	if streamName == "" {
		streamName = "camera"
	}

	ct := r.Header.Get("Content-Type")
	mediaType, params, err := mime.ParseMediaType(ct)
	if err == nil && strings.HasPrefix(mediaType, "multipart/") && params["boundary"] != "" {
		mr := multipart.NewReader(r.Body, params["boundary"])
		var count int
		for {
			part, err := mr.NextPart()
			if err != nil {
				break
			}
			frame, rerr := io.ReadAll(io.LimitReader(part, 4*1024*1024))
			_ = part.Close()
			if rerr != nil {
				break
			}
			if h.Broker.PublishFrame(nodeID, streamName, frame) == nil {
				count++
			}
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "frames": count})
		return
	}

	frame, err := io.ReadAll(io.LimitReader(r.Body, 4*1024*1024))
	if err != nil {
		http.Error(w, "read frame failed", http.StatusBadRequest)
		return
	}
	if err := h.Broker.PublishFrame(nodeID, streamName, frame); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "bytes": len(frame)})
}

// StartPollSweeper marks HTTP-polling MCUs offline if they haven't pinged within maxAge.
func (h *Handler) StartPollSweeper(ctx context.Context, interval, maxAge time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			ids, err := h.Store.MarkStalePollNodesOffline(time.Now().UTC().Add(-maxAge))
			if err == nil {
				for _, id := range ids {
					h.Hub.Publish(hub.Event{Type: "node.offline", NodeID: id})
				}
			}
		}
	}
}
