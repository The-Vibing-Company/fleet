package mcp

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"fleet/internal/hub"
	"fleet/internal/mcu"
	"fleet/internal/store"
)

func callMCP(t *testing.T, srv *Server, method string, params any) rpcResp {
	t.Helper()
	p, _ := json.Marshal(params)
	body, _ := json.Marshal(rpcReq{
		JSONRPC: "2.0",
		ID:      json.RawMessage("1"),
		Method:  method,
		Params:  p,
	})
	req := httptest.NewRequest(http.MethodPost, "/mcp", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("%s status=%d body=%s", method, rec.Code, rec.Body.String())
	}
	var resp rpcResp
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal resp: %v", err)
	}
	return resp
}

func TestMCPInitializeToolsAndSnapshot(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	h := hub.New()
	broker := mcu.NewStreamBroker(dir, st, h)
	_ = st.CreateNode(&store.Node{
		ID:             "cam-1",
		Name:           "Garage Cam",
		Kind:           store.KindMCU,
		ConnectionMode: store.ModeMCUPoll,
		Status:         store.StatusOnline,
	})

	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	img.Set(0, 0, color.RGBA{R: 200, G: 100, B: 50, A: 255})
	var jbuf bytes.Buffer
	_ = jpeg.Encode(&jbuf, img, nil)
	if err := broker.PublishFrame("cam-1", "camera", jbuf.Bytes()); err != nil {
		t.Fatalf("PublishFrame: %v", err)
	}

	srv := &Server{Store: st, Hub: h, Broker: broker}

	// initialize
	initResp := callMCP(t, srv, "initialize", map[string]any{})
	if initResp.Error != nil {
		t.Fatalf("initialize err: %+v", initResp.Error)
	}

	// tools/list
	listResp := callMCP(t, srv, "tools/list", map[string]any{})
	rawList, _ := json.Marshal(listResp.Result)
	if !strings.Contains(string(rawList), "fleet_list_nodes") || !strings.Contains(string(rawList), "fleet_stream_snapshot") {
		t.Fatalf("missing expected tools in %s", rawList)
	}

	// fleet_list_nodes
	call1 := callMCP(t, srv, "tools/call", map[string]any{
		"name":      "fleet_list_nodes",
		"arguments": map[string]any{"kind": "mcu"},
	})
	raw1, _ := json.Marshal(call1.Result)
	if !strings.Contains(string(raw1), "Garage Cam") {
		t.Fatalf("expected Garage Cam in fleet_list_nodes, got %s", raw1)
	}

	// fleet_stream_snapshot -> base64 JPEG image content block
	call2 := callMCP(t, srv, "tools/call", map[string]any{
		"name":      "fleet_stream_snapshot",
		"arguments": map[string]any{"node_id": "cam-1"},
	})
	raw2, _ := json.Marshal(call2.Result)
	if !strings.Contains(string(raw2), `"mimeType":"image/jpeg"`) {
		t.Fatalf("expected image/jpeg block, got %s", raw2)
	}

	// resources/read
	resResp := callMCP(t, srv, "resources/read", map[string]any{"uri": "fleet://nodes"})
	rawRes, _ := json.Marshal(resResp.Result)
	if !strings.Contains(string(rawRes), "cam-1") {
		t.Fatalf("expected cam-1 in fleet://nodes resource, got %s", rawRes)
	}
}
