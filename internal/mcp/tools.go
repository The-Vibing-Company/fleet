package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"fleet/internal/desktop"
	"fleet/internal/sshclient"
	"fleet/internal/store"
)

type toolDef struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	Annotations map[string]any `json:"annotations,omitempty"`
}

func toolDefinitions() []toolDef {
	return []toolDef{
		{
			Name:        "fleet_list_nodes",
			Description: "List managed computers and microcontrollers with optional kind/status/tag filtering and pagination.",
			Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"kind":            map[string]any{"type": "string", "enum": []string{"computer", "mcu"}, "description": "Filter by node kind"},
					"status":          map[string]any{"type": "string", "enum": []string{"online", "offline"}, "description": "Filter by live status"},
					"tag":             map[string]any{"type": "string", "description": "Filter by tag"},
					"limit":           map[string]any{"type": "integer", "default": 25, "minimum": 1, "maximum": 200},
					"offset":          map[string]any{"type": "integer", "default": 0, "minimum": 0},
					"response_format": map[string]any{"type": "string", "enum": []string{"markdown", "json"}, "default": "markdown"},
				},
			},
		},
		{
			Name:        "fleet_get_node",
			Description: "Inspect full details, declared capabilities/actions, and live telemetry for one node.",
			Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"node_id"},
				"properties": map[string]any{
					"node_id":         map[string]any{"type": "string", "description": "ID of the computer or microcontroller"},
					"response_format": map[string]any{"type": "string", "enum": []string{"markdown", "json"}, "default": "markdown"},
				},
			},
		},
		{
			Name:        "fleet_exec_command",
			Description: "Execute a shell command on a managed computer (via direct SSH or fleet-agent tunnel).",
			Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": false, "openWorldHint": true},
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"node_id", "command"},
				"properties": map[string]any{
					"node_id":         map[string]any{"type": "string"},
					"command":         map[string]any{"type": "string", "description": "Shell command to run"},
					"timeout_seconds": map[string]any{"type": "integer", "default": 30, "minimum": 1, "maximum": 300},
					"response_format": map[string]any{"type": "string", "enum": []string{"markdown", "json"}, "default": "markdown"},
				},
			},
		},
		{
			Name:        "fleet_read_file",
			Description: "Read a file from a managed computer via SFTP or agent RPC.",
			Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"node_id", "path"},
				"properties": map[string]any{
					"node_id":   map[string]any{"type": "string"},
					"path":      map[string]any{"type": "string", "description": "Remote file path"},
					"max_bytes": map[string]any{"type": "integer", "default": 131072, "minimum": 1, "maximum": 1048576},
				},
			},
		},
		{
			Name:        "fleet_write_file",
			Description: "Write text content to a file on a managed computer via SFTP or agent RPC.",
			Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": true, "openWorldHint": false},
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"node_id", "path", "content"},
				"properties": map[string]any{
					"node_id": map[string]any{"type": "string"},
					"path":    map[string]any{"type": "string"},
					"content": map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "fleet_desktop_ensure",
			Description: "Start or verify a headless virtual X11/VNC desktop on a computer (works with no physical monitor plugged in).",
			Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"node_id"},
				"properties": map[string]any{
					"node_id": map[string]any{"type": "string"},
					"width":   map[string]any{"type": "integer", "default": 1280},
					"height":  map[string]any{"type": "integer", "default": 800},
				},
			},
		},
		{
			Name:        "fleet_desktop_screenshot",
			Description: "Capture the computer's live or headless virtual desktop screen and return it as a PNG image.",
			Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"node_id"},
				"properties": map[string]any{
					"node_id": map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "fleet_desktop_input",
			Description: "Send mouse movement/clicks/scroll or keyboard typing/shortcuts to a computer's desktop.",
			Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": false, "openWorldHint": false},
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"node_id", "action"},
				"properties": map[string]any{
					"node_id": map[string]any{"type": "string"},
					"action":  map[string]any{"type": "string", "enum": []string{"move", "click", "double_click", "scroll", "type", "key"}},
					"x":       map[string]any{"type": "integer", "default": 0},
					"y":       map[string]any{"type": "integer", "default": 0},
					"button":  map[string]any{"type": "string", "enum": []string{"left", "middle", "right"}, "default": "left"},
					"delta":   map[string]any{"type": "integer", "default": 3, "description": "Scroll wheel steps (+ up, - down)"},
					"text":    map[string]any{"type": "string", "description": "Text to type when action='type'"},
					"key":     map[string]any{"type": "string", "description": "Key or combo like 'Return', 'Ctrl+c', 'Alt+Tab' when action='key'"},
				},
			},
		},
		{
			Name:        "fleet_mcu_invoke",
			Description: "Invoke any capability/action declared by a microcontroller (e.g. set_led, set_servo, start_stream).",
			Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": false, "openWorldHint": true},
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"node_id", "action"},
				"properties": map[string]any{
					"node_id":         map[string]any{"type": "string"},
					"action":          map[string]any{"type": "string", "description": "Action name from node capabilities"},
					"params":          map[string]any{"type": "object", "default": map[string]any{}, "description": "Action parameters JSON object"},
					"timeout_seconds": map[string]any{"type": "integer", "default": 10, "minimum": 1, "maximum": 60},
				},
			},
		},
		{
			Name:        "fleet_stream_snapshot",
			Description: "Fetch the latest JPEG frame from a microcontroller camera stream as an image.",
			Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false},
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"node_id"},
				"properties": map[string]any{
					"node_id": map[string]any{"type": "string"},
					"stream":  map[string]any{"type": "string", "default": "camera"},
				},
			},
		},
		{
			Name:        "fleet_stream_record",
			Description: "Start or stop central server-side video recording of a microcontroller camera stream, or list saved recordings.",
			Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": true, "idempotentHint": false, "openWorldHint": false},
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"action"},
				"properties": map[string]any{
					"action":  map[string]any{"type": "string", "enum": []string{"start", "stop", "list"}},
					"node_id": map[string]any{"type": "string", "description": "Required for start/stop; optional filter for list"},
					"stream":  map[string]any{"type": "string", "default": "camera"},
				},
			},
		},
	}
}

func (s *Server) callTool(ctx context.Context, name string, rawArgs json.RawMessage) map[string]any {
	if len(rawArgs) == 0 {
		rawArgs = json.RawMessage("{}")
	}

	switch name {
	case "fleet_list_nodes":
		var a struct {
			Kind   string `json:"kind"`
			Status string `json:"status"`
			Tag    string `json:"tag"`
			Limit  int    `json:"limit"`
			Offset int    `json:"offset"`
			Format string `json:"response_format"`
		}
		_ = json.Unmarshal(rawArgs, &a)
		if a.Limit <= 0 {
			a.Limit = 25
		}
		nodes, total, err := s.Store.ListNodes(store.NodeFilter{
			Kind: a.Kind, Status: a.Status, Tag: a.Tag, Limit: a.Limit, Offset: a.Offset,
		})
		if err != nil {
			return toolErr(err.Error())
		}
		hasMore := a.Offset+len(nodes) < total
		nextOffset := a.Offset + len(nodes)
		payload := map[string]any{
			"total_count": total,
			"count":       len(nodes),
			"offset":      a.Offset,
			"has_more":    hasMore,
			"next_offset": nextOffset,
			"items":       nodes,
		}
		if a.Format == "json" {
			return toolJSON(payload)
		}
		var sb strings.Builder
		fmt.Fprintf(&sb, "## Fleet Nodes (%d of %d)\n\n", len(nodes), total)
		for _, n := range nodes {
			fmt.Fprintf(&sb, "- **%s** (`%s`) — %s / %s — status: **%s**\n", n.Name, n.ID, n.Kind, n.ConnectionMode, n.Status)
		}
		if len(nodes) == 0 {
			sb.WriteString("_No matching nodes found._\n")
		}
		if hasMore {
			fmt.Fprintf(&sb, "\nMore available: call again with `offset=%d`.\n", nextOffset)
		}
		return toolText(sb.String(), payload)

	case "fleet_get_node":
		var a struct {
			NodeID string `json:"node_id"`
			Format string `json:"response_format"`
		}
		_ = json.Unmarshal(rawArgs, &a)
		n, err := s.Store.GetNode(a.NodeID)
		if err != nil {
			return toolErr(fmt.Sprintf("node %q not found; call fleet_list_nodes to see valid IDs", a.NodeID))
		}
		if a.Format == "json" {
			return toolJSON(n)
		}
		b, _ := json.MarshalIndent(n, "", "  ")
		return toolText(fmt.Sprintf("## %s (`%s`)\n\n```json\n%s\n```", n.Name, n.ID, string(b)), n)

	case "fleet_exec_command":
		var a struct {
			NodeID  string `json:"node_id"`
			Command string `json:"command"`
			Timeout int    `json:"timeout_seconds"`
			Format  string `json:"response_format"`
		}
		_ = json.Unmarshal(rawArgs, &a)
		n, err := s.Store.GetNode(a.NodeID)
		if err != nil {
			return toolErr(fmt.Sprintf("node %q not found", a.NodeID))
		}
		if a.Timeout <= 0 {
			a.Timeout = 30
		}
		res, err := sshclient.Exec(ctx, n, s.Hub, s.MasterKey, a.Command, time.Duration(a.Timeout)*time.Second)
		if err != nil {
			return toolErr(fmt.Sprintf("command failed on %s: %v", a.NodeID, err))
		}
		if a.Format == "json" {
			return toolJSON(res)
		}
		var sb strings.Builder
		fmt.Fprintf(&sb, "Exit code: `%d` (%d ms)\n", res.ExitCode, res.DurationMs)
		if res.Stdout != "" {
			fmt.Fprintf(&sb, "\n**stdout:**\n```\n%s\n```", strings.TrimRight(res.Stdout, "\n"))
		}
		if res.Stderr != "" {
			fmt.Fprintf(&sb, "\n**stderr:**\n```\n%s\n```", strings.TrimRight(res.Stderr, "\n"))
		}
		return toolText(sb.String(), res)

	case "fleet_read_file":
		var a struct {
			NodeID   string `json:"node_id"`
			Path     string `json:"path"`
			MaxBytes int64  `json:"max_bytes"`
		}
		_ = json.Unmarshal(rawArgs, &a)
		n, err := s.Store.GetNode(a.NodeID)
		if err != nil {
			return toolErr(fmt.Sprintf("node %q not found", a.NodeID))
		}
		data, err := sshclient.ReadFile(ctx, n, s.Hub, s.MasterKey, a.Path, a.MaxBytes)
		if err != nil {
			return toolErr(fmt.Sprintf("read file failed: %v", err))
		}
		return toolText(string(data), map[string]any{"path": a.Path, "bytes": len(data)})

	case "fleet_write_file":
		var a struct {
			NodeID  string `json:"node_id"`
			Path    string `json:"path"`
			Content string `json:"content"`
		}
		_ = json.Unmarshal(rawArgs, &a)
		n, err := s.Store.GetNode(a.NodeID)
		if err != nil {
			return toolErr(fmt.Sprintf("node %q not found", a.NodeID))
		}
		if err := sshclient.WriteFile(ctx, n, s.Hub, s.MasterKey, a.Path, []byte(a.Content)); err != nil {
			return toolErr(fmt.Sprintf("write file failed: %v", err))
		}
		return toolText(fmt.Sprintf("Wrote %d bytes to `%s` on `%s`.", len(a.Content), a.Path, a.NodeID), map[string]any{"ok": true, "bytes": len(a.Content)})

	case "fleet_desktop_ensure":
		var a struct {
			NodeID string `json:"node_id"`
			Width  int    `json:"width"`
			Height int    `json:"height"`
		}
		_ = json.Unmarshal(rawArgs, &a)
		n, err := s.Store.GetNode(a.NodeID)
		if err != nil {
			return toolErr(fmt.Sprintf("node %q not found", a.NodeID))
		}
		info, err := desktop.EnsureHeadlessDisplay(ctx, n, s.Hub, s.MasterKey, a.Width, a.Height)
		if err != nil {
			return toolErr(err.Error())
		}
		return toolJSON(info)

	case "fleet_desktop_screenshot":
		var a struct {
			NodeID string `json:"node_id"`
		}
		_ = json.Unmarshal(rawArgs, &a)
		n, err := s.Store.GetNode(a.NodeID)
		if err != nil {
			return toolErr(fmt.Sprintf("node %q not found", a.NodeID))
		}
		pngData, w, h, err := desktop.CaptureScreenshot(ctx, n, s.Hub, s.MasterKey)
		if err != nil {
			return toolErr(fmt.Sprintf("screenshot failed (tip: run fleet_desktop_ensure first if headless): %v", err))
		}
		return map[string]any{
			"content": []map[string]any{
				{"type": "text", "text": fmt.Sprintf("Captured %dx%d PNG screenshot of %s", w, h, a.NodeID)},
				{"type": "image", "data": base64.StdEncoding.EncodeToString(pngData), "mimeType": "image/png"},
			},
		}

	case "fleet_desktop_input":
		var a struct {
			NodeID string `json:"node_id"`
			desktop.InputAction
		}
		_ = json.Unmarshal(rawArgs, &a)
		n, err := s.Store.GetNode(a.NodeID)
		if err != nil {
			return toolErr(fmt.Sprintf("node %q not found", a.NodeID))
		}
		if err := desktop.SendInput(ctx, n, s.Hub, s.MasterKey, a.InputAction); err != nil {
			return toolErr(fmt.Sprintf("desktop input failed: %v", err))
		}
		return toolText(fmt.Sprintf("Sent desktop input `%s` to `%s`.", a.Action, a.NodeID), map[string]any{"ok": true})

	case "fleet_mcu_invoke":
		var a struct {
			NodeID  string          `json:"node_id"`
			Action  string          `json:"action"`
			Params  json.RawMessage `json:"params"`
			Timeout int             `json:"timeout_seconds"`
		}
		_ = json.Unmarshal(rawArgs, &a)
		n, err := s.Store.GetNode(a.NodeID)
		if err != nil {
			return toolErr(fmt.Sprintf("node %q not found", a.NodeID))
		}
		if n.Kind != store.KindMCU {
			return toolErr(fmt.Sprintf("node %q is a %s, not a microcontroller", a.NodeID, n.Kind))
		}
		if a.Timeout <= 0 {
			a.Timeout = 10
		}
		cmdCtx, cancel := context.WithTimeout(ctx, time.Duration(a.Timeout)*time.Second)
		defer cancel()
		res, err := s.Hub.SendMCUCommand(cmdCtx, n.ID, n.ConnectionMode, a.Action, a.Params)
		if err != nil {
			return toolErr(err.Error())
		}
		if !res.OK {
			return toolErr(fmt.Sprintf("microcontroller returned error: %s", res.Error))
		}
		return toolJSON(res)

	case "fleet_stream_snapshot":
		var a struct {
			NodeID string `json:"node_id"`
			Stream string `json:"stream"`
		}
		_ = json.Unmarshal(rawArgs, &a)
		if a.Stream == "" {
			a.Stream = "camera"
		}
		jpg, ts, err := s.Broker.GetSnapshot(a.NodeID, a.Stream)
		if err != nil {
			return toolErr(fmt.Sprintf("%v (tip: invoke start_stream or capture_snapshot on the MCU first)", err))
		}
		return map[string]any{
			"content": []map[string]any{
				{"type": "text", "text": fmt.Sprintf("Snapshot from %s/%s (%d bytes, captured %s)", a.NodeID, a.Stream, len(jpg), ts.Format(time.RFC3339))},
				{"type": "image", "data": base64.StdEncoding.EncodeToString(jpg), "mimeType": "image/jpeg"},
			},
		}

	case "fleet_stream_record":
		var a struct {
			Action string `json:"action"`
			NodeID string `json:"node_id"`
			Stream string `json:"stream"`
		}
		_ = json.Unmarshal(rawArgs, &a)
		if a.Stream == "" {
			a.Stream = "camera"
		}
		switch a.Action {
		case "start":
			rec, err := s.Broker.StartRecording(a.NodeID, a.Stream)
			if err != nil {
				return toolErr(err.Error())
			}
			return toolJSON(rec)
		case "stop":
			rec, err := s.Broker.StopRecording(a.NodeID, a.Stream)
			if err != nil {
				return toolErr(err.Error())
			}
			return toolJSON(rec)
		case "list":
			recs, err := s.Store.ListRecordings(a.NodeID, 50)
			if err != nil {
				return toolErr(err.Error())
			}
			return toolJSON(map[string]any{"recordings": recs})
		default:
			return toolErr("action must be 'start', 'stop', or 'list'")
		}

	default:
		return toolErr(fmt.Sprintf("unknown tool %q", name))
	}
}

func toolErr(msg string) map[string]any {
	return map[string]any{
		"isError": true,
		"content": []map[string]any{{"type": "text", "text": msg}},
	}
}

func toolText(text string, structured any) map[string]any {
	out := map[string]any{
		"content": []map[string]any{{"type": "text", "text": text}},
	}
	if structured != nil {
		out["structuredContent"] = structured
	}
	return out
}

func toolJSON(v any) map[string]any {
	b, _ := json.MarshalIndent(v, "", "  ")
	return map[string]any{
		"content":           []map[string]any{{"type": "text", "text": string(b)}},
		"structuredContent": v,
	}
}
