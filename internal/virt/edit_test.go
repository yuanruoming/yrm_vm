package virt

import (
	"strings"
	"testing"
)

func TestSetISO(t *testing.T) {
	desc := Spec{Name: "a", CPUs: 1, Memory: gb}.domain("/d/a.qcow2", "/iso/old.iso", true)
	const odd = "/iso/it's & <new>.iso"
	changed, err := setISO(desc, odd)
	if err != nil || isoPath(changed) != odd {
		t.Fatalf("%q %v", isoPath(changed), err)
	}
	if !strings.Contains(changed, "/d/a.qcow2") || strings.Contains(changed, "old.iso") {
		t.Error("the wrong disk was changed")
	}
	empty, _ := setISO(changed, "")
	if isoPath(empty) != "" || !strings.Contains(empty, "device='cdrom'") {
		t.Error("the drive is not empty:", empty)
	}
	if again, _ := setISO(empty, "/iso/b.iso"); isoPath(again) != "/iso/b.iso" {
		t.Error("nothing can be put back")
	}
	none := "<domain><devices><disk type='file' device='disk'><target dev='sda' bus='sata'/></disk></devices></domain>"
	if added, err := setISO(none, "/iso/b.iso"); err != nil || isoPath(added) != "/iso/b.iso" || !strings.Contains(added, "dev='sdb'") {
		t.Error("no drive was added:", added, err)
	}
}

func TestISOFirst(t *testing.T) {
	desc := isoFirst("<domain><os><boot dev='hd'/></os><devices>" +
		"<disk type='file' device='disk'><target dev='vda'/><boot order='1'/></disk>" +
		"<disk type='file' device='cdrom'><target dev='sda'/></disk></devices></domain>")
	want := "<domain><os></os><devices>" +
		"<disk type='file' device='disk'><target dev='vda'/><boot order='2'/></disk>" +
		"<disk type='file' device='cdrom'><target dev='sda'/><boot order='1'/></disk></devices></domain>"
	if desc != want {
		t.Error(desc)
	}
}

func TestSetSize(t *testing.T) {
	got := setSize("<memory unit='KiB'>1</memory><currentMemory unit='KiB'>1</currentMemory><vcpu placement='static' current='1'>2</vcpu>", 3, 2<<20)
	if got != "<memory unit='KiB'>2048</memory><currentMemory unit='KiB'>2048</currentMemory><vcpu placement='static'>3</vcpu>" {
		t.Error(got)
	}
}

func TestConfigCheck(t *testing.T) {
	o := Options{ISOs: []ISO{{Name: "b.iso"}}, CPUs: 4, Memory: 8 * gb, DiskFree: 10 * gb}
	now := Config{CPUs: 1, Memory: gb, Disk: 20 * gb, ISO: "gone.iso"}
	for name, c := range map[string]struct {
		want Config
		ok   bool
	}{
		"unchanged, ISO deleted": {now, true},
		"disk left alone":        {Config{CPUs: 2, Memory: gb, ISO: "b.iso"}, true},
		"no ISO, larger disk":    {Config{CPUs: 1, Memory: gb, Disk: 30 * gb}, true},
		"smaller disk":           {Config{CPUs: 1, Memory: gb, Disk: 19 * gb}, false},
		"disk too large":         {Config{CPUs: 1, Memory: gb, Disk: 31 * gb}, false},
		"other file":             {Config{CPUs: 1, Memory: gb, ISO: "../x.iso"}, false},
		"too many CPUs":          {Config{CPUs: 5, Memory: gb}, false},
	} {
		if err := c.want.check(now, o); (err == nil) != c.ok {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestSetResolution(t *testing.T) {
	for desc, want := range map[string]string{
		"<model type='vga' vram='16384' heads='1' primary='yes'/>": "<model type='vga' vram='16384' heads='1' primary='yes'>" + resolution + "</model>",
		"<model type='vga'><resolution x='800' y='600'/></model>":  "<model type='vga'><resolution x='800' y='600'/></model>",
		"<model type='virtio'/><model type='qxl' ram='65536'/>":    "<model type='virtio'/><model type='qxl' ram='65536'/>",
	} {
		if got := setResolution(desc); got != want {
			t.Errorf("%s = %s", desc, got)
		}
	}
}

func TestNetworksOf(t *testing.T) {
	got, err := networksOf(`<domain><devices><interface type='network'><source network='lan'/></interface><interface type='bridge'><source bridge='br0'/></interface><interface type='network'><source network='default'/></interface><interface type='network'><source network='lan'/></interface></devices></domain>`)
	if err != nil || strings.Join(got, " ") != "lan default" {
		t.Errorf("%v %v", got, err)
	}
}
