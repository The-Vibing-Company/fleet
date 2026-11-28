package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"log"
	"math"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/gorilla/websocket"
)

type simState struct {
	mu         sync.Mutex
	ledOn      bool
	relayOn    bool
	servoAngle int
	streaming  bool
	fps        int
	frameSeq   int64
}

func envOr(k, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return fallback
}

func main() {
	var serverURL, token, nodeID, name, mode string
	var autoStream bool
	flag.StringVar(&serverURL, "server", envOr("FLEET_SERVER", "http://127.0.0.1:8080"), "Central server URL")
	flag.StringVar(&token, "token", os.Getenv("FLEET_TOKEN"), "Fleet API token")
	flag.StringVar(&nodeID, "id", "sim-cam-01", "Simulated MCU node ID")
	flag.StringVar(&name, "name", "Lab Camera MCU (Sim)", "Simulated MCU display name")
	flag.StringVar(&mode, "mode", "ws", "Connection mode: ws or poll")
	flag.BoolVar(&autoStream, "autostream", true, "Start live MJPEG camera stream automatically")
	flag.Parse()

	if token == "" {
		log.Fatal("fleet-sim-mcu: --token or FLEET_TOKEN is required")
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	state := &simState{
		servoAngle: 90,
		streaming:  autoStream,
		fps:        8,
	}

	// Synthetic camera stream loop
	go streamLoop(ctx, serverURL, token, nodeID, state)

	if mode == "poll" {
		runPollLoop(ctx, serverURL, token, nodeID, name, state)
		return
	}
	runWSLoop(ctx, serverURL, token, nodeID, name, state)
}

func capabilitiesManifest() map[string]any {
	return map[string]any{
		"actions": []map[string]any{
			{
				"name":        "set_led",
				"description": "Toggle onboard status/flash LED",
				"params": map[string]any{
					"on": map[string]any{"type": "bool", "required": true, "default": true},
				},
			},
			{
				"name":        "set_relay",
				"description": "Toggle auxiliary GPIO relay",
				"params": map[string]any{
					"on": map[string]any{"type": "bool", "required": true, "default": false},
				},
			},
			{
				"name":        "set_servo",
				"description": "Set pan servo angle (0-180 deg)",
				"params": map[string]any{
					"angle": map[string]any{"type": "int", "min": 0, "max": 180, "default": 90, "required": true},
				},
			},
			{
				"name":        "start_stream",
				"description": "Start live MJPEG camera feed",
				"params": map[string]any{
					"fps": map[string]any{"type": "int", "min": 1, "max": 15, "default": 8},
				},
			},
			{
				"name":        "stop_stream",
				"description": "Stop live MJPEG camera feed",
				"params":      map[string]any{},
			},
			{
				"name":        "capture_snapshot",
				"description": "Immediately push one JPEG frame to the server",
				"params":      map[string]any{},
			},
		},
		"streams": []map[string]any{
			{"name": "camera", "format": "mjpeg"},
		},
		"telemetry": []string{"led_on", "relay_on", "servo_angle", "streaming", "fps", "temp_c", "rssi"},
	}
}

func snapshotTelemetry(s *simState) map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	temp := 26.4 + math.Sin(float64(time.Now().Unix())/10.0)*0.8
	return map[string]any{
		"led_on":      s.ledOn,
		"relay_on":    s.relayOn,
		"servo_angle": s.servoAngle,
		"streaming":   s.streaming,
		"fps":         s.fps,
		"temp_c":      math.Round(temp*10) / 10,
		"rssi":        -48,
	}
}

func executeAction(serverURL, token, nodeID string, s *simState, action string, rawParams json.RawMessage) (bool, string, any) {
	var params map[string]any
	_ = json.Unmarshal(rawParams, &params)
	if params == nil {
		params = map[string]any{}
	}

	switch action {
	case "set_led":
		on, _ := params["on"].(bool)
		s.mu.Lock()
		s.ledOn = on
		s.mu.Unlock()
		return true, "", map[string]any{"led_on": on}

	case "set_relay":
		on, _ := params["on"].(bool)
		s.mu.Lock()
		s.relayOn = on
		s.mu.Unlock()
		return true, "", map[string]any{"relay_on": on}

	case "set_servo":
		ang := 90
		if v, ok := params["angle"].(float64); ok {
			ang = int(v)
		}
		if ang < 0 {
			ang = 0
		} else if ang > 180 {
			ang = 180
		}
		s.mu.Lock()
		s.servoAngle = ang
		s.mu.Unlock()
		return true, "", map[string]any{"servo_angle": ang}

	case "start_stream":
		fps := 8
		if v, ok := params["fps"].(float64); ok && v >= 1 && v <= 15 {
			fps = int(v)
		}
		s.mu.Lock()
		s.streaming = true
		s.fps = fps
		s.mu.Unlock()
		return true, "", map[string]any{"streaming": true, "fps": fps}

	case "stop_stream":
		s.mu.Lock()
		s.streaming = false
		s.mu.Unlock()
		return true, "", map[string]any{"streaming": false}

	case "capture_snapshot":
		jpg := renderSyntheticFrame(s)
		if err := pushFrame(serverURL, token, nodeID, "camera", jpg); err != nil {
			return false, err.Error(), nil
		}
		return true, "", map[string]any{"captured_bytes": len(jpg)}

	default:
		return false, fmt.Sprintf("unknown action %q", action), nil
	}
}

func runWSLoop(ctx context.Context, serverURL, token, nodeID, name string, s *simState) {
	for {
		if ctx.Err() != nil {
			return
		}
		if err := runWSSession(ctx, serverURL, token, nodeID, name, s); err != nil && ctx.Err() == nil {
			log.Printf("sim-mcu ws disconnected (%v); reconnecting in 2s", err)
		}
		select {
		case <-time.After(2 * time.Second):
		case <-ctx.Done():
			return
		}
	}
}

func runWSSession(ctx context.Context, serverURL, token, nodeID, name string, s *simState) error {
	u, err := url.Parse(strings.TrimRight(serverURL, "/"))
	if err != nil {
		return err
	}
	if u.Scheme == "https" {
		u.Scheme = "wss"
	} else if u.Scheme != "wss" {
		u.Scheme = "ws"
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/api/v1/mcu/connect"
	q := u.Query()
	q.Set("token", token)
	u.RawQuery = q.Encode()

	ws, _, err := websocket.DefaultDialer.DialContext(ctx, u.String(), nil)
	if err != nil {
		return err
	}
	defer ws.Close()

	var writeMu sync.Mutex
	writeJSON := func(v any) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		return ws.WriteJSON(v)
	}

	if err := writeJSON(map[string]any{
		"type":         "hello",
		"node_id":      nodeID,
		"name":         name,
		"hardware":     "Fleet Virtual ESP32-CAM",
		"tags":         []string{"sim", "camera"},
		"capabilities": capabilitiesManifest(),
	}); err != nil {
		return err
	}

	log.Printf("fleet-sim-mcu connected via WebSocket as %s", nodeID)

	telCtx, telCancel := context.WithCancel(ctx)
	defer telCancel()
	go func() {
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		_ = writeJSON(map[string]any{"type": "telemetry", "node_id": nodeID, "data": snapshotTelemetry(s)})
		for {
			select {
			case <-telCtx.Done():
				return
			case <-ticker.C:
				_ = writeJSON(map[string]any{"type": "telemetry", "node_id": nodeID, "data": snapshotTelemetry(s)})
			}
		}
	}()

	go func() {
		<-ctx.Done()
		_ = ws.Close()
	}()

	for {
		var msg struct {
			Type   string          `json:"type"`
			ReqID  string          `json:"req_id"`
			Action string          `json:"action"`
			Params json.RawMessage `json:"params"`
		}
		if err := ws.ReadJSON(&msg); err != nil {
			return err
		}
		if msg.Type == "command" {
			ok, errMsg, data := executeAction(serverURL, token, nodeID, s, msg.Action, msg.Params)
			_ = writeJSON(map[string]any{
				"type":   "result",
				"req_id": msg.ReqID,
				"ok":     ok,
				"error":  errMsg,
				"data":   data,
			})
			_ = writeJSON(map[string]any{"type": "telemetry", "node_id": nodeID, "data": snapshotTelemetry(s)})
		}
	}
}

func runPollLoop(ctx context.Context, serverURL, token, nodeID, name string, s *simState) {
	client := &http.Client{Timeout: 5 * time.Second}
	base := strings.TrimRight(serverURL, "/")
	log.Printf("fleet-sim-mcu polling %s as %s", base, nodeID)
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		payload, _ := json.Marshal(map[string]any{
			"name":         name,
			"hardware":     "Fleet Virtual ESP32-CAM (Poll)",
			"tags":         []string{"sim", "camera"},
			"capabilities": capabilitiesManifest(),
			"telemetry":    snapshotTelemetry(s),
		})
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/v1/mcu/"+nodeID+"/ping", bytes.NewReader(payload))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err == nil {
			var pr struct {
				Commands []struct {
					ReqID  string          `json:"req_id"`
					Action string          `json:"action"`
					Params json.RawMessage `json:"params"`
				} `json:"commands"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&pr)
			_ = resp.Body.Close()
			for _, c := range pr.Commands {
				ok, errMsg, data := executeAction(serverURL, token, nodeID, s, c.Action, c.Params)
				resBody, _ := json.Marshal(map[string]any{
					"req_id": c.ReqID,
					"ok":     ok,
					"error":  errMsg,
					"data":   data,
				})
				rreq, _ := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/v1/mcu/"+nodeID+"/result", bytes.NewReader(resBody))
				rreq.Header.Set("Authorization", "Bearer "+token)
				rreq.Header.Set("Content-Type", "application/json")
				if rresp, err := client.Do(rreq); err == nil {
					_ = rresp.Body.Close()
				}
			}
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func streamLoop(ctx context.Context, serverURL, token, nodeID string, s *simState) {
	// Push an initial frame immediately so snapshot works right away
	_ = pushFrame(serverURL, token, nodeID, "camera", renderSyntheticFrame(s))
	for {
		s.mu.Lock()
		streaming := s.streaming
		fps := s.fps
		s.mu.Unlock()
		if fps <= 0 {
			fps = 5
		}
		if streaming {
			_ = pushFrame(serverURL, token, nodeID, "camera", renderSyntheticFrame(s))
		}
		delay := time.Second / time.Duration(fps)
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
	}
}

func pushFrame(serverURL, token, nodeID, streamName string, jpg []byte) error {
	base := strings.TrimRight(serverURL, "/")
	req, err := http.NewRequest(http.MethodPost, fmt.Sprintf("%s/api/v1/mcu/%s/stream/%s", base, nodeID, streamName), bytes.NewReader(jpg))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "image/jpeg")
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	return nil
}

func renderSyntheticFrame(s *simState) []byte {
	s.mu.Lock()
	s.frameSeq++
	seq := s.frameSeq
	led := s.ledOn
	relay := s.relayOn
	servo := s.servoAngle
	s.mu.Unlock()

	const w, h = 320, 240
	img := image.NewRGBA(image.Rect(0, 0, w, h))

	// Dark technical grid background
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.RGBA{R: 18, G: 21, B: 27, A: 255}
			if x%32 == 0 || y%32 == 0 {
				c = color.RGBA{R: 32, G: 37, B: 46, A: 255}
			}
			img.Set(x, y, c)
		}
	}

	// Moving radar/scan beam
	beamX := int((seq * 9) % w)
	for y := 20; y < h-20; y++ {
		for dx := -3; dx <= 3; dx++ {
			px := (beamX + dx + w) % w
			img.Set(px, y, color.RGBA{R: 232, G: 168, B: 56, A: 255})
		}
	}

	// Servo angle sweep bar at bottom
	barX := 20 + (servo*(w-40))/180
	drawRect(img, 20, h-28, w-40, 8, color.RGBA{R: 45, G: 52, B: 64, A: 255})
	drawRect(img, barX-4, h-32, 8, 16, color.RGBA{R: 56, G: 178, B: 122, A: 255})

	// LED indicator top-left
	ledCol := color.RGBA{R: 70, G: 75, B: 85, A: 255}
	if led {
		ledCol = color.RGBA{R: 255, G: 220, B: 90, A: 255}
	}
	drawRect(img, 18, 18, 28, 28, ledCol)

	// Relay indicator next to LED
	relCol := color.RGBA{R: 70, G: 75, B: 85, A: 255}
	if relay {
		relCol = color.RGBA{R: 56, G: 178, B: 122, A: 255}
	}
	drawRect(img, 56, 18, 28, 28, relCol)

	// Pulsing heartbeat dot top-right
	if seq%2 == 0 {
		drawRect(img, w-34, 18, 16, 16, color.RGBA{R: 224, G: 82, B: 82, A: 255})
	}

	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, img, &jpeg.Options{Quality: 78})
	return buf.Bytes()
}

func drawRect(img *image.RGBA, x0, y0, w, h int, c color.RGBA) {
	for y := y0; y < y0+h; y++ {
		for x := x0; x < x0+w; x++ {
			if x >= 0 && x < img.Bounds().Dx() && y >= 0 && y < img.Bounds().Dy() {
				img.Set(x, y, c)
			}
		}
	}
}
