package sshclient

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path"
	"sync"
	"time"

	"fleet/internal/hub"
	"fleet/internal/store"
	"github.com/gorilla/websocket"
	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

const maxExecBytes = 1024 * 1024 // 1 MiB cap per stream

// ExecResult contains command execution output.
type ExecResult struct {
	Stdout     string `json:"stdout"`
	Stderr     string `json:"stderr"`
	ExitCode   int    `json:"exit_code"`
	DurationMs int64  `json:"duration_ms"`
}

// FileEntry represents a directory item.
type FileEntry struct {
	Name    string    `json:"name"`
	Path    string    `json:"path"`
	IsDir   bool      `json:"is_dir"`
	Size    int64     `json:"size"`
	Mode    string    `json:"mode"`
	ModTime time.Time `json:"mod_time"`
}

func useAgentRPC(n *store.Node) bool {
	return n.ConnectionMode == store.ModeAgent && (n.SSHAuthType == "" || n.SSHAuthType == "agent_only" || n.SSHUser == "")
}

// DialNode opens an SSH client directly or through the fleet-agent Yamux tunnel.
func DialNode(ctx context.Context, n *store.Node, h *hub.Hub, masterKey []byte) (*ssh.Client, error) {
	if n.Kind != store.KindComputer {
		return nil, fmt.Errorf("node %q is not a computer", n.ID)
	}
	port := n.SSHPort
	if port == 0 {
		port = 22
	}
	var rawConn net.Conn
	var err error
	if n.ConnectionMode == store.ModeAgent {
		rawConn, err = h.DialAgentTCP(ctx, n.ID, fmt.Sprintf("127.0.0.1:%d", port))
		if err != nil {
			return nil, err
		}
	} else {
		if n.Host == "" {
			return nil, errors.New("node host is empty")
		}
		var d net.Dialer
		rawConn, err = d.DialContext(ctx, "tcp", net.JoinHostPort(n.Host, fmt.Sprintf("%d", port)))
		if err != nil {
			return nil, fmt.Errorf("dial ssh %s:%d: %w", n.Host, port, err)
		}
	}

	var authMethods []ssh.AuthMethod
	if n.SSHSecretEnc != "" {
		secret, err := store.Decrypt(masterKey, n.SSHSecretEnc)
		if err != nil {
			_ = rawConn.Close()
			return nil, fmt.Errorf("decrypt ssh credential: %w", err)
		}
		switch n.SSHAuthType {
		case "password":
			authMethods = append(authMethods, ssh.Password(string(secret)))
		default: // "key"
			signer, err := ssh.ParsePrivateKey(secret)
			if err != nil {
				_ = rawConn.Close()
				return nil, fmt.Errorf("parse ssh private key: %w", err)
			}
			authMethods = append(authMethods, ssh.PublicKeys(signer))
		}
	}
	if len(authMethods) == 0 {
		_ = rawConn.Close()
		return nil, errors.New("no SSH credentials configured for this node")
	}

	user := n.SSHUser
	if user == "" {
		user = "root"
	}
	// Personal/LAN fleet management accepts host keys directly; production deployments can add TOFU known_hosts.
	cfg := &ssh.ClientConfig{
		User:            user,
		Auth:            authMethods,
		HostKeyCallback: ssh.InsecureIgnoreHostKey(), //nolint:gosec
		Timeout:         10 * time.Second,
	}

	targetAddr := fmt.Sprintf("%s:%d", n.Host, port)
	if n.ConnectionMode == store.ModeAgent {
		targetAddr = fmt.Sprintf("127.0.0.1:%d", port)
	}
	c, chans, reqs, err := ssh.NewClientConn(rawConn, targetAddr, cfg)
	if err != nil {
		_ = rawConn.Close()
		return nil, fmt.Errorf("ssh handshake: %w", err)
	}
	return ssh.NewClient(c, chans, reqs), nil
}

// Exec executes a shell command on a computer via agent RPC or SSH.
func Exec(ctx context.Context, n *store.Node, h *hub.Hub, masterKey []byte, command string, timeout time.Duration) (ExecResult, error) {
	if timeout <= 0 {
		timeout = 30 * time.Second
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	if useAgentRPC(n) {
		raw, err := h.CallAgentRPC(runCtx, n.ID, "exec", map[string]any{
			"command":    command,
			"timeout_ms": timeout.Milliseconds(),
		})
		if err != nil {
			return ExecResult{}, err
		}
		var res ExecResult
		if err := json.Unmarshal(raw, &res); err != nil {
			return ExecResult{}, err
		}
		return res, nil
	}

	client, err := DialNode(runCtx, n, h, masterKey)
	if err != nil {
		return ExecResult{}, err
	}
	defer client.Close()

	sess, err := client.NewSession()
	if err != nil {
		return ExecResult{}, err
	}
	defer sess.Close()

	var stdout, stderr limitedBuffer
	stdout.limit = maxExecBytes
	stderr.limit = maxExecBytes
	sess.Stdout = &stdout
	sess.Stderr = &stderr

	start := time.Now()
	done := make(chan error, 1)
	go func() {
		done <- sess.Run(command)
	}()

	var runErr error
	select {
	case runErr = <-done:
	case <-runCtx.Done():
		_ = sess.Signal(ssh.SIGKILL)
		_ = sess.Close()
		return ExecResult{}, fmt.Errorf("command timed out after %s", timeout)
	}

	exitCode := 0
	if runErr != nil {
		var ee *ssh.ExitError
		if errors.As(runErr, &ee) {
			exitCode = ee.ExitStatus()
		} else {
			return ExecResult{}, runErr
		}
	}
	return ExecResult{
		Stdout:     stdout.String(),
		Stderr:     stderr.String(),
		ExitCode:   exitCode,
		DurationMs: time.Since(start).Milliseconds(),
	}, nil
}

// AttachTerminalWS bridges a browser xterm.js WebSocket to an SSH PTY or agent shell stream.
func AttachTerminalWS(ctx context.Context, n *store.Node, h *hub.Hub, masterKey []byte, ws *websocket.Conn) error {
	if useAgentRPC(n) {
		return attachAgentShellWS(ctx, n, h, ws)
	}
	client, err := DialNode(ctx, n, h, masterKey)
	if err != nil {
		return err
	}
	defer client.Close()

	sess, err := client.NewSession()
	if err != nil {
		return err
	}
	defer sess.Close()

	modes := ssh.TerminalModes{
		ssh.ECHO:          1,
		ssh.TTY_OP_ISPEED: 14400,
		ssh.TTY_OP_OSPEED: 14400,
	}
	if err := sess.RequestPty("xterm-256color", 24, 80, modes); err != nil {
		return err
	}
	stdin, err := sess.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := sess.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := sess.StderrPipe()
	if err != nil {
		return err
	}
	if err := sess.Shell(); err != nil {
		return err
	}

	var wsMu sync.Mutex
	writeWS := func(data []byte) error {
		wsMu.Lock()
		defer wsMu.Unlock()
		return ws.WriteMessage(websocket.BinaryMessage, data)
	}

	errCh := make(chan error, 3)
	pipeOut := func(r io.Reader) {
		buf := make([]byte, 8192)
		for {
			n, err := r.Read(buf)
			if n > 0 {
				if werr := writeWS(buf[:n]); werr != nil {
					errCh <- werr
					return
				}
			}
			if err != nil {
				errCh <- err
				return
			}
		}
	}
	go pipeOut(stdout)
	go pipeOut(stderr)

	go func() {
		for {
			msgType, data, err := ws.ReadMessage()
			if err != nil {
				errCh <- err
				return
			}
			if msgType == websocket.TextMessage && len(data) > 0 && data[0] == '{' {
				var ctrl struct {
					Type string `json:"type"`
					Cols int    `json:"cols"`
					Rows int    `json:"rows"`
				}
				if json.Unmarshal(data, &ctrl) == nil && ctrl.Type == "resize" && ctrl.Cols > 0 && ctrl.Rows > 0 {
					_ = sess.WindowChange(ctrl.Rows, ctrl.Cols)
					continue
				}
			}
			if _, err := stdin.Write(data); err != nil {
				errCh <- err
				return
			}
		}
	}()

	select {
	case <-ctx.Done():
	case <-errCh:
	}
	_ = stdin.Close()
	return nil
}

func attachAgentShellWS(ctx context.Context, n *store.Node, h *hub.Hub, ws *websocket.Conn) error {
	stream, err := h.OpenAgentStream(ctx, n.ID, "shell", nil)
	if err != nil {
		return err
	}
	defer stream.Close()

	var wsMu sync.Mutex
	errCh := make(chan error, 2)
	go func() {
		buf := make([]byte, 8192)
		for {
			n, err := stream.Read(buf)
			if n > 0 {
				wsMu.Lock()
				werr := ws.WriteMessage(websocket.BinaryMessage, buf[:n])
				wsMu.Unlock()
				if werr != nil {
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
			msgType, data, err := ws.ReadMessage()
			if err != nil {
				errCh <- err
				return
			}
			if msgType == websocket.TextMessage && len(data) > 0 && data[0] == '{' {
				var ctrl struct {
					Type string `json:"type"`
				}
				if json.Unmarshal(data, &ctrl) == nil && ctrl.Type == "resize" {
					continue
				}
			}
			if _, err := stream.Write(data); err != nil {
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

// ListDir lists directory entries via SFTP or agent RPC.
func ListDir(ctx context.Context, n *store.Node, h *hub.Hub, masterKey []byte, dirPath string) ([]FileEntry, error) {
	if dirPath == "" {
		dirPath = "."
	}
	if useAgentRPC(n) {
		raw, err := h.CallAgentRPC(ctx, n.ID, "list_dir", map[string]string{"path": dirPath})
		if err != nil {
			return nil, err
		}
		var entries []FileEntry
		if err := json.Unmarshal(raw, &entries); err != nil {
			return nil, err
		}
		return entries, nil
	}
	client, err := DialNode(ctx, n, h, masterKey)
	if err != nil {
		return nil, err
	}
	defer client.Close()

	sc, err := sftp.NewClient(client)
	if err != nil {
		return nil, err
	}
	defer sc.Close()

	if dirPath == "." {
		if wd, err := sc.Getwd(); err == nil {
			dirPath = wd
		}
	}
	infos, err := sc.ReadDir(dirPath)
	if err != nil {
		return nil, err
	}
	out := make([]FileEntry, 0, len(infos))
	for _, info := range infos {
		out = append(out, FileEntry{
			Name:    info.Name(),
			Path:    path.Join(dirPath, info.Name()),
			IsDir:   info.IsDir(),
			Size:    info.Size(),
			Mode:    info.Mode().String(),
			ModTime: info.ModTime(),
		})
	}
	return out, nil
}

// ReadFile reads up to maxBytes of a file from a computer.
func ReadFile(ctx context.Context, n *store.Node, h *hub.Hub, masterKey []byte, filePath string, maxBytes int64) ([]byte, error) {
	if maxBytes <= 0 {
		maxBytes = 512 * 1024
	}
	if useAgentRPC(n) {
		raw, err := h.CallAgentRPC(ctx, n.ID, "read_file", map[string]any{"path": filePath, "max_bytes": maxBytes})
		if err != nil {
			return nil, err
		}
		var resp struct {
			ContentB64 string `json:"content_b64"`
		}
		if err := json.Unmarshal(raw, &resp); err != nil {
			return nil, err
		}
		return base64.StdEncoding.DecodeString(resp.ContentB64)
	}
	client, err := DialNode(ctx, n, h, masterKey)
	if err != nil {
		return nil, err
	}
	defer client.Close()

	sc, err := sftp.NewClient(client)
	if err != nil {
		return nil, err
	}
	defer sc.Close()

	f, err := sc.Open(filePath)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, maxBytes))
}

// WriteFile writes content to filePath on a computer.
func WriteFile(ctx context.Context, n *store.Node, h *hub.Hub, masterKey []byte, filePath string, content []byte) error {
	if useAgentRPC(n) {
		_, err := h.CallAgentRPC(ctx, n.ID, "write_file", map[string]any{
			"path":        filePath,
			"content_b64": base64.StdEncoding.EncodeToString(content),
		})
		return err
	}
	client, err := DialNode(ctx, n, h, masterKey)
	if err != nil {
		return err
	}
	defer client.Close()

	sc, err := sftp.NewClient(client)
	if err != nil {
		return err
	}
	defer sc.Close()

	f, err := sc.OpenFile(filePath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = f.Write(content)
	return err
}

// DialRemoteTCP tunnels a TCP connection through an SSH session to targetAddr (e.g. 127.0.0.1:5999).
func DialRemoteTCP(ctx context.Context, n *store.Node, h *hub.Hub, masterKey []byte, targetAddr string) (net.Conn, io.Closer, error) {
	client, err := DialNode(ctx, n, h, masterKey)
	if err != nil {
		return nil, nil, err
	}
	conn, err := client.Dial("tcp", targetAddr)
	if err != nil {
		_ = client.Close()
		return nil, nil, fmt.Errorf("ssh tunnel dial %s: %w", targetAddr, err)
	}
	return conn, client, nil
}

type limitedBuffer struct {
	buf   bytes.Buffer
	limit int
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	if l.buf.Len() >= l.limit {
		return len(p), nil
	}
	rem := l.limit - l.buf.Len()
	if len(p) > rem {
		l.buf.Write(p[:rem])
		return len(p), nil
	}
	return l.buf.Write(p)
}

func (l *limitedBuffer) String() string {
	return l.buf.String()
}
