package store

import (
	"encoding/json"
	"path/filepath"
	"testing"
	"time"
)

func TestCryptoRoundTrip(t *testing.T) {
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "master.key")
	key, err := LoadOrCreateMasterKey(keyPath)
	if err != nil {
		t.Fatalf("LoadOrCreateMasterKey: %v", err)
	}
	if len(key) != 32 {
		t.Fatalf("expected 32 byte key, got %d", len(key))
	}
	key2, err := LoadOrCreateMasterKey(keyPath)
	if err != nil {
		t.Fatalf("reload key: %v", err)
	}
	if string(key) != string(key2) {
		t.Fatalf("reloaded key mismatch")
	}

	secret := []byte("super-secret-ssh-key")
	enc, err := Encrypt(key, secret)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	dec, err := Decrypt(key, enc)
	if err != nil {
		t.Fatalf("Decrypt: %v", err)
	}
	if string(dec) != string(secret) {
		t.Fatalf("expected %q, got %q", secret, dec)
	}
}

func TestStoreNodeKeyRecordingCRUD(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer s.Close()

	now := time.Now().UTC()
	n := &Node{
		ID:             "pc-1",
		Name:           "Workstation",
		Kind:           KindComputer,
		ConnectionMode: ModeDirect,
		Host:           "192.168.1.50",
		SSHPort:        22,
		SSHUser:        "alice",
		SSHAuthType:    "key",
		SSHSecretEnc:   "enc",
		Tags:           []string{"lab", "linux"},
		Capabilities:   json.RawMessage(`{"headless":true}`),
		Status:         StatusOnline,
		LastSeenAt:     &now,
	}
	if err := s.CreateNode(n); err != nil {
		t.Fatalf("CreateNode: %v", err)
	}
	got, err := s.GetNode("pc-1")
	if err != nil {
		t.Fatalf("GetNode: %v", err)
	}
	if !got.HasSSHSecret || got.Name != "Workstation" || len(got.Tags) != 2 {
		t.Fatalf("unexpected node: %+v", got)
	}

	nodes, total, err := s.ListNodes(NodeFilter{Kind: KindComputer, Tag: "lab"})
	if err != nil || total != 1 || len(nodes) != 1 {
		t.Fatalf("ListNodes failed: total=%d len=%d err=%v", total, len(nodes), err)
	}

	k := &APIKey{Name: "test", Prefix: "flt_adm_1234", KeyHash: "hash1", Scope: "admin"}
	if err := s.CreateAPIKey(k); err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}
	foundKey, err := s.LookupAPIKeyByHash("hash1")
	if err != nil || foundKey.Scope != "admin" {
		t.Fatalf("LookupAPIKeyByHash: %+v err=%v", foundKey, err)
	}

	rec := &Recording{ID: "rec-1", NodeID: "pc-1", StreamName: "camera", FilePath: "/tmp/a.mjpeg", Format: "mjpeg"}
	if err := s.CreateRecording(rec); err != nil {
		t.Fatalf("CreateRecording: %v", err)
	}
	if err := s.FinishRecording("rec-1", "/tmp/a.mjpeg", "mjpeg", "completed", 15, 2048); err != nil {
		t.Fatalf("FinishRecording: %v", err)
	}
	gotRec, err := s.GetRecording("rec-1")
	if err != nil || gotRec.FrameCount != 15 || gotRec.Status != "completed" {
		t.Fatalf("GetRecording: %+v err=%v", gotRec, err)
	}
}
