package virt

import (
	"testing"
	"time"
)

func TestFindScreen(t *testing.T) {
	for _, c := range []struct{ graphics, want string }{
		{`<graphics type='vnc' socket='/a/vnc.sock'><listen type='socket' socket='/a/vnc.sock'/></graphics>`, "unix /a/vnc.sock"},
		{`<graphics type='vnc'><listen type='socket' socket='/b/vnc.sock'/></graphics>`, "unix /b/vnc.sock"},
		{`<graphics type='vnc' port='5901' listen='127.0.0.1'><listen type='address' address='127.0.0.1'/></graphics>`, "tcp 127.0.0.1:5901"},
		{`<graphics type='vnc' port='5900' listen='0.0.0.0'><listen type='address' address='0.0.0.0'/></graphics>`, "tcp 127.0.0.1:5900"},
		{`<graphics type='vnc' port='-1' autoport='yes'/>`, ""},
		{`<graphics type='spice' port='5900'/>`, ""},
	} {
		s, err := findScreen("<domain><devices>" + c.graphics + "</devices></domain>")
		got := s.network + " " + s.address
		if err != nil {
			got = ""
		}
		if got != c.want {
			t.Errorf("%s = %q, want %q", c.graphics, got, c.want)
		}
	}
}

func TestLoad(t *testing.T) {
	h := New("", "", func() {})
	t0 := time.Now()
	sec := uint64(time.Second)
	for i, c := range []struct {
		after time.Duration
		used  uint64
		on    bool
		want  float64
	}{
		{0, 10 * sec, true, 0},                // nothing to compare with
		{2 * time.Second, 12 * sec, true, 50}, // 2 of 4 CPU seconds
		{2500 * time.Millisecond, 12 * sec, true, 50},
		{4 * time.Second, 30 * sec, true, 100},
		{6 * time.Second, 1 * sec, true, 0}, // restarted
		{7 * time.Second, 0, false, 0},
	} {
		if got := h.load("a", c.on, 2, c.used, t0.Add(c.after)); got != c.want {
			t.Errorf("step %d: %v, want %v", i, got, c.want)
		}
	}
	if len(h.last) != 0 {
		t.Error("a stopped machine is still measured")
	}
}

func TestBadID(t *testing.T) {
	h := New("/nowhere", "", func() {})
	for _, id := range []string{"", "zz", "abcd", "../../etc"} {
		if err := h.Do(id, "start"); err != ErrNotFound {
			t.Errorf("%q: %v", id, err)
		}
	}
}
