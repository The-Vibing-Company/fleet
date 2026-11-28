package desktop

import (
	"bytes"
	"context"
	"encoding/binary"
	"image/png"
	"io"
	"net"
	"testing"
	"time"
)

func TestRFBClientMockServer(t *testing.T) {
	c1, c2 := net.Pipe()
	defer c1.Close()
	defer c2.Close()

	pointerSeen := make(chan [6]byte, 2)
	keySeen := make(chan [8]byte, 4)

	// Minimal in-process RFB 3.8 server
	go func() {
		_, _ = c2.Write([]byte("RFB 003.008\n"))
		ver := make([]byte, 12)
		_, _ = io.ReadFull(c2, ver)

		// Security type 1 (None)
		_, _ = c2.Write([]byte{1, 1})
		sel := make([]byte, 1)
		_, _ = io.ReadFull(c2, sel)
		_, _ = c2.Write([]byte{0, 0, 0, 0}) // OK

		// ClientInit
		ci := make([]byte, 1)
		_, _ = io.ReadFull(c2, ci)

		// ServerInit: 4x2 framebuffer named "Mock"
		var init [24]byte
		binary.BigEndian.PutUint16(init[0:2], 4)
		binary.BigEndian.PutUint16(init[2:4], 2)
		init[4] = 32
		init[5] = 24
		binary.BigEndian.PutUint32(init[20:24], 4)
		_, _ = c2.Write(init[:])
		_, _ = c2.Write([]byte("Mock"))

		// Loop client messages
		for {
			var msgType [1]byte
			if _, err := io.ReadFull(c2, msgType[:]); err != nil {
				return
			}
			switch msgType[0] {
			case 0: // SetPixelFormat
				_, _ = io.CopyN(io.Discard, c2, 19)
			case 2: // SetEncodings
				var hdr [3]byte
				_, _ = io.ReadFull(c2, hdr[:])
				cnt := int(binary.BigEndian.Uint16(hdr[1:3]))
				_, _ = io.CopyN(io.Discard, c2, int64(cnt)*4)
			case 3: // FramebufferUpdateRequest
				_, _ = io.CopyN(io.Discard, c2, 9)
				// Reply with 1 rect (4x2 Raw pixels: solid red #FF0000)
				var upd [4]byte
				upd[0] = 0
				binary.BigEndian.PutUint16(upd[2:4], 1)
				_, _ = c2.Write(upd[:])
				var rh [12]byte
				binary.BigEndian.PutUint16(rh[4:6], 4)
				binary.BigEndian.PutUint16(rh[6:8], 2)
				_, _ = c2.Write(rh[:])
				px := make([]byte, 4*2*4)
				for i := 0; i < 8; i++ {
					px[i*4+0] = 255 // R
					px[i*4+1] = 10  // G
					px[i*4+2] = 20  // B
				}
				_, _ = c2.Write(px)
			case 4: // KeyEvent
				var b [7]byte
				_, _ = io.ReadFull(c2, b[:])
				var full [8]byte
				full[0] = 4
				copy(full[1:], b[:])
				keySeen <- full
			case 5: // PointerEvent
				var b [5]byte
				_, _ = io.ReadFull(c2, b[:])
				var full [6]byte
				full[0] = 5
				copy(full[1:], b[:])
				pointerSeen <- full
			}
		}
	}()

	client, err := Connect(c1, "")
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	if client.Width != 4 || client.Height != 2 || client.Name != "Mock" {
		t.Fatalf("unexpected server init: %+v", client)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	pngData, w, h, err := client.CapturePNG(ctx)
	if err != nil {
		t.Fatalf("CapturePNG: %v", err)
	}
	if w != 4 || h != 2 {
		t.Fatalf("unexpected dimensions %dx%d", w, h)
	}
	img, err := png.Decode(bytes.NewReader(pngData))
	if err != nil {
		t.Fatalf("png.Decode: %v", err)
	}
	r, g, b, _ := img.At(0, 0).RGBA()
	if r>>8 != 255 || g>>8 != 10 || b>>8 != 20 {
		t.Fatalf("unexpected pixel RGB: %d,%d,%d", r>>8, g>>8, b>>8)
	}

	if err := client.Click(2, 1, "left", false); err != nil {
		t.Fatalf("Click: %v", err)
	}
	p1 := <-pointerSeen
	if p1[1] != 1 || binary.BigEndian.Uint16(p1[2:4]) != 2 || binary.BigEndian.Uint16(p1[4:6]) != 1 {
		t.Fatalf("unexpected pointer down packet: %v", p1)
	}
	<-pointerSeen // release

	if err := client.PressKeyCombo("Return"); err != nil {
		t.Fatalf("PressKeyCombo: %v", err)
	}
	k1 := <-keySeen
	if k1[1] != 1 || binary.BigEndian.Uint32(k1[4:8]) != 0xff0d {
		t.Fatalf("unexpected key packet: %v", k1)
	}
}
