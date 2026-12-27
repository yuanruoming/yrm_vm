package virt

import (
	"errors"
	"fmt"
	"io"
	"log"
	"sync"
	"sync/atomic"
	"time"

	"github.com/digitalocean/go-libvirt"
)

// Job is an export or import. There is one at a time, and the last one stays to be asked for.
type Job struct {
	ID       int    `json:"id"`
	Kind     string `json:"kind"` // export | import
	VM       string `json:"vm"`   // the ID of the exported one
	Name     string `json:"name"`
	File     string `json:"file"`
	Done     int64  `json:"done"`
	Total    int64  `json:"total"`
	Running  bool   `json:"running"`
	Canceled bool   `json:"canceled"`
	Error    string `json:"error"`
	Stopped  int64  `json:"stopped"` // when it began, if the panel was stopped before its end

	files []string // the disks an import makes
}

var errCanceled = errors.New("canceled")

// work is what the running job needs. It has its own connection to libvirt: one that carries
// a disk answers nothing else meanwhile.
type work struct {
	h        *Host
	s        *stream
	done     atomic.Int64
	finished chan struct{}

	mu     sync.Mutex
	failed error
	sealed bool // too late to cancel
}

// Job returns the last job, or nil.
func (h *Host) Job() *Job {
	h.jobMu.Lock()
	defer h.jobMu.Unlock()
	if h.job == nil {
		return nil
	}
	j := *h.job
	if h.work != nil {
		j.Done = min(h.work.done.Load(), j.Total)
	}
	return &j
}

// begin starts a job; run does it in the background. The caller holds createMu.
func (h *Host) begin(j Job, run func(*work) error) error {
	h.jobMu.Lock()
	defer h.jobMu.Unlock()
	if err := h.free(); err != nil {
		return err
	}
	s, err := openStream(h.dialer())
	if err != nil {
		return fmt.Errorf("cannot reach libvirt: %w", err)
	}
	w := &work{h: h, s: s, finished: make(chan struct{})}
	if h.job != nil {
		j.ID = h.job.ID
	}
	j.ID++
	h.recordJob(j)
	j.Running = true
	h.job, h.work = &j, w
	log.Printf("[%s] %s started: %s", j.Kind, j.Name, j.File)
	go h.follow(w)
	go func() {
		err := run(w)
		s.close()
		if !errors.Is(err, errStopped) { // that is told after the start
			h.dropRecord(jobRecord)
		}
		h.jobMu.Lock()
		h.job.Done, h.job.Running = min(w.done.Load(), h.job.Total), false
		if errors.Is(err, errCanceled) {
			h.job.Canceled = true
		} else if err != nil {
			h.job.Error = err.Error()
		}
		h.work = nil
		h.jobMu.Unlock()
		if err != nil {
			log.Printf("[%s] %s: %v", j.Kind, j.Name, err)
		} else {
			log.Printf("[%s] %s done", j.Kind, j.Name)
		}
		close(w.finished)
		h.changed()
	}()
	return nil
}

// follow keeps the open pages up to date.
func (h *Host) follow(w *work) {
	t := time.NewTicker(time.Second)
	defer t.Stop()
	for {
		h.changed()
		select {
		case <-w.finished:
			return
		case <-t.C:
		}
	}
}

// free says whether another job can start. The caller holds jobMu.
func (h *Host) free() error {
	if h.work != nil {
		return Invalid("another export or import is still running")
	}
	return nil
}

// exporting refuses what would change a virtual machine while its disks are read.
func (h *Host) exporting(id string) error {
	h.jobMu.Lock()
	defer h.jobMu.Unlock()
	if h.work != nil && h.job.VM == id {
		return Invalid("it is being exported")
	}
	return nil
}

// Cancel stops the running job.
func (h *Host) Cancel(id int) error {
	h.jobMu.Lock()
	defer h.jobMu.Unlock()
	if h.work == nil || h.job.ID != id {
		return Invalid("this is no longer running")
	}
	if !h.work.fail(errCanceled) {
		return Invalid("it is almost done")
	}
	return nil
}

// Close cancels the running job and waits until it has cleaned up.
func (h *Host) Close() {
	h.jobMu.Lock()
	w := h.work
	h.jobMu.Unlock()
	if w == nil {
		return
	}
	w.fail(errStopped)
	select {
	case <-w.finished:
	case <-time.After(6 * time.Second):
	}
}

// fail ends the job after the current piece.
func (w *work) fail(err error) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.sealed {
		return false
	}
	if w.failed == nil {
		w.failed = err
	}
	return true
}

func (w *work) err() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.failed
}

// seal is called before the last step, which is not interrupted.
func (w *work) seal() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.sealed = w.failed == nil
	return w.failed
}

// Disks go through libvirt in pieces that are held in memory. It must never wait for the
// panel in the middle of one: when the connection breaks at that moment, libvirt 11.3.0 can
// lock up as a whole. That is also why a job only stops between two pieces.
const piece = 32 << 20

func (w *work) download(vol libvirt.StorageVol, to io.Writer, size int64) error {
	buf := make([]byte, min(size, piece))
	for at := int64(0); at < size; {
		if err := w.err(); err != nil {
			return err
		}
		part := buf[:min(size-at, piece)]
		if err := w.s.download(vol, at, part); err != nil {
			return err
		}
		if at == 0 {
			if err := checkQcow2(part); err != nil {
				return err
			}
		}
		if _, err := to.Write(part); err != nil {
			return plain(err)
		}
		at += int64(len(part))
		w.done.Add(int64(len(part)))
	}
	return nil
}

func (w *work) upload(vol libvirt.StorageVol, from io.Reader, size int64) error {
	buf := make([]byte, min(size, piece))
	for at := int64(0); at < size; {
		if err := w.err(); err != nil {
			return err
		}
		part := buf[:min(size-at, piece)]
		if _, err := io.ReadFull(from, part); errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
			return Invalid("the file is not complete")
		} else if err != nil {
			return plain(err)
		}
		if at == 0 {
			if err := checkQcow2(part); err != nil {
				return err
			}
		}
		if err := w.s.upload(vol, at, part); err != nil {
			return err
		}
		at += int64(len(part))
		w.done.Add(int64(len(part)))
	}
	return nil
}
