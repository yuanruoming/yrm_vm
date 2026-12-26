package virt

import (
	"archive/tar"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"slices"
	"time"

	"github.com/digitalocean/go-libvirt"
)

// volume is a disk file as libvirt sees it.
type volume struct {
	vol      libvirt.StorageVol
	size     int64 // of the disk
	length   int64 // of the file
	modified string
}

func readVolume(l *libvirt.Libvirt, file string) (volume, error) {
	vol, err := l.StorageVolLookupByPath(file)
	if err != nil {
		return volume{}, Invalid(file + " is missing")
	}
	desc, err := l.StorageVolGetXMLDesc(vol, 0)
	if err != nil {
		return volume{}, err
	}
	var x struct {
		Capacity int64 `xml:"capacity"`
		Physical int64 `xml:"physical"`
		Format   struct {
			Type string `xml:"type,attr"`
		} `xml:"target>format"`
		Modified string `xml:"target>timestamps>mtime"`
		Backing  string `xml:"backingStore>path"`
	}
	if err := xml.Unmarshal([]byte(desc), &x); err != nil {
		return volume{}, err
	}
	if x.Format.Type != "qcow2" || x.Backing != "" || x.Physical <= 0 {
		return volume{}, Invalid(path.Base(file) + " is not a complete disk in the format qcow2")
	}
	return volume{vol: vol, size: x.Capacity, length: x.Physical, modified: x.Modified}, nil
}

// manifest describes a virtual machine that is off, with its snapshots.
func (h *Host) manifest(l *libvirt.Libvirt, d libvirt.Domain) (Manifest, []volume, error) {
	m := Manifest{Version: manifestVersion, Name: d.Name, Created: time.Now().Unix(), Snapshots: []ManifestSnapshot{}}
	fail := func(err error) (Manifest, []volume, error) { return Manifest{}, nil, err }
	desc, err := l.DomainGetXMLDesc(d, libvirt.DomainXMLInactive|libvirt.DomainXMLSecure)
	if err != nil {
		return fail(err)
	}
	m.Domain = withoutISO(desc)
	list, _, err := l.DomainListAllSnapshots(d, 1, 0)
	if err != nil {
		return fail(err)
	}
	for _, s := range list {
		desc, err := l.DomainSnapshotGetXMLDesc(s, uint32(libvirt.DomainSnapshotXMLSecure))
		if err != nil {
			return fail(err)
		}
		if externalState.MatchString(desc) {
			return fail(Invalid(`the snapshot "` + s.Name + `" is kept in other files`))
		}
		current, err := l.DomainSnapshotIsCurrent(s, 0)
		if err != nil {
			return fail(err)
		}
		desc = snapshotDomains.ReplaceAllStringFunc(desc, withoutISO)
		m.Snapshots = append(m.Snapshots, ManifestSnapshot{XML: desc, Current: current == 1})
	}
	if m.Snapshots, err = inOrder(m.Snapshots); err != nil {
		return fail(err)
	}
	disks, err := h.disks(l, d)
	if err != nil {
		return fail(err)
	}
	vols, have := []volume{}, []string{}
	for i, disk := range disks {
		if disk.Fixed {
			return fail(Invalid(disk.Path + " is elsewhere or in use by another virtual machine"))
		}
		v, err := readVolume(l, disk.Path)
		if err != nil {
			return fail(err)
		}
		vols, have = append(vols, v), append(have, disk.Path)
		m.Disks = append(m.Disks, ManifestDisk{File: fmt.Sprintf("disk-%d.qcow2", i+1), Path: disk.Path, Size: v.size, Len: v.length})
	}
	if len(m.Disks) == 0 {
		return fail(Invalid("it has no disk"))
	}
	for _, desc := range m.definitions() {
		if err := checkPortable(desc); err != nil {
			return fail(err)
		}
		files, err := diskFiles(desc)
		if err != nil {
			return fail(err)
		}
		for _, f := range files {
			if !slices.Contains(have, f) {
				return fail(Invalid("a snapshot needs " + f + ", which it no longer has"))
			}
		}
	}
	return m, vols, nil
}

// ExportSize is about how large an export becomes. It also finds out whether one is possible.
func (h *Host) ExportSize(id string) (int64, error) {
	l, d, err := h.find(id)
	if err != nil {
		return 0, err
	}
	m, _, err := h.manifest(l, d)
	return m.length(), err
}

// Export starts to write a virtual machine that is off into a new file in dir.
func (h *Host) Export(id, dir string) error {
	h.createMu.Lock()
	defer h.createMu.Unlock()
	l, d, err := h.find(id)
	if err != nil {
		return err
	}
	// Nobody may start it between the check and the beginning.
	h.startMu.Lock()
	defer h.startMu.Unlock()
	if err := h.mustBeOff(l, d); err != nil {
		return err
	}
	m, vols, err := h.manifest(l, d)
	if err != nil {
		return err
	}
	root, rel, err := h.openDrive(dir)
	if err != nil {
		return err
	}
	keep := false
	defer func() {
		if !keep {
			_ = root.Close()
		}
	}()
	folder, err := root.Open(rel)
	if err != nil {
		return plain(err)
	}
	info, err := folder.Stat()
	free := freeSpace(folder)
	_ = folder.Close()
	if err != nil || !info.IsDir() {
		return Invalid("this is not a folder")
	}
	if m.length()+maxManifest > free {
		return Invalid("this drive does not have that much free space")
	}
	name, out, err := newExport(root, rel, d.Name+"_"+time.Now().Format("2006-01-02"))
	if err != nil {
		return plain(err)
	}
	part := path.Join(rel, name+partExt)
	err = h.begin(Job{Kind: "export", VM: id, Name: d.Name, File: path.Join(dir, name), Total: m.length()}, func(w *work) error {
		defer root.Close()
		err := w.export(out, m, vols, d)
		if e := out.Close(); err == nil {
			err = e
		}
		if err == nil {
			inherit(root, rel, part, false)
			if _, e := root.Lstat(path.Join(rel, name)); !errors.Is(e, fs.ErrNotExist) {
				err = Invalid(name + " was created by someone else meanwhile")
			} else {
				err = root.Rename(part, path.Join(rel, name))
			}
		}
		if err != nil {
			_ = root.Remove(part)
		}
		return err
	})
	if err != nil {
		_ = out.Close()
		_ = root.Remove(part)
		return err
	}
	keep = true
	return nil
}

const partExt = ".part" // until it is complete

// newExport opens a file under a name that is not taken.
func newExport(root *os.Root, dir, base string) (string, *os.File, error) {
	for n := 1; ; n++ {
		name := base + exportExt
		if n > 1 {
			name = fmt.Sprintf("%s-%d%s", base, n, exportExt)
		}
		if _, err := root.Lstat(path.Join(dir, name)); err == nil {
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", nil, err
		}
		f, err := root.OpenFile(path.Join(dir, name+partExt), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		return name, f, err
	}
}

func writeJSONFile(t *tar.Writer, name string, v any, at time.Time) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := t.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(data)), ModTime: at}); err != nil {
		return err
	}
	_, err = t.Write(data)
	return err
}

func (w *work) export(out *os.File, m Manifest, vols []volume, d libvirt.Domain) error {
	at := time.Unix(m.Created, 0)
	t := tar.NewWriter(out)
	if err := writeJSONFile(t, manifestName, m, at); err != nil {
		return plain(err)
	}
	sums := map[string]string{}
	for i, disk := range m.Disks {
		if err := t.WriteHeader(&tar.Header{Name: disk.File, Mode: 0o600, Size: disk.Len, ModTime: at}); err != nil {
			return plain(err)
		}
		sum := sha256.New()
		if err := w.download(vols[i].vol, io.MultiWriter(t, sum), disk.Len); err != nil {
			return err
		}
		sums[disk.File] = hex.EncodeToString(sum.Sum(nil))
	}
	// The panel keeps it from starting, but virsh could: then the disks do not fit together.
	l, err := w.h.connect()
	if err != nil {
		return err
	}
	if active, err := l.DomainIsActive(d); err != nil {
		return err
	} else if active == 1 {
		return Invalid("it was started meanwhile")
	}
	if _, err := w.h.pool(l, imagesDir, "default"); err != nil {
		return err
	}
	for i, disk := range m.Disks {
		if now, err := readVolume(l, disk.Path); err != nil {
			return err
		} else if now.modified != vols[i].modified || now.length != vols[i].length {
			return Invalid("its disks were changed meanwhile")
		}
	}
	if err := writeJSONFile(t, sumsName, sums, at); err != nil {
		return plain(err)
	}
	if err := t.Close(); err != nil {
		return plain(err)
	}
	if err := out.Sync(); err != nil {
		return plain(err)
	}
	return w.seal()
}
