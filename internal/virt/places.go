package virt

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
)

// Place is a folder that exports can be kept in, as this panel sees it: the drives that are
// mounted into its container, under the same path as on the host.
type Place struct {
	Path    string   `json:"path"` // "" is the list of the drives
	Top     bool     `json:"top"`  // there is nothing above
	Free    int64    `json:"free"`
	Folders []string `json:"folders"` // full paths
	Files   []File   `json:"files"`
}

// File is one that may be an export.
type File struct {
	Path string `json:"path"`
	Size int64  `json:"size"`
}

const exportExt = ".tar"

// Mounted for other reasons, or by Docker itself.
var ownMounts = []string{"/app", "/dev", "/etc", "/init", "/lib", "/proc", "/run", "/sys", "/tmp", "/usr", "/var/run", "/var/lib/libvirt"}

func inside(dir, of string) bool {
	return dir == of || of == "/" || strings.HasPrefix(dir, of+"/")
}

// drivesOf picks the folders for exports out of all mount points.
func drivesOf(mounts []string) []string {
	mounts = slices.Clone(mounts)
	slices.Sort(mounts)
	out := []string{}
	for _, m := range mounts {
		if m == "/" || slices.ContainsFunc(ownMounts, func(own string) bool { return inside(m, own) }) ||
			slices.ContainsFunc(out, func(above string) bool { return inside(m, above) }) {
			continue
		}
		if info, err := os.Stat(m); err == nil && info.IsDir() {
			out = append(out, m)
		}
	}
	return out
}

func (h *Host) driveList() []string {
	if h.drives != nil {
		return h.drives
	}
	return drivesOf(mountPoints())
}

// openDrive opens the drive a path is on. Nothing outside of it can be reached, not even
// through a link.
func (h *Host) openDrive(file string) (root *os.Root, rel string, err error) {
	if !path.IsAbs(file) || path.Clean(file) != file {
		return nil, "", Invalid("this is not a folder for exports")
	}
	for _, drive := range h.driveList() {
		if !inside(file, drive) {
			continue
		}
		root, err := os.OpenRoot(drive)
		if err != nil {
			return nil, "", plain(err)
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(file, drive), "/")
		if rel == "" {
			rel = "."
		}
		return root, rel, nil
	}
	return nil, "", Invalid("this folder is not available")
}

// plain leaves out the technical part of an error about a file.
func plain(err error) error {
	var p *fs.PathError
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return Invalid("this no longer exists")
	case errors.Is(err, fs.ErrExist):
		return Invalid("this name is taken")
	case errors.As(err, &p):
		return Invalid(p.Err.Error())
	}
	return err
}

// OpenPlace lists a folder. An empty path stands for the drives, or the drive if there is one.
func (h *Host) OpenPlace(dir string) (Place, error) {
	drives := h.driveList()
	if dir == "" {
		if len(drives) != 1 {
			return Place{Top: true, Folders: drives, Files: []File{}}, nil
		}
		dir = drives[0]
	}
	root, rel, err := h.openDrive(dir)
	if err != nil {
		return Place{}, err
	}
	defer root.Close()
	f, err := root.Open(rel)
	if err != nil {
		return Place{}, plain(err)
	}
	defer f.Close()
	entries, err := f.ReadDir(-1)
	if err != nil {
		return Place{}, plain(err)
	}
	p := Place{Path: dir, Top: len(drives) == 1 && dir == drives[0], Free: freeSpace(f), Folders: []string{}, Files: []File{}}
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") || name == "lost+found" {
			continue
		}
		isFile := strings.EqualFold(path.Ext(name), exportExt)
		if !e.IsDir() && e.Type()&fs.ModeSymlink == 0 && !isFile {
			continue
		}
		info, err := root.Stat(path.Join(rel, name))
		if err != nil {
			continue // a link to elsewhere, or deleted meanwhile
		}
		if info.IsDir() {
			p.Folders = append(p.Folders, path.Join(dir, name))
		} else if isFile && info.Mode().IsRegular() {
			p.Files = append(p.Files, File{Path: path.Join(dir, name), Size: info.Size()})
		}
	}
	order := func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) }
	slices.SortFunc(p.Folders, order)
	slices.SortFunc(p.Files, func(a, b File) int { return order(a.Path, b.Path) })
	return p, nil
}

// MakeFolder creates a folder and returns its path.
func (h *Host) MakeFolder(dir, name string) (string, error) {
	if name == "" || len(name) > 200 || strings.HasPrefix(name, ".") || strings.ContainsAny(name, "/\\\x00\n\r") {
		return "", Invalid("this name cannot be used")
	}
	root, rel, err := h.openDrive(dir)
	if err != nil {
		return "", err
	}
	defer root.Close()
	target := path.Join(rel, name)
	if err := root.Mkdir(target, 0o755); err != nil {
		return "", plain(err)
	}
	inherit(root, rel, target, true)
	return path.Join(dir, name), nil
}

// inherit gives a new item the owner of the folder it is in: the panel runs as root, and
// nobody else could move or delete it. Best effort, FAT and NTFS have no owners.
func inherit(root *os.Root, parent, rel string, dir bool) {
	like, err := root.Stat(parent)
	if err != nil {
		return
	}
	mode := like.Mode().Perm()
	if dir {
		mode |= like.Mode() & fs.ModeSetgid
	} else {
		mode &= 0o666
	}
	if uid, gid, ok := ownerOf(like); ok {
		_ = root.Lchown(rel, uid, gid)
	}
	_ = root.Chmod(rel, mode) // after the owner, which clears setgid
}
