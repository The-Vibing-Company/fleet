package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"fleet/internal/hub"
	"fleet/internal/mcu"
	"fleet/internal/store"
)

const ProtocolVersion = "2025-03-26"

// Server implements the Model Context Protocol (MCP) over Streamable HTTP.
type Server struct {
	Store     *store.Store
	Hub       *hub.Hub
	Broker    *mcu.StreamBroker
	MasterKey []byte
}

type rpcReq struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResp struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// ServeHTTP handles POST /mcp (Streamable HTTP stateless JSON mode) and GET /mcp info.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"name":             "fleet-mcp",
			"protocol_version": ProtocolVersion,
			"transport":        "streamable-http",
		})
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, 2*1024*1024))
	if err != nil {
		writeRPCError(w, nil, -32700, "failed to read request body")
		return
	}

	var req rpcReq
	if err := json.Unmarshal(body, &req); err != nil {
		writeRPCError(w, nil, -32700, "invalid JSON-RPC payload")
		return
	}
	if req.JSONRPC == "" {
		req.JSONRPC = "2.0"
	}

	// JSON-RPC notifications have no id (or null id)
	if len(req.ID) == 0 || string(req.ID) == "null" {
		if req.Method == "notifications/initialized" || strings.HasPrefix(req.Method, "notifications/") {
			w.WriteHeader(http.StatusAccepted)
			return
		}
	}

	res, rpcErr := s.dispatch(r.Context(), req)
	w.Header().Set("Content-Type", "application/json")
	if rpcErr != nil {
		_ = json.NewEncoder(w).Encode(rpcResp{JSONRPC: "2.0", ID: req.ID, Error: rpcErr})
		return
	}
	_ = json.NewEncoder(w).Encode(rpcResp{JSONRPC: "2.0", ID: req.ID, Result: res})
}

func writeRPCError(w http.ResponseWriter, id json.RawMessage, code int, msg string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	_ = json.NewEncoder(w).Encode(rpcResp{
		JSONRPC: "2.0",
		ID:      id,
		Error:   &rpcError{Code: code, Message: msg},
	})
}

func (s *Server) dispatch(ctx context.Context, req rpcReq) (any, *rpcError) {
	switch req.Method {
	case "initialize":
		return map[string]any{
			"protocolVersion": ProtocolVersion,
			"capabilities": map[string]any{
				"tools":     map[string]any{"listChanged": false},
				"resources": map[string]any{"subscribe": false, "listChanged": false},
			},
			"serverInfo": map[string]any{
				"name":    "fleet-mcp",
				"version": "1.0.0",
			},
			"instructions": "Control computers (SSH/agent exec, files, headless virtual desktops) and microcontrollers (dynamic actions, live camera snapshots, recordings) connected to Fleet.",
		}, nil

	case "ping":
		return map[string]any{}, nil

	case "tools/list":
		return map[string]any{"tools": toolDefinitions()}, nil

	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil || p.Name == "" {
			return nil, &rpcError{Code: -32602, Message: "tools/call requires name and arguments"}
		}
		return s.callTool(ctx, p.Name, p.Arguments), nil

	case "resources/list":
		return map[string]any{
			"resources": []map[string]any{
				{
					"uri":         "fleet://nodes",
					"name":        "Fleet Inventory",
					"description": "Live list of all computers and microcontrollers registered in Fleet",
					"mimeType":    "application/json",
				},
			},
		}, nil

	case "resources/read":
		var p struct {
			URI string `json:"uri"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil || p.URI == "" {
			return nil, &rpcError{Code: -32602, Message: "resources/read requires uri"}
		}
		return s.readResource(p.URI)

	default:
		return nil, &rpcError{Code: -32601, Message: fmt.Sprintf("method not found: %s", req.Method)}
	}
}

func (s *Server) readResource(uri string) (any, *rpcError) {
	if uri == "fleet://nodes" {
		nodes, total, err := s.Store.ListNodes(store.NodeFilter{Limit: 200})
		if err != nil {
			return nil, &rpcError{Code: -32603, Message: err.Error()}
		}
		b, _ := json.MarshalIndent(map[string]any{"total": total, "nodes": nodes}, "", "  ")
		return map[string]any{
			"contents": []map[string]any{
				{"uri": uri, "mimeType": "application/json", "text": string(b)},
			},
		}, nil
	}
	if strings.HasPrefix(uri, "fleet://nodes/") && strings.HasSuffix(uri, "/telemetry") {
		id := strings.TrimSuffix(strings.TrimPrefix(uri, "fleet://nodes/"), "/telemetry")
		n, err := s.Store.GetNode(id)
		if err != nil {
			return nil, &rpcError{Code: -32002, Message: fmt.Sprintf("node %q not found", id)}
		}
		return map[string]any{
			"contents": []map[string]any{
				{"uri": uri, "mimeType": "application/json", "text": string(n.Telemetry)},
			},
		}, nil
	}
	return nil, &rpcError{Code: -32002, Message: fmt.Sprintf("unknown resource URI: %s", uri)}
}
