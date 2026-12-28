package virt

import (
	"testing"
	"time"

	"github.com/digitalocean/go-libvirt"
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

func TestMeasure(t *testing.T) {
	h := New("", "", "", func() {})
	t0 := time.Now()
	sec := uint64(time.Second)
	for i, c := range []struct {
		after time.Duration
		now   counters
		on    bool
		want  rates
	}{
		{0, counters{cpu: 10 * sec, rx: 1000, tx: 500}, true, rates{}}, // nothing to compare with
		{2 * time.Second, counters{cpu: 12 * sec, rx: 5000, tx: 500}, true, rates{50, 2000, 0}},
		{2500 * time.Millisecond, counters{cpu: 12 * sec, rx: 5000, tx: 500}, true, rates{50, 2000, 0}},
		{4 * time.Second, counters{cpu: 30 * sec, rx: 5000, tx: 2500}, true, rates{100, 0, 1000}},
		{6 * time.Second, counters{cpu: 1 * sec}, true, rates{}}, // started again
		{7 * time.Second, counters{}, false, rates{}},
	} {
		if got := h.measure("a", c.on, 2, c.now, t0.Add(c.after)); got != c.want {
			t.Errorf("step %d: %v, want %v", i, got, c.want)
		}
	}
	if len(h.last) != 0 {
		t.Error("a stopped machine is still measured")
	}
}

func TestReadStats(t *testing.T) {
	num := func(field string, v uint64) libvirt.TypedParam {
		return libvirt.TypedParam{Field: field, Value: *libvirt.NewTypedParamValueUllong(v)}
	}
	text := func(field, v string) libvirt.TypedParam {
		return libvirt.TypedParam{Field: field, Value: *libvirt.NewTypedParamValueString(v)}
	}
	state := func(state libvirt.DomainState, reason libvirt.DomainPausedReason) []libvirt.TypedParam {
		return []libvirt.TypedParam{
			{Field: "state.state", Value: *libvirt.NewTypedParamValueInt(int32(state))},
			{Field: "state.reason", Value: *libvirt.NewTypedParamValueInt(int32(reason))},
		}
	}
	if !readStats(state(libvirt.DomainPaused, libvirt.DomainPausedIoerror)).diskFull {
		t.Error("a full disk is not noticed")
	}
	if readStats(state(libvirt.DomainPaused, libvirt.DomainPausedUser)).diskFull || readStats(state(libvirt.DomainRunning, 5)).diskFull {
		t.Error("the disk is not full")
	}
	got := readStats([]libvirt.TypedParam{
		num("balloon.available", 1000), num("balloon.usable", 600), num("balloon.unused", 100),
		num("net.0.rx.bytes", 7), num("net.0.tx.bytes", 3), num("net.1.rx.bytes", 1),
		text("block.0.path", "/d/a.qcow2"), num("block.0.physical", 5), num("block.0.allocation", 0), num("block.0.capacity", 50),
		text("block.1.path", "/iso/x.ISO"), num("block.1.physical", 9), num("block.1.capacity", 9),
	})
	want := usage{counters: counters{rx: 8, tx: 3}, memoryUsed: 400 << 10, disk: 50, diskUsed: 5}
	if got != want {
		t.Errorf("%+v, want %+v", got, want)
	}
}

func TestBadID(t *testing.T) {
	h := New("/nowhere", "", "", func() {})
	for _, id := range []string{"", "zz", "abcd", "../../etc"} {
		if err := h.Do(id, "start"); err != ErrNotFound {
			t.Errorf("%q: %v", id, err)
		}
	}
}
