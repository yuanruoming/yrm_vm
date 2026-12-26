package virt

import (
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"
)

const vmXML = `<domain type='kvm'><name>old</name><uuid>1-2</uuid><metadata><x:os xmlns:x="http://x"><kernel/></x:os></metadata>
<devices><emulator>/tmp/evil</emulator><disk type='file' device='disk'><driver name='qemu' type='qcow2'/><source file='/i/old.qcow2'/><target dev='vda'/></disk>
<disk type='file' device='cdrom'><driver type='raw'/><source file='/iso/a.iso'/><target dev='sda'/></disk>
<interface type='network'><mac address='52:54:00:AA:00:01'/><source network='default'/></interface><channel type='unix'><target name='x'/></channel></devices></domain>`

func TestCheckPortable(t *testing.T) {
	if err := checkPortable(vmXML); err != nil {
		t.Fatal(err)
	}
	for _, x := range [][2]string{
		{"<devices>", "<os><nvram>/x</nvram></os><devices>"},
		{"<devices>", "<devices><tpm/>"},
		{"<devices>", "<devices><hostdev/>"},
		{"<devices>", "<devices><filesystem><source dir='/'/></filesystem>"},
		{"<devices>", "<devices><serial type='file'><source path='/etc/passwd'/></serial>"},
		{"<devices>", "<os><kernel>/x</kernel></os><devices>"},
		{"<devices>", "<q:commandline xmlns:q='http://libvirt.org/schemas/domain/qemu/1.0'/><devices>"},
		{"<devices>", "<devices><disk type='block' device='disk'><driver type='qcow2'/><source dev='/dev/sda'/><target dev='vdb'/></disk>"},
		{"type='qcow2'", "type='raw'"},
		{"<target dev='vda'/>", "<backingStore type='file'><source file='/x'/></backingStore><target dev='vda'/>"},
	} {
		if err := checkPortable(strings.Replace(vmXML, x[0], x[1], 1)); err == nil {
			t.Error("accepted", x[1])
		}
	}
}

func TestIdentity(t *testing.T) {
	id := identity{name: "a&b", uuid: "9-9", files: map[string]string{"/i/old.qcow2": "/i/new.qcow2"}, macs: map[string]string{"52:54:00:aa:00:01": "52:54:00:00:00:02"}}
	snap := "<domainsnapshot><name>one</name>" + vmXML + "</domainsnapshot>"
	got, err := id.applySnapshot(snap)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<name>one</name>", "<name>a&amp;b</name>", "<uuid>9-9</uuid>", "'/i/new.qcow2'", "52:54:00:00:00:02"} {
		if !strings.Contains(got, want) {
			t.Error("no", want)
		}
	}
	for _, not := range []string{"old", "evil", "a.iso", "AA:00:01"} {
		if strings.Contains(got, not) {
			t.Errorf("still has %s: %s", not, got)
		}
	}
	if _, err := (identity{}).apply(vmXML); err == nil {
		t.Error("a disk is missing")
	}
}

func TestInOrder(t *testing.T) {
	snap := func(name, parent string) ManifestSnapshot {
		if parent != "" {
			parent = "<parent>\n <name>" + parent + "</name></parent>"
		}
		return ManifestSnapshot{XML: "<domainsnapshot><name>" + name + "</name>" + parent + "</domainsnapshot>"}
	}
	got, err := inOrder([]ManifestSnapshot{snap("c", "b &amp; 1"), snap("b &amp; 1", "a"), snap("a", ""), snap("d", "a")})
	if err != nil || len(got) != 4 || !strings.Contains(got[0].XML, "<name>a<") || !strings.Contains(got[3].XML, "<name>c<") {
		t.Error(got, err)
	}
	if _, err := inOrder([]ManifestSnapshot{snap("a", "gone")}); err == nil {
		t.Error("the parent is missing")
	}
}

func TestCheckQcow2(t *testing.T) {
	head := func(change func([]byte)) []byte {
		b := make([]byte, qcow2Header)
		copy(b, "QFI\xfb\x00\x00\x00\x03")
		change(b)
		return b
	}
	if err := checkQcow2(head(func([]byte) {})); err != nil {
		t.Error(err)
	}
	for name, b := range map[string][]byte{
		"empty": nil, "raw": make([]byte, qcow2Header), "short": head(func([]byte) {})[:75],
		"backing file": head(func(b []byte) { b[15] = 1 }), "data file": head(func(b []byte) { b[79] = 4 }),
	} {
		if checkQcow2(b) == nil {
			t.Error("accepted", name)
		}
	}
}

func TestPlaces(t *testing.T) {
	base := filepath.ToSlash(t.TempDir())
	if !path.IsAbs(base) {
		t.Skip("needs paths as on Linux")
	}
	a, b := path.Join(base, "a"), path.Join(base, "b")
	for _, dir := range []string{a + "/one/two", a + "/.hidden", b} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{a + "/x.tar", a + "/y.txt", b + "/secret.tar"} {
		if err := os.WriteFile(f, []byte("no export"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	_ = os.Symlink(b, a+"/link")
	_ = os.Symlink(b+"/secret.tar", a+"/link.tar")
	h := &Host{drives: []string{a}}
	p, err := h.OpenPlace("")
	if err != nil || p.Path != a || !p.Top || len(p.Folders) != 1 || len(p.Files) != 1 || p.Free == 0 {
		t.Errorf("%+v %v", p, err)
	}
	if made, err := h.MakeFolder(a+"/one", "new"); err != nil || made != a+"/one/new" {
		t.Error(made, err)
	}
	for _, name := range []string{"", ".x", "../x", "a/b", "new"} {
		if _, err := h.MakeFolder(a+"/one", name); err == nil {
			t.Error("made", name)
		}
	}
	for _, dir := range []string{b, a + "/../b", a + "/link", base, "/etc", a + "/none", "x"} {
		if _, err := h.OpenPlace(dir); err == nil {
			t.Error("opened", dir)
		}
	}
	for _, f := range []string{a + "/x.tar", a + "/link.tar", a, b + "/secret.tar"} {
		if _, _, _, err := h.openExport(f); err == nil {
			t.Error("opened", f)
		}
	}
	h.drives = []string{a, b}
	if p, err := h.OpenPlace(""); err != nil || p.Path != "" || len(p.Folders) != 2 {
		t.Errorf("%+v %v", p, err)
	}
	if got := drivesOf([]string{"/", "/etc", "/tmp", "/var/lib", "/var", "/none", "/home"}); strings.Join(got, " ") != "/home /var" {
		t.Error(got)
	}
}
