package desktop

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os/exec"
	"runtime"
	"strings"
	"time"

	"fleet/internal/hub"
	"fleet/internal/sshclient"
	"fleet/internal/store"
)

// HeadlessInfo describes the running virtual X11/VNC display.
type HeadlessInfo struct {
	Running bool   `json:"running"`
	Display string `json:"display"`
	VNCPort int    `json:"vnc_port"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	Backend string `json:"backend"`
}

func checkLocalPort(port int) bool {
	c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 300*time.Millisecond)
	if err == nil {
		_ = c.Close()
		return true
	}
	return false
}

// EnsureHeadlessLocal guarantees a virtual display + VNC server is running on 127.0.0.1:vncPort.
func EnsureHeadlessLocal(width, height, vncPort int) (HeadlessInfo, error) {
	if width <= 0 {
		width = 1280
	}
	if height <= 0 {
		height = 800
	}
	if vncPort <= 0 {
		vncPort = 5999
	}

	if checkLocalPort(vncPort) {
		return HeadlessInfo{
			Running: true,
			Display: ":99",
			VNCPort: vncPort,
			Width:   width,
			Height:  height,
			Backend: "existing",
		}, nil
	}

	if runtime.GOOS != "linux" {
		return HeadlessInfo{}, fmt.Errorf("no VNC server listening on 127.0.0.1:%d (on %s, start TightVNC/Screen Sharing + virtual display driver)", vncPort, runtime.GOOS)
	}

	script := BuildEnsureHeadlessScript(width, height, vncPort)
	out, err := exec.Command("sh", "-c", script).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return HeadlessInfo{}, fmt.Errorf("headless display bootstrap failed: %s", msg)
	}
	backend := strings.TrimSpace(string(out))
	if backend == "" {
		backend = "xvnc"
	}
	return HeadlessInfo{
		Running: true,
		Display: ":99",
		VNCPort: vncPort,
		Width:   width,
		Height:  height,
		Backend: backend,
	}, nil
}

// BuildEnsureHeadlessScript returns a POSIX sh script that starts Xvnc (or Xvfb+x11vnc) on :99 bound to 127.0.0.1.
func BuildEnsureHeadlessScript(width, height, vncPort int) string {
	return fmt.Sprintf(`set -e
export HOME="${HOME:-/root}"
W=%d
H=%d
PORT=%d
DISP=":99"

if command -v ss >/dev/null 2>&1 && ss -ltn | grep -q ":${PORT} "; then
  echo "existing"
  exit 0
fi

start_wm() {
  if command -v startxfce4 >/dev/null 2>&1 || command -v xfce4-session >/dev/null 2>&1; then
    local xfce_cmd="xfce4-session"
    command -v startxfce4 >/dev/null 2>&1 && xfce_cmd="startxfce4"
    if command -v dbus-run-session >/dev/null 2>&1; then
      DISPLAY="$DISP" nohup dbus-run-session -- "$xfce_cmd" >/tmp/fleet-wm.log 2>&1 </dev/null &
    else
      DISPLAY="$DISP" nohup "$xfce_cmd" >/tmp/fleet-wm.log 2>&1 </dev/null &
    fi
    return
  fi
  if command -v startlxde >/dev/null 2>&1 || command -v lxsession >/dev/null 2>&1; then
    local lx_cmd="lxsession"
    command -v startlxde >/dev/null 2>&1 && lx_cmd="startlxde"
    if command -v dbus-run-session >/dev/null 2>&1; then
      DISPLAY="$DISP" nohup dbus-run-session -- "$lx_cmd" >/tmp/fleet-wm.log 2>&1 </dev/null &
    else
      DISPLAY="$DISP" nohup "$lx_cmd" >/tmp/fleet-wm.log 2>&1 </dev/null &
    fi
    return
  fi
  if command -v openbox >/dev/null 2>&1; then
    DISPLAY="$DISP" nohup openbox >/tmp/fleet-wm.log 2>&1 </dev/null &
  elif command -v fluxbox >/dev/null 2>&1; then
    DISPLAY="$DISP" nohup fluxbox >/tmp/fleet-wm.log 2>&1 </dev/null &
  fi
  if command -v xterm >/dev/null 2>&1; then
    DISPLAY="$DISP" nohup xterm >/tmp/fleet-xterm.log 2>&1 </dev/null &
  fi
}

BACKEND=""
if command -v Xvnc >/dev/null 2>&1; then
  nohup Xvnc "$DISP" -geometry "${W}x${H}" -depth 24 -localhost -SecurityTypes None -rfbport "$PORT" >/tmp/fleet-xvnc.log 2>&1 </dev/null &
  sleep 0.5
  start_wm
  BACKEND="xvnc"
elif command -v Xvfb >/dev/null 2>&1 && command -v x11vnc >/dev/null 2>&1; then
  nohup Xvfb "$DISP" -screen 0 "${W}x${H}x24" >/tmp/fleet-xvfb.log 2>&1 </dev/null &
  sleep 0.5
  start_wm
  nohup x11vnc -display "$DISP" -localhost -nopw -forever -shared -rfbport "$PORT" >/tmp/fleet-x11vnc.log 2>&1 </dev/null &
  BACKEND="xvfb+x11vnc"
else
  echo "Neither Xvnc (tigervnc-standalone-server) nor Xvfb+x11vnc is installed. Run scripts/install-headless-deps.sh on the target machine." >&2
  exit 1
fi

for i in 1 2 3 4 5 6 7 8 9 10; do
  if (echo >/dev/tcp/127.0.0.1/"$PORT") >/dev/null 2>&1 || (command -v ss >/dev/null 2>&1 && ss -ltn | grep -q ":${PORT} "); then
    echo "$BACKEND"
    exit 0
  fi
  sleep 0.3
done
echo "$BACKEND"
`, width, height, vncPort)
}

// EnsureHeadlessDisplay ensures a virtual display is running on a managed node (agent or SSH).
func EnsureHeadlessDisplay(ctx context.Context, n *store.Node, h *hub.Hub, masterKey []byte, width, height int) (HeadlessInfo, error) {
	if n.Kind != store.KindComputer {
		return HeadlessInfo{}, fmt.Errorf("node %q is not a computer", n.ID)
	}
	port := n.VNCPort
	if port == 0 {
		port = 5999
	}
	if width <= 0 {
		width = 1280
	}
	if height <= 0 {
		height = 800
	}

	if n.ConnectionMode == store.ModeAgent {
		raw, err := h.CallAgentRPC(ctx, n.ID, "desktop_ensure", map[string]int{
			"width":    width,
			"height":   height,
			"vnc_port": port,
		})
		if err != nil {
			return HeadlessInfo{}, err
		}
		var info HeadlessInfo
		if err := json.Unmarshal(raw, &info); err != nil {
			return HeadlessInfo{}, err
		}
		return info, nil
	}

	res, err := sshclient.Exec(ctx, n, h, masterKey, BuildEnsureHeadlessScript(width, height, port), 15*time.Second)
	if err != nil {
		return HeadlessInfo{}, err
	}
	if res.ExitCode != 0 {
		return HeadlessInfo{}, fmt.Errorf("headless setup failed (exit %d): %s", res.ExitCode, strings.TrimSpace(res.Stderr+res.Stdout))
	}
	backend := strings.TrimSpace(res.Stdout)
	if backend == "" {
		backend = "xvnc"
	}
	return HeadlessInfo{
		Running: true,
		Display: ":99",
		VNCPort: port,
		Width:   width,
		Height:  height,
		Backend: backend,
	}, nil
}
