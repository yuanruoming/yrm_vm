package virt

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestRecall(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "exports")
	names := func() []string {
		out := []string{}
		list, _ := os.ReadDir(folder)
		for _, e := range list {
			out = append(out, e.Name())
		}
		return out
	}
	start := func() *Host { return New("nowhere", "", folder, func() {}) }

	// Nothing there: not even the folder is made
	if h := start(); h.Job() != nil || h.settle() != nil {
		t.Error("something was left")
	}
	if _, err := os.Stat(folder); err == nil {
		t.Error("the folder was created")
	}

	// An export was cut off
	h := start()
	h.recordJob(Job{ID: 4, Kind: "export", Name: "a", File: "a_2026-01-02.tar"})
	for _, f := range []string{"a_2026-01-02.tar", "a_2026-01-02-2.tar.part", "a_2026-01-02.tar.part", "mine.tar.part", "b.txt"} {
		if err := os.WriteFile(filepath.Join(folder, f), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	h = start()
	if j := h.Job(); j == nil || j.ID != 4 || j.Running || j.Error == "" || j.Stopped == 0 {
		t.Errorf("%+v", j)
	}
	done, err := h.change("x") // needs no libvirt
	if err != nil {
		t.Fatal(err)
	}
	if !h.Changing() {
		t.Error("not changing")
	}
	done()
	if want := []string{"a_2026-01-02.tar", "b.txt", "mine.tar.part"}; h.Changing() || !slices.Equal(names(), want) {
		t.Error(names())
	}
	if h.Job() == nil || start().Job() != nil {
		t.Error("it is not told once")
	}

	// An import and a restore stay until libvirt can be reached
	h.recordJob(Job{ID: 1, Kind: "import", files: []string{"/x/a.qcow2"}})
	h = start()
	if _, err := h.change(""); err == nil || len(h.cut.Files) != 1 {
		t.Error("not settled, but goes on")
	}
	h.dropRecord(jobRecord)
	h.record(restoreRecord, restoring{VM: "00000000000000000000000000000000", Before: "<domain/>"})
	h = start()
	if _, err := h.change("00000000000000000000000000000000"); err == nil {
		t.Error("changes a virtual machine that is not put back")
	}
	if done, err := h.change("other"); err != nil {
		t.Error("holds up another one:", err)
	} else {
		done()
	}
	if start().restore == nil {
		t.Error("forgotten")
	}

	// A broken record is not in the way
	_ = os.WriteFile(filepath.Join(folder, jobRecord), []byte("{"), 0o600)
	h.dropRecord(restoreRecord)
	if h := start(); h.Job() != nil || h.settle() != nil {
		t.Error("broken record")
	}
}
