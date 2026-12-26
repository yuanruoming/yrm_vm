package virt

import (
	"encoding/xml"
	"errors"
	"fmt"
	"log"
	"path"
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

	domainElement = regexp.MustCompile(`(?s)<domain\b.*?</domain>`)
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
	desc, err := l.DomainGetXMLDesc(d, libvirt.DomainXMLInactive)
	if err != nil {
		return err
	}
	if err := h.checkFiles(l, desc, true); err != nil {
		return err
	}
	if _, err := l.DomainSnapshotCreateXML(d, "<domainsnapshot><name>"+escape(name)+"</name></domainsnapshot>", 0); err != nil {
		return err
	}
	log.Printf("[vm] snapshot %q of %s created", name, d.Name)
	return nil
}

// domainOf returns the definition kept in a snapshot.
func domainOf(l *libvirt.Libvirt, s libvirt.DomainSnapshot) (string, error) {
	desc, err := l.DomainSnapshotGetXMLDesc(s, 0)
	if err != nil {
		return "", err
	}
	if desc = domainElement.FindString(desc); desc == "" {
		return "", errors.New("the snapshot has no definition")
	}
	return desc, nil
}

// checkFiles makes sure that the disks can be reached. libvirt goes through them one by one:
// if the second is not there it reports a failure, with the first already changed.
func (h *Host) checkFiles(l *libvirt.Libvirt, desc string, all bool) error {
	files, err := diskFiles(desc)
	if err != nil {
		return err
	}
	folders, err := h.folders(l)
	if err != nil {
		return err
	}
	for _, file := range files {
		i := indexFolder(folders, path.Dir(file))
		if i < 0 {
			continue // libvirt cannot tell
		}
		if !folders[i].Available {
			return Invalid(folders[i].Path + " is unavailable")
		}
		if _, err := l.StorageVolLookupByPath(file); err != nil && all {
			return Invalid(file + " is missing")
		}
	}
	return nil
}

// notInSnapshot protects the disks of snapshots: without one of them a snapshot is useless.
func notInSnapshot(l *libvirt.Libvirt, d libvirt.Domain, files []string) error {
	if len(files) == 0 {
		return nil
	}
	list, _, err := l.DomainListAllSnapshots(d, 1, 0)
	if err != nil {
		return err
	}
	for _, s := range list {
		desc, err := domainOf(l, s)
		if err != nil {
			return err
		}
		in, err := diskFiles(desc)
		if err != nil {
			return err
		}
		for _, file := range files {
			if slices.Contains(in, file) {
				return Invalid(path.Base(file) + ` is part of the snapshot "` + s.Name + `". Delete the snapshot first`)
			}
		}
	}
	return nil
}

// RestoreSnapshot goes back to a snapshot: the disks and the settings. The snapshot stays,
// and so do disks that were added later: libvirt alone would drop them from the definition.
func (h *Host) RestoreSnapshot(id, name string) error {
	return h.withSnapshot(id, name, "restored", func(l *libvirt.Libvirt, d libvirt.Domain, s libvirt.DomainSnapshot) error {
		desc, err := domainOf(l, s)
		if err != nil {
			return err
		}
		if err := h.checkFiles(l, desc, true); err != nil {
			return err
		}
		const flags = libvirt.DomainXMLInactive | libvirt.DomainXMLSecure
		before, err := l.DomainGetXMLDesc(d, flags)
		if err != nil {
			return err
		}
		if err := l.DomainRevertToSnapshot(s, 0); err != nil {
			return err
		}
		now, err := l.DomainGetXMLDesc(d, flags)
		if err != nil {
			return err
		}
		kept, err := keepDisks(before, now)
		if err == nil && kept != now {
			_, err = l.DomainDefineXML(kept)
		}
		if err != nil {
			return fmt.Errorf("it was restored, but without the disks that were added later: %w", err)
		}
		return nil
	})
}

// DeleteSnapshot forgets a snapshot. The current state and the other snapshots stay.
func (h *Host) DeleteSnapshot(id, name string) error {
	return h.withSnapshot(id, name, "deleted", func(l *libvirt.Libvirt, _ libvirt.Domain, s libvirt.DomainSnapshot) error {
		desc, err := domainOf(l, s)
		if err != nil {
			return err
		}
		if err := h.checkFiles(l, desc, false); err != nil {
			return err
		}
		return l.DomainSnapshotDelete(s, 0)
	})
}

func (h *Host) withSnapshot(id, name, done string, do func(*libvirt.Libvirt, libvirt.Domain, libvirt.DomainSnapshot) error) error {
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
	if err := do(l, d, s); err != nil {
		return err
	}
	log.Printf("[vm] snapshot %q of %s %s", name, d.Name, done)
	return nil
}
