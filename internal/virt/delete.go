package virt

import (
	"encoding/xml"
	"log"
	"path"
	"slices"
	"strings"

	"github.com/digitalocean/go-libvirt"
)

// Disk is a disk file of a virtual machine.
type Disk struct {
	Path string `json:"path"`
	Name string `json:"name"`
	Used int64  `json:"used"` // bytes on the host
}

// diskFiles lists the files a virtual machine writes to; CDs and shared disks are not its own.
func diskFiles(desc string) ([]string, error) {
	var dom struct {
		Disks []struct {
			Type   string `xml:"type,attr"`
			Device string `xml:"device,attr"`
			Source struct {
				File string `xml:"file,attr"`
			} `xml:"source"`
			ReadOnly  *struct{} `xml:"readonly"`
			Shareable *struct{} `xml:"shareable"`
		} `xml:"devices>disk"`
	}
	if err := xml.Unmarshal([]byte(desc), &dom); err != nil {
		return nil, err
	}
	out := []string{}
	for _, d := range dom.Disks {
		if d.Type != "file" || (d.Device != "" && d.Device != "disk") || d.ReadOnly != nil || d.Shareable != nil ||
			d.Source.File == "" || strings.EqualFold(path.Ext(d.Source.File), ".iso") {
			continue
		}
		out = append(out, d.Source.File)
	}
	return out, nil
}

// Disks lists the files that Delete would remove: those in the folder for disks that no
// other virtual machine uses.
func (h *Host) Disks(id string) ([]Disk, error) {
	l, d, err := h.find(id)
	if err != nil {
		return nil, err
	}
	return h.disks(l, d)
}

func (h *Host) disks(l *libvirt.Libvirt, d libvirt.Domain) ([]Disk, error) {
	if _, err := h.pool(l, imagesDir, "default"); err != nil {
		return nil, err
	}
	doms, _, err := l.ConnectListAllDomains(1, 0)
	if err != nil {
		return nil, err
	}
	var own []string
	others := map[string]bool{}
	for _, other := range doms {
		desc, err := l.DomainGetXMLDesc(other, libvirt.DomainXMLInactive)
		if err != nil {
			return nil, err
		}
		files, err := diskFiles(desc)
		if err != nil {
			return nil, err
		}
		if other.UUID == d.UUID {
			own = files
			continue
		}
		for _, f := range files {
			others[f] = true
		}
	}
	out := []Disk{}
	for _, f := range own {
		if others[f] || path.Dir(f) != imagesDir {
			continue
		}
		vol, err := l.StorageVolLookupByPath(f)
		if err != nil {
			continue // already gone
		}
		_, _, used, err := l.StorageVolGetInfo(vol)
		if err != nil {
			return nil, err
		}
		out = append(out, Disk{Path: f, Name: path.Base(f), Used: int64(used)})
	}
	return out, nil
}

// Delete removes a virtual machine that is off, together with its disks. confirmed holds
// the paths that were shown before: nothing else is ever deleted.
func (h *Host) Delete(id string, confirmed []string) error {
	h.createMu.Lock()
	defer h.createMu.Unlock()
	l, d, err := h.find(id)
	if err != nil {
		return err
	}
	disks, err := h.disks(l, d)
	if err != nil {
		return err
	}
	for _, disk := range disks {
		if !slices.Contains(confirmed, disk.Path) {
			return Invalid("its disks have changed. Try again")
		}
	}
	// Without this check a running one would lose its definition and go on.
	active, err := l.DomainIsActive(d)
	if err != nil {
		return err
	}
	if active == 1 {
		return Invalid("it is running. Turn it off first")
	}
	if err := l.DomainUndefineFlags(d, libvirt.DomainUndefineManagedSave|libvirt.DomainUndefineSnapshotsMetadata|libvirt.DomainUndefineNvram); err != nil {
		return err
	}
	log.Printf("[vm] deleted %s", d.Name)
	for _, disk := range disks {
		vol, err := l.StorageVolLookupByPath(disk.Path)
		if err == nil {
			err = l.StorageVolDelete(vol, 0)
		}
		if err != nil {
			log.Printf("[vm] %s was left behind: %v", disk.Path, err)
			return Invalid("the virtual machine is gone, but its disk " + disk.Name + " could not be deleted: " + err.Error())
		}
	}
	return nil
}
