package store

import (
	"encoding/json"
	"time"
)

// Node kind constants.
const (
	KindComputer = "computer"
	KindMCU      = "mcu"
)

// Node connection mode constants.
const (
	ModeDirect  = "direct"
	ModeAgent   = "agent"
	ModeMCUWS   = "mcu_ws"
	ModeMCUPoll = "mcu_poll"
)

// Node status constants.
const (
	StatusOnline  = "online"
	StatusOffline = "offline"
)

// Node represents a managed computer or microcontroller.
type Node struct {
	ID               string          `json:"id"`
	Name             string          `json:"name"`
	Kind             string          `json:"kind"`
	ConnectionMode   string          `json:"connection_mode"`
	Host             string          `json:"host,omitempty"`
	SSHPort          int             `json:"ssh_port,omitempty"`
	SSHUser          string          `json:"ssh_user,omitempty"`
	SSHAuthType      string          `json:"ssh_auth_type,omitempty"`
	SSHSecretEnc     string          `json:"-"`
	VNCHost          string          `json:"vnc_host,omitempty"`
	VNCPort          int             `json:"vnc_port,omitempty"`
	VNCPasswordEnc   string          `json:"-"`
	Tags             []string        `json:"tags"`
	Capabilities     json.RawMessage `json:"capabilities"`
	Telemetry        json.RawMessage `json:"telemetry"`
	Metadata         json.RawMessage `json:"metadata"`
	Status           string          `json:"status"`
	LastSeenAt       *time.Time      `json:"last_seen_at,omitempty"`
	CreatedAt        time.Time       `json:"created_at"`
	UpdatedAt        time.Time       `json:"updated_at"`
	HasSSHSecret     bool            `json:"has_ssh_secret"`
	HasVNCPassword   bool            `json:"has_vnc_password"`
}

// NodeFilter filters ListNodes results.
type NodeFilter struct {
	Kind   string
	Status string
	Tag    string
	Limit  int
	Offset int
}

// APIKey represents a scoped Bearer token record.
type APIKey struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	Prefix     string     `json:"prefix"`
	KeyHash    string     `json:"-"`
	Scope      string     `json:"scope"`
	NodeID     string     `json:"node_id,omitempty"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at,omitempty"`
}

// Recording represents a server-side camera stream recording.
type Recording struct {
	ID         string     `json:"id"`
	NodeID     string     `json:"node_id"`
	StreamName string     `json:"stream_name"`
	FilePath   string     `json:"file_path"`
	Format     string     `json:"format"`
	FrameCount int64      `json:"frame_count"`
	SizeBytes  int64      `json:"size_bytes"`
	Status     string     `json:"status"`
	StartedAt  time.Time  `json:"started_at"`
	EndedAt    *time.Time `json:"ended_at,omitempty"`
}

// AuditLog records control plane actions.
type AuditLog struct {
	ID        int64     `json:"id"`
	Actor     string    `json:"actor"`
	Action    string    `json:"action"`
	NodeID    string    `json:"node_id,omitempty"`
	Detail    string    `json:"detail,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}
