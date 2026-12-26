//go:build linux

package virt

import (
	"bytes"
	"crypto/rand"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"
)

// TestRealStream needs the same as TestReal. libvirt must not keep anything open.
func TestRealStream(t *testing.T) {
	if os.Getenv("YRM_LIBVIRT") == "" {
		t.Skip("needs libvirt")
	}
	open := func() int {
		pid, err := os.ReadFile("/run/libvirtd.pid")
		if err != nil {
			t.Fatal(err)
		}
		list, _ := os.ReadDir("/proc/" + strings.TrimSpace(string(pid)) + "/fd")
		return len(list)
	}
	h := New("/var/run/libvirt/libvirt-sock", "", "", func() {})
	l, err := h.connect()
	if err != nil {
		t.Fatal(err)
	}
	pool, err := h.pool(l, imagesDir, "default")
	if err != nil {
		t.Fatal(err)
	}
	vol, err := l.StorageVolCreateXML(pool, fmt.Sprintf(`<volume><name>stream</name><capacity>%d</capacity><allocation>0</allocation><target><format type='raw'/></target></volume>`, 64<<20), 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.StorageVolDelete(vol, 0) }()
	s, err := openStream(h.dialer())
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	before := open()
	data, got := make([]byte, 700_001), make([]byte, 700_001)
	n := 0
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); n++ {
		_, _ = rand.Read(data[:1000])
		at := int64(n%60) << 20
		if err := s.upload(vol, at, data); err != nil {
			t.Fatal(n, err)
		}
		if err := s.download(vol, at, got); err != nil {
			t.Fatal(n, err)
		}
		if !bytes.Equal(data, got) {
			t.Fatal(n, "other content")
		}
	}
	if now := open(); now > before+5 {
		t.Errorf("%d files open before, %d after %d rounds", before, now, n)
	}
	t.Log(n, "rounds")

	// An error does not disturb what comes next
	gone := vol
	gone.Name, gone.Key = "none", "/none"
	if err := s.download(gone, 0, got); err == nil {
		t.Error("read a disk that is not there")
	} else {
		t.Log(err)
	}
	if err := s.download(vol, 63<<20, make([]byte, 5<<20)); err == nil {
		t.Error("read past the end")
	} else {
		t.Log(err)
	}
	if err := s.download(vol, 0, got); err != nil {
		t.Error(err)
	}
}
