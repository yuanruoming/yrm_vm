package virt

import (
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"io"
	"regexp"
	"slices"
	"strings"
)

// Manifest is the first file in an export; the disks follow. The definitions keep their old
// paths, which Disks connects to the files.
type Manifest struct {
	Version   int                `json:"version"`
	Name      string             `json:"name"`
	Created   int64              `json:"created"` // Unix seconds
	Domain    string             `json:"domain"`
	Snapshots []ManifestSnapshot `json:"snapshots"` // each after the one it is based on
	Disks     []ManifestDisk     `json:"disks"`
}

type ManifestSnapshot struct {
	XML     string `json:"xml"`
	Current bool   `json:"current"`
}

type ManifestDisk struct {
	File string `json:"file"` // in the export
	Path string `json:"path"` // in the definitions
	Size int64  `json:"size"` // bytes the virtual machine sees
	Len  int64  `json:"len"`  // bytes of the file
}

const (
	manifestName    = "vm.json"
	manifestVersion = 1
	maxManifest     = 32 << 20
	sumsName        = "sha256.json" // last: an export without it is not complete
)

func (m Manifest) length() (n int64) {
	for _, d := range m.Disks {
		n += d.Len
	}
	return n
}

// definitions returns the domain and those in the snapshots.
func (m Manifest) definitions() []string {
	out := []string{m.Domain}
	for _, s := range m.Snapshots {
		out = append(out, snapshotDomains.FindAllString(s.XML, -1)...)
	}
	return out
}

var (
	snapshotDomains = regexp.MustCompile(`(?s)<(?:domain|inactiveDomain)\b.*?</(?:domain|inactiveDomain)>`)
	nameElement     = regexp.MustCompile(`<name>[^<]*</name>`)
	uuidElement     = regexp.MustCompile(`<uuid>[^<]*</uuid>`)
	emulatorElement = regexp.MustCompile(`\s*<emulator>[^<]*</emulator>`)
	macAddress      = regexp.MustCompile(`<mac address=['"]([0-9A-Fa-f:]{17})['"]`)
	parentName      = regexp.MustCompile(`(?s)<parent>\s*<name>([^<]*)</name>`)
	externalState   = regexp.MustCompile(`\bsnapshot=['"]external['"]`)
)

// Parts that depend on the host, or live in files that are not exported.
var notPortable = map[string]string{
	"nvram": "UEFI", "tpm": "a TPM", "hostdev": "a device of the host", "filesystem": "a folder of the host",
	"kernel": "a kernel of the host", "initrd": "a kernel of the host", "script": "a script of the host",
	"shmem": "shared memory", "pstore": "a file of the host", "nvdimm": "a file of the host",
}

// checkPortable refuses what would not work elsewhere, both when exporting and importing:
// an export must not be able to reach other files of the host.
func checkPortable(desc string) error {
	files, err := diskFiles(desc)
	if err != nil {
		return err
	}
	for _, block := range diskBlock.FindAllString(desc, -1) {
		if isCDROM(block) {
			continue
		}
		ok, err := ownQcow2(block)
		if err != nil {
			return err
		}
		if !ok || !slices.Contains(files, blockFile(block)) {
			return Invalid("it has a disk that is not a file of its own in the format qcow2")
		}
	}
	dec := xml.NewDecoder(strings.NewReader(desc))
	in := []string{}
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		switch e := tok.(type) {
		case xml.EndElement:
			in = in[:len(in)-1]
		case xml.StartElement:
			name := e.Name.Local
			if name == "metadata" {
				if err := dec.Skip(); err != nil {
					return err
				}
				continue
			}
			if e.Name.Space != "" {
				return Invalid("it has settings made by hand for QEMU")
			}
			if what := notPortable[name]; what != "" {
				return Invalid("it uses " + what + ", which cannot be exported")
			}
			if name == "source" && !slices.Contains(in, "disk") && !slices.Contains(in, "interface") {
				for _, a := range e.Attr {
					if a.Name.Local == "path" || a.Name.Local == "file" || a.Name.Local == "dev" {
						return Invalid("it uses " + a.Value + " of the host, which cannot be exported")
					}
				}
			}
			in = append(in, name)
		}
	}
}

// ownQcow2 tells whether a disk is in the format qcow2 and does not continue in another file.
// An empty <backingStore/> says that it does not.
func ownQcow2(block string) (bool, error) {
	var disk struct {
		Drivers []struct {
			Type string `xml:"type,attr"`
		} `xml:"driver"`
		Backing []struct {
			Inside string `xml:",innerxml"`
			Type   string `xml:"type,attr"`
		} `xml:"backingStore"`
	}
	if err := xml.Unmarshal([]byte(block), &disk); err != nil {
		return false, err
	}
	for _, b := range disk.Backing {
		if b.Type != "" || strings.TrimSpace(b.Inside) != "" {
			return false, nil
		}
	}
	return len(disk.Drivers) == 1 && disk.Drivers[0].Type == "qcow2", nil
}

// withoutISO empties the CD drives: ISOs are not part of an export.
func withoutISO(desc string) string {
	return diskBlock.ReplaceAllStringFunc(desc, func(block string) string {
		if isCDROM(block) {
			return sourceElement.ReplaceAllString(block, "")
		}
		return block
	})
}

// identity is what an imported virtual machine is called here.
type identity struct {
	name, uuid string
	files      map[string]string // old path → new path
	macs       map[string]string // old → new, only those that are taken
}

// apply rewrites a definition.
func (id identity) apply(desc string) (string, error) {
	missing := ""
	desc = diskBlock.ReplaceAllStringFunc(withoutISO(desc), func(block string) string {
		if isCDROM(block) {
			return block
		}
		file, ok := id.files[blockFile(block)]
		if !ok {
			missing = blockFile(block)
			return block
		}
		block = sourceElement.ReplaceAllString(block, "")
		at := targetElement.FindStringIndex(block)
		if at == nil {
			missing = file
			return block
		}
		return block[:at[0]] + "<source file='" + escape(file) + "'/>" + block[at[0]:]
	})
	if missing != "" {
		return "", Invalid("the disk " + missing + " is not in the export")
	}
	desc = emulatorElement.ReplaceAllString(desc, "") // libvirt fills in the one of this host
	desc = replaceFirst(nameElement, desc, "<name>"+escape(id.name)+"</name>")
	desc = replaceFirst(uuidElement, desc, "<uuid>"+id.uuid+"</uuid>")
	desc = macAddress.ReplaceAllStringFunc(desc, func(s string) string {
		old := macAddress.FindStringSubmatch(s)[1]
		if mac := id.macs[strings.ToLower(old)]; mac != "" {
			return "<mac address='" + mac + "'"
		}
		return s
	})
	return desc, nil
}

// applySnapshot rewrites the definitions within a snapshot.
func (id identity) applySnapshot(desc string) (string, error) {
	var failed error
	out := snapshotDomains.ReplaceAllStringFunc(desc, func(dom string) string {
		dom, err := id.apply(dom)
		if err != nil {
			failed = err
		}
		return dom
	})
	return out, failed
}

func replaceFirst(re *regexp.Regexp, s, with string) string {
	at := re.FindStringIndex(s)
	if at == nil {
		return s
	}
	return s[:at[0]] + with + s[at[1]:]
}

// inOrder puts each snapshot after the one it is based on: libvirt wants to know that first.
func inOrder(list []ManifestSnapshot) ([]ManifestSnapshot, error) {
	out, known := []ManifestSnapshot{}, map[string]bool{}
	for len(out) < len(list) {
		before := len(out)
		for _, s := range list {
			snap, err := readSnapshot(s.XML)
			if err != nil {
				return nil, err
			}
			parent := ""
			if m := parentName.FindStringSubmatch(s.XML); m != nil {
				parent = unescape(m[1])
			}
			if known[snap.Name] || (parent != "" && !known[parent]) {
				continue
			}
			known[snap.Name] = true
			out = append(out, s)
		}
		if len(out) == before {
			return nil, errors.New("the snapshots do not fit together")
		}
	}
	return out, nil
}

const qcow2Header = 104

// checkQcow2 looks at the start of a disk file. One that continues in another file is refused:
// that file is not in the export, and could be any file of the host.
func checkQcow2(head []byte) error {
	if len(head) < 72 || !bytes.HasPrefix(head, []byte("QFI\xfb")) {
		return Invalid("a disk is not in the format qcow2")
	}
	if binary.BigEndian.Uint64(head[8:]) != 0 {
		return Invalid("a disk depends on another file")
	}
	if version := binary.BigEndian.Uint32(head[4:]); version >= 3 {
		if len(head) < 80 {
			return Invalid("a disk is not in the format qcow2")
		}
		if binary.BigEndian.Uint64(head[72:])&4 != 0 {
			return Invalid("a disk keeps its data in another file")
		}
	}
	return nil
}
