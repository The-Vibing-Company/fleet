package mcu

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"time"

	"fleet/internal/hub"
	"fleet/internal/store"
	"github.com/google/uuid"
)

const mjpegBoundary = "fleetframe"

type activeRecorder struct {
	rec        *store.Recording
	file       *os.File
	frameCount int64
	sizeBytes  int64
}

type streamState struct {
	mu          sync.Mutex
	latestFrame []byte
	latestAt    time.Time
	subs        map[uint64]chan []byte
	nextSubID   uint64
	recorder    *activeRecorder
}

// StreamBroker manages live JPEG ingest, MJPEG fan-out, snapshots, and disk recordings.
type StreamBroker struct {
	dataDir string
	store   *store.Store
	hub     *hub.Hub

	mu      sync.RWMutex
	streams map[string]*streamState // key: nodeID + "/" + streamName
}

// NewStreamBroker creates a StreamBroker storing recordings under <dataDir>/recordings.
func NewStreamBroker(dataDir string, st *store.Store, h *hub.Hub) *StreamBroker {
	_ = os.MkdirAll(filepath.Join(dataDir, "recordings"), 0o755)
	return &StreamBroker{
		dataDir: dataDir,
		store:   st,
		hub:     h,
		streams: make(map[string]*streamState),
	}
}

func streamKey(nodeID, streamName string) string {
	if streamName == "" {
		streamName = "camera"
	}
	return nodeID + "/" + streamName
}

func (b *StreamBroker) getOrCreate(nodeID, streamName string) *streamState {
	k := streamKey(nodeID, streamName)
	b.mu.Lock()
	defer b.mu.Unlock()
	st, ok := b.streams[k]
	if !ok {
		st = &streamState{
			subs: make(map[uint64]chan []byte),
		}
		b.streams[k] = st
	}
	return st
}

// PublishFrame validates JPEG bytes, caches the latest frame, fans out to live viewers, and writes to an active recording.
func (b *StreamBroker) PublishFrame(nodeID, streamName string, jpegBytes []byte) error {
	if len(jpegBytes) < 2 || jpegBytes[0] != 0xFF || jpegBytes[1] != 0xD8 {
		return errors.New("invalid JPEG frame (missing SOI 0xFF 0xD8)")
	}
	cp := make([]byte, len(jpegBytes))
	copy(cp, jpegBytes)

	st := b.getOrCreate(nodeID, streamName)
	st.mu.Lock()
	st.latestFrame = cp
	st.latestAt = time.Now().UTC()

	for _, ch := range st.subs {
		select {
		case ch <- cp:
		default:
			// Drop oldest frame so slow viewers never stall the microcontroller.
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- cp:
			default:
			}
		}
	}

	if st.recorder != nil {
		n, err := st.recorder.file.Write(cp)
		if err == nil {
			st.recorder.frameCount++
			st.recorder.sizeBytes += int64(n)
		}
	}
	st.mu.Unlock()
	return nil
}

// GetSnapshot returns the most recent JPEG frame and its capture timestamp.
func (b *StreamBroker) GetSnapshot(nodeID, streamName string) ([]byte, time.Time, error) {
	k := streamKey(nodeID, streamName)
	b.mu.RLock()
	st, ok := b.streams[k]
	b.mu.RUnlock()
	if !ok {
		return nil, time.Time{}, fmt.Errorf("no frames received yet for %s/%s", nodeID, streamName)
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if len(st.latestFrame) == 0 {
		return nil, time.Time{}, fmt.Errorf("no frames received yet for %s/%s", nodeID, streamName)
	}
	cp := make([]byte, len(st.latestFrame))
	copy(cp, st.latestFrame)
	return cp, st.latestAt, nil
}

// IsRecording reports whether the given stream is currently recording.
func (b *StreamBroker) IsRecording(nodeID, streamName string) (*store.Recording, bool) {
	k := streamKey(nodeID, streamName)
	b.mu.RLock()
	st, ok := b.streams[k]
	b.mu.RUnlock()
	if !ok {
		return nil, false
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if st.recorder == nil {
		return nil, false
	}
	rec := *st.recorder.rec
	rec.FrameCount = st.recorder.frameCount
	rec.SizeBytes = st.recorder.sizeBytes
	return &rec, true
}

// ServeLiveMJPEG streams multipart/x-mixed-replace MJPEG to an HTTP client.
func (b *StreamBroker) ServeLiveMJPEG(w http.ResponseWriter, r *http.Request, nodeID, streamName string) {
	if streamName == "" {
		streamName = "camera"
	}
	st := b.getOrCreate(nodeID, streamName)

	w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary="+mjpegBoundary)
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
	w.Header().Set("Connection", "close")

	flusher, _ := w.(http.Flusher)

	st.mu.Lock()
	subID := st.nextSubID
	st.nextSubID++
	ch := make(chan []byte, 2)
	st.subs[subID] = ch
	initial := st.latestFrame
	st.mu.Unlock()

	defer func() {
		st.mu.Lock()
		delete(st.subs, subID)
		close(ch)
		st.mu.Unlock()
	}()

	writeFrame := func(frame []byte) bool {
		hdr := fmt.Sprintf("--%s\r\nContent-Type: image/jpeg\r\nContent-Length: %d\r\n\r\n", mjpegBoundary, len(frame))
		if _, err := w.Write([]byte(hdr)); err != nil {
			return false
		}
		if _, err := w.Write(frame); err != nil {
			return false
		}
		if _, err := w.Write([]byte("\r\n")); err != nil {
			return false
		}
		if flusher != nil {
			flusher.Flush()
		}
		return true
	}

	if len(initial) > 0 {
		if !writeFrame(initial) {
			return
		}
	}

	for {
		select {
		case <-r.Context().Done():
			return
		case frame, ok := <-ch:
			if !ok {
				return
			}
			if !writeFrame(frame) {
				return
			}
		}
	}
}

// StartRecording starts writing incoming JPEG frames to disk for (nodeID, streamName).
func (b *StreamBroker) StartRecording(nodeID, streamName string) (*store.Recording, error) {
	if streamName == "" {
		streamName = "camera"
	}
	st := b.getOrCreate(nodeID, streamName)
	st.mu.Lock()
	defer st.mu.Unlock()

	if st.recorder != nil {
		rec := *st.recorder.rec
		rec.FrameCount = st.recorder.frameCount
		rec.SizeBytes = st.recorder.sizeBytes
		return &rec, nil
	}

	recID := "rec_" + uuid.NewString()[:12]
	recDir := filepath.Join(b.dataDir, "recordings")
	if err := os.MkdirAll(recDir, 0o755); err != nil {
		return nil, err
	}
	filePath := filepath.Join(recDir, recID+".mjpeg")
	f, err := os.Create(filePath)
	if err != nil {
		return nil, err
	}

	rec := &store.Recording{
		ID:         recID,
		NodeID:     nodeID,
		StreamName: streamName,
		FilePath:   filePath,
		Format:     "mjpeg",
		Status:     "recording",
		StartedAt:  time.Now().UTC(),
	}
	if err := b.store.CreateRecording(rec); err != nil {
		_ = f.Close()
		_ = os.Remove(filePath)
		return nil, err
	}
	st.recorder = &activeRecorder{rec: rec, file: f}

	if len(st.latestFrame) > 0 {
		n, err := f.Write(st.latestFrame)
		if err == nil {
			st.recorder.frameCount++
			st.recorder.sizeBytes += int64(n)
		}
	}

	b.hub.Publish(hub.Event{Type: "recording.updated", NodeID: nodeID})
	return rec, nil
}

// StopRecording finalizes the active recording (and remuxes to MP4 if ffmpeg is present).
func (b *StreamBroker) StopRecording(nodeID, streamName string) (*store.Recording, error) {
	if streamName == "" {
		streamName = "camera"
	}
	k := streamKey(nodeID, streamName)
	b.mu.RLock()
	st, ok := b.streams[k]
	b.mu.RUnlock()
	if !ok {
		return nil, fmt.Errorf("no active recording for %s/%s", nodeID, streamName)
	}

	st.mu.Lock()
	active := st.recorder
	st.recorder = nil
	st.mu.Unlock()

	if active == nil {
		return nil, fmt.Errorf("no active recording for %s/%s", nodeID, streamName)
	}

	_ = active.file.Close()
	finalPath := active.rec.FilePath
	finalFormat := "mjpeg"
	finalSize := active.sizeBytes

	// Optional zero-config MP4 remux if ffmpeg is installed on the central server.
	if active.frameCount > 0 {
		if ffmpegBin, err := exec.LookPath("ffmpeg"); err == nil {
			mp4Path := finalPath[:len(finalPath)-len(filepath.Ext(finalPath))] + ".mp4"
			cmd := exec.Command(ffmpegBin, "-y", "-f", "mjpeg", "-i", finalPath, "-c:v", "libx264", "-pix_fmt", "yuv420p", "-movflags", "+faststart", mp4Path)
			if cmd.Run() == nil {
				if info, statErr := os.Stat(mp4Path); statErr == nil && info.Size() > 0 {
					_ = os.Remove(finalPath)
					finalPath = mp4Path
					finalFormat = "mp4"
					finalSize = info.Size()
				}
			}
		}
	}

	if err := b.store.FinishRecording(active.rec.ID, finalPath, finalFormat, "completed", active.frameCount, finalSize); err != nil {
		return nil, err
	}
	b.hub.Publish(hub.Event{Type: "recording.updated", NodeID: nodeID})
	return b.store.GetRecording(active.rec.ID)
}

// ServeMJPEGFile streams a saved .mjpeg recording file as multipart/x-mixed-replace for browser playback.
func ServeMJPEGFile(w http.ResponseWriter, r *http.Request, filePath string) error {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return err
	}
	frames := splitJPEGFrames(data)
	w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary="+mjpegBoundary)
	w.Header().Set("Cache-Control", "no-store")
	flusher, _ := w.(http.Flusher)

	for _, fr := range frames {
		select {
		case <-r.Context().Done():
			return nil
		default:
		}
		hdr := fmt.Sprintf("--%s\r\nContent-Type: image/jpeg\r\nContent-Length: %d\r\n\r\n", mjpegBoundary, len(fr))
		if _, err := w.Write([]byte(hdr)); err != nil {
			return nil
		}
		if _, err := w.Write(fr); err != nil {
			return nil
		}
		if _, err := w.Write([]byte("\r\n")); err != nil {
			return nil
		}
		if flusher != nil {
			flusher.Flush()
		}
		time.Sleep(100 * time.Millisecond)
	}
	return nil
}

func splitJPEGFrames(data []byte) [][]byte {
	var frames [][]byte
	start := -1
	for i := 0; i < len(data)-1; i++ {
		if data[i] == 0xFF && data[i+1] == 0xD8 {
			if start >= 0 && i > start {
				frames = append(frames, data[start:i])
			}
			start = i
		}
	}
	if start >= 0 && start < len(data) {
		frames = append(frames, data[start:])
	}
	return frames
}
