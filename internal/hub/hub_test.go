package hub

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"fleet/internal/tunnel"
	"github.com/gorilla/websocket"
	"github.com/hashicorp/yamux"
)

func TestHubAgentYamuxRPCAndTCP(t *testing.T) {
	h := New()
	upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade: %v", err)
			return
		}
		var hello tunnel.AgentHello
		if err := ws.ReadJSON(&hello); err != nil {
			return
		}
		_ = ws.WriteJSON(tunnel.AgentAck{OK: true, NodeID: hello.NodeID})
		sess, err := yamux.Server(tunnel.NewWSNetConn(ws), nil)
		if err != nil {
			return
		}
		h.RegisterAgent(hello.NodeID, hello, sess)
	}))
	defer srv.Close()

	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http")
	ws, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial ws: %v", err)
	}
	defer ws.Close()

	if err := ws.WriteJSON(tunnel.AgentHello{NodeID: "ag-1", Name: "Agent 1"}); err != nil {
		t.Fatalf("write hello: %v", err)
	}
	var ack tunnel.AgentAck
	if err := ws.ReadJSON(&ack); err != nil || !ack.OK {
		t.Fatalf("ack failed: %+v err=%v", ack, err)
	}

	clientSess, err := yamux.Client(tunnel.NewWSNetConn(ws), nil)
	if err != nil {
		t.Fatalf("yamux client: %v", err)
	}
	defer clientSess.Close()

	// Accept streams on agent side
	go func() {
		for {
			st, err := clientSess.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				br := bufio.NewReader(c)
				line, err := br.ReadBytes('\n')
				if err != nil {
					return
				}
				var hdr tunnel.StreamHeader
				_ = json.Unmarshal(line, &hdr)
				if hdr.Type == "rpc" && hdr.Method == "ping" {
					resp, _ := json.Marshal(tunnel.StreamResp{OK: true, Data: json.RawMessage(`{"pong":true}`)})
					_, _ = c.Write(append(resp, '\n'))
				}
			}(st)
		}
	}()

	// Wait briefly for server registration
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, ok := h.GetAgent("ag-1"); ok {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	data, err := h.CallAgentRPC(ctx, "ag-1", "ping", nil)
	if err != nil {
		t.Fatalf("CallAgentRPC: %v", err)
	}
	if !strings.Contains(string(data), "pong") {
		t.Fatalf("unexpected rpc data: %s", data)
	}
}
