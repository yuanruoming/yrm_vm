//go:build linux

package virt

import (
	"os"
	"os/exec"
	"path"
	"strconv"
	"testing"
	"time"
)

// writer is a boot sector that keeps writing to the disk, 32 KB at a time.
var writer = []byte{
	0x31, 0xc0, // xor ax, ax
	0x8e, 0xd8, // mov ds, ax
	0xbe, 0x19, 0x7c, // mov si, packet
	0xb4, 0x43, // next: mov ah, 43h (extended write)
	0xb0, 0x00, // mov al, 0
	0xcd, 0x13, // int 13h
	0x83, 0x06, 0x21, 0x7c, 0x40, // add word [packet+8], 64
	0x83, 0x16, 0x23, 0x7c, 0x00, // adc word [packet+10], 0
	0xeb, 0xee, // jmp next
	0x10, 0x00, 0x40, 0x00, 0x00, 0x80, 0x00, 0x00, // packet: 64 sectors from 0:8000h
	0x00, 0x08, 0, 0, 0, 0, 0, 0, // to sector 2048
}

// TestRealFull needs the same as TestReal. The host runs out of space.
func TestRealFull(t *testing.T) {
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
	base, err := os.MkdirTemp("/srv", "real")
	must(err)
	defer os.RemoveAll(base)
	must(os.Chmod(base, 0o755))
	must(os.WriteFile(path.Join(base, "x.iso"), make([]byte, 1<<20), 0o644))
	small := path.Join(base, "small")
	must(os.WriteFile(small, nil, 0o600))
	must(os.Truncate(small, 3*gb))
	run("mkfs.ext4", "-q", "-m", "0", small)
	run("mount", "-o", "loop", small, imagesDir)
	defer func() { _ = exec.Command("umount", imagesDir).Run() }()

	h := New(realSocket, base, "", func() {})
	id, err := h.Create(Spec{Name: "full", ISO: "x.iso", CPUs: 1, Memory: minMemory, Disks: []Disk{{Size: gb}}})
	must(err)
	defer func() { _ = h.Do(id, "off"); d, _ := h.Disks(id); _ = h.Delete(id, paths(d)) }()
	is := func(what string, ok func(VM) bool) {
		t.Helper()
		var vm VM
		for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
			list, err := h.List()
			must(err)
			if vm = list[0]; ok(vm) {
				return
			}
		}
		t.Fatalf("not %s: %+v", what, vm)
	}
	full := func(vm VM) bool { return vm.State == Paused && vm.DiskFull }
	writing := func(vm VM) bool { return vm.State == Running && !vm.DiskFull }

	is("running", writing)
	run("virsh", "suspend", "full")
	is("paused by hand", func(vm VM) bool { return vm.State == Paused && !vm.DiskFull })
	must(h.Do(id, "off"))
	is("off", func(vm VM) bool { return vm.State == Off && !vm.DiskFull })

	boot := path.Join(base, "boot")
	must(os.WriteFile(boot, append(append(writer, make([]byte, 510-len(writer))...), 0x55, 0xaa), 0o600))
	run("qemu-io", "-c", "write -s "+boot+" 0 512", path.Join(imagesDir, "full.qcow2"))
	filler := path.Join(imagesDir, "filler")
	folder, err := os.Open(imagesDir)
	must(err)
	run("fallocate", "-l", strconv.FormatInt(freeSpace(folder)-(50<<20), 10), filler)
	must(folder.Close())
	must(h.Do(id, "start"))
	is("stopped by the full disk", full)
	must(h.Do(id, "resume")) // nothing has changed
	time.Sleep(time.Second)
	is("stopped again", full)
	must(os.Remove(filler))
	must(h.Do(id, "resume"))
	is("going on", writing)
	must(h.Do(id, "off"))
}
