package virt

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/jpeg"
	"io"
	"net"
	"time"
)

const (
	pictureWidth = 320
	pictureAge   = 4 * time.Second // younger pictures are used again
	maxSide      = 8192
)

type picture struct {
	at   time.Time
	data []byte
}

// Picture returns a small JPEG of the screen. It reads one frame over VNC: libvirt's own
// screenshot needs a stream, which the client library may never finish.
func (h *Host) Picture(id string) ([]byte, error) {
	h.picMu.Lock()
	defer h.picMu.Unlock()
	if p, ok := h.pictures[id]; ok && time.Since(p.at) < pictureAge {
		return p.data, nil
	}
	conn, err := h.Screen(id)
	if err != nil {
		delete(h.pictures, id)
		return nil, err
	}
	defer conn.Close()
	img, err := grab(conn)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, shrink(img, pictureWidth), &jpeg.Options{Quality: 80}); err != nil {
		return nil, err
	}
	h.pictures[id] = picture{time.Now(), out.Bytes()}
	return out.Bytes(), nil
}

// grab reads one full frame as a VNC client (RFC 6143) next to the one in the page.
func grab(conn net.Conn) (*image.RGBA, error) {
	_ = conn.SetDeadline(time.Now().Add(4 * time.Second))
	read := func(n int) ([]byte, error) {
		b := make([]byte, n)
		_, err := io.ReadFull(conn, b)
		return b, err
	}
	if _, err := read(12); err != nil {
		return nil, err
	}
	if _, err := conn.Write([]byte("RFB 003.008\n")); err != nil {
		return nil, err
	}
	count, err := read(1)
	if err != nil {
		return nil, err
	}
	types, err := read(int(count[0]))
	if err != nil {
		return nil, err
	}
	if !bytes.Contains(types, []byte{1}) {
		return nil, errors.New("the screen has a password")
	}
	if _, err := conn.Write([]byte{1}); err != nil {
		return nil, err
	}
	if result, err := read(4); err != nil || binary.BigEndian.Uint32(result) != 0 {
		return nil, errors.Join(errors.New("the screen refused the connection"), err)
	}
	if _, err := conn.Write([]byte{1}); err != nil { // shared: does not throw the page out
		return nil, err
	}
	init, err := read(24)
	if err != nil {
		return nil, err
	}
	if _, err := io.CopyN(io.Discard, conn, int64(binary.BigEndian.Uint32(init[20:]))); err != nil {
		return nil, err
	}
	w, h := int(binary.BigEndian.Uint16(init)), int(binary.BigEndian.Uint16(init[2:]))
	if w < 1 || h < 1 || w > maxSide || h > maxSide {
		return nil, errors.New("the screen has an unusual size")
	}
	ask := []byte{
		0, 0, 0, 0, 32, 24, 0, 1, 0, 255, 0, 255, 0, 255, 0, 8, 16, 0, 0, 0, // pixels as R G B x
		2, 0, 0, 1, 0, 0, 0, 0, // not compressed
		3, 0, 0, 0, 0, 0, init[0], init[1], init[2], init[3], // everything, once
	}
	if _, err := conn.Write(ask); err != nil {
		return nil, err
	}

	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for missing := w * h; missing > 0; {
		kind, err := read(1)
		if err != nil {
			return nil, err
		}
		switch kind[0] {
		case 0:
			head, err := read(3)
			if err != nil {
				return nil, err
			}
			for range binary.BigEndian.Uint16(head[1:]) {
				r, err := read(12)
				if err != nil {
					return nil, err
				}
				at := func(i int) int { return int(binary.BigEndian.Uint16(r[i:])) }
				x, y, rw, rh := at(0), at(2), at(4), at(6)
				if binary.BigEndian.Uint32(r[8:]) != 0 || x+rw > w || y+rh > h {
					return nil, errors.New("unexpected data from the screen")
				}
				for line := y; line < y+rh; line++ {
					start := img.PixOffset(x, line)
					if _, err := io.ReadFull(conn, img.Pix[start:start+rw*4]); err != nil {
						return nil, err
					}
				}
				missing -= max(rw*rh, 1)
			}
		case 2: // bell
		case 3: // clipboard
			head, err := read(7)
			if err != nil {
				return nil, err
			}
			if _, err := io.CopyN(io.Discard, conn, int64(binary.BigEndian.Uint32(head[3:]))); err != nil {
				return nil, err
			}
		default:
			return nil, errors.New("unexpected data from the screen")
		}
	}
	return img, nil
}

// shrink averages the pixels that fall together.
func shrink(src *image.RGBA, width int) *image.RGBA {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	width = min(width, w)
	height := max(1, h*width/w)
	out := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		y0, y1 := y*h/height, max((y+1)*h/height, y*h/height+1)
		for x := range width {
			x0, x1 := x*w/width, max((x+1)*w/width, x*w/width+1)
			var r, g, b, n int
			for sy := y0; sy < y1; sy++ {
				for i := src.PixOffset(x0, sy); i < src.PixOffset(x0, sy)+(x1-x0)*4; i += 4 {
					r, g, b, n = r+int(src.Pix[i]), g+int(src.Pix[i+1]), b+int(src.Pix[i+2]), n+1
				}
			}
			o := out.PixOffset(x, y)
			out.Pix[o], out.Pix[o+1], out.Pix[o+2], out.Pix[o+3] = uint8(r/n), uint8(g/n), uint8(b/n), 255
		}
	}
	return out
}
