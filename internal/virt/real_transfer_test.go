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

	"github.com/digitalocean/go-libvirt"
)

// TestRealTransfer needs the same as TestReal.
func TestRealTransfer(t *testing.T) {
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
	holds := func(pattern, file string) bool {
		return exec.Command("qemu-io", "-c", "read -P "+pattern+" 0 64k", file).Run() == nil
	}
	images := func() string {
		list, _ := filepath.Glob(imagesDir + "/*")
		return strings.Join(list, " ")
	}

	base, err := os.MkdirTemp("/srv", "real")
	must(err)
	defer os.RemoveAll(base)
	must(os.Chmod(base, 0o755))
	iso, drive, small := path.Join(base, "iso"), path.Join(base, "drive"), path.Join(base, "small")
	for _, dir := range []string{iso, drive, small} {
		must(os.Mkdir(dir, 0o755))
	}
	must(os.WriteFile(path.Join(iso, "x.iso"), make([]byte, 1<<20), 0o644))
	run("mount", "-t", "tmpfs", "-o", "size=60m", "t", small)
	defer func() { _ = exec.Command("umount", small).Run() }()
	h := New("/var/run/libvirt/libvirt-sock", iso, drive, func() {})
	defer h.Close()
	wait := func() Job {
		t.Helper()
		for range 400 {
			if j := h.Job(); !j.Running {
				return *j
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatal("the job hangs")
		return Job{}
	}
	done := func() Job {
		t.Helper()
		j := wait()
		if j.Error != "" || j.Canceled || j.Done != j.Total {
			t.Fatalf("%+v", j)
		}
		return j
	}
	find := func(name string) string {
		t.Helper()
		list, err := h.List()
		must(err)
		for _, vm := range list {
			if vm.Name == name {
				return vm.ID
			}
		}
		return ""
	}
	remove := func(name string) {
		if id := find(name); id != "" {
			_ = h.Do(id, "off")
			d, _ := h.Disks(id)
			if err := h.Delete(id, paths(d)); err != nil {
				t.Error(err)
			}
		}
	}
	defer func() { remove("box"); remove("copy") }()

	// Two disks, two snapshots, each with other content
	id, err := h.Create(Spec{Name: "box", ISO: "x.iso", CPUs: 1, Memory: minMemory, Network: "network:default", Disks: []Disk{{Size: gb}, {Size: 2 * gb}}})
	must(err)
	if err := h.Export(id); err == nil {
		t.Fatal("exported while running")
	}
	must(h.Do(id, "off"))
	first, second := path.Join(imagesDir, "box.qcow2"), path.Join(imagesDir, "box-2.qcow2")
	run("qemu-io", "-c", "write -P 1 0 64k", "-c", "write -P 5 100M 300M", first)
	must(h.CreateSnapshot(id, "one"))
	run("qemu-io", "-c", "write -P 2 0 64k", second)
	must(h.CreateSnapshot(id, "two"))
	run("qemu-io", "-c", "write -P 3 0 64k", first)

	// Out and in again, under the same name
	must(h.Export(id))
	refused(h.Do(id, "start"), "being exported")
	refused(h.Edit(id, Config{}), "being exported")
	refused(h.DeleteSnapshot(id, "one"), "being exported")
	refused(h.Delete(id, []string{first, second}), "being exported")
	refused(h.Export(id), "being exported")
	at := time.Now()
	_, err = h.Options()
	must(err)
	if time.Since(at) > time.Second {
		t.Error("the panel waits for the export")
	}
	file := done().File
	if want := "box_" + time.Now().Format("2006-01-02") + ".tar"; file != want {
		t.Fatal(file, want)
	}
	onDisk := path.Join(drive, file)
	run("tar", "-tf", onDisk)
	if list, err := h.Exports(); err != nil || len(list) != 1 || list[0].Name != file {
		t.Errorf("%+v %v", list, err)
	}
	p, err := h.Inspect(file)
	must(err)
	if p.Name != "box" || p.Snapshots != 2 || len(p.Disks) != 2 || p.Disks[1] != 2*gb || p.Memory != minMemory || p.Need < 300<<20 {
		t.Errorf("%+v", p)
	}
	refused(h.Import(file, "box"), "already is")
	l, d, err := h.find(id)
	must(err)
	before, err := l.DomainGetXMLDesc(d, libvirt.DomainXMLInactive)
	must(err)
	remove("box")
	if images() != "" {
		t.Fatal(images())
	}
	must(h.Import(file, "box"))
	for h.Job().Running { // the pool is read all the time meanwhile
		if _, err := h.Options(); err != nil {
			t.Error("options:", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	done()
	if find("box") != id {
		t.Error("it has another UUID")
	}
	l, d, err = h.find(id)
	must(err)
	after, err := l.DomainGetXMLDesc(d, libvirt.DomainXMLInactive)
	must(err)
	if want := withoutISO(before); after != want {
		t.Errorf("before %s\nafter %s", want, after)
	}
	if !holds("3", first) || !holds("2", second) {
		t.Error("other content")
	}
	run("qemu-img", "check", first)
	must(h.Do(id, "start"))
	must(h.Do(id, "off"))

	// Its snapshots work: back, new and delete
	must(h.RestoreSnapshot(id, "one"))
	if !holds("1", first) || !holds("0", second) {
		t.Error("the first snapshot has other content")
	}
	must(h.RestoreSnapshot(id, "two"))
	if !holds("1", first) || !holds("2", second) {
		t.Error("the second snapshot has other content")
	}
	must(h.CreateSnapshot(id, "three"))
	must(h.DeleteSnapshot(id, "one"))
	must(h.RestoreSnapshot(id, "three"))

	// A copy next to it gets its own UUID and MAC address, also after going back
	must(h.Import(file, "copy"))
	done()
	other := find("copy")
	mac := func(id string) string {
		l, d, err := h.find(id)
		must(err)
		desc, err := l.DomainGetXMLDesc(d, libvirt.DomainXMLInactive)
		must(err)
		return macAddress.FindString(desc)
	}
	fresh := mac(other)
	if other == id || other == "" || fresh == mac(id) {
		t.Error(other, fresh)
	}
	must(h.RestoreSnapshot(other, "one"))
	if mac(other) != fresh || !holds("1", path.Join(imagesDir, "copy.qcow2")) || !holds("2", second) {
		t.Error("the copy is mixed up with the first one")
	}
	must(h.Do(id, "start"))
	must(h.Do(other, "start"))
	remove("copy")
	must(h.Do(id, "off"))

	// Canceled, at both ends
	was := images()
	must(h.Export(id))
	time.Sleep(60 * time.Millisecond)
	must(h.Cancel(h.Job().ID))
	if j := wait(); !j.Canceled {
		t.Errorf("%+v", j)
	}
	must(h.Import(file, "copy"))
	time.Sleep(60 * time.Millisecond)
	must(h.Cancel(h.Job().ID))
	if j := wait(); !j.Canceled || find("copy") != "" || images() != was {
		t.Errorf("%+v %s", j, images())
	}
	refused(h.Cancel(h.Job().ID), "no longer")

	// Too small, and full while writing
	h.exports = small
	refused(h.Export(id), "are free")
	h.exports = drive
	run("mount", "-t", "tmpfs", "-o", "size=1200m", "t", imagesDir) // the export fits, but not with 1 GB to spare
	p, err = h.Inspect(file)
	if err != nil || p.Fits || p.Need > p.Free {
		t.Errorf("%+v %v", p, err)
	}
	refused(h.Import(file, "copy"), "are free")
	run("umount", imagesDir)
	if p, err = h.Inspect(file); err != nil || !p.Fits {
		t.Errorf("%+v %v", p, err)
	}
	if _, err := l.StorageVolLookupByPath(path.Join(imagesDir, "gone.qcow2")); !noVolume(err) {
		t.Errorf("not recognized: %v", err)
	}
	out, err := os.Create(path.Join(small, "full"))
	must(err)
	m, vols, err := h.manifest(l, d)
	must(err)
	must(h.begin(Job{Kind: "export", Name: "full", Total: m.length()}, func(w *work) error { return w.export(out, m, vols, d) }))
	if j := wait(); !strings.Contains(j.Error, "no space") {
		t.Errorf("%+v", j)
	}
	_ = out.Close()

	// Started by someone else, or changed, meanwhile
	must(h.Export(id))
	must(l.DomainCreate(d))
	if j := wait(); !strings.Contains(j.Error, "started meanwhile") {
		t.Errorf("%+v", j)
	}
	must(h.Do(id, "off"))
	must(h.Export(id))
	run("qemu-io", "-c", "write -P 8 1M 64k", second)
	if j := wait(); !strings.Contains(j.Error, "changed meanwhile") {
		t.Errorf("%+v", j)
	}
	if list, _ := os.ReadDir(drive); len(list) != 1 {
		t.Error("left behind", list)
	}

	// Damaged files leave nothing behind
	for name, do := range map[string]string{
		"cut":     "head -c 200M $1 > $2",
		"end":     "head -c -20K $1 > $2",
		"flipped": "cp $1 $2; printf X | dd of=$2 bs=1 seek=150000000 conv=notrunc 2>/dev/null",
		"other":   "echo hello > $2",
	} {
		bad := path.Join(drive, "bad.tar")
		run("sh", "-c", do, "sh", onDisk, bad)
		err := h.Import("bad.tar", "copy")
		if err == nil {
			if j := wait(); j.Error == "" {
				t.Error("imported", name)
			} else {
				err = Invalid(j.Error)
			}
		}
		t.Log(name, err)
		if find("copy") != "" || images() != was {
			t.Error(name, "left behind:", images())
		}
		must(os.Remove(bad))
	}

	// The panel is stopped in the middle
	must(h.Import(file, "copy"))
	h.Close()
	if j := h.Job(); j.Running || !strings.Contains(j.Error, "restarted") || images() != was {
		t.Errorf("%+v %s", j, images())
	}

	// libvirt is still fine after all this
	run("timeout", "3", "virsh", "list")

	// The second export of a day gets another name
	must(h.Export(id))
	if got := done().File; !strings.HasSuffix(got, "-2.tar") {
		t.Error(got)
	}
}
