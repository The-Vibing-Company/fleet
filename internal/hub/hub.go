package hub

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"fleet/internal/tunnel"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/hashicorp/yamux"
)

// Event represents a live control-plane notification broadcast over WS /api/v1/events.
type Event struct {
	Type      string          `json:"type"`
	NodeID    string          `json:"node_id,omitempty"`
	Payload   json.RawMessage `json:"payload,omitempty"`
	Timestamp time.Time       `json:"timestamp"`
}

// AgentSession holds a live Yamux-multiplexed dial-home agent connection.
type AgentSession struct {
	NodeID  string
	Hello   tunnel.AgentHello
	Session *yamux.Session
}

// MCUCmdResult carries the outcome of an MCU action invocation.
type MCUCmdResult struct {
	OK    bool            `json:"ok"`
	Error string          `json:"error,omitempty"`
	Data  json.RawMessage `json:"data,omitempty"`
}

// PollCommand represents a command queued for an HTTP-polling MCU.
type PollCommand struct {
	ReqID  string          `json:"req_id"`
	Action string          `json:"action"`
	Params json.RawMessage `json:"params"`
}

type mcuWSSession struct {
	nodeID  string
	ws      *websocket.Conn
	writeMu sync.Mutex
}

// Hub manages all active agent sessions, MCU sessions, poll queues, and event subscribers.
type Hub struct {
	mu          sync.RWMutex
	agents      map[string]*AgentSession
	mcuWS       map[string]*mcuWSSession
	pendingCmds map[string]chan MCUCmdResult
	pollQueues  map[string][]PollCommand
	subs        map[string]chan Event
}

// New creates an initialized Hub.
func New() *Hub {
	return &Hub{
		agents:      make(map[string]*AgentSession),
		mcuWS:       make(map[string]*mcuWSSession),
		pendingCmds: make(map[string]chan MCUCmdResult),
		pollQueues:  make(map[string][]PollCommand),
		subs:        make(map[string]chan Event),
	}
}

// Publish emits an event to all active WebSocket subscribers without blocking.
func (h *Hub) Publish(ev Event) {
	if ev.Timestamp.IsZero() {
		ev.Timestamp = time.Now().UTC()
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, ch := range h.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

// Subscribe registers a listener channel and returns a cancel function.
func (h *Hub) Subscribe() (<-chan Event, func()) {
	id := uuid.NewString()
	ch := make(chan Event, 32)
	h.mu.Lock()
	h.subs[id] = ch
	h.mu.Unlock()
	return ch, func() {
		h.mu.Lock()
		if _, ok := h.subs[id]; ok {
			delete(h.subs, id)
			close(ch)
		}
		h.mu.Unlock()
	}
}

// RegisterAgent stores an active agent Yamux session, closing any stale previous session.
func (h *Hub) RegisterAgent(nodeID string, hello tunnel.AgentHello, sess *yamux.Session) {
	h.mu.Lock()
	prev := h.agents[nodeID]
	h.agents[nodeID] = &AgentSession{NodeID: nodeID, Hello: hello, Session: sess}
	h.mu.Unlock()
	if prev != nil && prev.Session != nil && prev.Session != sess {
		_ = prev.Session.Close()
	}
}

// UnregisterAgent removes the session only if it matches sess.
func (h *Hub) UnregisterAgent(nodeID string, sess *yamux.Session) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	cur, ok := h.agents[nodeID]
	if !ok || (sess != nil && cur.Session != sess) {
		return false
	}
	delete(h.agents, nodeID)
	return true
}

// GetAgent returns the active AgentSession if connected.
func (h *Hub) GetAgent(nodeID string) (*AgentSession, bool) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	s, ok := h.agents[nodeID]
	return s, ok && s.Session != nil && !s.Session.IsClosed()
}

// DialAgentTCP opens a multiplexed TCP stream through the connected fleet-agent to addr.
func (h *Hub) DialAgentTCP(ctx context.Context, nodeID, addr string) (net.Conn, error) {
	ag, ok := h.GetAgent(nodeID)
	if !ok {
		return nil, fmt.Errorf("agent %q is offline", nodeID)
	}
	stream, err := ag.Session.Open()
	if err != nil {
		return nil, fmt.Errorf("open agent stream: %w", err)
	}
	if deadline, has := ctx.Deadline(); has {
		_ = stream.SetDeadline(deadline)
		defer func() { _ = stream.SetDeadline(time.Time{}) }()
	}
	hdr := tunnel.StreamHeader{Type: "tcp", Addr: addr}
	b, _ := json.Marshal(hdr)
	if _, err := stream.Write(append(b, '\n')); err != nil {
		_ = stream.Close()
		return nil, err
	}
	br := bufio.NewReader(stream)
	line, err := br.ReadBytes('\n')
	if err != nil {
		_ = stream.Close()
		return nil, fmt.Errorf("read agent tcp ack: %w", err)
	}
	var resp tunnel.StreamResp
	if err := json.Unmarshal(line, &resp); err != nil {
		_ = stream.Close()
		return nil, err
	}
	if !resp.OK {
		_ = stream.Close()
		return nil, errors.New(resp.Error)
	}
	if br.Buffered() > 0 {
		return &prefixedConn{Conn: stream, br: br}, nil
	}
	return stream, nil
}

// CallAgentRPC executes an RPC method over a dedicated Yamux stream on fleet-agent.
func (h *Hub) CallAgentRPC(ctx context.Context, nodeID, method string, params any) (json.RawMessage, error) {
	ag, ok := h.GetAgent(nodeID)
	if !ok {
		return nil, fmt.Errorf("agent %q is offline", nodeID)
	}
	stream, err := ag.Session.Open()
	if err != nil {
		return nil, fmt.Errorf("open agent rpc stream: %w", err)
	}
	defer stream.Close()

	if deadline, has := ctx.Deadline(); has {
		_ = stream.SetDeadline(deadline)
	}
	var rawParams json.RawMessage
	if params != nil {
		rawParams, err = json.Marshal(params)
		if err != nil {
			return nil, err
		}
	}
	hdr := tunnel.StreamHeader{Type: "rpc", Method: method, Params: rawParams}
	b, _ := json.Marshal(hdr)
	if _, err := stream.Write(append(b, '\n')); err != nil {
		return nil, err
	}
	br := bufio.NewReader(stream)
	line, err := br.ReadBytes('\n')
	if err != nil {
		return nil, fmt.Errorf("read agent rpc response: %w", err)
	}
	var resp tunnel.StreamResp
	if err := json.Unmarshal(line, &resp); err != nil {
		return nil, err
	}
	if !resp.OK {
		return nil, errors.New(resp.Error)
	}
	return resp.Data, nil
}

// OpenAgentStream opens a raw RPC stream (used for interactive shell fallback).
func (h *Hub) OpenAgentStream(ctx context.Context, nodeID, method string, params any) (net.Conn, error) {
	ag, ok := h.GetAgent(nodeID)
	if !ok {
		return nil, fmt.Errorf("agent %q is offline", nodeID)
	}
	stream, err := ag.Session.Open()
	if err != nil {
		return nil, err
	}
	var rawParams json.RawMessage
	if params != nil {
		rawParams, _ = json.Marshal(params)
	}
	hdr := tunnel.StreamHeader{Type: "rpc", Method: method, Params: rawParams}
	b, _ := json.Marshal(hdr)
	if _, err := stream.Write(append(b, '\n')); err != nil {
		_ = stream.Close()
		return nil, err
	}
	return stream, nil
}

// RegisterMCUWS registers a live WebSocket MCU connection.
func (h *Hub) RegisterMCUWS(nodeID string, ws *websocket.Conn) {
	h.mu.Lock()
	prev := h.mcuWS[nodeID]
	h.mcuWS[nodeID] = &mcuWSSession{nodeID: nodeID, ws: ws}
	h.mu.Unlock()
	if prev != nil && prev.ws != ws {
		_ = prev.ws.Close()
	}
}

// UnregisterMCUWS removes the WS session if it matches ws.
func (h *Hub) UnregisterMCUWS(nodeID string, ws *websocket.Conn) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	cur, ok := h.mcuWS[nodeID]
	if !ok || (ws != nil && cur.ws != ws) {
		return false
	}
	delete(h.mcuWS, nodeID)
	return true
}

// IsMCUWSOnline reports whether an MCU has an active WebSocket connection.
func (h *Hub) IsMCUWSOnline(nodeID string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	_, ok := h.mcuWS[nodeID]
	return ok
}

// SendMCUCommand sends an action to a WebSocket-connected MCU (or queues it for an HTTP-polling MCU) and awaits the result.
func (h *Hub) SendMCUCommand(ctx context.Context, nodeID, mode, action string, params json.RawMessage) (MCUCmdResult, error) {
	if len(params) == 0 {
		params = json.RawMessage("{}")
	}
	reqID := "req_" + uuid.NewString()[:12]
	resCh := make(chan MCUCmdResult, 1)

	h.mu.Lock()
	wsSess, hasWS := h.mcuWS[nodeID]
	h.pendingCmds[reqID] = resCh
	if !hasWS {
		if mode != "mcu_poll" {
			delete(h.pendingCmds, reqID)
			h.mu.Unlock()
			return MCUCmdResult{}, fmt.Errorf("microcontroller %q is offline", nodeID)
		}
		h.pollQueues[nodeID] = append(h.pollQueues[nodeID], PollCommand{
			ReqID:  reqID,
			Action: action,
			Params: params,
		})
	}
	h.mu.Unlock()

	defer func() {
		h.mu.Lock()
		delete(h.pendingCmds, reqID)
		h.mu.Unlock()
	}()

	if hasWS {
		msg := map[string]any{
			"type":   "command",
			"req_id": reqID,
			"action": action,
			"params": json.RawMessage(params),
		}
		wsSess.writeMu.Lock()
		err := wsSess.ws.WriteJSON(msg)
		wsSess.writeMu.Unlock()
		if err != nil {
			return MCUCmdResult{}, fmt.Errorf("write mcu command: %w", err)
		}
	}

	select {
	case res := <-resCh:
		return res, nil
	case <-ctx.Done():
		return MCUCmdResult{}, fmt.Errorf("timed out waiting for microcontroller %q response to %q", nodeID, action)
	}
}

// ResolveMCUResult delivers a command response from either WS or HTTP-poll result endpoint.
func (h *Hub) ResolveMCUResult(reqID string, res MCUCmdResult) bool {
	h.mu.RLock()
	ch, ok := h.pendingCmds[reqID]
	h.mu.RUnlock()
	if !ok {
		return false
	}
	select {
	case ch <- res:
		return true
	default:
		return false
	}
}

// DequeuePollCommands pops all pending commands for an HTTP-polling MCU.
func (h *Hub) DequeuePollCommands(nodeID string) []PollCommand {
	h.mu.Lock()
	defer h.mu.Unlock()
	cmds := h.pollQueues[nodeID]
	if len(cmds) == 0 {
		return nil
	}
	delete(h.pollQueues, nodeID)
	return cmds
}

type prefixedConn struct {
	net.Conn
	br *bufio.Reader
}

func (p *prefixedConn) Read(b []byte) (int, error) {
	if p.br.Buffered() > 0 {
		return p.br.Read(b)
	}
	return p.Conn.Read(b)
}
