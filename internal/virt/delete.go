package virt

import (
	"log"
	"slices"

	"github.com/digitalocean/go-libvirt"
)

// Delete removes a virtual machine that is off, together with its disks. confirmed holds
// the paths that were shown before: nothing else is ever deleted.
func (h *Host) Delete(id string, confirmed []string) error {
	done, err := h.change(id)
	if err != nil {
		return err
	}
	defer done()
	l, d, err := h.find(id)
	if err != nil {
		return err
	}
	disks, err := h.ownDisks(l, d)
	if err != nil {
		return err
	}
	for _, disk := range disks {
		if !slices.Contains(confirmed, disk.Path) {
			return Invalid("its disks have changed. Try again")
		}
	}
	// Without this check a running one would lose its definition and go on.
	if err := h.mustBeOff(l, d); err != nil {
		return err
	}
	if err := l.DomainUndefineFlags(d, libvirt.DomainUndefineManagedSave|libvirt.DomainUndefineSnapshotsMetadata|libvirt.DomainUndefineNvram); err != nil {
		return err
	}
	log.Printf("[vm] deleted %s", d.Name)
	files := []string{}
	for _, disk := range disks {
		if !disk.Missing {
			files = append(files, disk.Path)
		}
	}
	if err := deleteFiles(l, files); err != nil {
		return Invalid("the virtual machine is gone, but " + err.Error())
	}
	return nil
}
