package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	_ "modernc.org/sqlite"
)

var ErrNotFound = errors.New("not found")

// Store wraps SQLite persistence for Fleet.
type Store struct {
	db *sql.DB
}

// Open initializes SQLite in WAL mode and runs schema migrations.
func Open(dataDir string) (*Store, error) {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}
	dbPath := filepath.Join(dataDir, "fleet.db")
	dsn := dbPath + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

// Close closes the underlying database.
func (s *Store) Close() error {
	return s.db.Close()
}

func (s *Store) migrate() error {
	const ddl = `
CREATE TABLE IF NOT EXISTS nodes (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	kind TEXT NOT NULL,
	connection_mode TEXT NOT NULL,
	host TEXT NOT NULL DEFAULT '',
	ssh_port INTEGER NOT NULL DEFAULT 22,
	ssh_user TEXT NOT NULL DEFAULT '',
	ssh_auth_type TEXT NOT NULL DEFAULT '',
	ssh_secret_enc TEXT NOT NULL DEFAULT '',
	vnc_host TEXT NOT NULL DEFAULT '',
	vnc_port INTEGER NOT NULL DEFAULT 5999,
	vnc_password_enc TEXT NOT NULL DEFAULT '',
	tags_json TEXT NOT NULL DEFAULT '[]',
	capabilities_json TEXT NOT NULL DEFAULT '{}',
	telemetry_json TEXT NOT NULL DEFAULT '{}',
	metadata_json TEXT NOT NULL DEFAULT '{}',
	status TEXT NOT NULL DEFAULT 'offline',
	last_seen_at DATETIME,
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS api_keys (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	prefix TEXT NOT NULL,
	key_hash TEXT NOT NULL UNIQUE,
	scope TEXT NOT NULL,
	node_id TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL,
	last_used_at DATETIME
);

CREATE TABLE IF NOT EXISTS recordings (
	id TEXT PRIMARY KEY,
	node_id TEXT NOT NULL,
	stream_name TEXT NOT NULL,
	file_path TEXT NOT NULL,
	format TEXT NOT NULL,
	frame_count INTEGER NOT NULL DEFAULT 0,
	size_bytes INTEGER NOT NULL DEFAULT 0,
	status TEXT NOT NULL DEFAULT 'recording',
	started_at DATETIME NOT NULL,
	ended_at DATETIME
);

CREATE TABLE IF NOT EXISTS audit_logs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	actor TEXT NOT NULL,
	action TEXT NOT NULL,
	node_id TEXT NOT NULL DEFAULT '',
	detail TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL
);
`
	_, err := s.db.Exec(ddl)
	return err
}

func normalizeJSON(raw json.RawMessage, fallback string) string {
	if len(raw) == 0 {
		return fallback
	}
	return string(raw)
}

func marshalTags(tags []string) string {
	if len(tags) == 0 {
		return "[]"
	}
	b, _ := json.Marshal(tags)
	return string(b)
}

// CreateNode inserts a new node.
func (s *Store) CreateNode(n *Node) error {
	now := time.Now().UTC()
	if n.ID == "" {
		n.ID = uuid.NewString()
	}
	if n.Status == "" {
		n.Status = StatusOffline
	}
	if n.SSHPort == 0 && n.Kind == KindComputer {
		n.SSHPort = 22
	}
	if n.VNCPort == 0 && n.Kind == KindComputer {
		n.VNCPort = 5999
	}
	n.CreatedAt = now
	n.UpdatedAt = now

	_, err := s.db.Exec(`
		INSERT INTO nodes (
			id, name, kind, connection_mode, host, ssh_port, ssh_user, ssh_auth_type, ssh_secret_enc,
			vnc_host, vnc_port, vnc_password_enc, tags_json, capabilities_json, telemetry_json, metadata_json,
			status, last_seen_at, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		n.ID, n.Name, n.Kind, n.ConnectionMode, n.Host, n.SSHPort, n.SSHUser, n.SSHAuthType, n.SSHSecretEnc,
		n.VNCHost, n.VNCPort, n.VNCPasswordEnc, marshalTags(n.Tags),
		normalizeJSON(n.Capabilities, "{}"), normalizeJSON(n.Telemetry, "{}"), normalizeJSON(n.Metadata, "{}"),
		n.Status, n.LastSeenAt, n.CreatedAt, n.UpdatedAt,
	)
	return err
}

// UpsertNode creates or updates an agent/MCU node on registration.
func (s *Store) UpsertNode(n *Node) error {
	existing, err := s.GetNode(n.ID)
	if errors.Is(err, ErrNotFound) {
		return s.CreateNode(n)
	}
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	if n.Name == "" {
		n.Name = existing.Name
	}
	if n.Host == "" {
		n.Host = existing.Host
	}
	if n.SSHPort == 0 {
		n.SSHPort = existing.SSHPort
	}
	if n.SSHUser == "" {
		n.SSHUser = existing.SSHUser
	}
	if n.SSHAuthType == "" {
		n.SSHAuthType = existing.SSHAuthType
	}
	if n.SSHSecretEnc == "" {
		n.SSHSecretEnc = existing.SSHSecretEnc
	}
	if n.VNCHost == "" {
		n.VNCHost = existing.VNCHost
	}
	if n.VNCPort == 0 {
		n.VNCPort = existing.VNCPort
	}
	if n.VNCPasswordEnc == "" {
		n.VNCPasswordEnc = existing.VNCPasswordEnc
	}
	if len(n.Tags) == 0 {
		n.Tags = existing.Tags
	}
	if len(n.Capabilities) == 0 {
		n.Capabilities = existing.Capabilities
	}
	if len(n.Telemetry) == 0 {
		n.Telemetry = existing.Telemetry
	}
	if len(n.Metadata) == 0 {
		n.Metadata = existing.Metadata
	}
	n.CreatedAt = existing.CreatedAt
	n.UpdatedAt = now
	n.HasSSHSecret = n.SSHSecretEnc != ""
	n.HasVNCPassword = n.VNCPasswordEnc != ""

	_, err = s.db.Exec(`
		UPDATE nodes SET
			name=?, kind=?, connection_mode=?, host=?, ssh_port=?, ssh_user=?, ssh_auth_type=?, ssh_secret_enc=?,
			vnc_host=?, vnc_port=?, vnc_password_enc=?, tags_json=?, capabilities_json=?, telemetry_json=?, metadata_json=?,
			status=?, last_seen_at=?, updated_at=?
		WHERE id=?`,
		n.Name, n.Kind, n.ConnectionMode, n.Host, n.SSHPort, n.SSHUser, n.SSHAuthType, n.SSHSecretEnc,
		n.VNCHost, n.VNCPort, n.VNCPasswordEnc, marshalTags(n.Tags),
		normalizeJSON(n.Capabilities, "{}"), normalizeJSON(n.Telemetry, "{}"), normalizeJSON(n.Metadata, "{}"),
		n.Status, n.LastSeenAt, n.UpdatedAt, n.ID,
	)
	return err
}

// GetNode fetches a single node by ID.
func (s *Store) GetNode(id string) (*Node, error) {
	row := s.db.QueryRow(`
		SELECT id, name, kind, connection_mode, host, ssh_port, ssh_user, ssh_auth_type, ssh_secret_enc,
			vnc_host, vnc_port, vnc_password_enc, tags_json, capabilities_json, telemetry_json, metadata_json,
			status, last_seen_at, created_at, updated_at
		FROM nodes WHERE id=?`, id)
	n, err := scanNode(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return n, err
}

// ListNodes returns filtered nodes and total matching count.
func (s *Store) ListNodes(f NodeFilter) ([]*Node, int, error) {
	var where []string
	var args []any
	if f.Kind != "" {
		where = append(where, "kind = ?")
		args = append(args, f.Kind)
	}
	if f.Status != "" {
		where = append(where, "status = ?")
		args = append(args, f.Status)
	}
	if f.Tag != "" {
		where = append(where, "tags_json LIKE ?")
		args = append(args, fmt.Sprintf(`%%"%s"%%`, f.Tag))
	}
	clause := ""
	if len(where) > 0 {
		clause = " WHERE " + strings.Join(where, " AND ")
	}

	var total int
	if err := s.db.QueryRow("SELECT COUNT(*) FROM nodes"+clause, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	offset := f.Offset
	if offset < 0 {
		offset = 0
	}

	queryArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.db.Query(`
		SELECT id, name, kind, connection_mode, host, ssh_port, ssh_user, ssh_auth_type, ssh_secret_enc,
			vnc_host, vnc_port, vnc_password_enc, tags_json, capabilities_json, telemetry_json, metadata_json,
			status, last_seen_at, created_at, updated_at
		FROM nodes`+clause+` ORDER BY kind ASC, name ASC LIMIT ? OFFSET ?`, queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	var nodes []*Node
	for rows.Next() {
		n, err := scanNode(rows)
		if err != nil {
			return nil, 0, err
		}
		nodes = append(nodes, n)
	}
	return nodes, total, rows.Err()
}

// DeleteNode deletes a node by ID.
func (s *Store) DeleteNode(id string) error {
	res, err := s.db.Exec("DELETE FROM nodes WHERE id=?", id)
	if err != nil {
		return err
	}
	aff, _ := res.RowsAffected()
	if aff == 0 {
		return ErrNotFound
	}
	return nil
}

// SetNodeStatus updates status and optionally last_seen_at.
func (s *Store) SetNodeStatus(id, status string, seenAt *time.Time) error {
	now := time.Now().UTC()
	if seenAt != nil {
		_, err := s.db.Exec("UPDATE nodes SET status=?, last_seen_at=?, updated_at=? WHERE id=?", status, seenAt, now, id)
		return err
	}
	_, err := s.db.Exec("UPDATE nodes SET status=?, updated_at=? WHERE id=?", status, now, id)
	return err
}

// UpdateNodeTelemetry updates node telemetry, status='online', and last_seen_at.
func (s *Store) UpdateNodeTelemetry(id string, telemetry json.RawMessage) error {
	now := time.Now().UTC()
	_, err := s.db.Exec("UPDATE nodes SET telemetry_json=?, status=?, last_seen_at=?, updated_at=? WHERE id=?",
		normalizeJSON(telemetry, "{}"), StatusOnline, now, now, id)
	return err
}

// MarkStalePollNodesOffline marks mcu_poll nodes whose last_seen_at is older than cutoff as offline.
func (s *Store) MarkStalePollNodesOffline(cutoff time.Time) ([]string, error) {
	rows, err := s.db.Query(`SELECT id FROM nodes WHERE connection_mode=? AND status=? AND (last_seen_at IS NULL OR last_seen_at < ?)`,
		ModeMCUPoll, StatusOnline, cutoff)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if len(ids) == 0 {
		return nil, nil
	}
	now := time.Now().UTC()
	for _, id := range ids {
		_, _ = s.db.Exec(`UPDATE nodes SET status=?, updated_at=? WHERE id=?`, StatusOffline, now, id)
	}
	return ids, nil
}

type scanner interface {
	Scan(dest ...any) error
}

func scanNode(sc scanner) (*Node, error) {
	var n Node
	var tagsJSON, capJSON, telJSON, metaJSON string
	var lastSeen sql.NullTime
	err := sc.Scan(
		&n.ID, &n.Name, &n.Kind, &n.ConnectionMode, &n.Host, &n.SSHPort, &n.SSHUser, &n.SSHAuthType, &n.SSHSecretEnc,
		&n.VNCHost, &n.VNCPort, &n.VNCPasswordEnc, &tagsJSON, &capJSON, &telJSON, &metaJSON,
		&n.Status, &lastSeen, &n.CreatedAt, &n.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	if lastSeen.Valid {
		t := lastSeen.Time
		n.LastSeenAt = &t
	}
	_ = json.Unmarshal([]byte(tagsJSON), &n.Tags)
	if n.Tags == nil {
		n.Tags = []string{}
	}
	n.Capabilities = json.RawMessage(capJSON)
	n.Telemetry = json.RawMessage(telJSON)
	n.Metadata = json.RawMessage(metaJSON)
	n.HasSSHSecret = n.SSHSecretEnc != ""
	n.HasVNCPassword = n.VNCPasswordEnc != ""
	return &n, nil
}

// CountAPIKeys returns the total number of stored API keys.
func (s *Store) CountAPIKeys() (int, error) {
	var count int
	err := s.db.QueryRow("SELECT COUNT(*) FROM api_keys").Scan(&count)
	return count, err
}

// CreateAPIKey persists a new hashed API key.
func (s *Store) CreateAPIKey(k *APIKey) error {
	if k.ID == "" {
		k.ID = uuid.NewString()
	}
	k.CreatedAt = time.Now().UTC()
	_, err := s.db.Exec(
		"INSERT INTO api_keys (id, name, prefix, key_hash, scope, node_id, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)",
		k.ID, k.Name, k.Prefix, k.KeyHash, k.Scope, k.NodeID, k.CreatedAt,
	)
	return err
}

// LookupAPIKeyByHash finds an API key by SHA-256 hash and updates last_used_at.
func (s *Store) LookupAPIKeyByHash(hash string) (*APIKey, error) {
	row := s.db.QueryRow("SELECT id, name, prefix, key_hash, scope, node_id, created_at, last_used_at FROM api_keys WHERE key_hash=?", hash)
	var k APIKey
	var lastUsed sql.NullTime
	err := row.Scan(&k.ID, &k.Name, &k.Prefix, &k.KeyHash, &k.Scope, &k.NodeID, &k.CreatedAt, &lastUsed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if lastUsed.Valid {
		t := lastUsed.Time
		k.LastUsedAt = &t
	}
	_, _ = s.db.Exec("UPDATE api_keys SET last_used_at=? WHERE id=?", time.Now().UTC(), k.ID)
	return &k, nil
}

// ListAPIKeys returns all API keys (without hashes).
func (s *Store) ListAPIKeys() ([]*APIKey, error) {
	rows, err := s.db.Query("SELECT id, name, prefix, scope, node_id, created_at, last_used_at FROM api_keys ORDER BY created_at DESC")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var keys []*APIKey
	for rows.Next() {
		var k APIKey
		var lastUsed sql.NullTime
		if err := rows.Scan(&k.ID, &k.Name, &k.Prefix, &k.Scope, &k.NodeID, &k.CreatedAt, &lastUsed); err != nil {
			return nil, err
		}
		if lastUsed.Valid {
			t := lastUsed.Time
			k.LastUsedAt = &t
		}
		keys = append(keys, &k)
	}
	return keys, rows.Err()
}

// DeleteAPIKey removes an API key by ID.
func (s *Store) DeleteAPIKey(id string) error {
	res, err := s.db.Exec("DELETE FROM api_keys WHERE id=?", id)
	if err != nil {
		return err
	}
	aff, _ := res.RowsAffected()
	if aff == 0 {
		return ErrNotFound
	}
	return nil
}

// CreateRecording inserts a new stream recording record.
func (s *Store) CreateRecording(r *Recording) error {
	if r.ID == "" {
		r.ID = uuid.NewString()
	}
	if r.StartedAt.IsZero() {
		r.StartedAt = time.Now().UTC()
	}
	if r.Status == "" {
		r.Status = "recording"
	}
	_, err := s.db.Exec(`
		INSERT INTO recordings (id, node_id, stream_name, file_path, format, frame_count, size_bytes, status, started_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.NodeID, r.StreamName, r.FilePath, r.Format, r.FrameCount, r.SizeBytes, r.Status, r.StartedAt,
	)
	return err
}

// FinishRecording updates a recording upon completion or failure.
func (s *Store) FinishRecording(id, filePath, format, status string, frameCount, sizeBytes int64) error {
	now := time.Now().UTC()
	_, err := s.db.Exec(`
		UPDATE recordings SET file_path=?, format=?, status=?, frame_count=?, size_bytes=?, ended_at=? WHERE id=?`,
		filePath, format, status, frameCount, sizeBytes, now, id,
	)
	return err
}

// ListRecordings returns recordings optionally filtered by nodeID.
func (s *Store) ListRecordings(nodeID string, limit int) ([]*Recording, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	var rows *sql.Rows
	var err error
	if nodeID != "" {
		rows, err = s.db.Query(`
			SELECT id, node_id, stream_name, file_path, format, frame_count, size_bytes, status, started_at, ended_at
			FROM recordings WHERE node_id=? ORDER BY started_at DESC LIMIT ?`, nodeID, limit)
	} else {
		rows, err = s.db.Query(`
			SELECT id, node_id, stream_name, file_path, format, frame_count, size_bytes, status, started_at, ended_at
			FROM recordings ORDER BY started_at DESC LIMIT ?`, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var recs []*Recording
	for rows.Next() {
		r, err := scanRecording(rows)
		if err != nil {
			return nil, err
		}
		recs = append(recs, r)
	}
	return recs, rows.Err()
}

// GetRecording fetches a single recording by ID.
func (s *Store) GetRecording(id string) (*Recording, error) {
	row := s.db.QueryRow(`
		SELECT id, node_id, stream_name, file_path, format, frame_count, size_bytes, status, started_at, ended_at
		FROM recordings WHERE id=?`, id)
	r, err := scanRecording(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return r, err
}

// DeleteRecording deletes a recording metadata row.
func (s *Store) DeleteRecording(id string) error {
	res, err := s.db.Exec("DELETE FROM recordings WHERE id=?", id)
	if err != nil {
		return err
	}
	aff, _ := res.RowsAffected()
	if aff == 0 {
		return ErrNotFound
	}
	return nil
}

func scanRecording(sc scanner) (*Recording, error) {
	var r Recording
	var ended sql.NullTime
	if err := sc.Scan(&r.ID, &r.NodeID, &r.StreamName, &r.FilePath, &r.Format, &r.FrameCount, &r.SizeBytes, &r.Status, &r.StartedAt, &ended); err != nil {
		return nil, err
	}
	if ended.Valid {
		t := ended.Time
		r.EndedAt = &t
	}
	return &r, nil
}

// AddAuditLog appends an audit entry.
func (s *Store) AddAuditLog(actor, action, nodeID, detail string) error {
	_, err := s.db.Exec(
		"INSERT INTO audit_logs (actor, action, node_id, detail, created_at) VALUES (?, ?, ?, ?, ?)",
		actor, action, nodeID, detail, time.Now().UTC(),
	)
	return err
}
