package tunnel

import (
	"encoding/json"
	"io"
	"net"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

// AgentHello is sent by fleet-agent immediately after opening the WebSocket.
type AgentHello struct {
	NodeID   string `json:"node_id"`
	Name     string `json:"name"`
	OS       string `json:"os"`
	Arch     string `json:"arch"`
	Hostname string `json:"hostname"`
	SSHPort  int    `json:"ssh_port"`
	VNCPort  int    `json:"vnc_port"`
}

// AgentAck is returned by fleetd before upgrading the connection to Yamux.
type AgentAck struct {
	OK     bool   `json:"ok"`
	NodeID string `json:"node_id"`
	Error  string `json:"error,omitempty"`
}

// StreamHeader is the 1-line JSON header written by fleetd on each new Yamux stream.
type StreamHeader struct {
	Type   string          `json:"type"` // "tcp" or "rpc"
	Addr   string          `json:"addr,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
}

// StreamResp is the 1-line JSON response returned by fleet-agent on a Yamux stream.
type StreamResp struct {
	OK    bool            `json:"ok"`
	Error string          `json:"error,omitempty"`
	Data  json.RawMessage `json:"data,omitempty"`
}

// WSNetConn adapts a *websocket.Conn into a net.Conn suitable for Yamux multiplexing.
type WSNetConn struct {
	ws      *websocket.Conn
	readMu  sync.Mutex
	writeMu sync.Mutex
	reader  io.Reader
}

// NewWSNetConn wraps ws as a net.Conn.
func NewWSNetConn(ws *websocket.Conn) net.Conn {
	return &WSNetConn{ws: ws}
}

func (c *WSNetConn) Read(p []byte) (int, error) {
	c.readMu.Lock()
	defer c.readMu.Unlock()

	for {
		if c.reader == nil {
			_, r, err := c.ws.NextReader()
			if err != nil {
				return 0, err
			}
			c.reader = r
		}
		n, err := c.reader.Read(p)
		if err == io.EOF {
			c.reader = nil
			if n > 0 {
				return n, nil
			}
			continue
		}
		return n, err
	}
}

func (c *WSNetConn) Write(p []byte) (int, error) {
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	if err := c.ws.WriteMessage(websocket.BinaryMessage, p); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (c *WSNetConn) Close() error {
	return c.ws.Close()
}

func (c *WSNetConn) LocalAddr() net.Addr {
	return c.ws.LocalAddr()
}

func (c *WSNetConn) RemoteAddr() net.Addr {
	return c.ws.RemoteAddr()
}

func (c *WSNetConn) SetDeadline(t time.Time) error {
	if err := c.SetReadDeadline(t); err != nil {
		return err
	}
	return c.SetWriteDeadline(t)
}

func (c *WSNetConn) SetReadDeadline(t time.Time) error {
	return c.ws.SetReadDeadline(t)
}

func (c *WSNetConn) SetWriteDeadline(t time.Time) error {
	return c.ws.SetWriteDeadline(t)
}
