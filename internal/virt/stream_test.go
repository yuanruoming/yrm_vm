package virt

import (
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"testing"

	"github.com/digitalocean/go-libvirt"
	"github.com/digitalocean/go-libvirt/socket"
)

type pipeDialer struct{ conn net.Conn }

func (d pipeDialer) Dial() (net.Conn, error) { return d.conn, nil }

// The reply to a download may come before, between or after the content.
func TestDownloadOrder(t *testing.T) {
	type sent struct {
		kind, status uint32
		data         string
	}
	reply, end := sent{socket.Reply, socket.StatusOK, ""}, sent{socket.Stream, socket.StatusContinue, ""}
	one, two := sent{socket.Stream, socket.StatusContinue, "one "}, sent{socket.Stream, socket.StatusContinue, "two."}
	orders := [][]sent{{reply, one, two, end}, {one, reply, two, end}, {one, two, reply, end}, {one, two, end, reply}}

	here, there := net.Pipe()
	go func() {
		defer there.Close()
		downloads := 0
		for {
			head := make([]byte, 28) // length, program, version, procedure, type, serial, status
			if _, err := io.ReadFull(there, head); err != nil {
				return
			}
			_, _ = io.CopyN(io.Discard, there, int64(binary.BigEndian.Uint32(head))-28)
			answer := []sent{reply}
			if binary.BigEndian.Uint32(head[16:]) == socket.Stream { // the client agrees to the end
				answer = []sent{{socket.Stream, socket.StatusOK, ""}}
			} else if binary.BigEndian.Uint32(head[12:]) == procVolDownload {
				answer = orders[downloads%len(orders)]
				downloads++
			}
			for _, a := range answer {
				var b bytes.Buffer
				putInt(&b, uint32(28+len(a.data)))
				b.Write(head[4:16])
				putInt(&b, a.kind)
				b.Write(head[20:24])
				putInt(&b, a.status)
				b.WriteString(a.data)
				if _, err := there.Write(b.Bytes()); err != nil {
					return
				}
			}
		}
	}()
	s, err := openStream(pipeDialer{here})
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	for i := range 2 * len(orders) {
		got := make([]byte, 8)
		if err := s.download(libvirt.StorageVol{Name: "a"}, 0, got); err != nil || string(got) != "one two." {
			t.Errorf("%d: %q %v", i, got, err)
		}
	}
}
