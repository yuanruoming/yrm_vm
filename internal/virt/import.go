package virt

import (
	"archive/tar"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/digitalocean/go-libvirt"
)

// Package is what an export holds, to be shown before the import.
type Package struct {
	Name      string  `json:"name"`
	CPUs      int     `json:"cpus"`
	Memory    int64   `json:"memory"`
	Disks     []int64 `json:"disks"` // their sizes
	Snapshots int     `json:"snapshots"`
	Need      int64   `json:"need"` // bytes on this host
	Free      int64   `json:"free"`
	Fits      bool    `json:"fits"`
}

const notAnExport = Invalid("this is not an export of a virtual machine")

// openExport reads the first part of an export. The disks come next.
func (h *Host) openExport(file string) (*os.File, *tar.Reader, Manifest, error) {
	fail := func(err error) (*os.File, *tar.Reader, Manifest, error) { return nil, nil, Manifest{}, err }
	root, err := h.openExports()
	if err != nil {
		return fail(err)
	}
	defer root.Close()
	// Anything but a plain file could block when it is opened.
	if info, err := root.Lstat(file); err != nil {
		return fail(plain(err))
	} else if !info.Mode().IsRegular() {
		return fail(notAnExport)
	}
	f, err := root.Open(file)
	if err != nil {
		return fail(plain(err))
	}
	t := tar.NewReader(f)
	m, err := readManifest(t)
	if err == nil {
		if info, e := f.Stat(); e != nil || info.Size() < m.length() {
			err = Invalid("the file is not complete")
		}
	}
	if err != nil {
		_ = f.Close()
		return fail(err)
	}
	return f, t, m, nil
}

func readJSONFile(t *tar.Reader, name string, into any) error {
	head, err := t.Next()
	if err != nil {
		return err
	}
	if head.Name != name || head.Typeflag != tar.TypeReg || head.Size > maxManifest {
		return errors.New("unexpected " + head.Name)
	}
	return json.NewDecoder(t).Decode(into)
}

func readManifest(t *tar.Reader) (Manifest, error) {
	var m Manifest
	if err := readJSONFile(t, manifestName, &m); err != nil || m.Version < 1 || m.Domain == "" {
		return m, notAnExport
	}
	if m.Version > manifestVersion {
		return m, Invalid("this export was made by a newer version")
	}
	if len(m.Disks) == 0 || len(m.Disks) > maxDisks {
		return m, notAnExport
	}
	for _, d := range m.Disks {
		if d.Len < qcow2Header || d.Size <= 0 || d.Len > 1<<50 {
			return m, notAnExport
		}
	}
	for _, desc := range m.definitions() {
		if err := checkPortable(desc); err != nil {
			return m, err
		}
	}
	return m, nil
}

// Inspect shows what is in an export.
func (h *Host) Inspect(file string) (Package, error) {
	f, _, m, err := h.openExport(file)
	if err != nil {
		return Package{}, err
	}
	_ = f.Close()
	x, err := readSize(m.Domain)
	if err != nil {
		return Package{}, err
	}
	p := Package{Name: m.Name, CPUs: x.CPUs, Memory: x.Memory << 10, Disks: []int64{}, Snapshots: len(m.Snapshots), Need: m.length()}
	for _, d := range m.Disks {
		p.Disks = append(p.Disks, d.Size)
	}
	l, err := h.connect()
	if err != nil {
		return p, err
	}
	p.Free, err = h.imagesFree(l)
	p.Fits = fits(p.Need, p.Free) == nil
	return p, err
}

func (h *Host) imagesFree(l *libvirt.Libvirt) (int64, error) {
	pool, err := h.pool(l, imagesDir, "default")
	if err != nil {
		return 0, fmt.Errorf("cannot use %s: %w", imagesDir, err)
	}
	_, _, _, free, err := l.StoragePoolGetInfo(pool)
	return int64(free), err
}

// Import starts to make a virtual machine out of an export. It is not turned on.
func (h *Host) Import(file, name string) error {
	if !vmName.MatchString(name) {
		return errName
	}
	done, err := h.change("")
	if err != nil {
		return err
	}
	defer done()
	h.jobMu.Lock()
	err = h.free()
	h.jobMu.Unlock()
	if err != nil {
		return err
	}
	l, err := h.connect()
	if err != nil {
		return err
	}
	if err := nameFree(l, name); err != nil {
		return err
	}
	f, t, m, err := h.openExport(file)
	if err != nil {
		return err
	}
	free, err := h.imagesFree(l)
	if err == nil {
		err = fits(m.length(), free)
	}
	if err != nil {
		_ = f.Close()
		return err
	}
	// The files are created now, so that nothing else takes their names.
	lengths := []Disk{}
	for _, d := range m.Disks {
		lengths = append(lengths, Disk{Size: d.Len})
	}
	files, err := h.newFiles(l, name, len(lengths), true)
	if err != nil {
		_ = f.Close()
		return err
	}
	job := Job{Kind: "import", Name: name, File: file, Total: m.length(), files: files}
	h.recordJob(job)
	if err := h.createFiles(l, files, lengths, "raw"); err != nil {
		h.dropRecord(jobRecord)
		_ = f.Close()
		return err
	}
	err = h.begin(job, func(w *work) error {
		defer f.Close()
		err := w.importInto(t, m, name, files)
		if err != nil {
			h.dropFiles(files)
		}
		return err
	})
	if err != nil {
		_ = f.Close()
		_ = deleteFiles(l, files)
		h.dropRecord(jobRecord)
	}
	return err
}

func noVolume(err error) bool {
	var e libvirt.Error
	return errors.As(err, &e) && e.Code == uint32(libvirt.ErrNoStorageVol)
}

// dropFiles deletes the disks of an import that failed, also when libvirt was restarted.
func (h *Host) dropFiles(files []string) {
	files = slices.Clone(files)
	for try := 0; ; try++ {
		l, err := h.connect()
		if err == nil {
			files = slices.DeleteFunc(files, func(file string) bool {
				vol, err := l.StorageVolLookupByPath(file)
				if err != nil {
					return noVolume(err)
				}
				return l.StorageVolDelete(vol, 0) == nil
			})
		}
		if len(files) == 0 {
			return
		}
		if try == 15 {
			log.Printf("[import] left behind: %s", strings.Join(files, ", "))
			return
		}
		time.Sleep(300 * time.Millisecond)
	}
}

func (w *work) importInto(t *tar.Reader, m Manifest, name string, files []string) error {
	sums, paths := map[string]string{}, map[string]string{}
	l, err := w.h.connect()
	if err != nil {
		return err
	}
	for i, disk := range m.Disks {
		head, err := t.Next()
		if err != nil || head.Name != disk.File || head.Size != disk.Len || head.Typeflag != tar.TypeReg {
			return Invalid("the file is damaged")
		}
		vol, err := l.StorageVolLookupByPath(files[i])
		if err != nil {
			return err
		}
		sum := sha256.New()
		if err := w.upload(vol, io.TeeReader(t, sum), disk.Len); err != nil {
			return err
		}
		sums[disk.File] = hex.EncodeToString(sum.Sum(nil))
		paths[disk.Path] = files[i]
	}
	want := map[string]string{}
	if err := readJSONFile(t, sumsName, &want); err != nil {
		return Invalid("the file is not complete")
	}
	for name, sum := range sums {
		if want[name] != sum {
			return Invalid("the file is damaged")
		}
	}

	h := w.h
	h.createMu.Lock()
	defer h.createMu.Unlock()
	if err := w.seal(); err != nil {
		return err
	}
	if l, err = h.connect(); err != nil { // it may have been restarted
		return err
	}
	// Now libvirt sees what the files really are.
	if _, err := h.pool(l, imagesDir, "default"); err != nil {
		return err
	}
	for i, disk := range m.Disks {
		if v, err := readVolume(l, files[i]); err != nil {
			return err
		} else if v.size != disk.Size {
			return Invalid("the file is damaged")
		}
	}
	if err := nameFree(l, name); err != nil {
		return err
	}
	id := identity{name: name, files: paths}
	if id.uuid, id.macs, err = unique(l, m); err != nil {
		return err
	}
	desc, err := id.apply(m.Domain)
	if err != nil {
		return err
	}
	d, err := l.DomainDefineXML(desc)
	if err != nil {
		return err
	}
	for _, s := range m.Snapshots {
		flags := libvirt.DomainSnapshotCreateRedefine
		if s.Current {
			flags |= libvirt.DomainSnapshotCreateCurrent
		}
		desc, err := id.applySnapshot(s.XML)
		if err == nil {
			_, err = l.DomainSnapshotCreateXML(d, desc, uint32(flags))
		}
		if err != nil {
			if e := l.DomainUndefineFlags(d, libvirt.DomainUndefineSnapshotsMetadata); e != nil {
				log.Printf("[import] %s was left behind: %v", name, e)
			}
			return fmt.Errorf("its snapshots could not be imported: %w", err)
		}
	}
	if networks, err := networksOf(desc); err == nil {
		for _, n := range networks {
			if err := startNetwork(l, n); err != nil {
				log.Printf("[import] network %s of %s: %v", n, name, err) // another can be chosen in Edit
			}
		}
	}
	return nil
}

func nameFree(l *libvirt.Libvirt, name string) error {
	if _, err := l.DomainLookupByName(name); err == nil {
		return Invalid("there already is a virtual machine with this name")
	} else if !libvirt.IsNotFound(err) {
		return err
	}
	return nil
}

// unique keeps the UUID and the MAC addresses, so that the system inside notices nothing,
// unless another virtual machine has them.
func unique(l *libvirt.Libvirt, m Manifest) (uuid string, macs map[string]string, err error) {
	var x struct {
		UUID string `xml:"uuid"`
	}
	if err := xml.Unmarshal([]byte(m.Domain), &x); err != nil {
		return "", nil, err
	}
	raw, err := hex.DecodeString(strings.ReplaceAll(strings.TrimSpace(x.UUID), "-", ""))
	taken := map[string]bool{}
	fresh := err != nil || len(raw) != 16
	doms, _, err := l.ConnectListAllDomains(1, 0)
	if err != nil {
		return "", nil, err
	}
	for _, d := range doms {
		fresh = fresh || slices.Equal(d.UUID[:], raw)
		desc, err := l.DomainGetXMLDesc(d, libvirt.DomainXMLInactive)
		if err != nil {
			return "", nil, err
		}
		for _, mac := range macAddress.FindAllStringSubmatch(desc, -1) {
			taken[strings.ToLower(mac[1])] = true
		}
	}
	if fresh {
		raw = make([]byte, 16)
		_, _ = rand.Read(raw)
		raw[6], raw[8] = raw[6]&0x0f|0x40, raw[8]&0x3f|0x80
	}
	macs = map[string]string{}
	for _, desc := range m.definitions() {
		for _, mac := range macAddress.FindAllStringSubmatch(desc, -1) {
			old := strings.ToLower(mac[1])
			if !taken[old] || macs[old] != "" {
				continue
			}
			b := make([]byte, 3)
			_, _ = rand.Read(b)
			macs[old] = fmt.Sprintf("52:54:00:%02x:%02x:%02x", b[0], b[1], b[2])
		}
	}
	return fmt.Sprintf("%x-%x-%x-%x-%x", raw[:4], raw[4:6], raw[6:8], raw[8:10], raw[10:]), macs, nil
}
