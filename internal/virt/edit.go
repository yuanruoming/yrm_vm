package virt

import (
	"encoding/hex"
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

// KeepISO stands for an ISO outside of the folder: it can stay, but not be chosen again.
const KeepISO = "*"

// Config is what can be changed about a virtual machine.
type Config struct {
	CPUs      int      `json:"cpus"`
	Memory    int64    `json:"memory"`
	Disks     []Disk   `json:"disks"`            // nil: leave them as they are
	Delete    []string `json:"delete,omitempty"` // paths of disks to delete
	ISO       string   `json:"iso"`              // name in the folder, KeepISO or ""
	ISOName   string   `json:"isoName"`
	Network   *string  `json:"network"`   // as in Spec, or KeepNetwork; nil: leave it as it is
	Autostart bool     `json:"autostart"` // starts with the host
}

// The definition is changed as text, so that everything this panel does not know stays.
var (
	diskBlock     = regexp.MustCompile(`(?s)<disk [^>]*>.*?</disk>`)
	cdromStart    = regexp.MustCompile(`^<disk [^>]*device=['"]cdrom['"]`)
	sourceElement = regexp.MustCompile(`(?s)\s*<source\b[^>]*?(?:/>|>.*?</source>)`)
	sourceFile    = regexp.MustCompile(`<source\b[^>]*\bfile=(?:'([^']*)'|"([^"]*)")`)
	targetElement = regexp.MustCompile(`<target\b`)
	targetDev     = regexp.MustCompile(`<target\b[^>]*\bdev=['"]([^'"]+)['"]`)
	bootElement   = regexp.MustCompile(`\s*<boot (?:dev|order)=[^>]*/>`)
	memoryElement = regexp.MustCompile(`<(memory|currentMemory)\b[^>]*>\d+</`)
	vcpuElement   = regexp.MustCompile(`<vcpu\b[^>]*>\d+</vcpu>`)
	plainScreen   = regexp.MustCompile(`(<model type=['"]vga['"][^>]*?)\s*/>`)
)

func isCDROM(block string) bool { return cdromStart.MatchString(block) }

// isoPath returns the file in the first CD drive.
func isoPath(desc string) string {
	for _, block := range diskBlock.FindAllString(desc, -1) {
		if !isCDROM(block) {
			continue
		}
		m := sourceFile.FindStringSubmatch(block)
		if m == nil {
			return ""
		}
		return unescape(m[1] + m[2])
	}
	return ""
}

func unescape(s string) string {
	var x struct {
		Text string `xml:",chardata"`
	}
	if xml.Unmarshal([]byte("<x>"+s+"</x>"), &x) != nil {
		return s
	}
	return x.Text
}

// isoSource lets a virtual machine start even when its ISO was deleted meanwhile.
func isoSource(file string) string {
	return "<source file='" + escape(file) + "' startupPolicy='optional'/>"
}

// setISO puts a file into the first CD drive, or takes it out. A missing drive is added.
func setISO(desc, file string) (string, error) {
	done := false
	desc = diskBlock.ReplaceAllStringFunc(desc, func(block string) string {
		if done || !isCDROM(block) {
			return block
		}
		done = true
		block = sourceElement.ReplaceAllString(block, "")
		if file == "" {
			return block
		}
		at := targetElement.FindStringIndex(block)
		if at == nil {
			return block
		}
		return block[:at[0]] + isoSource(file) + "\n      " + block[at[0]:]
	})
	if done || file == "" {
		return desc, nil
	}
	used := []string{}
	for _, m := range targetDev.FindAllStringSubmatch(desc, -1) {
		used = append(used, m[1])
	}
	for _, dev := range []string{"sda", "sdb", "sdc", "sdd", "sde", "sdf"} {
		if slices.Contains(used, dev) {
			continue
		}
		at := strings.LastIndex(desc, "</devices>")
		if at < 0 {
			break
		}
		return desc[:at] + "<disk type='file' device='cdrom'><driver name='qemu' type='raw'/>" + isoSource(file) +
			"<target dev='" + dev + "' bus='sata'/><readonly/></disk>" + desc[at:], nil
	}
	return "", errors.New("there is no room for a CD drive")
}

func setSize(desc string, cpus int, memory int64) string {
	desc = memoryElement.ReplaceAllString(desc, fmt.Sprintf("<$1 unit='KiB'>%d</", memory>>10))
	return vcpuElement.ReplaceAllString(desc, fmt.Sprintf("<vcpu placement='static'>%d</vcpu>", cpus))
}

// resolution is what a system uses until it is told otherwise. QEMU's own 1280x800 does not
// fit into a window on a laptop, and a console cannot be made smaller without a blur.
const resolution = "<resolution x='1152' y='640'/>"

// setResolution leaves a screen alone that already has one.
func setResolution(desc string) string {
	return plainScreen.ReplaceAllString(desc, "$1>"+resolution+"</model>")
}

// isoFirst changes the boot order: CD drive, then the first disk.
func isoFirst(desc string) string {
	desc = bootElement.ReplaceAllString(desc, "")
	cd, disk := false, false
	return diskBlock.ReplaceAllStringFunc(desc, func(block string) string {
		order := ""
		if isCDROM(block) {
			if !cd {
				order, cd = "1", true
			}
		} else if !disk {
			order, disk = "2", true
		}
		if order == "" {
			return block
		}
		return strings.TrimSuffix(block, "</disk>") + "<boot order='" + order + "'/></disk>"
	})
}

// startFromISO starts a virtual machine from its ISO this one time: its definition stays.
func (h *Host) startFromISO(l *libvirt.Libvirt, d libvirt.Domain) error {
	if err := h.mustBeOff(l, d); err != nil {
		return err
	}
	desc, err := l.DomainGetXMLDesc(d, libvirt.DomainXMLInactive|libvirt.DomainXMLSecure)
	if err != nil {
		return err
	}
	if isoPath(desc) == "" {
		return Invalid("it has no ISO. Choose one in Edit")
	}
	_, err = l.DomainCreateXML(isoFirst(desc), 0)
	return err
}

// mustBeOff also refuses one that is being exported.
func (h *Host) mustBeOff(l *libvirt.Libvirt, d libvirt.Domain) error {
	active, err := l.DomainIsActive(d)
	if err != nil {
		return err
	}
	if active == 1 {
		return Invalid("it is running. Turn it off first")
	}
	return h.exporting(hex.EncodeToString(d.UUID[:]))
}

// Config returns the current values.
func (h *Host) Config(id string) (Config, error) {
	l, d, err := h.find(id)
	if err != nil {
		return Config{}, err
	}
	c, _, err := h.config(l, d)
	return c, err
}

func (h *Host) config(l *libvirt.Libvirt, d libvirt.Domain) (Config, string, error) {
	var c Config
	desc, err := l.DomainGetXMLDesc(d, libvirt.DomainXMLInactive|libvirt.DomainXMLSecure)
	if err != nil {
		return c, "", err
	}
	x, err := readSize(desc)
	if err != nil {
		return c, "", err
	}
	c.CPUs, c.Memory = x.CPUs, x.Memory<<10
	network := networkOf(desc)
	c.Network = &network
	if file := isoPath(desc); file != "" {
		c.ISO, c.ISOName = KeepISO, path.Base(file)
		if path.Dir(file) == h.isoDir {
			c.ISO = c.ISOName
		}
	}
	autostart, err := l.DomainGetAutostart(d)
	if err != nil {
		return c, "", err
	}
	c.Autostart = autostart == 1
	c.Disks, err = h.disks(l, d)
	return c, desc, err
}

// Edit changes a virtual machine that is off.
func (h *Host) Edit(id string, want Config) error {
	done, err := h.change(id)
	if err != nil {
		return err
	}
	defer done()
	l, d, err := h.find(id)
	if err != nil {
		return err
	}
	if err := h.mustBeOff(l, d); err != nil {
		return err
	}
	o, err := h.Options()
	if err != nil {
		return err
	}
	now, desc, err := h.config(l, d)
	if err != nil {
		return err
	}
	if err := want.check(now, o); err != nil {
		return err
	}
	if err := notInSnapshot(l, d, want.Delete); err != nil {
		return err
	}
	if want.ISO != KeepISO && want.ISO != now.ISO {
		file := ""
		if i := slices.IndexFunc(o.ISOs, func(i ISO) bool { return i.Name == want.ISO }); i >= 0 {
			file = o.ISOs[i].path
		}
		if desc, err = setISO(desc, file); err != nil {
			return err
		}
	}
	if n := want.Network; n != nil && *n != *now.Network {
		if name, ok := strings.CutPrefix(*n, "network:"); ok {
			if err := startNetwork(l, name); err != nil {
				return fmt.Errorf("network %s: %w", name, err)
			}
		}
		if desc, err = setNetwork(desc, *n); err != nil {
			return err
		}
	}
	var networks []libvirt.Network
	if want.Autostart { // looked up before anything is changed: one may be gone
		if networks, err = findNetworks(l, desc); err != nil {
			return err
		}
	}
	for _, file := range want.Delete {
		desc = removeDisk(desc, file)
	}
	added := []Disk{}
	for _, disk := range want.Disks {
		if disk.Path == "" {
			added = append(added, disk)
		}
	}
	files, err := h.createDisks(l, d.Name, added, false)
	if err != nil {
		return err
	}
	for _, file := range files {
		if desc, err = addDisk(desc, file); err != nil {
			break
		}
	}
	if err == nil {
		_, err = l.DomainDefineXML(setResolution(setSize(desc, want.CPUs, want.Memory)))
	}
	if err != nil {
		_ = deleteFiles(l, files)
		return err
	}
	// The definition is saved. Whatever fails from here on must not hold up the rest: a disk
	// that is no longer in the definition cannot be deleted later.
	var failed []error
	if err := setAutostart(l, d, networks, want.Autostart); err != nil {
		failed = append(failed, fmt.Errorf("the start with the host could not be changed: %w", err))
	}
	for _, disk := range want.Disks {
		i := indexDisk(now.Disks, disk.Path)
		if i < 0 || disk.Size <= now.Disks[i].Size {
			continue
		}
		vol, err := l.StorageVolLookupByPath(disk.Path)
		if err == nil {
			err = l.StorageVolResize(vol, uint64(disk.Size), 0)
		}
		if err != nil {
			failed = append(failed, fmt.Errorf("the size of %s could not be changed: %w", disk.Path, err))
		}
	}
	gone := slices.DeleteFunc(slices.Clone(want.Delete), func(file string) bool { return now.Disks[indexDisk(now.Disks, file)].Missing })
	if err := errors.Join(append(failed, deleteFiles(l, gone))...); err != nil {
		return fmt.Errorf("the rest was saved, but %w", err)
	}
	log.Printf("[vm] edited %s", d.Name)
	return nil
}

// networksOf lists the libvirt networks a virtual machine is connected to.
func networksOf(desc string) ([]string, error) {
	var x struct {
		Interfaces []struct {
			Source struct {
				Network string `xml:"network,attr"`
			} `xml:"source"`
		} `xml:"devices>interface"`
	}
	if err := xml.Unmarshal([]byte(desc), &x); err != nil {
		return nil, err
	}
	var out []string
	for _, i := range x.Interfaces {
		if n := i.Source.Network; n != "" && !slices.Contains(out, n) {
			out = append(out, n)
		}
	}
	return out, nil
}

// setAutostart makes a virtual machine start with the host, or not. Its networks have to
// start as well, otherwise it could not. They stay that way: others may use them.
func setAutostart(l *libvirt.Libvirt, d libvirt.Domain, networks []libvirt.Network, on bool) error {
	if !on {
		return l.DomainSetAutostart(d, 0)
	}
	for _, n := range networks {
		if err := l.NetworkSetAutostart(n, 1); err != nil {
			return fmt.Errorf("network %s: %w", n.Name, err)
		}
	}
	return l.DomainSetAutostart(d, 1)
}

func findNetworks(l *libvirt.Libvirt, desc string) ([]libvirt.Network, error) {
	names, err := networksOf(desc)
	if err != nil {
		return nil, err
	}
	out := []libvirt.Network{}
	for _, name := range names {
		n, err := l.NetworkLookupByName(name)
		var e libvirt.Error
		if errors.As(err, &e) && e.Code == uint32(libvirt.ErrNoNetwork) {
			return nil, Invalid("the network " + name + " no longer exists")
		} else if err != nil {
			return nil, fmt.Errorf("network %s: %w", name, err)
		}
		out = append(out, n)
	}
	return out, nil
}

func (c Config) check(now Config, o Options) error {
	if err := checkSize(c.CPUs, c.Memory, o); err != nil {
		return err
	}
	if c.Network != nil && *c.Network != *now.Network {
		if *now.Network == KeepNetwork {
			return Invalid("its network cannot be changed here")
		}
		if err := checkNetwork(*c.Network, o); err != nil {
			return err
		}
	}
	switch {
	case c.ISO != "" && c.ISO != now.ISO && !slices.ContainsFunc(o.ISOs, func(i ISO) bool { return i.Name == c.ISO }):
		return Invalid("this ISO no longer exists")
	case c.Disks == nil && len(c.Delete) == 0:
		return nil
	}
	return checkDisks(c.Disks, c.Delete, now.Disks, o.DiskFree)
}

func indexDisk(disks []Disk, file string) int {
	return slices.IndexFunc(disks, func(d Disk) bool { return d.Path == file })
}

// checkDisks compares the disks asked for with those there are. Each of those has to be
// named, to keep or to delete: a list that is out of date never deletes anything.
func checkDisks(want []Disk, remove []string, now []Disk, free int64) error {
	if len(want) > maxDisks {
		return Invalid(fmt.Sprintf("%d disks at most", maxDisks))
	}
	added, grow, seen := []Disk{}, int64(0), map[string]bool{}
	for _, d := range want {
		if d.Path == "" {
			added = append(added, d)
			continue
		}
		i := indexDisk(now, d.Path)
		if i < 0 || seen[d.Path] {
			return Invalid("its disks have changed. Try again")
		}
		seen[d.Path] = true
		switch old := now[i]; {
		case d.Size == old.Size:
		case old.Fixed || old.Missing:
			return Invalid("the size of " + old.Path + " cannot be changed")
		case d.Size < old.Size:
			return Invalid("a disk can only become larger")
		default:
			if d.Size-old.Size > free {
				return Invalid("the host does not have that much free disk space")
			}
			grow += d.Size - old.Size
		}
	}
	for _, file := range remove {
		i := indexDisk(now, file)
		if i < 0 || seen[file] {
			return Invalid("its disks have changed. Try again")
		}
		seen[file] = true
		switch {
		case i == 0:
			return Invalid("the first disk cannot be deleted")
		case now[i].Fixed:
			return Invalid(file + " cannot be deleted here")
		}
	}
	if len(seen) != len(now) {
		return Invalid("its disks have changed. Try again")
	}
	return checkNew(added, grow, free)
}

// size is what a virtual machine has; the memory is in KiB.
type size struct {
	Memory int64 `xml:"memory"`
	CPUs   int   `xml:"vcpu"`
}

func readSize(desc string) (x size, err error) {
	return x, xml.Unmarshal([]byte(desc), &x)
}
