package virt

import (
	"encoding/xml"
	"slices"
	"strings"
	"testing"
)

func TestSpecCheck(t *testing.T) {
	o := Options{ISOs: []ISO{{Name: "debian.iso"}}, Networks: []Network{{ID: "network:default"}}, CPUs: 4, Memory: 8 * gb, Folders: []Folder{{Path: imagesDir, Free: 50 * gb, Available: true}, {Path: "/data/vm", Free: 100 * gb}}}
	good := Spec{Name: "deb-13", ISO: "debian.iso", CPUs: 2, Memory: 2 * gb, Disks: []Disk{{Folder: imagesDir, Size: 20 * gb}}, Network: "network:default"}
	if err := good.check(o); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*Spec){
		"name with a slash": func(s *Spec) { s.Name = "../x" },
		"no name":           func(s *Spec) { s.Name = "" },
		"other file":        func(s *Spec) { s.ISO = "/etc/passwd" },
		"no CPU":            func(s *Spec) { s.CPUs = 0 },
		"too many CPUs":     func(s *Spec) { s.CPUs = 5 },
		"too much memory":   func(s *Spec) { s.Memory = 9 * gb },
		"negative memory":   func(s *Spec) { s.Memory = -1 },
		"no disk":           func(s *Spec) { s.Disks = nil },
		"too large disk":    func(s *Spec) { s.Disks = []Disk{{Folder: imagesDir, Size: 51 * gb}} },
		"too large in all": func(s *Spec) {
			s.Disks = []Disk{{Folder: imagesDir, Size: 30 * gb}, {Folder: imagesDir, Size: 30 * gb}}
		},
		"tiny disk":        func(s *Spec) { s.Disks = []Disk{{Folder: imagesDir, Size: 1}} },
		"unknown folder":   func(s *Spec) { s.Disks = []Disk{{Folder: "/etc", Size: gb}} },
		"unmounted folder": func(s *Spec) { s.Disks = []Disk{{Folder: "/data/vm", Size: gb}} },
		"bad bridge name":  func(s *Spec) { s.Network = "bridge:br0'/>" },
		"unknown network":  func(s *Spec) { s.Network = "network:other" },
	} {
		s := good
		change(&s)
		if s.check(o) == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	for _, network := range []string{"", "bridge:br0"} {
		good.Network = network
		if err := good.check(o); err != nil {
			t.Errorf("network %q: %v", network, err)
		}
	}
}

func TestDomain(t *testing.T) {
	s := Spec{Name: "a", CPUs: 1, Memory: gb, Network: "bridge:br0"}
	desc := s.domain([]string{"/d/a.qcow2", "/e/it's-2.qcow2"}, "/iso/it's <new> & big.iso", true)
	var x struct {
		Type  string `xml:"type,attr"`
		Disks []struct {
			Source struct {
				File string `xml:"file,attr"`
			} `xml:"source"`
		} `xml:"devices>disk"`
		Bridge struct {
			Name string `xml:"bridge,attr"`
		} `xml:"devices>interface>source"`
	}
	if err := xml.Unmarshal([]byte(desc), &x); err != nil {
		t.Fatal(err)
	}
	if x.Type != "kvm" || x.Disks[2].Source.File != "/iso/it's <new> & big.iso" || x.Bridge.Name != "br0" {
		t.Errorf("%+v", x)
	}
	files, err := diskFiles(desc)
	if err != nil || !slices.Equal(files, []string{"/d/a.qcow2", "/e/it's-2.qcow2"}) {
		t.Errorf("own disks: %v %v", files, err)
	}
	if s.Network = ""; strings.Contains(s.domain(nil, "", false), "<interface") {
		t.Error("connected without a network")
	}
}
