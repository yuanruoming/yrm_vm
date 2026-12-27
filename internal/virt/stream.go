package virt

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"time"

	"github.com/digitalocean/go-libvirt"
	"github.com/digitalocean/go-libvirt/socket"
)

// stream is a connection to libvirt that only moves the content of disks. go-libvirt can do
// that as well, but never confirms the end of a download: libvirt keeps the file open each
// time, and go-libvirt locks up when something else arrives at that moment.
type stream struct {
	s       *socket.Socket
	packets chan packet
	early   []packet // content that arrived before the reply to the call that asked for it
	quit    chan struct{}
	serial  int32
}

type packet struct {
	kind   uint32 // socket.Reply or socket.Stream
	serial int32
	status uint32
	data   []byte
}

// From the protocol of libvirt, which does not change these.
const (
	remoteProgram = 0x20008086

	procConnectOpen  = 1
	procConnectClose = 2
	procAuthList     = 66
	procAuthPolkit   = 70
	procVolUpload    = 208
	procVolDownload  = 209

	authPolkit = 2
)

const (
	streamPatience = 2 * time.Minute // without any answer
	streamPacket   = 1 << 20
)

// Route takes what arrives.
func (s *stream) Route(h *socket.Header, data []byte) {
	if h.Program != remoteProgram || (h.Type != socket.Reply && h.Type != socket.Stream) {
		return
	}
	select {
	case s.packets <- packet{h.Type, h.Serial, h.Status, data}:
	case <-s.quit:
	}
}

func openStream(dialer socket.Dialer) (*stream, error) {
	s := &stream{packets: make(chan packet, 16), quit: make(chan struct{})}
	s.s = socket.New(dialer, s)
	if err := s.s.Connect(); err != nil {
		return nil, err
	}
	if err := s.sayHello(); err != nil {
		s.close()
		return nil, err
	}
	return s, nil
}

func (s *stream) sayHello() error {
	types, err := s.call(procAuthList, nil)
	if err != nil {
		return err
	}
	for at := 4; at+4 <= len(types); at += 4 {
		if binary.BigEndian.Uint32(types[at:]) == authPolkit {
			if _, err := s.call(procAuthPolkit, nil); err != nil {
				return err
			}
			break
		}
	}
	var args bytes.Buffer
	putInt(&args, 1) // there is a name
	putString(&args, string(libvirt.QEMUSystem))
	putInt(&args, 0)
	_, err = s.call(procConnectOpen, args.Bytes())
	return err
}

func (s *stream) close() {
	if !s.gone() {
		_, _ = s.call(procConnectClose, nil)
	}
	close(s.quit)
	_ = s.s.Disconnect()
}

func (s *stream) gone() bool {
	select {
	case <-s.s.Disconnected():
		return true
	default:
		return false
	}
}

func putInt(b *bytes.Buffer, n uint32) { _ = binary.Write(b, binary.BigEndian, n) }

func putString(b *bytes.Buffer, s string) {
	putInt(b, uint32(len(s)))
	b.WriteString(s)
	b.Write(make([]byte, (4-len(s)%4)%4))
}

// next waits for the next packet of the current call. When the host is busy, libvirt can send
// the first content before the reply.
func (s *stream) next(kind uint32) (packet, error) {
	if kind == socket.Stream && len(s.early) > 0 {
		p := s.early[0]
		s.early = s.early[1:]
		return p, nil
	}
	timeout := time.NewTimer(streamPatience)
	defer timeout.Stop()
	for {
		select {
		case p := <-s.packets:
			if p.serial != s.serial {
				continue // late, of an earlier call
			}
			if p.status == socket.StatusError {
				return p, remoteError(p.data)
			}
			if p.kind != kind {
				s.early = append(s.early, p)
				continue
			}
			return p, nil
		case <-s.s.Disconnected():
			return packet{}, errors.New("the connection to libvirt was lost")
		case <-timeout.C:
			return packet{}, errors.New("libvirt does not answer")
		}
	}
}

func (s *stream) call(proc uint32, args []byte) ([]byte, error) {
	s.serial++
	s.early = nil
	if err := s.s.SendPacket(s.serial, proc, remoteProgram, args, socket.Call, socket.StatusOK); err != nil {
		return nil, err
	}
	p, err := s.next(socket.Reply)
	return p.data, err
}

func (s *stream) start(proc uint32, vol libvirt.StorageVol, at, n int64) error {
	var args bytes.Buffer
	for _, part := range []string{vol.Pool, vol.Name, vol.Key} {
		putString(&args, part)
	}
	_ = binary.Write(&args, binary.BigEndian, []uint64{uint64(at), uint64(n)})
	putInt(&args, 0)
	_, err := s.call(proc, args.Bytes())
	return err
}

// finish tells libvirt that everything has been sent or received, and waits until it agrees.
func (s *stream) finish(proc uint32) error {
	if err := s.s.SendPacket(s.serial, proc, remoteProgram, nil, socket.Stream, socket.StatusOK); err != nil {
		return err
	}
	for {
		if p, err := s.next(socket.Stream); err != nil || p.status == socket.StatusOK {
			return err
		}
	}
}

// download fills buf with a part of a disk file.
func (s *stream) download(vol libvirt.StorageVol, at int64, buf []byte) error {
	if err := s.start(procVolDownload, vol, at, int64(len(buf))); err != nil {
		return err
	}
	got := 0
	for {
		p, err := s.next(socket.Stream)
		if err != nil {
			return err
		}
		if len(p.data) == 0 { // the end
			break
		}
		if got+len(p.data) > len(buf) {
			return fmt.Errorf("%s: more than was asked for", vol.Name)
		}
		got += copy(buf[got:], p.data)
	}
	if err := s.finish(procVolDownload); err != nil {
		return err
	}
	if got != len(buf) {
		return fmt.Errorf("%s: got %d of %d bytes", vol.Name, got, len(buf))
	}
	return nil
}

// upload writes a part of a disk file.
func (s *stream) upload(vol libvirt.StorageVol, at int64, data []byte) error {
	if err := s.start(procVolUpload, vol, at, int64(len(data))); err != nil {
		return err
	}
	for len(data) > 0 {
		n := min(len(data), streamPacket)
		if err := s.s.SendPacket(s.serial, procVolUpload, remoteProgram, data[:n], socket.Stream, socket.StatusContinue); err != nil {
			return err
		}
		data = data[n:]
	}
	return s.finish(procVolUpload)
}

// remoteError reads the text of an error: code, domain, then the message if there is one.
func remoteError(data []byte) error {
	if len(data) >= 16 && binary.BigEndian.Uint32(data[8:]) == 1 {
		if n := int(binary.BigEndian.Uint32(data[12:])); n <= len(data)-16 {
			return errors.New(string(data[16 : 16+n]))
		}
	}
	return errors.New("libvirt reported an error")
}
