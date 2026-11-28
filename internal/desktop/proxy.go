package desktop

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"

	"fleet/internal/hub"
	"fleet/internal/sshclient"
	"fleet/internal/store"
	"github.com/gorilla/websocket"
)

// InputAction describes a programmatic mouse/keyboard input command.
type InputAction struct {
	Action string `json:"action"` // move | click | double_click | scroll | type | key
	X      int    `json:"x,omitempty"`
	Y      int    `json:"y,omitempty"`
	Button string `json:"button,omitempty"` // left | middle | right
	Delta  int    `json:"delta,omitempty"`  // scroll steps (+ up, - down)
	Text   string `json:"text,omitempty"`
	Key    string `json:"key,omitempty"`
}

// DialVNC opens a raw TCP connection to the target's VNC port via agent, SSH tunnel, or direct TCP.
func DialVNC(ctx context.Context, n *store.Node, h *hub.Hub, masterKey []byte) (net.Conn, io.Closer, error) {
	if n.Kind != store.KindComputer {
		return nil, nil, fmt.Errorf("node %q is not a computer", n.ID)
	}
	port := n.VNCPort
	if port == 0 {
		port = 5999
	}
	vncHost := n.VNCHost
	if vncHost == "" {
		vncHost = "127.0.0.1"
	}
	targetAddr := net.JoinHostPort(vncHost, fmt.Sprintf("%d", port))

	if n.ConnectionMode == store.ModeAgent {
		conn, err := h.DialAgentTCP(ctx, n.ID, targetAddr)
		return conn, nil, err
	}

	if n.SSHUser != "" && n.SSHSecretEnc != "" {
		return sshclient.DialRemoteTCP(ctx, n, h, masterKey, targetAddr)
	}

	if n.Host == "" {
		return nil, nil, errors.New("node host is empty")
	}
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(n.Host, fmt.Sprintf("%d", port)))
	return conn, nil, err
}

// DecryptVNCPassword returns the stored VNC password if any.
func DecryptVNCPassword(n *store.Node, masterKey []byte) (string, error) {
	if n.VNCPasswordEnc == "" {
		return "", nil
	}
	b, err := store.Decrypt(masterKey, n.VNCPasswordEnc)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// CaptureScreenshot connects via RFB, grabs a full PNG frame, and closes cleanly.
func CaptureScreenshot(ctx context.Context, n *store.Node, h *hub.Hub, masterKey []byte) ([]byte, int, int, error) {
	conn, extraCloser, err := DialVNC(ctx, n, h, masterKey)
	if err != nil {
		return nil, 0, 0, err
	}
	defer func() {
		_ = conn.Close()
		if extraCloser != nil {
			_ = extraCloser.Close()
		}
	}()
	pw, err := DecryptVNCPassword(n, masterKey)
	if err != nil {
		return nil, 0, 0, err
	}
	client, err := Connect(conn, pw)
	if err != nil {
		return nil, 0, 0, err
	}
	return client.CapturePNG(ctx)
}

// SendInput sends a mouse or keyboard action to the remote desktop over RFB.
func SendInput(ctx context.Context, n *store.Node, h *hub.Hub, masterKey []byte, act InputAction) error {
	conn, extraCloser, err := DialVNC(ctx, n, h, masterKey)
	if err != nil {
		return err
	}
	defer func() {
		_ = conn.Close()
		if extraCloser != nil {
			_ = extraCloser.Close()
		}
	}()
	pw, err := DecryptVNCPassword(n, masterKey)
	if err != nil {
		return err
	}
	client, err := Connect(conn, pw)
	if err != nil {
		return err
	}
	switch act.Action {
	case "move":
		return client.SendPointer(uint16(act.X), uint16(act.Y), 0)
	case "click":
		return client.Click(uint16(act.X), uint16(act.Y), act.Button, false)
	case "double_click":
		return client.Click(uint16(act.X), uint16(act.Y), act.Button, true)
	case "scroll":
		return client.Scroll(uint16(act.X), uint16(act.Y), act.Delta)
	case "type":
		return client.TypeText(act.Text)
	case "key":
		return client.PressKeyCombo(act.Key)
	default:
		return fmt.Errorf("unknown desktop input action %q", act.Action)
	}
}

// ProxyNoVNC bridges a noVNC browser WebSocket directly to the remote RFB TCP socket.
func ProxyNoVNC(ctx context.Context, n *store.Node, h *hub.Hub, masterKey []byte, ws *websocket.Conn) error {
	conn, extraCloser, err := DialVNC(ctx, n, h, masterKey)
	if err != nil {
		return err
	}
	defer func() {
		_ = conn.Close()
		if extraCloser != nil {
			_ = extraCloser.Close()
		}
	}()

	errCh := make(chan error, 2)
	go func() {
		buf := make([]byte, 32*1024)
		for {
			nr, err := conn.Read(buf)
			if nr > 0 {
				if werr := ws.WriteMessage(websocket.BinaryMessage, buf[:nr]); werr != nil {
					errCh <- werr
					return
				}
			}
			if err != nil {
				errCh <- err
				return
			}
		}
	}()
	go func() {
		for {
			_, data, err := ws.ReadMessage()
			if err != nil {
				errCh <- err
				return
			}
			if _, err := conn.Write(data); err != nil {
				errCh <- err
				return
			}
		}
	}()

	select {
	case <-ctx.Done():
	case <-errCh:
	}
	return nil
}
