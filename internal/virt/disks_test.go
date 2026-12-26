package virt

import (
	"slices"
	"strings"
	"testing"
)

func files(t *testing.T, desc string) string {
	t.Helper()
	list, err := diskFiles(desc)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(list, " ")
}

func TestAddAndRemoveDisk(t *testing.T) {
	desc := Spec{Name: "a", CPUs: 1, Memory: gb}.domain([]string{"/d/a.qcow2"}, "/d/x.iso", true)
	const odd = "/d/it's & <new>.qcow2"
	desc, err := addDisk(desc, odd)
	if err != nil {
		t.Fatal(err)
	}
	if desc, err = addDisk(desc, "/d/c.qcow2"); err != nil || files(t, desc) != "/d/a.qcow2 "+odd+" /d/c.qcow2" {
		t.Fatalf("%v %s", err, desc)
	}
	desc = removeDisk(desc, odd)
	if files(t, desc) != "/d/a.qcow2 /d/c.qcow2" || isoPath(desc) != "/d/x.iso" {
		t.Error("removed the wrong one:", desc)
	}
	// vdb is free again, but the system knows the last one as vdc.
	if desc, _ = addDisk(desc, "/d/d.qcow2"); !strings.Contains(desc, "/d/d.qcow2'/><target dev='vdd'") {
		t.Error("the order changed:", desc)
	}
	if dev, err := nextDev("<target dev='vda'/><target dev='vdz'/>"); dev != "vdb" || err != nil {
		t.Error(dev, err)
	}
}

func TestKeepDisks(t *testing.T) {
	spec := Spec{Name: "a", CPUs: 1, Memory: gb}
	then := spec.domain([]string{"/d/a.qcow2"}, "/d/old.iso", true)
	now := strings.Replace(spec.domain([]string{"/d/a.qcow2", "/d/b.qcow2"}, "/d/new.iso", true),
		"<target dev='vdb' bus='virtio'/>", "<target dev='vdb' bus='virtio'/><address type='pci' slot='0x01'/>", 1)
	got, err := keepDisks(now, then)
	if err != nil || files(t, got) != "/d/a.qcow2 /d/b.qcow2" || isoPath(got) != "/d/old.iso" || strings.Contains(got, "<address") {
		t.Error(err, got)
	}
	if same, _ := keepDisks(then, now); same != now {
		t.Error("changed without a reason")
	}
	clash := spec.domain([]string{"/d/a.qcow2", "/d/c.qcow2"}, "", true)
	if got, _ = keepDisks(now, clash); !strings.Contains(got, "/d/b.qcow2'/><target dev='vdc'") {
		t.Error("two disks have the same name:", got)
	}
}

func TestDiskName(t *testing.T) {
	taken := []string{"a.qcow2", "a-2.qcow2", "a-4.qcow2"}
	if got := diskName("a", func(n string) bool { return slices.Contains(taken, n) }); got != "a-3.qcow2" {
		t.Error(got)
	}
}

func TestCleanFolder(t *testing.T) {
	for in, want := range map[string]string{" /data/vm/ ": "/data/vm", "/data/../data/vm": "/data/vm", "/": "", "/..": "", "vm": "", "": "", "/a\nb": ""} {
		if got, err := cleanFolder(in); got != want || (err == nil) != (want != "") {
			t.Errorf("%q = %q, %v", in, got, err)
		}
	}
}
