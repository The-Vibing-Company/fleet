package desktop

import (
	"bytes"
	"context"
	"crypto/des"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"net"
	"strings"
	"sync"
	"time"
)

// RFBClient implements a pure-Go RFB 3.8 (VNC) client for headless screenshots and input.
type RFBClient struct {
	conn   net.Conn
	mu     sync.Mutex
	Width  int
	Height int
	Name   string
}

// Connect performs the RFB 3.8 handshake and optional VNC password authentication.
func Connect(conn net.Conn, password string) (*RFBClient, error) {
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
	defer func() { _ = conn.SetDeadline(time.Time{}) }()

	ver := make([]byte, 12)
	if _, err := io.ReadFull(conn, ver); err != nil {
		return nil, fmt.Errorf("read rfb version: %w", err)
	}
	if !bytes.HasPrefix(ver, []byte("RFB ")) {
		return nil, fmt.Errorf("unexpected rfb banner: %q", ver)
	}
	if _, err := conn.Write([]byte("RFB 003.008\n")); err != nil {
		return nil, err
	}

	// Security types list
	var nSec [1]byte
	if _, err := io.ReadFull(conn, nSec[:]); err != nil {
		return nil, err
	}
	if nSec[0] == 0 {
		msg, _ := readRFBString(conn)
		return nil, fmt.Errorf("rfb security error: %s", msg)
	}
	secTypes := make([]byte, nSec[0])
	if _, err := io.ReadFull(conn, secTypes); err != nil {
		return nil, err
	}

	chosen := byte(0)
	hasNone, hasVNC := false, false
	for _, st := range secTypes {
		if st == 1 {
			hasNone = true
		} else if st == 2 {
			hasVNC = true
		}
	}
	switch {
	case hasNone && password == "":
		chosen = 1
	case hasVNC:
		chosen = 2
	case hasNone:
		chosen = 1
	default:
		return nil, fmt.Errorf("no supported rfb security type (offered %v)", secTypes)
	}

	if _, err := conn.Write([]byte{chosen}); err != nil {
		return nil, err
	}

	if chosen == 2 {
		challenge := make([]byte, 16)
		if _, err := io.ReadFull(conn, challenge); err != nil {
			return nil, err
		}
		resp := vncDESEncrypt(challenge, password)
		if _, err := conn.Write(resp); err != nil {
			return nil, err
		}
	}

	var secResult uint32
	if err := binary.Read(conn, binary.BigEndian, &secResult); err != nil {
		return nil, err
	}
	if secResult != 0 {
		msg, _ := readRFBString(conn)
		return nil, fmt.Errorf("vnc auth failed (%d): %s", secResult, msg)
	}

	// ClientInit: shared-flag = 1
	if _, err := conn.Write([]byte{1}); err != nil {
		return nil, err
	}

	// ServerInit (24 bytes + name)
	var initHdr [24]byte
	if _, err := io.ReadFull(conn, initHdr[:]); err != nil {
		return nil, err
	}
	w := int(binary.BigEndian.Uint16(initHdr[0:2]))
	h := int(binary.BigEndian.Uint16(initHdr[2:4]))
	nameLen := binary.BigEndian.Uint32(initHdr[20:24])
	nameBuf := make([]byte, nameLen)
	if nameLen > 0 {
		if _, err := io.ReadFull(conn, nameBuf); err != nil {
			return nil, err
		}
	}

	c := &RFBClient{
		conn:   conn,
		Width:  w,
		Height: h,
		Name:   string(nameBuf),
	}
	if err := c.setPixelFormatAndEncodings(); err != nil {
		return nil, err
	}
	return c, nil
}

func (c *RFBClient) setPixelFormatAndEncodings() error {
	// SetPixelFormat (msg 0): 32bpp, depth 24, little-endian, true-color, R@0 G@8 B@16
	var pf [20]byte
	pf[0] = 0 // SetPixelFormat
	pf[4] = 32
	pf[5] = 24
	pf[6] = 0 // little-endian
	pf[7] = 1 // true-color
	binary.BigEndian.PutUint16(pf[8:10], 255)
	binary.BigEndian.PutUint16(pf[10:12], 255)
	binary.BigEndian.PutUint16(pf[12:14], 255)
	pf[14] = 0
	pf[15] = 8
	pf[16] = 16
	if _, err := c.conn.Write(pf[:]); err != nil {
		return err
	}
	// SetEncodings (msg 2): Raw encoding (0)
	var enc [8]byte
	enc[0] = 2
	binary.BigEndian.PutUint16(enc[2:4], 1)
	binary.BigEndian.PutUint32(enc[4:8], 0)
	_, err := c.conn.Write(enc[:])
	return err
}

// CapturePNG captures the full remote framebuffer as a PNG image.
func (c *RFBClient) CapturePNG(ctx context.Context) ([]byte, int, int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	if deadline, ok := ctx.Deadline(); ok {
		_ = c.conn.SetDeadline(deadline)
	} else {
		_ = c.conn.SetDeadline(time.Now().Add(15 * time.Second))
	}
	defer func() { _ = c.conn.SetDeadline(time.Time{}) }()

	var req [10]byte
	req[0] = 3 // FramebufferUpdateRequest
	req[1] = 0 // incremental = 0 (full frame)
	binary.BigEndian.PutUint16(req[6:8], uint16(c.Width))
	binary.BigEndian.PutUint16(req[8:10], uint16(c.Height))
	if _, err := c.conn.Write(req[:]); err != nil {
		return nil, 0, 0, err
	}

	img := image.NewNRGBA(image.Rect(0, 0, c.Width, c.Height))
	for {
		var msgType [1]byte
		if _, err := io.ReadFull(c.conn, msgType[:]); err != nil {
			return nil, 0, 0, err
		}
		switch msgType[0] {
		case 0: // FramebufferUpdate
			var hdr [3]byte
			if _, err := io.ReadFull(c.conn, hdr[:]); err != nil {
				return nil, 0, 0, err
			}
			nRects := int(binary.BigEndian.Uint16(hdr[1:3]))
			for i := 0; i < nRects; i++ {
				var rh [12]byte
				if _, err := io.ReadFull(c.conn, rh[:]); err != nil {
					return nil, 0, 0, err
				}
				rx := int(binary.BigEndian.Uint16(rh[0:2]))
				ry := int(binary.BigEndian.Uint16(rh[2:4]))
				rw := int(binary.BigEndian.Uint16(rh[4:6]))
				rhH := int(binary.BigEndian.Uint16(rh[6:8]))
				encType := int32(binary.BigEndian.Uint32(rh[8:12]))
				if encType != 0 {
					return nil, 0, 0, fmt.Errorf("unsupported rfb encoding %d", encType)
				}
				rowBuf := make([]byte, rw*4)
				for y := 0; y < rhH; y++ {
					if _, err := io.ReadFull(c.conn, rowBuf); err != nil {
						return nil, 0, 0, err
					}
					py := ry + y
					if py < 0 || py >= c.Height {
						continue
					}
					for x := 0; x < rw; x++ {
						px := rx + x
						if px < 0 || px >= c.Width {
							continue
						}
						off := py*img.Stride + px*4
						sOff := x * 4
						img.Pix[off+0] = rowBuf[sOff+0]
						img.Pix[off+1] = rowBuf[sOff+1]
						img.Pix[off+2] = rowBuf[sOff+2]
						img.Pix[off+3] = 255
					}
				}
			}
			var out bytes.Buffer
			if err := png.Encode(&out, img); err != nil {
				return nil, 0, 0, err
			}
			return out.Bytes(), c.Width, c.Height, nil
		case 1: // SetColourMapEntries
			var hdr [5]byte
			if _, err := io.ReadFull(c.conn, hdr[:]); err != nil {
				return nil, 0, 0, err
			}
			cnt := int(binary.BigEndian.Uint16(hdr[3:5]))
			if _, err := io.CopyN(io.Discard, c.conn, int64(cnt)*6); err != nil {
				return nil, 0, 0, err
			}
		case 2: // Bell
		case 3: // ServerCutText
			var hdr [7]byte
			if _, err := io.ReadFull(c.conn, hdr[:]); err != nil {
				return nil, 0, 0, err
			}
			ln := int64(binary.BigEndian.Uint32(hdr[3:7]))
			if _, err := io.CopyN(io.Discard, c.conn, ln); err != nil {
				return nil, 0, 0, err
			}
		default:
			return nil, 0, 0, fmt.Errorf("unexpected rfb server message %d", msgType[0])
		}
	}
}

// SendPointer sends an RFB PointerEvent (msg 5).
func (c *RFBClient) SendPointer(x, y uint16, buttonMask uint8) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	var msg [6]byte
	msg[0] = 5
	msg[1] = buttonMask
	binary.BigEndian.PutUint16(msg[2:4], x)
	binary.BigEndian.PutUint16(msg[4:6], y)
	_, err := c.conn.Write(msg[:])
	return err
}

// Click performs a mouse click at (x, y).
func (c *RFBClient) Click(x, y uint16, button string, double bool) error {
	mask := uint8(1) // left
	switch strings.ToLower(button) {
	case "middle":
		mask = 2
	case "right":
		mask = 4
	}
	count := 1
	if double {
		count = 2
	}
	for i := 0; i < count; i++ {
		if err := c.SendPointer(x, y, mask); err != nil {
			return err
		}
		time.Sleep(25 * time.Millisecond)
		if err := c.SendPointer(x, y, 0); err != nil {
			return err
		}
		if i+1 < count {
			time.Sleep(40 * time.Millisecond)
		}
	}
	return nil
}

// Scroll sends wheel up/down events at (x, y).
func (c *RFBClient) Scroll(x, y uint16, delta int) error {
	mask := uint8(8) // wheel up
	steps := delta
	if delta < 0 {
		mask = 16 // wheel down
		steps = -delta
	}
	if steps == 0 {
		steps = 1
	}
	for i := 0; i < steps; i++ {
		if err := c.SendPointer(x, y, mask); err != nil {
			return err
		}
		if err := c.SendPointer(x, y, 0); err != nil {
			return err
		}
	}
	return nil
}

// SendKey sends an RFB KeyEvent (msg 4).
func (c *RFBClient) SendKey(down bool, keysym uint32) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	var msg [8]byte
	msg[0] = 4
	if down {
		msg[1] = 1
	}
	binary.BigEndian.PutUint32(msg[4:8], keysym)
	_, err := c.conn.Write(msg[:])
	return err
}

// TypeText types a UTF-8/ASCII string as key down/up events.
func (c *RFBClient) TypeText(text string) error {
	for _, r := range text {
		ks, shift := runeToKeysym(r)
		if ks == 0 {
			continue
		}
		if shift {
			if err := c.SendKey(true, 0xffe1); err != nil {
				return err
			}
		}
		if err := c.SendKey(true, ks); err != nil {
			return err
		}
		if err := c.SendKey(false, ks); err != nil {
			return err
		}
		if shift {
			if err := c.SendKey(false, 0xffe1); err != nil {
				return err
			}
		}
	}
	return nil
}

// PressKeyCombo presses a named key or combination like "Return", "Ctrl+c", or "Alt+Tab".
func (c *RFBClient) PressKeyCombo(combo string) error {
	parts := strings.Split(combo, "+")
	if len(parts) == 0 {
		return errors.New("empty key combo")
	}
	syms := make([]uint32, 0, len(parts))
	for _, p := range parts {
		ks := namedKeyToKeysym(strings.TrimSpace(p))
		if ks == 0 {
			return fmt.Errorf("unknown key %q", p)
		}
		syms = append(syms, ks)
	}
	for _, ks := range syms {
		if err := c.SendKey(true, ks); err != nil {
			return err
		}
	}
	for i := len(syms) - 1; i >= 0; i-- {
		if err := c.SendKey(false, syms[i]); err != nil {
			return err
		}
	}
	return nil
}

func namedKeyToKeysym(name string) uint32 {
	switch strings.ToLower(name) {
	case "ctrl", "control":
		return 0xffe3
	case "alt":
		return 0xffe9
	case "shift":
		return 0xffe1
	case "super", "meta", "win":
		return 0xffeb
	case "return", "enter":
		return 0xff0d
	case "tab":
		return 0xff09
	case "esc", "escape":
		return 0xff1b
	case "backspace":
		return 0xff08
	case "delete", "del":
		return 0xffff
	case "space":
		return 0x0020
	case "up":
		return 0xff52
	case "down":
		return 0xff54
	case "left":
		return 0xff51
	case "right":
		return 0xff53
	case "home":
		return 0xff50
	case "end":
		return 0xff57
	case "pageup":
		return 0xff55
	case "pagedown":
		return 0xff56
	case "f1":
		return 0xffbe
	case "f2":
		return 0xffbf
	case "f3":
		return 0xffc0
	case "f4":
		return 0xffc1
	case "f5":
		return 0xffc2
	case "f11":
		return 0xffc8
	case "f12":
		return 0xffc9
	}
	runes := []rune(name)
	if len(runes) == 1 {
		ks, _ := runeToKeysym(runes[0])
		return ks
	}
	return 0
}

func runeToKeysym(r rune) (uint32, bool) {
	if r == '\n' || r == '\r' {
		return 0xff0d, false
	}
	if r == '\t' {
		return 0xff09, false
	}
	if r >= 0x20 && r <= 0x7e {
		shift := (r >= 'A' && r <= 'Z') || strings.ContainsRune(`~!@#$%^&*()_+{}|:"<>?`, r)
		return uint32(r), shift
	}
	return 0, false
}

func readRFBString(r io.Reader) (string, error) {
	var ln uint32
	if err := binary.Read(r, binary.BigEndian, &ln); err != nil {
		return "", err
	}
	if ln > 4096 {
		ln = 4096
	}
	buf := make([]byte, ln)
	if _, err := io.ReadFull(r, buf); err != nil {
		return "", err
	}
	return string(buf), nil
}

// VNC DES auth reverses the bits of each byte in the 8-byte key.
func vncDESEncrypt(challenge []byte, password string) []byte {
	var key [8]byte
	for i := 0; i < 8 && i < len(password); i++ {
		b := password[i]
		var rev byte
		for bit := 0; bit < 8; bit++ {
			if b&(1<<bit) != 0 {
				rev |= 1 << (7 - bit)
			}
		}
		key[i] = rev
	}
	block, err := des.NewCipher(key[:])
	if err != nil {
		return make([]byte, 16)
	}
	out := make([]byte, 16)
	block.Encrypt(out[0:8], challenge[0:8])
	block.Encrypt(out[8:16], challenge[8:16])
	return out
}
