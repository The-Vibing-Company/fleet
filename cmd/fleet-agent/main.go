package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"fleet/internal/desktop"
	"fleet/internal/tunnel"
	"github.com/gorilla/websocket"
	"github.com/hashicorp/yamux"
)

type agentConfig struct {
	ServerURL string
	Token     string
	NodeID    string
	Name      string
	SSHPort   int
	VNCPort   int
}

func envOr(k, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return fallback
}

func main() {
	hostname, _ := os.Hostname()
	if hostname == "" {
		hostname = "node"
	}

	var cfg agentConfig
	flag.StringVar(&cfg.ServerURL, "server", envOr("FLEET_SERVER", "ws://127.0.0.1:8080"), "Central server HTTP/WS base URL")
	flag.StringVar(&cfg.Token, "token", os.Getenv("FLEET_TOKEN"), "Fleet API key token")
	flag.StringVar(&cfg.NodeID, "id", envOr("FLEET_NODE_ID", sanitizeID(hostname)), "Unique node ID")
	flag.StringVar(&cfg.Name, "name", envOr("FLEET_NODE_NAME", hostname), "Human-readable node name")
	flag.IntVar(&cfg.SSHPort, "ssh-port", 22, "Local SSH port to expose over tunnel")
	flag.IntVar(&cfg.VNCPort, "vnc-port", 5999, "Local VNC port to expose over tunnel")
	flag.Parse()

	if cfg.Token == "" {
		log.Fatal("fleet-agent: --token or FLEET_TOKEN is required")
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	backoff := time.Second
	for {
		if ctx.Err() != nil {
			return
		}
		err := runSession(ctx, cfg, hostname)
		if ctx.Err() != nil {
			return
		}
		log.Printf("fleet-agent disconnected (%v); reconnecting in %s", err, backoff)
		select {
		case <-time.After(backoff):
		case <-ctx.Done():
			return
		}
		if backoff < 30*time.Second {
			backoff *= 2
			if backoff > 30*time.Second {
				backoff = 30 * time.Second
			}
		}
	}
}

func sanitizeID(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	res := strings.Trim(b.String(), "-")
	if res == "" {
		return "agent-node"
	}
	return res
}

func buildWSURL(base, token string) (string, error) {
	u, err := url.Parse(strings.TrimRight(base, "/"))
	if err != nil {
		return "", err
	}
	switch u.Scheme {
	case "http":
		u.Scheme = "ws"
	case "https":
		u.Scheme = "wss"
	case "ws", "wss":
	default:
		u.Scheme = "ws"
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/api/v1/agent/connect"
	q := u.Query()
	q.Set("token", token)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

func runSession(ctx context.Context, cfg agentConfig, hostname string) error {
	wsURL, err := buildWSURL(cfg.ServerURL, cfg.Token)
	if err != nil {
		return err
	}
	dialer := websocket.Dialer{HandshakeTimeout: 10 * time.Second}
	ws, _, err := dialer.DialContext(ctx, wsURL, nil)
	if err != nil {
		return err
	}
	defer ws.Close()

	hello := tunnel.AgentHello{
		NodeID:   cfg.NodeID,
		Name:     cfg.Name,
		OS:       runtime.GOOS,
		Arch:     runtime.GOARCH,
		Hostname: hostname,
		SSHPort:  cfg.SSHPort,
		VNCPort:  cfg.VNCPort,
	}
	if err := ws.WriteJSON(hello); err != nil {
		return err
	}
	var ack tunnel.AgentAck
	if err := ws.ReadJSON(&ack); err != nil {
		return err
	}
	if !ack.OK {
		return fmt.Errorf("server rejected agent: %s", ack.Error)
	}
	log.Printf("fleet-agent connected as %s (%s/%s)", ack.NodeID, runtime.GOOS, runtime.GOARCH)

	sess, err := yamux.Client(tunnel.NewWSNetConn(ws), nil)
	if err != nil {
		return err
	}
	defer sess.Close()

	// Periodically push lightweight system telemetry over RPC stream or update.
	go func() {
		<-ctx.Done()
		_ = sess.Close()
	}()

	for {
		stream, err := sess.Accept()
		if err != nil {
			return err
		}
		go handleStream(stream, cfg)
	}
}

func handleStream(c net.Conn, cfg agentConfig) {
	defer c.Close()
	br := bufio.NewReader(c)
	line, err := br.ReadBytes('\n')
	if err != nil {
		return
	}
	var hdr tunnel.StreamHeader
	if err := json.Unmarshal(line, &hdr); err != nil {
		writeResp(c, false, "invalid stream header", nil)
		return
	}

	switch hdr.Type {
	case "tcp":
		handleTCPForward(c, br, hdr.Addr, cfg)
	case "rpc":
		handleRPC(c, hdr.Method, hdr.Params, cfg)
	default:
		writeResp(c, false, "unknown stream type", nil)
	}
}

func handleTCPForward(c net.Conn, br *bufio.Reader, addr string, cfg agentConfig) {
	host, portStr, err := net.SplitHostPort(addr)
	if err != nil {
		writeResp(c, false, "invalid target address", nil)
		return
	}
	if host != "127.0.0.1" && host != "localhost" && host != "::1" {
		writeResp(c, false, "agent only forwards loopback ports", nil)
		return
	}
	var port int
	_, _ = fmt.Sscanf(portStr, "%d", &port)
	allowed := port == cfg.SSHPort || port == cfg.VNCPort || (port >= 5900 && port <= 5999)
	if !allowed {
		writeResp(c, false, fmt.Sprintf("port %d is not allowlisted", port), nil)
		return
	}

	target, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", portStr), 5*time.Second)
	if err != nil {
		writeResp(c, false, fmt.Sprintf("dial local %s: %v", addr, err), nil)
		return
	}
	defer target.Close()

	writeResp(c, true, "", nil)
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = io.Copy(target, br)
		if tc, ok := target.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
	}()
	go func() {
		defer wg.Done()
		_, _ = io.Copy(c, target)
	}()
	wg.Wait()
}

func handleRPC(c net.Conn, method string, rawParams json.RawMessage, cfg agentConfig) {
	switch method {
	case "exec":
		var p struct {
			Command   string `json:"command"`
			TimeoutMs int64  `json:"timeout_ms"`
		}
		if err := json.Unmarshal(rawParams, &p); err != nil || p.Command == "" {
			writeResp(c, false, "command is required", nil)
			return
		}
		timeout := 30 * time.Second
		if p.TimeoutMs > 0 {
			timeout = time.Duration(p.TimeoutMs) * time.Millisecond
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()

		var cmd *exec.Cmd
		if runtime.GOOS == "windows" {
			cmd = exec.CommandContext(ctx, "cmd.exe", "/C", p.Command)
		} else {
			cmd = exec.CommandContext(ctx, "sh", "-c", p.Command)
		}
		var stdout, stderr bytes.Buffer
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
		start := time.Now()
		err := cmd.Run()
		exitCode := 0
		if err != nil {
			if ee, ok := err.(*exec.ExitError); ok {
				exitCode = ee.ExitCode()
			} else if ctx.Err() != nil {
				writeResp(c, false, "command timed out", nil)
				return
			} else {
				writeResp(c, false, err.Error(), nil)
				return
			}
		}
		writeResp(c, true, "", map[string]any{
			"stdout":      truncateStr(stdout.String(), 1024*1024),
			"stderr":      truncateStr(stderr.String(), 1024*1024),
			"exit_code":   exitCode,
			"duration_ms": time.Since(start).Milliseconds(),
		})

	case "shell":
		var cmd *exec.Cmd
		if runtime.GOOS == "windows" {
			cmd = exec.Command("cmd.exe")
		} else if _, err := exec.LookPath("script"); err == nil {
			cmd = exec.Command("script", "-q", "-c", "sh -i", "/dev/null")
		} else {
			cmd = exec.Command("sh", "-i")
		}
		stdin, err := cmd.StdinPipe()
		if err != nil {
			return
		}
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			return
		}
		cmd.Stderr = cmd.Stdout
		if err := cmd.Start(); err != nil {
			_, _ = fmt.Fprintf(c, "shell error: %v\r\n", err)
			return
		}
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			_, _ = io.Copy(c, stdout)
		}()
		go func() {
			defer wg.Done()
			_, _ = io.Copy(stdin, c)
			_ = stdin.Close()
		}()
		_ = cmd.Wait()
		wg.Wait()

	case "list_dir":
		var p struct {
			Path string `json:"path"`
		}
		_ = json.Unmarshal(rawParams, &p)
		dir := p.Path
		if dir == "" || dir == "." {
			if home, err := os.UserHomeDir(); err == nil {
				dir = home
			} else {
				dir = "."
			}
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			writeResp(c, false, err.Error(), nil)
			return
		}
		type item struct {
			Name    string    `json:"name"`
			Path    string    `json:"path"`
			IsDir   bool      `json:"is_dir"`
			Size    int64     `json:"size"`
			Mode    string    `json:"mode"`
			ModTime time.Time `json:"mod_time"`
		}
		out := make([]item, 0, len(entries))
		for _, e := range entries {
			info, _ := e.Info()
			var sz int64
			var mode string
			var mt time.Time
			if info != nil {
				sz = info.Size()
				mode = info.Mode().String()
				mt = info.ModTime()
			}
			out = append(out, item{
				Name:    e.Name(),
				Path:    filepath.Join(dir, e.Name()),
				IsDir:   e.IsDir(),
				Size:    sz,
				Mode:    mode,
				ModTime: mt,
			})
		}
		writeResp(c, true, "", out)

	case "read_file":
		var p struct {
			Path     string `json:"path"`
			MaxBytes int64  `json:"max_bytes"`
		}
		_ = json.Unmarshal(rawParams, &p)
		if p.MaxBytes <= 0 {
			p.MaxBytes = 512 * 1024
		}
		f, err := os.Open(p.Path)
		if err != nil {
			writeResp(c, false, err.Error(), nil)
			return
		}
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, p.MaxBytes))
		if err != nil {
			writeResp(c, false, err.Error(), nil)
			return
		}
		writeResp(c, true, "", map[string]string{
			"content_b64": base64.StdEncoding.EncodeToString(data),
		})

	case "write_file":
		var p struct {
			Path       string `json:"path"`
			ContentB64 string `json:"content_b64"`
		}
		if err := json.Unmarshal(rawParams, &p); err != nil {
			writeResp(c, false, err.Error(), nil)
			return
		}
		data, err := base64.StdEncoding.DecodeString(p.ContentB64)
		if err != nil {
			writeResp(c, false, err.Error(), nil)
			return
		}
		if err := os.MkdirAll(filepath.Dir(p.Path), 0o755); err != nil {
			writeResp(c, false, err.Error(), nil)
			return
		}
		if err := os.WriteFile(p.Path, data, 0o644); err != nil {
			writeResp(c, false, err.Error(), nil)
			return
		}
		writeResp(c, true, "", map[string]any{"bytes": len(data)})

	case "desktop_ensure":
		var p struct {
			Width   int `json:"width"`
			Height  int `json:"height"`
			VNCPort int `json:"vnc_port"`
		}
		_ = json.Unmarshal(rawParams, &p)
		if p.VNCPort <= 0 {
			p.VNCPort = cfg.VNCPort
		}
		info, err := desktop.EnsureHeadlessLocal(p.Width, p.Height, p.VNCPort)
		if err != nil {
			writeResp(c, false, err.Error(), nil)
			return
		}
		writeResp(c, true, "", info)

	case "system_info":
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		info := map[string]any{
			"os":       runtime.GOOS,
			"arch":     runtime.GOARCH,
			"num_cpu":  runtime.NumCPU(),
			"alloc_kb": ms.Alloc / 1024,
			"ssh_port": cfg.SSHPort,
			"vnc_port": cfg.VNCPort,
		}
		enrichSystemInfo(info)
		writeResp(c, true, "", info)

	default:
		writeResp(c, false, fmt.Sprintf("unknown rpc method %q", method), nil)
	}
}

func enrichSystemInfo(info map[string]any) {
	if ip := primaryLANIP(); ip != "" {
		info["ip"] = ip
	}
	if runtime.GOOS == "linux" {
		if raw, err := os.ReadFile("/proc/device-tree/model"); err == nil {
			if model := strings.TrimSpace(strings.ReplaceAll(string(raw), "\x00", "")); model != "" {
				info["model"] = model
			}
		}
		if raw, err := os.ReadFile("/sys/class/thermal/thermal_zone0/temp"); err == nil {
			if milli, err := strconv.ParseFloat(strings.TrimSpace(string(raw)), 64); err == nil {
				info["cpu_temp_c"] = math.Round((milli/1000.0)*10) / 10
			}
		}
		if raw, err := os.ReadFile("/proc/uptime"); err == nil {
			if fields := strings.Fields(string(raw)); len(fields) > 0 {
				if secs, err := strconv.ParseFloat(fields[0], 64); err == nil {
					info["uptime_sec"] = int64(secs)
				}
			}
		}
		if raw, err := os.ReadFile("/proc/loadavg"); err == nil {
			if fields := strings.Fields(string(raw)); len(fields) > 0 {
				if l1, err := strconv.ParseFloat(fields[0], 64); err == nil {
					info["load_1m"] = l1
				}
			}
		}
		if raw, err := os.ReadFile("/proc/meminfo"); err == nil {
			var totalKB, availKB int64
			for _, line := range strings.Split(string(raw), "\n") {
				if strings.HasPrefix(line, "MemTotal:") {
					totalKB = parseMeminfoKB(line)
				} else if strings.HasPrefix(line, "MemAvailable:") {
					availKB = parseMeminfoKB(line)
				}
			}
			if totalKB > 0 {
				info["mem_total_mb"] = totalKB / 1024
			}
			if availKB > 0 {
				info["mem_avail_mb"] = availKB / 1024
			}
		}
		_, hasXvnc := exec.LookPath("Xvnc")
		_, hasXvfb := exec.LookPath("Xvfb")
		_, hasX11vnc := exec.LookPath("x11vnc")
		info["headless_ready"] = hasXvnc == nil || (hasXvfb == nil && hasX11vnc == nil)
	}
}

func parseMeminfoKB(line string) int64 {
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return 0
	}
	v, _ := strconv.ParseInt(fields[1], 10, 64)
	return v
}

func primaryLANIP() string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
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
			if ip4 != nil && !ip4.IsLoopback() && !ip4.IsLinkLocalUnicast() {
				return ip4.String()
			}
		}
	}
	return ""
}

func truncateStr(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "\n...[truncated]"
}

func writeResp(w io.Writer, ok bool, errMsg string, data any) {
	var raw json.RawMessage
	if data != nil {
		b, _ := json.Marshal(data)
		raw = b
	}
	resp, _ := json.Marshal(tunnel.StreamResp{OK: ok, Error: errMsg, Data: raw})
	_, _ = w.Write(append(resp, '\n'))
}
