package virt

import (
	"strings"
	"testing"
)

func TestSnapshotName(t *testing.T) {
	for name, ok := range map[string]bool{
		"clean": true, "2026-12-25 08:30": true, "before v1.2": true, strings.Repeat("a", 50): true,
		"": false, "1": false, "2026": false, "../x": false, "a/b": false, ".a": false, "-a": false, "a ": false, "a\nb": false, strings.Repeat("a", 51): false,
	} {
		if err := checkSnapshotName(name); (err == nil) != ok {
			t.Errorf("%q: %v", name, err)
		}
	}
}

func TestReadSnapshot(t *testing.T) {
	got, err := readSnapshot(`<domainsnapshot><name>clean</name><state>shutoff</state><creationTime>1798159439</creationTime><domain><name>debian</name></domain></domainsnapshot>`)
	if err != nil || got != (Snapshot{Name: "clean", Created: 1798159439}) {
		t.Errorf("%+v %v", got, err)
	}
}
