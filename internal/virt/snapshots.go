package virt

import (
	"encoding/xml"
	"log"
	"regexp"
	"slices"
	"strings"

	"github.com/digitalocean/go-libvirt"
)

// Snapshot is a state of the disks and the settings to go back to. It is stored inside the
// disk files.
type Snapshot struct {
	Name    string `json:"name"`
	Created int64  `json:"created"` // Unix seconds
}

var (
	snapshotName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 :._-]{0,49}$`)
	onlyDigits   = regexp.MustCompile(`^[0-9]+$`)
)

func checkSnapshotName(name string) error {
	switch {
	case !snapshotName.MatchString(name) || strings.HasSuffix(name, " "):
		return Invalid("the name may only have letters, digits, spaces, colons, dots, dashes and underscores (50 at most)")
	case onlyDigits.MatchString(name):
		// QEMU numbers the snapshots in a disk and looks for the number first: "1" could
		// restore or delete another one.
		return Invalid("the name needs more than digits")
	}
	return nil
}

func readSnapshot(desc string) (Snapshot, error) {
	var x struct {
		Name    string `xml:"name"`
		Created int64  `xml:"creationTime"`
	}
	err := xml.Unmarshal([]byte(desc), &x)
	return Snapshot{Name: x.Name, Created: x.Created}, err
}

// Snapshots lists the snapshots of a virtual machine, the newest first.
func (h *Host) Snapshots(id string) ([]Snapshot, error) {
	l, d, err := h.find(id)
	if err != nil {
		return nil, err
	}
	return snapshots(l, d)
}

func snapshots(l *libvirt.Libvirt, d libvirt.Domain) ([]Snapshot, error) {
	list, _, err := l.DomainListAllSnapshots(d, 1, 0)
	if err != nil {
		return nil, err
	}
	out := make([]Snapshot, 0, len(list))
	for _, s := range list {
		desc, err := l.DomainSnapshotGetXMLDesc(s, 0)
		if err != nil {
			return nil, err
		}
		snap, err := readSnapshot(desc)
		if err != nil {
			return nil, err
		}
		out = append(out, snap)
	}
	slices.SortStableFunc(out, func(a, b Snapshot) int { return int(b.Created - a.Created) })
	return out, nil
}

// CreateSnapshot keeps the current state of a virtual machine that is off.
func (h *Host) CreateSnapshot(id, name string) error {
	if err := checkSnapshotName(name); err != nil {
		return err
	}
	h.createMu.Lock()
	defer h.createMu.Unlock()
	l, d, err := h.find(id)
	if err != nil {
		return err
	}
	if err := mustBeOff(l, d); err != nil {
		return err
	}
	list, err := snapshots(l, d)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(list, func(s Snapshot) bool { return s.Name == name }) {
		return Invalid("there already is a snapshot with this name")
	}
	if _, err := l.DomainSnapshotCreateXML(d, "<domainsnapshot><name>"+escape(name)+"</name></domainsnapshot>", 0); err != nil {
		return err
	}
	log.Printf("[vm] snapshot %q of %s created", name, d.Name)
	return nil
}

// RestoreSnapshot goes back to a snapshot: the disks and the settings. The snapshot stays.
func (h *Host) RestoreSnapshot(id, name string) error {
	return h.withSnapshot(id, name, "restored", func(l *libvirt.Libvirt, s libvirt.DomainSnapshot) error {
		return l.DomainRevertToSnapshot(s, 0)
	})
}

// DeleteSnapshot forgets a snapshot. The current state and the other snapshots stay.
func (h *Host) DeleteSnapshot(id, name string) error {
	return h.withSnapshot(id, name, "deleted", func(l *libvirt.Libvirt, s libvirt.DomainSnapshot) error {
		return l.DomainSnapshotDelete(s, 0)
	})
}

func (h *Host) withSnapshot(id, name, done string, do func(*libvirt.Libvirt, libvirt.DomainSnapshot) error) error {
	h.createMu.Lock()
	defer h.createMu.Unlock()
	l, d, err := h.find(id)
	if err != nil {
		return err
	}
	list, err := snapshots(l, d)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(list, func(s Snapshot) bool { return s.Name == name }) {
		return Invalid("this snapshot no longer exists")
	}
	s, err := l.DomainSnapshotLookupByName(d, name, 0)
	if err != nil {
		return err
	}
	// Last, because going back would turn off a running one without a question.
	if err := mustBeOff(l, d); err != nil {
		return err
	}
	if err := do(l, s); err != nil {
		return err
	}
	log.Printf("[vm] snapshot %q of %s %s", name, d.Name, done)
	return nil
}
