package virt

import (
	"fmt"
	"log"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/digitalocean/go-libvirt"
)

// Folder is a place on the host for disks. The folders are libvirt storage pools: nothing
// about them is stored here.
type Folder struct {
	Path      string `json:"path"`
	Total     int64  `json:"total"`
	Free      int64  `json:"free"`
	Available bool   `json:"available"`
	Used      bool   `json:"used"` // a virtual machine has a disk in it
}

// The names tell the panel's own pools from others. One on another drive is called "mount":
// when that drive is not mounted and the folder is there all the same, the disks would
// silently end up on the system drive.
const (
	folderPool = "yrm_vm_folder_"
	mountPool  = "yrm_vm_mount_"
)

func isFolderPool(name string) bool {
	return strings.HasPrefix(name, folderPool) || strings.HasPrefix(name, mountPool)
}

// folders lists where disks can be, the standard folder first.
func (h *Host) folders(l *libvirt.Libvirt) ([]Folder, error) {
	images, err := h.pool(l, imagesDir, "default")
	if err != nil {
		return nil, fmt.Errorf("cannot use %s: %w", imagesDir, err)
	}
	_, total, _, free, err := l.StoragePoolGetInfo(images)
	if err != nil {
		return nil, err
	}
	out := []Folder{{Path: imagesDir, Total: int64(total), Free: int64(free), Available: true}}
	h.poolMu.Lock()
	defer h.poolMu.Unlock()
	pools, _, err := l.ConnectListAllStoragePools(1, 0)
	if err != nil {
		return nil, err
	}
	for _, p := range pools {
		if !isFolderPool(p.Name) {
			continue
		}
		f := Folder{Path: poolPath(l, p)}
		if f.Path == "" {
			continue
		}
		if capacity, free, err := openPool(l, p); err == nil && !(strings.HasPrefix(p.Name, mountPool) && capacity == total) {
			f.Total, f.Free, f.Available = int64(capacity), int64(free), true
		}
		out = append(out, f)
	}
	slices.SortFunc(out[1:], func(a, b Folder) int { return strings.Compare(a.Path, b.Path) })
	return out, nil
}

// openPool reads the folder again. It never creates one, unlike pool.
func openPool(l *libvirt.Libvirt, p libvirt.StoragePool) (total, free uint64, err error) {
	active, err := l.StoragePoolIsActive(p)
	if err != nil {
		return 0, 0, err
	}
	if active == 0 {
		err = l.StoragePoolCreate(p, 0)
	} else {
		err = l.StoragePoolRefresh(p, 0)
	}
	if err != nil {
		return 0, 0, err
	}
	_, total, _, free, err = l.StoragePoolGetInfo(p)
	return total, free, err
}

// Folders lists the folders for disks and whether they are in use.
func (h *Host) Folders() ([]Folder, error) {
	l, err := h.connect()
	if err != nil {
		return nil, err
	}
	folders, err := h.folders(l)
	if err != nil {
		return nil, err
	}
	doms, _, err := l.ConnectListAllDomains(1, 0)
	if err != nil {
		return nil, err
	}
	for _, d := range doms {
		desc, err := l.DomainGetXMLDesc(d, libvirt.DomainXMLInactive)
		if err != nil {
			return nil, err
		}
		files, err := diskFiles(desc)
		if err != nil {
			return nil, err
		}
		for _, file := range files {
			if i := indexFolder(folders, path.Dir(file)); i >= 0 {
				folders[i].Used = true
			}
		}
	}
	return folders, nil
}

func indexFolder(folders []Folder, dir string) int {
	return slices.IndexFunc(folders, func(f Folder) bool { return f.Path == dir })
}

func cleanFolder(dir string) (string, error) {
	dir = strings.TrimSpace(dir)
	if !path.IsAbs(dir) || path.Clean(dir) == "/" || strings.ContainsFunc(dir, func(r rune) bool { return r < ' ' }) {
		return "", Invalid("enter a full path, such as /data/vm")
	}
	return path.Clean(dir), nil
}

// AddFolder makes an existing folder of the host available for disks.
func (h *Host) AddFolder(dir string) error {
	dir, err := cleanFolder(dir)
	if err != nil {
		return err
	}
	if dir == h.isoDir {
		return Invalid("this folder is for the ISOs")
	}
	if isSystemFolder(dir) {
		return Invalid("this folder belongs to the system")
	}
	h.createMu.Lock()
	defer h.createMu.Unlock()
	l, err := h.connect()
	if err != nil {
		return err
	}
	folders, err := h.folders(l)
	if err != nil {
		return err
	}
	if indexFolder(folders, dir) >= 0 {
		return Invalid("this folder is already added")
	}
	h.poolMu.Lock()
	defer h.poolMu.Unlock()
	if err := h.checkReach(l, dir); err != nil {
		return err
	}
	total, err := addPool(l, dir, folderPool)
	if err != nil {
		return err
	}
	if int64(total) != folders[0].Total {
		if err := removePool(l, dir); err != nil {
			return err
		}
		if _, err := addPool(l, dir, mountPool); err != nil {
			return err
		}
	}
	log.Printf("[folders] added %s", dir)
	return nil
}

func addPool(l *libvirt.Libvirt, dir, prefix string) (total uint64, err error) {
	pools, _, err := l.ConnectListAllStoragePools(1, 0)
	if err != nil {
		return 0, err
	}
	n := 1
	for slices.ContainsFunc(pools, func(p libvirt.StoragePool) bool { return p.Name == prefix+strconv.Itoa(n) }) {
		n++
	}
	pool, err := l.StoragePoolDefineXML(fmt.Sprintf(`<pool type='dir'><name>%s%d</name><target><path>%s</path></target></pool>`,
		prefix, n, escape(dir)), 0)
	if err != nil {
		return 0, Invalid(err.Error()) // another pool has this folder
	}
	total, _, err = openPool(l, pool)
	if err == nil {
		err = l.StoragePoolSetAutostart(pool, 1)
	}
	if err != nil {
		_ = l.StoragePoolDestroy(pool)
		_ = l.StoragePoolUndefine(pool)
		return 0, Invalid(err.Error()) // usually it does not exist
	}
	return total, nil
}

// removePool forgets one of the panel's own pools. The files stay.
func removePool(l *libvirt.Libvirt, dir string) error {
	pools, _, err := l.ConnectListAllStoragePools(1, 0)
	if err != nil {
		return err
	}
	for _, p := range pools {
		if !isFolderPool(p.Name) || poolPath(l, p) != dir {
			continue
		}
		if active, err := l.StoragePoolIsActive(p); err != nil {
			return err
		} else if active == 1 {
			if err := l.StoragePoolDestroy(p); err != nil { // only stops it
				return err
			}
		}
		return l.StoragePoolUndefine(p)
	}
	return Invalid("this folder is no longer in the list")
}

// RemoveFolder takes a folder off the list. Nothing in it is deleted.
func (h *Host) RemoveFolder(dir string) error {
	h.createMu.Lock()
	defer h.createMu.Unlock()
	folders, err := h.Folders()
	if err != nil {
		return err
	}
	if i := indexFolder(folders, dir); i >= 0 && folders[i].Used {
		return Invalid("a virtual machine has a disk in this folder")
	}
	l, err := h.connect()
	if err != nil {
		return err
	}
	h.poolMu.Lock()
	defer h.poolMu.Unlock()
	if err := removePool(l, dir); err != nil {
		return err
	}
	log.Printf("[folders] removed %s", dir)
	return nil
}
