package mcu

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"fleet/internal/hub"
	"fleet/internal/store"
	"github.com/gorilla/websocket"
)

func makeTestJPEG(t *testing.T, c color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatalf("jpeg.Encode: %v", err)
	}
	return buf.Bytes()
}

func TestMCUWSPollStreamAndRecording(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	defer st.Close()

	h := hub.New()
	broker := NewStreamBroker(dir, st, h)
	handler := &Handler{Store: st, Hub: h, Broker: broker}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/mcu/connect", handler.HandleMCUWS)
	mux.HandleFunc("POST /api/v1/mcu/{id}/ping", handler.HandleMCUPing)
	mux.HandleFunc("POST /api/v1/mcu/{id}/result", handler.HandleMCUResult)
	mux.HandleFunc("POST /api/v1/mcu/{id}/stream/{stream}", handler.HandleStreamIngest)
	mux.HandleFunc("GET /api/v1/nodes/{id}/streams/{stream}/live", func(w http.ResponseWriter, r *http.Request) {
		broker.ServeLiveMJPEG(w, r, r.PathValue("id"), r.PathValue("stream"))
	})

	srv := httptest.NewServer(mux)
	defer srv.Close()

	// 1. Test WebSocket MCU registration and command invocation
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/v1/mcu/connect"
	ws, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial ws: %v", err)
	}
	defer ws.Close()

	if err := ws.WriteJSON(map[string]any{
		"type":     "hello",
		"node_id":  "esp-ws-1",
		"name":     "ESP WS",
		"hardware": "ESP32-CAM",
		"capabilities": map[string]any{
			"actions": []map[string]any{{"name": "set_led"}},
		},
	}); err != nil {
		t.Fatalf("write hello: %v", err)
	}
	var ack map[string]any
	if err := ws.ReadJSON(&ack); err != nil {
		t.Fatalf("read ack: %v", err)
	}

	// Echo command handler on WS MCU
	go func() {
		for {
			var cmd struct {
				Type   string          `json:"type"`
				ReqID  string          `json:"req_id"`
				Action string          `json:"action"`
				Params json.RawMessage `json:"params"`
			}
			if err := ws.ReadJSON(&cmd); err != nil {
				return
			}
			if cmd.Type == "command" {
				_ = ws.WriteJSON(map[string]any{
					"type":   "result",
					"req_id": cmd.ReqID,
					"ok":     true,
					"data":   map[string]any{"led": true},
				})
			}
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	res, err := h.SendMCUCommand(ctx, "esp-ws-1", store.ModeMCUWS, "set_led", json.RawMessage(`{"on":true}`))
	if err != nil || !res.OK {
		t.Fatalf("SendMCUCommand ws failed: %+v err=%v", res, err)
	}

	// 2. Test HTTP-polling MCU ping + queued command + result
	pingBody := `{"name":"Poll MCU","telemetry":{"temp_c":24.5}}`
	resp, err := http.Post(srv.URL+"/api/v1/mcu/esp-poll-1/ping", "application/json", strings.NewReader(pingBody))
	if err != nil {
		t.Fatalf("ping: %v", err)
	}
	_ = resp.Body.Close()

	cmdDone := make(chan hub.MCUCmdResult, 1)
	go func() {
		r, err := h.SendMCUCommand(ctx, "esp-poll-1", store.ModeMCUPoll, "blink", json.RawMessage(`{}`))
		if err != nil {
			t.Errorf("SendMCUCommand poll: %v", err)
			return
		}
		cmdDone <- r
	}()

	time.Sleep(40 * time.Millisecond)
	resp2, err := http.Post(srv.URL+"/api/v1/mcu/esp-poll-1/ping", "application/json", strings.NewReader(`{}`))
	if err != nil {
		t.Fatalf("second ping: %v", err)
	}
	var pingResp struct {
		Commands []hub.PollCommand `json:"commands"`
	}
	_ = json.NewDecoder(resp2.Body).Decode(&pingResp)
	_ = resp2.Body.Close()
	if len(pingResp.Commands) != 1 || pingResp.Commands[0].Action != "blink" {
		t.Fatalf("expected 1 queued blink command, got %+v", pingResp.Commands)
	}
	resBody, _ := json.Marshal(map[string]any{
		"req_id": pingResp.Commands[0].ReqID,
		"ok":     true,
		"data":   map[string]bool{"blinked": true},
	})
	resp3, err := http.Post(srv.URL+"/api/v1/mcu/esp-poll-1/result", "application/json", bytes.NewReader(resBody))
	if err != nil {
		t.Fatalf("post result: %v", err)
	}
	_ = resp3.Body.Close()
	if got := <-cmdDone; !got.OK {
		t.Fatalf("expected ok poll cmd result, got %+v", got)
	}

	// 3. Test JPEG ingest + snapshot + recording
	jpg := makeTestJPEG(t, color.RGBA{R: 255, G: 120, B: 0, A: 255})
	rec, err := broker.StartRecording("esp-ws-1", "camera")
	if err != nil || rec.ID == "" {
		t.Fatalf("StartRecording: rec=%+v err=%v", rec, err)
	}
	for i := 0; i < 3; i++ {
		r, err := http.Post(srv.URL+"/api/v1/mcu/esp-ws-1/stream/camera", "image/jpeg", bytes.NewReader(jpg))
		if err != nil || r.StatusCode != 200 {
			t.Fatalf("ingest frame %d: err=%v resp=%v", i, err, r)
		}
		_ = r.Body.Close()
	}
	snap, _, err := broker.GetSnapshot("esp-ws-1", "camera")
	if err != nil || len(snap) == 0 {
		t.Fatalf("GetSnapshot failed: %v", err)
	}
	stopped, err := broker.StopRecording("esp-ws-1", "camera")
	if err != nil {
		t.Fatalf("StopRecording: %v", err)
	}
	if stopped.FrameCount < 3 || stopped.SizeBytes == 0 {
		t.Fatalf("expected >=3 recorded frames, got %+v", stopped)
	}
	if _, err := os.Stat(stopped.FilePath); err != nil {
		t.Fatalf("recording file missing on disk: %v", err)
	}
}
