package virt

import (
	"io"
	"net"
	"testing"
)

func TestGrab(t *testing.T) {
	client, server := net.Pipe()
	defer client.Close()
	go func() {
		defer server.Close()
		skip := func(n int64) { _, _ = io.CopyN(io.Discard, server, n) }
		send := func(b ...byte) { _, _ = server.Write(b) }
		send([]byte("RFB 003.008\n")...)
		skip(12)
		send(1, 1)
		skip(1)
		send(0, 0, 0, 0)
		skip(1)
		send(append([]byte{0, 4, 0, 2, 15: 0, 23: 2}, "vm"...)...)
		skip(38)
		send(2)                           // bell
		send(3, 0, 0, 0, 0, 0, 0, 1, 'x') // clipboard
		// The left half in red, then the right half in blue.
		send(0, 0, 0, 1, 0, 0, 0, 0, 0, 2, 0, 2, 0, 0, 0, 0)
		send(255, 0, 0, 0, 255, 0, 0, 0, 255, 0, 0, 0, 255, 0, 0, 0)
		send(0, 0, 0, 1, 0, 2, 0, 0, 0, 2, 0, 2, 0, 0, 0, 0)
		send(0, 0, 255, 0, 0, 0, 255, 0, 0, 0, 255, 0, 0, 0, 255, 0)
	}()
	img, err := grab(client)
	if err != nil {
		t.Fatal(err)
	}
	small := shrink(img, 2)
	if small.Rect.Dx() != 2 || small.Rect.Dy() != 1 {
		t.Fatal(small.Rect)
	}
	if got := [8]uint8(small.Pix); got != [8]uint8{255, 0, 0, 255, 0, 0, 255, 255} {
		t.Error(got)
	}
}
