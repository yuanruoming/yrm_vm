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

// KeepISO stands for an ISO outside of the folder: it can stay, but not be chosen again.
const KeepISO = "*"

// Config is what can be changed about a virtual machine.
type Config struct {
	CPUs      int    `json:"cpus"`
	Memory    int64  `json:"memory"`
	Disk      int64  `json:"disk"` // 0: it has none, or more than one
	ISO       string `json:"iso"`  // name in the folder, KeepISO or ""
	ISOName   string `json:"isoName"`
	Autostart bool   `json:"autostart"` // starts with the host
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
func startFromISO(l *libvirt.Libvirt, d libvirt.Domain) error {
	if err := mustBeOff(l, d); err != nil {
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

func mustBeOff(l *libvirt.Libvirt, d libvirt.Domain) error {
	active, err := l.DomainIsActive(d)
	if err != nil {
		return err
	}
	if active == 1 {
		return Invalid("it is running. Turn it off first")
	}
	return nil
}

// Config returns the current values.
func (h *Host) Config(id string) (Config, error) {
	l, d, err := h.find(id)
	if err != nil {
		return Config{}, err
	}
	c, _, _, err := h.config(l, d)
	return c, err
}

func (h *Host) config(l *libvirt.Libvirt, d libvirt.Domain) (Config, string, *Disk, error) {
	var c Config
	desc, err := l.DomainGetXMLDesc(d, libvirt.DomainXMLInactive|libvirt.DomainXMLSecure)
	if err != nil {
		return c, "", nil, err
	}
	var x struct {
		Memory int64 `xml:"memory"` // libvirt always answers in KiB
		CPUs   int   `xml:"vcpu"`
	}
	if err := xml.Unmarshal([]byte(desc), &x); err != nil {
		return c, "", nil, err
	}
	c.CPUs, c.Memory = x.CPUs, x.Memory<<10
	if file := isoPath(desc); file != "" {
		c.ISO, c.ISOName = KeepISO, path.Base(file)
		if path.Dir(file) == h.isoDir {
			c.ISO = c.ISOName
		}
	}
	autostart, err := l.DomainGetAutostart(d)
	if err != nil {
		return c, "", nil, err
	}
	c.Autostart = autostart == 1
	disks, err := h.disks(l, d)
	if err != nil {
		return c, "", nil, err
	}
	if len(disks) != 1 {
		return c, desc, nil, nil
	}
	c.Disk = disks[0].Size
	return c, desc, &disks[0], nil
}

// Edit changes a virtual machine that is off. Disk 0 leaves the disk as it is.
func (h *Host) Edit(id string, want Config) error {
	h.createMu.Lock()
	defer h.createMu.Unlock()
	l, d, err := h.find(id)
	if err != nil {
		return err
	}
	if err := mustBeOff(l, d); err != nil {
		return err
	}
	o, err := h.Options()
	if err != nil {
		return err
	}
	now, desc, disk, err := h.config(l, d)
	if err != nil {
		return err
	}
	if err := want.check(now, o); err != nil {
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
	if _, err := l.DomainDefineXML(setResolution(setSize(desc, want.CPUs, want.Memory))); err != nil {
		return err
	}
	if err := setAutostart(l, d, desc, want.Autostart); err != nil {
		return fmt.Errorf("the start with the host could not be changed: %w", err)
	}
	if want.Disk > now.Disk {
		vol, err := l.StorageVolLookupByPath(disk.Path)
		if err == nil {
			err = l.StorageVolResize(vol, uint64(want.Disk), 0)
		}
		if err != nil {
			return fmt.Errorf("everything was saved except the disk size: %w", err)
		}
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
func setAutostart(l *libvirt.Libvirt, d libvirt.Domain, desc string, on bool) error {
	if !on {
		return l.DomainSetAutostart(d, 0)
	}
	networks, err := networksOf(desc)
	if err != nil {
		return err
	}
	for _, name := range networks {
		n, err := l.NetworkLookupByName(name)
		if err == nil {
			err = l.NetworkSetAutostart(n, 1)
		}
		if err != nil {
			return fmt.Errorf("network %s: %w", name, err)
		}
	}
	return l.DomainSetAutostart(d, 1)
}

func (c Config) check(now Config, o Options) error {
	if err := checkSize(c.CPUs, c.Memory, o); err != nil {
		return err
	}
	switch {
	case c.ISO != "" && c.ISO != now.ISO && !slices.ContainsFunc(o.ISOs, func(i ISO) bool { return i.Name == c.ISO }):
		return Invalid("this ISO no longer exists")
	case c.Disk == 0 || c.Disk == now.Disk:
		return nil
	case now.Disk == 0:
		return Invalid("it does not have exactly one disk")
	case c.Disk < now.Disk:
		return Invalid("a disk can only become larger")
	case c.Disk-now.Disk > o.DiskFree:
		return Invalid("the host does not have that much free disk space")
	}
	return nil
}
