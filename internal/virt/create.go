package virt

import (
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"log"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/digitalocean/go-libvirt"
)

const (
	imagesDir = "/var/lib/libvirt/images"
	gb        = 1 << 30
	minMemory = 128 << 20
)

// Invalid is a mistake in what was asked for, as opposed to a failure of libvirt.
type Invalid string

func (e Invalid) Error() string { return string(e) }

// ISO is an installation image that can be chosen.
type ISO struct {
	Name string `json:"name"`
	Size int64  `json:"size"`

	path     string
	modified float64
}

// Network is something a virtual machine can be connected to.
type Network struct {
	ID   string `json:"id"` // "network:default"
	Name string `json:"name"`
	Kind string `json:"kind"` // nat | bridge | isolated
}

// Options is what a new virtual machine can be made of.
type Options struct {
	ISOs       []ISO     `json:"isos"`
	ISOError   string    `json:"isoError"`
	Networks   []Network `json:"networks"`
	CPUs       int       `json:"cpus"`
	Memory     int64     `json:"memory"`
	MemoryFree int64     `json:"memoryFree"`
	DiskFree   int64     `json:"diskFree"`
}

// Spec describes a new virtual machine.
type Spec struct {
	Name    string `json:"name"`
	ISO     string `json:"iso"`
	CPUs    int    `json:"cpus"`
	Memory  int64  `json:"memory"`  // bytes
	Disks   []Disk `json:"disks"`   // their sizes
	Network string `json:"network"` // an ID from the options, "bridge:br0" or ""
}

// Prepare creates the folder for the ISOs, so that it is there to put files into, and
// finishes what the last run of the panel left.
func (h *Host) Prepare() {
	l, err := h.connect()
	if err == nil && h.isoDir != "" && h.checkISODir() == nil {
		_, err = h.pool(l, h.isoDir, "yrm_vm_iso")
	}
	if err != nil {
		log.Printf("[iso] %v", err)
	}
	for try := 0; ; try++ {
		done := h.turn()
		err := h.settle()
		done()
		if err == nil {
			return
		}
		if try == 0 {
			log.Printf("[vm] not settled yet: %v", err)
		}
		time.Sleep(10 * time.Second)
	}
}

// checkISODir also catches ${PWD}/iso when PWD was empty: that would be /iso on the host.
func (h *Host) checkISODir() error {
	switch {
	case h.isoDir == "":
		return errors.New("ISO_DIR is not set in the compose file")
	case !path.IsAbs(h.isoDir) || path.Dir(h.isoDir) == "/":
		return fmt.Errorf("ISO_DIR must be the full path of a folder on the host, not %s", h.isoDir)
	}
	return nil
}

// pool returns the running storage pool of a folder with its current content. The folder is
// read through libvirt, not mounted: whoever manages the files is not blocked by this panel.
func (h *Host) pool(l *libvirt.Libvirt, dir, name string) (libvirt.StoragePool, error) {
	h.poolMu.Lock()
	defer h.poolMu.Unlock()
	pools, _, err := l.ConnectListAllStoragePools(1, 0)
	if err != nil {
		return libvirt.StoragePool{}, err
	}
	var pool libvirt.StoragePool
	found, taken := false, map[string]bool{}
	for _, p := range pools {
		if poolPath(l, p) == dir {
			pool, found = p, true
			break
		}
		taken[p.Name] = true
	}
	for taken[name] {
		name += "_2" // the folder was changed: the old pool is left alone
	}
	if !found {
		pool, err = l.StoragePoolDefineXML(fmt.Sprintf(
			`<pool type='dir'><name>%s</name><target><path>%s</path><permissions><mode>0755</mode></permissions></target></pool>`,
			escape(name), escape(dir)), 0)
		if err != nil {
			return pool, err
		}
	}
	if active, err := l.StoragePoolIsActive(pool); err != nil {
		return pool, err
	} else if active == 0 {
		if err := l.StoragePoolCreate(pool, 0); err != nil {
			// Usually the folder does not exist yet.
			if err := l.StoragePoolBuild(pool, 0); err != nil {
				return pool, err
			}
			if err := l.StoragePoolCreate(pool, 0); err != nil {
				return pool, err
			}
		}
		_ = l.StoragePoolSetAutostart(pool, 1)
	}
	return pool, l.StoragePoolRefresh(pool, 0)
}

func poolPath(l *libvirt.Libvirt, p libvirt.StoragePool) string {
	desc, err := l.StoragePoolGetXMLDesc(p, 0)
	if err != nil {
		return ""
	}
	var x struct {
		Path string `xml:"target>path"`
	}
	if xml.Unmarshal([]byte(desc), &x) != nil || x.Path == "" {
		return ""
	}
	return filepath.ToSlash(filepath.Clean(x.Path))
}

func (h *Host) isos(l *libvirt.Libvirt) ([]ISO, error) {
	if err := h.checkISODir(); err != nil {
		return nil, err
	}
	pool, err := h.pool(l, h.isoDir, "yrm_vm_iso")
	if err != nil {
		return nil, fmt.Errorf("cannot read %s: %w", h.isoDir, err)
	}
	vols, _, err := l.StoragePoolListAllVolumes(pool, 1, 0)
	if err != nil {
		return nil, err
	}
	out := []ISO{}
	for _, v := range vols {
		if !strings.EqualFold(filepath.Ext(v.Name), ".iso") {
			continue
		}
		desc, err := l.StorageVolGetXMLDesc(v, 0)
		if err != nil {
			continue // deleted meanwhile
		}
		var x struct {
			Capacity int64  `xml:"capacity"`
			Path     string `xml:"target>path"`
			Modified string `xml:"target>timestamps>mtime"`
		}
		if xml.Unmarshal([]byte(desc), &x) != nil || x.Capacity == 0 {
			continue
		}
		modified, _ := strconv.ParseFloat(x.Modified, 64)
		out = append(out, ISO{Name: v.Name, Size: x.Capacity, path: x.Path, modified: modified})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].modified > out[j].modified })
	return out, nil
}

// Bridges of the host are not listed: libvirt leaves them out, and a container cannot see
// them. Their name is typed in.
var (
	bridgeName  = regexp.MustCompile(`^bridge:[A-Za-z0-9][A-Za-z0-9_.-]{0,14}$`)
	networkKind = map[string]string{"nat": "nat", "route": "nat", "open": "nat", "bridge": "bridge", "": "isolated"}
)

func (h *Host) networks(l *libvirt.Libvirt) ([]Network, error) {
	nets, _, err := l.ConnectListAllNetworks(1, 0)
	if err != nil {
		return nil, err
	}
	out := []Network{}
	for _, n := range nets {
		desc, err := l.NetworkGetXMLDesc(n, 0)
		if err != nil {
			continue
		}
		var x struct {
			Forward struct {
				Mode string `xml:"mode,attr"`
			} `xml:"forward"`
		}
		if xml.Unmarshal([]byte(desc), &x) != nil {
			continue
		}
		if kind, ok := networkKind[x.Forward.Mode]; ok {
			out = append(out, Network{ID: "network:" + n.Name, Name: n.Name, Kind: kind})
		}
	}
	// libvirt's own NAT first: it is the choice that cannot disturb anything.
	sort.SliceStable(out, func(i, j int) bool { return out[i].Name == "default" && out[j].Name != "default" })
	return out, nil
}

// Options asks what is there right now.
func (h *Host) Options() (Options, error) {
	l, err := h.connect()
	if err != nil {
		return Options{}, err
	}
	var o Options
	if o.ISOs, err = h.isos(l); err != nil {
		o.ISOs, o.ISOError = []ISO{}, err.Error()
	}
	if o.Networks, err = h.networks(l); err != nil {
		return o, err
	}
	_, memory, cpus, _, _, _, _, _, err := l.NodeGetInfo()
	if err != nil {
		return o, err
	}
	o.CPUs, o.Memory = int(cpus), int64(memory)<<10
	o.MemoryFree = freeMemory(l)
	o.DiskFree, err = h.imagesFree(l)
	return o, err
}

// freeMemory counts the disk cache as free: Linux gives it up when needed.
func freeMemory(l *libvirt.Libvirt) int64 {
	_, count, err := l.NodeGetMemoryStats(0, -1, 0)
	if err != nil {
		return 0
	}
	stats, _, err := l.NodeGetMemoryStats(count, -1, 0)
	if err != nil {
		return 0
	}
	var kb uint64
	for _, s := range stats {
		if s.Field == "free" || s.Field == "buffers" || s.Field == "cached" {
			kb += s.Value
		}
	}
	return int64(kb) << 10
}

var vmName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,49}$`)

const errName = Invalid("the name may only have letters, digits, dots, dashes and underscores (50 at most)")

func (s Spec) check(o Options) error {
	switch {
	case !vmName.MatchString(s.Name):
		return errName
	case !slices.ContainsFunc(o.ISOs, func(i ISO) bool { return i.Name == s.ISO }):
		return Invalid("this ISO no longer exists")
	case len(s.Disks) == 0:
		return Invalid("it needs a disk")
	case len(s.Disks) > maxDisks:
		return Invalid(fmt.Sprintf("%d disks at most", maxDisks))
	}
	if err := checkNetwork(s.Network, o); err != nil {
		return err
	}
	if err := checkNew(s.Disks, 0, o.DiskFree); err != nil {
		return err
	}
	return checkSize(s.CPUs, s.Memory, o)
}

func checkNetwork(network string, o Options) error {
	if strings.HasPrefix(network, "bridge:") {
		if !bridgeName.MatchString(network) {
			return Invalid("this is not the name of a bridge")
		}
	} else if network != "" && !slices.ContainsFunc(o.Networks, func(n Network) bool { return n.ID == network }) {
		return Invalid("this network no longer exists")
	}
	return nil
}

func checkSize(cpus int, memory int64, o Options) error {
	switch {
	case cpus < 1 || cpus > o.CPUs:
		return Invalid(fmt.Sprintf("CPUs: 1 to %d", o.CPUs))
	case memory < minMemory:
		return Invalid("memory: 128 MB at least")
	case memory > o.Memory:
		return Invalid("this is more memory than the host has")
	}
	return nil
}

// Create makes a virtual machine with empty disks and starts it from the ISO. When it
// does not start, nothing is left behind.
func (h *Host) Create(s Spec) (id string, err error) {
	done, err := h.change("")
	if err != nil {
		return "", err
	}
	defer done()
	o, err := h.Options()
	if err != nil {
		return "", err
	}
	if o.ISOError != "" {
		return "", errors.New(o.ISOError)
	}
	if err := s.check(o); err != nil {
		return "", err
	}
	l, err := h.connect()
	if err != nil {
		return "", err
	}
	if err := nameFree(l, s.Name); err != nil {
		return "", err
	}
	if name, ok := strings.CutPrefix(s.Network, "network:"); ok {
		if err := startNetwork(l, name); err != nil {
			return "", fmt.Errorf("network %s: %w", name, err)
		}
	}
	caps, err := l.ConnectGetCapabilities()
	if err != nil {
		return "", err
	}
	files, err := h.createDisks(l, s.Name, s.Disks, true)
	if err != nil {
		return "", err
	}
	defer func() {
		if err != nil {
			_ = deleteFiles(l, files)
		}
	}()
	iso := o.ISOs[slices.IndexFunc(o.ISOs, func(i ISO) bool { return i.Name == s.ISO })].path
	dom, err := l.DomainDefineXML(s.domain(files, iso, strings.Contains(caps, "<domain type='kvm'")))
	if err != nil {
		return "", err
	}
	if err = l.DomainCreate(dom); err != nil {
		if e := l.DomainUndefineFlags(dom, 0); e != nil {
			log.Printf("[vm] %s was left behind: %v", s.Name, e)
		}
		return "", fmt.Errorf("it did not start: %w", err)
	}
	log.Printf("[vm] created %s", s.Name)
	return hex.EncodeToString(dom.UUID[:]), nil
}

// startNetwork also makes the network start with the host, otherwise the virtual machine
// could not be started after a reboot.
func startNetwork(l *libvirt.Libvirt, name string) error {
	n, err := l.NetworkLookupByName(name)
	if err != nil {
		return err
	}
	active, err := l.NetworkIsActive(n)
	if err != nil || active == 1 {
		return err
	}
	if err := l.NetworkCreate(n); err != nil {
		return err
	}
	return l.NetworkSetAutostart(n, 1)
}

func escape(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// domain describes the virtual machine to libvirt. The first disk is first in the boot order:
// while it is empty the ISO starts, afterwards the installed system does.
func (s Spec) domain(files []string, iso string, kvm bool) string {
	kind, cpu := "qemu", ""
	if kvm {
		kind, cpu = "kvm", "<cpu mode='host-passthrough'/>"
	}
	disks := ""
	for i, file := range files {
		boot := ""
		if i == 0 {
			boot = "<boot order='1'/>"
		}
		disks += diskXML(file, "vd"+string(rune('a'+i)), boot) + "\n    "
	}
	return fmt.Sprintf(`<domain type='%s'>
  <name>%s</name>
  <memory unit='KiB'>%d</memory>
  <vcpu>%d</vcpu>
  <os><type arch='x86_64' machine='q35'>hvm</type></os>
  <features><acpi/><apic/></features>
  %s
  <clock offset='utc'/>
  <on_poweroff>destroy</on_poweroff>
  <on_reboot>restart</on_reboot>
  <on_crash>destroy</on_crash>
  <devices>
    %s<disk type='file' device='cdrom'>
      <driver name='qemu' type='raw'/>
      %s
      <target dev='sda' bus='sata'/>
      <readonly/>
      <boot order='2'/>
    </disk>
    %s
    <channel type='unix'><target type='virtio' name='org.qemu.guest_agent.0'/></channel>
    <input type='tablet' bus='usb'/>
    <graphics type='vnc'><listen type='socket'/></graphics>
    <video><model type='vga'>%s</model></video>
    <rng model='virtio'><backend model='random'>/dev/urandom</backend></rng>
  </devices>
</domain>`, kind, escape(s.Name), s.Memory>>10, s.CPUs, cpu, disks, isoSource(iso), interfaceXML(s.Network), resolution)
}
