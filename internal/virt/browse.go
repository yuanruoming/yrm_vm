package virt

import (
	"encoding/xml"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/digitalocean/go-libvirt"
)

// Blocked says that virtual machines cannot reach a folder. They do not run as root, and so
// need the right to pass through each folder on the way. The panel does not change that by
// itself: libvirt can only set a whole mode, and silently clears setgid and sticky.
type Blocked struct {
	Folder  string
	Command string // for the host
}

func (e Blocked) Error() string {
	return "virtual machines cannot reach " + e.Folder + ". Run this on the host: " + e.Command
}

const browsePool = "yrm_vm_browse"

// Folders of the system itself: never a place for disks, and some cannot even be read.
var systemFolders = []string{"bin", "boot", "dev", "etc", "lib", "lib32", "lib64", "libx32", "lost+found", "proc", "root", "run", "sbin", "sys", "tmp", "usr"}

func isSystemFolder(dir string) bool {
	top, _, _ := strings.Cut(strings.TrimPrefix(dir, "/"), "/")
	return slices.Contains(systemFolders, top)
}

// Browse lists the folders in a folder of the host.
func (h *Host) Browse(dir string) ([]string, error) {
	if !path.IsAbs(dir) || path.Clean(dir) != dir || isSystemFolder(dir) {
		return nil, Invalid("this folder cannot be opened")
	}
	l, err := h.connect()
	if err != nil {
		return nil, err
	}
	h.poolMu.Lock()
	defer h.poolMu.Unlock()
	out := []string{}
	err = readFolder(l, dir, func(p libvirt.StoragePool) error {
		vols, _, err := l.StoragePoolListAllVolumes(p, 1, 0)
		if err != nil {
			return err
		}
		for _, v := range vols {
			if strings.HasPrefix(v.Name, ".") || isSystemFolder(path.Join(dir, v.Name)) {
				continue
			}
			kind, _, _, err := l.StorageVolGetInfo(v)
			if err == nil && libvirt.StorageVolType(kind) == libvirt.StorageVolDir {
				out = append(out, v.Name)
			}
		}
		return nil
	})
	slices.SortFunc(out, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	return out, err
}

// readFolder looks into any folder through a pool that only exists meanwhile. libvirt allows
// one pool for a folder, so one that is there already is used. The caller holds poolMu.
func readFolder(l *libvirt.Libvirt, dir string, read func(libvirt.StoragePool) error) error {
	pools, _, err := l.ConnectListAllStoragePools(1, 0)
	if err != nil {
		return err
	}
	for _, p := range pools {
		if p.Name == browsePool { // left from a panel that was stopped
			_ = l.StoragePoolDestroy(p)
			continue
		}
		if active, err := l.StoragePoolIsActive(p); err == nil && active == 1 && poolPath(l, p) == dir {
			if err := l.StoragePoolRefresh(p, 0); err != nil {
				return Invalid(err.Error())
			}
			return read(p)
		}
	}
	p, err := l.StoragePoolCreateXML(fmt.Sprintf(`<pool type='dir'><name>%s</name><target><path>%s</path></target></pool>`, browsePool, escape(dir)), 0)
	if err != nil {
		return Invalid(err.Error()) // usually it does not exist
	}
	defer func() { _ = l.StoragePoolDestroy(p) }()
	return read(p)
}

type permissions struct {
	Mode  string `xml:"target>permissions>mode"`
	Owner int    `xml:"target>permissions>owner"`
	Group int    `xml:"target>permissions>group"`
}

// class returns the letter for chmod when a user cannot pass through a folder, or "". Only
// one of the three classes counts: a group without the right is not helped by the others.
func (p permissions) class(uid, gid int) (string, error) {
	mode, err := strconv.ParseUint(p.Mode, 8, 32)
	if err != nil {
		return "", err
	}
	class, bit := "o", uint64(0o001)
	if uid == p.Owner {
		class, bit = "u", 0o100
	} else if gid == p.Group {
		class, bit = "g", 0o010
	}
	if uid == 0 || mode&bit != 0 {
		return "", nil
	}
	return class, nil
}

var baseLabel = regexp.MustCompile(`<baselabel type=['"](?:kvm|qemu)['"]>\+(\d+):\+(\d+)</baselabel>`)

// machineUser is who the virtual machines run as.
func machineUser(caps string) (uid, gid int, ok bool) {
	m := baseLabel.FindStringSubmatch(caps)
	if m == nil {
		return 0, 0, false
	}
	uid, _ = strconv.Atoi(m[1])
	gid, _ = strconv.Atoi(m[2])
	return uid, gid, true
}

// capabilities can take libvirt seconds to find out. They only change when it is restarted,
// and then there is a new connection.
func (h *Host) capabilities(l *libvirt.Libvirt) (string, error) {
	h.capsMu.Lock()
	defer h.capsMu.Unlock()
	if h.capsOf == l {
		return h.caps, nil
	}
	caps, err := l.ConnectGetCapabilities()
	if err == nil {
		h.capsOf, h.caps = l, caps
	}
	return caps, err
}

// checkReach returns Blocked when virtual machines cannot get to a folder. The caller holds
// poolMu.
func (h *Host) checkReach(l *libvirt.Libvirt, dir string) error {
	caps, err := h.capabilities(l)
	if err != nil {
		return err
	}
	uid, gid, ok := machineUser(caps)
	if !ok {
		return nil
	}
	blocked := map[string][]string{}
	for at := dir; at != "/"; at = path.Dir(at) {
		err := readFolder(l, at, func(p libvirt.StoragePool) error {
			desc, err := l.StoragePoolGetXMLDesc(p, 0)
			if err != nil {
				return err
			}
			var perm permissions
			if err := xml.Unmarshal([]byte(desc), &perm); err != nil {
				return err
			}
			class, err := perm.class(uid, gid)
			if class != "" {
				blocked[class] = append([]string{at}, blocked[class]...)
			}
			return err
		})
		if err != nil {
			return err
		}
	}
	if len(blocked) == 0 {
		return nil
	}
	return Blocked{Folder: dir, Command: chmodCommand(blocked)}
}

func chmodCommand(blocked map[string][]string) string {
	commands := []string{}
	for _, class := range []string{"u", "g", "o"} {
		if len(blocked[class]) == 0 {
			continue
		}
		c := "sudo chmod " + class + "+x"
		for _, dir := range blocked[class] {
			c += " " + shellQuote(dir)
		}
		commands = append(commands, c)
	}
	return strings.Join(commands, " && ")
}

var plainPath = regexp.MustCompile(`^[A-Za-z0-9/._+-]+$`)

func shellQuote(s string) string {
	if plainPath.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// explain turns "Permission denied" into what to do about it.
func (h *Host) explain(l *libvirt.Libvirt, files []string, err error) error {
	if err == nil || !strings.Contains(err.Error(), "Permission denied") {
		return err
	}
	h.poolMu.Lock()
	defer h.poolMu.Unlock()
	for _, file := range files {
		if blocked, ok := h.checkReach(l, path.Dir(file)).(Blocked); ok {
			return blocked
		}
	}
	return err
}
