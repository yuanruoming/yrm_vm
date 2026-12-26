//go:build linux

package virt

import (
	"os"
	"os/exec"
	"path"
	"regexp"
	"strings"
	"testing"

	"github.com/digitalocean/go-libvirt"
)

// TestReal needs root and a libvirt of its own, in a system that is thrown away:
// YRM_LIBVIRT=1 ./virt.test -test.run Real -test.v
func TestReal(t *testing.T) {
	if os.Getenv("YRM_LIBVIRT") == "" {
		t.Skip("needs libvirt")
	}
	run := func(name string, args ...string) string {
		t.Helper()
		out, err := exec.Command(name, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("%s %v: %v %s", name, args, err, out)
		}
		return string(out)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	refused := func(err error, part string) {
		t.Helper()
		if err == nil || !strings.Contains(err.Error(), part) {
			t.Errorf("got %v, want an error with %q", err, part)
		}
	}
	exists := func(file string) bool { _, err := os.Stat(file); return err == nil }

	holds := func(pattern, file string) bool {
		return exec.Command("qemu-io", "-c", "read -P "+pattern+" 0 64k", file).Run() == nil
	}

	base, err := os.MkdirTemp("/srv", "real")
	must(err)
	defer os.RemoveAll(base)
	must(os.Chmod(base, 0o755))
	iso := path.Join(base, "iso")
	must(os.MkdirAll(iso, 0o755))
	must(os.WriteFile(path.Join(iso, "x.iso"), make([]byte, 1<<20), 0o644))
	h := New("/var/run/libvirt/libvirt-sock", iso, "", func() {})

	// A new one with two disks
	id, err := h.Create(Spec{Name: "real", ISO: "x.iso", CPUs: 1, Memory: minMemory, Disks: []Disk{{Size: gb}, {Size: gb}}})
	must(err)
	defer func() { _ = h.Do(id, "off"); d, _ := h.Disks(id); _ = h.Delete(id, paths(d)) }()
	config := func() Config { t.Helper(); c, err := h.Config(id); must(err); return c }
	refused(h.Edit(id, config()), "running")
	must(h.Do(id, "off"))
	first, second := path.Join(imagesDir, "real.qcow2"), path.Join(imagesDir, "real-2.qcow2")
	if got := paths(config().Disks); strings.Join(got, " ") != first+" "+second || !exists(first) || !exists(second) {
		t.Fatal(got)
	}

	// Another network and back, with the same card
	mac := func() string {
		_, d, err := h.find(id)
		must(err)
		l, _ := h.connect()
		desc, err := l.DomainGetXMLDesc(d, libvirt.DomainXMLInactive)
		must(err)
		return regexp.MustCompile(`<mac address='([^']+)'`).FindString(desc)
	}
	connect := func(to string) error { c := config(); c.Network = &to; return h.Edit(id, c) }
	must(connect("bridge:br0"))
	card := mac()
	must(connect("bridge:br1"))
	if got := *config().Network; got != "bridge:br1" || mac() != card || card == "" {
		t.Error(got, mac(), card)
	}
	refused(connect("network:none"), "no longer exists")
	must(connect(""))
	if got := *config().Network; got != "" || mac() != "" {
		t.Error(got, mac())
	}

	// Snapshot of two disks, then a third, and the first becomes larger
	must(h.CreateSnapshot(id, "two disks"))
	c := config()
	c.Disks[0].Size = 2 * gb
	c.Disks = append(c.Disks, Disk{Size: gb})
	must(h.Edit(id, c))
	third := path.Join(imagesDir, "real-3.qcow2")
	c = config()
	if strings.Join(paths(c.Disks), " ") != first+" "+second+" "+third || c.Disks[0].Size != 2*gb {
		t.Fatalf("%+v", c.Disks)
	}
	must(h.Do(id, "start"))
	must(h.Do(id, "off"))
	must(h.CreateSnapshot(id, "three disks"))
	run("qemu-io", "-c", "write -P 7 0 64k", third)

	// Going back keeps the later disk and its content
	must(h.RestoreSnapshot(id, "two disks"))
	c = config()
	if strings.Join(paths(c.Disks), " ") != first+" "+second+" "+third || c.Disks[0].Size != gb {
		t.Fatalf("after going back: %+v", c.Disks)
	}
	if !holds("7", third) {
		t.Error("the later disk was changed")
	}
	must(h.Do(id, "start"))
	must(h.Do(id, "off"))
	must(h.RestoreSnapshot(id, "three disks"))
	if holds("7", third) {
		t.Error("the third disk did not go back")
	}

	// A disk of a snapshot is not deleted, one of no snapshot is
	drop := func(file string) error {
		c := config()
		c.Disks = deleteDisk(c.Disks, file)
		c.Delete = []string{file}
		return h.Edit(id, c)
	}
	refused(drop(third), `part of the snapshot "three disks"`)
	if !exists(third) || len(config().Disks) != 3 {
		t.Fatal("the disk is gone")
	}
	must(h.DeleteSnapshot(id, "three disks"))
	must(drop(third))
	if exists(third) || len(config().Disks) != 2 {
		t.Fatal("the disk is still there")
	}
	refused(drop(first), "first disk")

	// A file is gone: nothing may change
	run("qemu-io", "-c", "write -P 9 0 64k", first)
	must(os.Rename(second, path.Join(base, "away")))
	refused(h.RestoreSnapshot(id, "two disks"), "missing")
	if !holds("9", first) {
		t.Error("the first disk was changed")
	}
	refused(h.CreateSnapshot(id, "new"), "missing")
	if c := config(); !c.Disks[1].Missing || c.Disks[0].Missing {
		t.Errorf("%+v", c.Disks)
	}
	must(h.Edit(id, config())) // the rest can still be changed
	must(os.Rename(path.Join(base, "away"), second))
	must(h.RestoreSnapshot(id, "two disks"))
	if holds("9", first) {
		t.Error("the first disk did not go back")
	}

	// Made by hand elsewhere: shown, never touched
	far := path.Join(base, "far.qcow2")
	run("qemu-img", "create", "-q", "-f", "qcow2", far, "10M")
	l, d, err := h.find(id)
	must(err)
	desc, err := l.DomainGetXMLDesc(d, libvirt.DomainXMLInactive)
	must(err)
	desc, err = addDisk(desc, far)
	must(err)
	_, err = l.DomainDefineXML(desc)
	must(err)
	if c := config(); len(c.Disks) != 3 || !c.Disks[2].Fixed {
		t.Errorf("%+v", c.Disks)
	}
	refused(drop(far), "cannot be deleted")
	must(h.Edit(id, config()))

	disks, err := h.Disks(id)
	must(err)
	if len(disks) != 2 {
		t.Errorf("%+v", disks)
	}
	refused(h.Delete(id, []string{first}), "changed")
	must(h.Delete(id, paths(disks)))
	if exists(first) || exists(second) || !exists(far) {
		t.Error("the wrong files were deleted")
	}
}

func paths(disks []Disk) []string {
	out := []string{}
	for _, d := range disks {
		out = append(out, d.Path)
	}
	return out
}

func deleteDisk(disks []Disk, file string) []Disk {
	out := []Disk{}
	for _, d := range disks {
		if d.Path != file {
			out = append(out, d)
		}
	}
	return out
}
