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

// Disk is a disk file of a virtual machine. One without a path is to be created.
type Disk struct {
	Path    string `json:"path"`
	Name    string `json:"name"`
	Size    int64  `json:"size"`    // bytes the virtual machine sees
	Used    int64  `json:"used"`    // bytes on the host
	Missing bool   `json:"missing"` // the file is not there
	Fixed   bool   `json:"fixed"`   // outside of the folder for disks, or another virtual machine has it too
}

const maxDisks = 20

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
	return h.ownDisks(l, d)
}

func (h *Host) ownDisks(l *libvirt.Libvirt, d libvirt.Domain) ([]Disk, error) {
	disks, err := h.disks(l, d)
	return slices.DeleteFunc(disks, func(d Disk) bool { return d.Fixed || d.Missing }), err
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
		disk := Disk{Path: f, Name: path.Base(f), Fixed: others[f] || path.Dir(f) != imagesDir}
		if vol, err := l.StorageVolLookupByPath(f); err != nil {
			disk.Missing = !disk.Fixed // libvirt does not know files elsewhere
		} else {
			_, size, used, err := l.StorageVolGetInfo(vol)
			if err != nil {
				return nil, err
			}
			disk.Size, disk.Used = int64(size), int64(used)
		}
		out = append(out, disk)
	}
	return out, nil
}

// checkNew looks at the disks to be created. grow is what existing ones need besides them.
func checkNew(disks []Disk, grow, free int64) error {
	need := grow
	for _, d := range disks {
		if d.Size < gb {
			return Invalid("disk: 1 GB at least")
		}
		if d.Size > free {
			return Invalid("the host does not have that much free disk space")
		}
		need += d.Size
	}
	if need > 0 && need > free {
		return Invalid("the host does not have that much free disk space")
	}
	return nil
}

// diskName finds a name for a further disk: <name>-2.qcow2 and so on.
func diskName(vm string, taken func(string) bool) string {
	for n := 2; ; n++ {
		if name := fmt.Sprintf("%s-%d.qcow2", vm, n); !taken(name) {
			return name
		}
	}
}

// createDisks makes empty disk files and returns their paths. When one fails, none is left.
func (h *Host) createDisks(l *libvirt.Libvirt, vm string, disks []Disk, first bool) ([]string, error) {
	files, err := h.newFiles(l, vm, len(disks), first)
	if err != nil {
		return nil, err
	}
	return files, h.createFiles(l, files, disks, "qcow2")
}

// newFiles finds free paths for n disks, with or without the first one of a virtual machine.
func (h *Host) newFiles(l *libvirt.Libvirt, vm string, n int, first bool) ([]string, error) {
	if n == 0 {
		return nil, nil
	}
	pool, err := h.pool(l, imagesDir, "default")
	if err != nil {
		return nil, err
	}
	vols, _, err := l.StoragePoolListAllVolumes(pool, 1, 0)
	if err != nil {
		return nil, err
	}
	files, taken := []string{}, []string{}
	for _, v := range vols {
		taken = append(taken, v.Name)
	}
	for i := range n {
		file := vm + ".qcow2"
		if i > 0 || !first {
			file = diskName(vm, func(name string) bool { return slices.Contains(taken, name) })
		} else if slices.Contains(taken, file) {
			return nil, Invalid("a disk called " + file + " is left from before. Choose another name")
		}
		taken = append(taken, file)
		files = append(files, path.Join(imagesDir, file))
	}
	return files, nil
}

// createFiles also makes raw ones: with exactly the given size, to be filled by an import.
func (h *Host) createFiles(l *libvirt.Libvirt, files []string, disks []Disk, format string) error {
	if len(files) == 0 {
		return nil
	}
	pool, err := h.pool(l, imagesDir, "default")
	if err != nil {
		return err
	}
	for i, d := range disks {
		_, err := l.StorageVolCreateXML(pool, fmt.Sprintf(
			`<volume><name>%s</name><capacity>%d</capacity><allocation>0</allocation><target><format type='%s'/></target></volume>`,
			escape(path.Base(files[i])), d.Size, format), 0)
		if err != nil {
			_ = deleteFiles(l, files[:i])
			return fmt.Errorf("the disk could not be created: %w", err)
		}
	}
	return nil
}

func deleteFiles(l *libvirt.Libvirt, files []string) error {
	var failed []error
	for _, file := range files {
		vol, err := l.StorageVolLookupByPath(file)
		if err == nil {
			err = l.StorageVolDelete(vol, 0)
		}
		if err != nil {
			log.Printf("[vm] %s was left behind: %v", file, err)
			failed = append(failed, fmt.Errorf("%s could not be deleted: %w", file, err))
		}
	}
	return errors.Join(failed...)
}

func diskXML(file, dev, more string) string {
	return "<disk type='file' device='disk'><driver name='qemu' type='qcow2' discard='unmap'/><source file='" +
		escape(file) + "'/><target dev='" + dev + "' bus='virtio'/>" + more + "</disk>"
}

var (
	virtioDev      = regexp.MustCompile(`^vd([a-z])$`)
	addressElement = regexp.MustCompile(`\s*<address\b[^>]*/>`)
)

// nextDev returns the name after the last one: the disks a system knows keep their order.
func nextDev(desc string) (string, error) {
	used, last := []string{}, byte('a'-1)
	for _, m := range targetDev.FindAllStringSubmatch(desc, -1) {
		used = append(used, m[1])
		if v := virtioDev.FindStringSubmatch(m[1]); v != nil {
			last = max(last, v[1][0])
		}
	}
	if last < 'z' {
		return "vd" + string(rune(last+1)), nil
	}
	for c := 'a'; c <= 'z'; c++ {
		if dev := "vd" + string(c); !slices.Contains(used, dev) {
			return dev, nil
		}
	}
	return "", errors.New("there is no room for another disk")
}

func insertDisk(desc, block string) (string, error) {
	at := strings.LastIndex(desc, "</devices>")
	if at < 0 {
		return "", errors.New("the definition has no devices")
	}
	return desc[:at] + block + desc[at:], nil
}

func addDisk(desc, file string) (string, error) {
	dev, err := nextDev(desc)
	if err != nil {
		return "", err
	}
	return insertDisk(desc, diskXML(file, dev, ""))
}

func blockFile(block string) string {
	if m := sourceFile.FindStringSubmatch(block); m != nil {
		return unescape(m[1] + m[2])
	}
	return ""
}

func removeDisk(desc, file string) string {
	return diskBlock.ReplaceAllStringFunc(desc, func(block string) string {
		if !isCDROM(block) && blockFile(block) == file {
			return ""
		}
		return block
	})
}

// keepDisks puts the disks of before that now lacks back into it.
func keepDisks(before, now string) (string, error) {
	files, err := diskFiles(before)
	if err != nil {
		return "", err
	}
	have, err := diskFiles(now)
	if err != nil {
		return "", err
	}
	for _, block := range diskBlock.FindAllString(before, -1) {
		file := blockFile(block)
		if isCDROM(block) || !slices.Contains(files, file) || slices.Contains(have, file) {
			continue
		}
		// The slot may be taken: libvirt finds another.
		block = bootElement.ReplaceAllString(addressElement.ReplaceAllString(block, ""), "")
		if dev := targetDev.FindStringSubmatch(block); dev != nil && slices.ContainsFunc(targetDev.FindAllStringSubmatch(now, -1), func(m []string) bool { return m[1] == dev[1] }) {
			free, err := nextDev(now)
			if err != nil {
				return "", err
			}
			block = diskXML(file, free, "")
		}
		if now, err = insertDisk(now, block); err != nil {
			return "", err
		}
	}
	return now, nil
}
