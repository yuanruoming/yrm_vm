package virt

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/digitalocean/go-libvirt"
)

// What the panel is doing is written down next to the exports: when it is killed in the
// middle, or the host loses power, the next start puts things right.
const (
	jobRecord     = ".job.json"
	restoreRecord = ".restore.json"
)

var (
	errStopped = errors.New("the panel was restarted")
	partName   = regexp.MustCompile(`_\d{4}-\d{2}-\d{2}(-\d+)?\.tar\.part$`)
)

// startedJob is an export or import that has begun.
type startedJob struct {
	Job   Job      `json:"job"`
	Files []string `json:"files"` // the disks an import makes
}

// restoring is a virtual machine that goes back to a snapshot.
type restoring struct {
	VM     string `json:"vm"`
	Before string `json:"before"` // its definition
}

func (h *Host) recordJob(j Job) {
	j.Stopped = time.Now().Unix()
	h.record(jobRecord, startedJob{j, j.files})
}

// record is best effort: without it only the cleaning up after a crash is missing.
func (h *Host) record(name string, v any) {
	if h.exports == "" {
		return
	}
	if err := h.writeRecord(name, v); err != nil {
		log.Printf("[vm] %s was not written: %v", name, err)
	}
}

func (h *Host) writeRecord(name string, v any) error {
	root, err := h.openExports()
	if err != nil {
		return err
	}
	defer root.Close()
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	temp := name + ".new"
	f, err := root.OpenFile(temp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = root.Rename(temp, name)
	}
	if err != nil {
		_ = root.Remove(temp)
		return err
	}
	return syncFolder(root)
}

func (h *Host) dropRecord(name string) {
	if root, err := os.OpenRoot(h.exports); err == nil {
		_ = root.Remove(name)
		_ = root.Close()
	}
}

// recall reads what the last run of the panel did not finish, and deletes its incomplete
// exports. Nothing runs yet.
func (h *Host) recall() {
	root, err := os.OpenRoot(h.exports)
	if h.exports == "" || err != nil {
		return
	}
	defer root.Close()
	folder, err := root.Open(".")
	if err != nil {
		return
	}
	names, _ := folder.Readdirnames(-1)
	_ = folder.Close()
	for _, name := range names {
		if partName.MatchString(name) {
			log.Printf("[export] %s is not complete, deleting it: %v", name, root.Remove(name))
		}
	}
	read := func(name string, into any) bool {
		data, err := root.ReadFile(name)
		if err != nil {
			return false
		}
		if err := json.Unmarshal(data, into); err != nil {
			log.Printf("[vm] %s: %v", name, err)
			_ = root.Remove(name)
			return false
		}
		return true
	}
	var j startedJob
	if read(jobRecord, &j) {
		j.Job.Error = errStopped.Error()
		h.job, h.cut = &j.Job, &j
	}
	var r restoring
	if read(restoreRecord, &r) {
		h.restore = &r
	}
}

// change waits for its turn to change something, and first settles what recall found. A
// restore that cannot be settled only holds up its own virtual machine.
func (h *Host) change(id string) (done func(), err error) {
	done = h.turn()
	if err := h.settle(); err != nil && (h.cut != nil || h.restore != nil && strings.EqualFold(h.restore.VM, id)) {
		done()
		return nil, err
	}
	return done, nil
}

func (h *Host) turn() (done func()) {
	h.createMu.Lock()
	h.changing.Store(true)
	return func() {
		h.changing.Store(false)
		h.createMu.Unlock()
	}
}

// Changing reports whether something is being changed right now: until a snapshot is done,
// libvirt answers no question about its virtual machine.
func (h *Host) Changing() bool { return h.changing.Load() }

func (h *Host) settle() error {
	if h.cut != nil {
		if err := h.settleJob(); err != nil {
			return err
		}
	}
	if h.restore != nil {
		return h.putBack()
	}
	return nil
}

// settleJob deletes the disks of an import that did not get to its end.
func (h *Host) settleJob() error {
	if files := h.cut.Files; len(files) > 0 {
		l, err := h.connect()
		if err != nil {
			return err
		}
		if _, err := h.pool(l, imagesDir, "default"); err != nil {
			return err
		}
		doms, _, err := l.ConnectListAllDomains(1, 0)
		if err != nil {
			return err
		}
		used := false
		for _, d := range doms {
			desc, err := l.DomainGetXMLDesc(d, libvirt.DomainXMLInactive)
			if err != nil {
				return err
			}
			for _, file := range files {
				used = used || strings.Contains(desc, escape(file))
			}
		}
		if used { // it was stopped right after the end
			h.jobMu.Lock()
			if h.job == &h.cut.Job {
				h.job = nil
			}
			h.jobMu.Unlock()
		} else {
			h.dropFiles(files)
		}
	}
	h.dropRecord(jobRecord)
	h.cut = nil
	return nil
}

// putBack gives a virtual machine that went back to a snapshot the disks that were added
// later: libvirt drops them from the definition. libvirt goes on when the panel is stopped,
// but answers only when it is done.
func (h *Host) putBack() error {
	const flags = libvirt.DomainXMLInactive | libvirt.DomainXMLSecure
	l, d, err := h.find(h.restore.VM)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	if err == nil {
		var now, kept string
		if now, err = l.DomainGetXMLDesc(d, flags); err != nil {
			return err
		}
		if kept, err = keepDisks(h.restore.Before, now); err == nil && kept != now {
			_, err = l.DomainDefineXML(kept)
			var refused libvirt.Error
			if err != nil && !errors.As(err, &refused) {
				return err // the connection was lost
			}
		}
		if err != nil {
			err = fmt.Errorf("it was restored, but without the disks that were added later: %w", err)
			log.Printf("[vm] %s: %v", d.Name, err)
		}
	} else {
		err = nil
	}
	h.dropRecord(restoreRecord)
	h.restore = nil
	return err
}
