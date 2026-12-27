//go:build linux

package virt

import (
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const realSocket = "/var/run/libvirt/libvirt-sock"

// TestRealUnfinished needs the same as TestReal. The panel is killed at bad moments.
func TestRealUnfinished(t *testing.T) {
	if os.Getenv("YRM_LIBVIRT") == "" {
		t.Skip("needs libvirt")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	run := func(name string, args ...string) {
		t.Helper()
		if out, err := exec.Command(name, args...).CombinedOutput(); err != nil {
			t.Fatalf("%s %v: %v %s", name, args, err, out)
		}
	}
	names := func(folder string) string {
		list, _ := os.ReadDir(folder)
		out := []string{}
		for _, e := range list {
			out = append(out, e.Name())
		}
		return strings.Join(out, " ")
	}
	base, err := os.MkdirTemp("/srv", "real")
	must(err)
	defer os.RemoveAll(base)
	must(os.Chmod(base, 0o755))
	iso, exports := path.Join(base, "iso"), path.Join(base, "exports")
	must(os.Mkdir(iso, 0o755))
	must(os.WriteFile(path.Join(iso, "x.iso"), make([]byte, 1<<20), 0o644))
	start := func() *Host { return New(realSocket, iso, exports, func() {}) }
	wait := func(h *Host) Job {
		for h.Job().Running {
			time.Sleep(20 * time.Millisecond)
		}
		return *h.Job()
	}
	// killed runs a panel of its own and kills it once ready says so.
	killed := func(ready func() bool, what ...string) {
		t.Helper()
		cmd := exec.Command(os.Args[0], "-test.run", "TestRealChild")
		cmd.Env = append(os.Environ(), "YRM_CHILD="+strings.Join(append([]string{iso, exports}, what...), "|"))
		must(cmd.Start())
		for range 500 {
			if ready() {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if !ready() {
			t.Error(what, "did not get that far")
		}
		must(cmd.Process.Kill())
		_ = cmd.Wait()
	}
	larger := func(pattern string, size int64) func() bool {
		return func() bool {
			list, _ := filepath.Glob(pattern)
			for _, f := range list {
				if info, err := os.Stat(f); err == nil && info.Size() > size {
					return true
				}
			}
			return false
		}
	}

	h := start()
	id, err := h.Create(Spec{Name: "cut", ISO: "x.iso", CPUs: 1, Memory: minMemory, Disks: []Disk{{Size: gb}}})
	must(err)
	defer func() { _ = h.Do(id, "off"); d, _ := h.Disks(id); _ = h.Delete(id, paths(d)) }()
	must(h.Do(id, "off"))
	first, second := path.Join(imagesDir, "cut.qcow2"), path.Join(imagesDir, "cut-2.qcow2")
	run("qemu-io", "-c", "write -P 1 0 600M", first)
	must(h.Export(id))
	file := wait(h).File

	// In the middle of an export
	killed(larger(exports+"/*.part", 64<<20), "export", id)
	h = start()
	if j := h.Job(); j == nil || j.Kind != "export" || j.Error == "" || names(exports) != jobRecord+" "+file {
		t.Errorf("%+v, %s", j, names(exports))
	}
	h.Prepare()
	if names(exports) != file {
		t.Error("left behind:", names(exports))
	}

	// In the middle of an import: the name is free again
	was := names(imagesDir)
	killed(func() bool {
		out, _ := exec.Command("du", "-m", path.Join(imagesDir, "again.qcow2")).Output()
		return len(out) > 3 && !strings.HasPrefix(string(out), "0")
	}, "import", file)
	if names(imagesDir) == was {
		t.Error("nothing was left to clean up")
	}
	h = start()
	h.Prepare()
	if j := h.Job(); j == nil || j.Kind != "import" || j.Error == "" || names(imagesDir) != was || names(exports) != file {
		t.Errorf("%+v, %s, %s", j, names(imagesDir), names(exports))
	}
	must(h.Import(file, "again"))
	if j := wait(h); j.Error != "" {
		t.Error(j.Error)
	}

	// Right after the end of an import: everything stays
	h.recordJob(Job{Kind: "import", Name: "again", files: []string{path.Join(imagesDir, "again.qcow2")}})
	h = start()
	h.Prepare()
	if h.Job() != nil || names(imagesDir) != "again.qcow2 "+was || names(exports) != file {
		t.Errorf("%+v, %s, %s", h.Job(), names(imagesDir), names(exports))
	}
	list, err := h.List()
	must(err)
	for _, vm := range list {
		if vm.Name == "again" {
			d, _ := h.Disks(vm.ID)
			must(h.Delete(vm.ID, paths(d)))
		}
	}

	// While going back to a snapshot, which takes a while: the later disk stays
	must(h.CreateSnapshot(id, "one disk"))
	config := func() Config { t.Helper(); c, err := h.Config(id); must(err); return c }
	c := config()
	c.Disks = append(c.Disks, Disk{Size: gb})
	must(h.Edit(id, c))
	run("qemu-io", "-c", "write -P 7 0 64k", second)
	const tool, moved, busy = "/usr/bin/qemu-img", "/usr/bin/qemu-img.real", "/tmp/yrm-restoring"
	must(os.Rename(tool, moved))
	defer func() { _ = os.Rename(moved, tool); _ = os.Remove(busy) }()
	must(os.WriteFile(tool, []byte("#!/bin/sh\ncase \"$*\" in *'snapshot -a'*) touch "+busy+"; sleep 3;; esac\nexec "+moved+" \"$@\"\n"), 0o755))
	killed(func() bool { _, err := os.Stat(busy); return err == nil }, "restore", id)
	h = start()
	h.Prepare()
	if got := paths(config().Disks); strings.Join(got, " ") != first+" "+second || names(exports) != file {
		t.Error(got, names(exports))
	}
	if exec.Command("qemu-io", "-c", "read -P 7 0 64k", second).Run() != nil {
		t.Error("the later disk was changed")
	}
	must(h.Do(id, "start"))
	must(h.Do(id, "off"))

	// Its network is gone: nothing changes
	l, err := h.connect()
	must(err)
	n, err := l.NetworkDefineXML("<network><name>gone</name></network>")
	must(err)
	c = config()
	to := "network:gone"
	c.Network = &to
	must(h.Edit(id, c))
	_ = l.NetworkDestroy(n)
	must(l.NetworkUndefine(n))
	c = config()
	c.Autostart, c.CPUs, c.Delete, c.Disks = true, 2, []string{second}, c.Disks[:1]
	c.Disks[0].Size = 2 * gb
	if err := h.Edit(id, c); err == nil || !strings.Contains(err.Error(), "gone no longer exists") {
		t.Error(err)
	}
	if now := config(); now.CPUs != 1 || len(now.Disks) != 2 || now.Disks[0].Size != gb {
		t.Errorf("changed: %+v", now)
	}

	// One disk cannot become larger: the other one is deleted all the same
	none := ""
	c.Autostart, c.Network = false, &none
	run("chattr", "+i", first)
	err = h.Edit(id, c)
	run("chattr", "-i", first)
	if err == nil || !strings.Contains(err.Error(), "the size of "+first) {
		t.Error(err)
	}
	if now := config(); now.CPUs != 2 || len(now.Disks) != 1 || names(imagesDir) != "cut.qcow2" {
		t.Errorf("%+v, %s", now, names(imagesDir))
	}
}

// TestRealChild is the panel that gets killed.
func TestRealChild(t *testing.T) {
	args := strings.Split(os.Getenv("YRM_CHILD"), "|")
	if len(args) != 4 {
		t.Skip()
	}
	h := New(realSocket, args[0], args[1], func() {})
	switch args[2] {
	case "export":
		_ = h.Export(args[3])
	case "import":
		_ = h.Import(args[3], "again")
	case "restore":
		_ = h.RestoreSnapshot(args[3], "one disk")
	}
	time.Sleep(20 * time.Second)
}
