// Package virt talks to libvirt on the host.
package virt

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"net"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/digitalocean/go-libvirt"
	"github.com/digitalocean/go-libvirt/socket/dialers"
)

// States a virtual machine can be in, as the page knows them.
const (
	Running  = "running"
	Paused   = "paused"
	Stopping = "stopping"
	Off      = "off"
	Crashed  = "crashed"
)

var (
	ErrNotFound = errors.New("this virtual machine no longer exists")
	ErrAction   = errors.New("unknown action")
)

// VM is one virtual machine. Everything that is measured is 0 while it is off.
type VM struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	State      string  `json:"state"`
	DiskFull   bool    `json:"diskFull"` // paused because the host has no space left
	Boots      int     `json:"boots"`    // restarts seen so far: tells that a restart really happened
	CPUs       int     `json:"cpus"`
	Load       float64 `json:"load"`   // percent of its own CPUs
	Memory     int64   `json:"memory"` // bytes, like all sizes
	MemoryUsed int64   `json:"memoryUsed"`
	Disk       int64   `json:"disk"`
	DiskUsed   int64   `json:"diskUsed"` // on the host, also while it is off
	Down       int64   `json:"down"`     // bytes per second
	Up         int64   `json:"up"`
}

// Host is the connection to libvirt. It is opened when needed and again after libvirt restarted.
type Host struct {
	socket  string
	isoDir  string
	exports string
	changed func()

	mu   sync.Mutex
	conn *libvirt.Libvirt

	loadMu sync.Mutex
	last   map[string]sample
	boots  map[string]int
	polled map[string]int32 // running machines that were asked to report their memory

	poolMu   sync.Mutex
	createMu sync.Mutex // held while something is changed, see change
	changing atomic.Bool
	cut      *startedJob // what the last run of the panel did not finish, until it is settled
	restore  *restoring

	startMu sync.RWMutex // held for writing while an export begins: nothing starts meanwhile
	jobMu   sync.Mutex
	job     *Job
	work    *work // nil unless a job is running

	picMu    sync.Mutex
	pictures map[string]picture
}

// New returns a host. isoDir is the folder on the host with the ISOs, exports the
// one for exports as this panel sees it. changed is called whenever a virtual machine starts, stops, and so on.
func New(socket, isoDir, exports string, changed func()) *Host {
	h := &Host{socket: socket, isoDir: isoDir, exports: exports, changed: changed, last: map[string]sample{}, boots: map[string]int{}, polled: map[string]int32{}, pictures: map[string]picture{}}
	h.recall()
	return h
}

func (h *Host) dialer() *dialers.Local {
	return dialers.NewLocal(dialers.WithSocket(h.socket), dialers.WithLocalTimeout(5*time.Second))
}

func (h *Host) connect() (*libvirt.Libvirt, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.conn != nil && h.conn.IsConnected() {
		return h.conn, nil
	}
	l := libvirt.NewWithDialer(h.dialer())
	if err := l.Connect(); err != nil {
		return nil, fmt.Errorf("cannot reach libvirt: %w", err)
	}
	h.conn = l
	log.Printf("[libvirt] connected")
	events, err := l.LifecycleEvents(context.Background())
	if err != nil {
		log.Printf("[libvirt] no events, changes show up a little later: %v", err)
		return l, nil
	}
	h.countBoots(l)
	go func() {
		for range events {
			h.changed()
		}
		log.Printf("[libvirt] disconnected")
		h.changed()
	}()
	return l, nil
}

// countBoots notices when a virtual machine restarts: it stays "running" all the while.
func (h *Host) countBoots(l *libvirt.Libvirt) {
	events, err := l.SubscribeEvents(context.Background(), libvirt.DomainEventIDReboot, nil)
	if err != nil {
		log.Printf("[libvirt] restarts cannot be noticed: %v", err)
		return
	}
	go func() {
		for e := range events {
			if m, ok := e.(*libvirt.DomainEventCallbackRebootMsg); ok {
				h.loadMu.Lock()
				h.boots[hex.EncodeToString(m.Msg.Dom.UUID[:])]++
				h.loadMu.Unlock()
				h.changed()
			}
		}
	}()
}

// Version of libvirt, e.g. "11.3.0".
func (h *Host) Version() (string, error) {
	l, err := h.connect()
	if err != nil {
		return "", err
	}
	v, err := l.ConnectGetLibVersion()
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%d.%d.%d", v/1000000, v/1000%1000, v%1000), nil
}

// List returns all virtual machines, sorted by name.
func (h *Host) List() ([]VM, error) {
	l, err := h.connect()
	if err != nil {
		return nil, err
	}
	doms, _, err := l.ConnectListAllDomains(1, 0)
	if err != nil {
		return nil, err
	}
	stats := h.stats(l, doms)
	list := make([]VM, 0, len(doms))
	seen := map[string]bool{}
	for _, d := range doms {
		state, maxMem, _, cpus, used, err := l.DomainGetInfo(d)
		if err != nil {
			continue // deleted meanwhile
		}
		id := hex.EncodeToString(d.UUID[:])
		seen[id] = true
		vm := VM{ID: id, Name: d.Name, State: stateName(state), CPUs: int(cpus), Memory: int64(maxMem) << 10}
		on := vm.State != Off && vm.State != Crashed
		st := stats[id]
		vm.Disk, vm.DiskUsed = st.disk, st.diskUsed
		vm.DiskFull = vm.State == Paused && st.diskFull
		if on {
			vm.MemoryUsed = min(st.memoryUsed, vm.Memory)
			h.reportMemory(l, d, id)
		}
		st.cpu = used
		r := h.measure(id, on, vm.CPUs, st.counters, time.Now())
		vm.Load, vm.Down, vm.Up = r.load, r.down, r.up
		h.loadMu.Lock()
		vm.Boots = h.boots[id]
		h.loadMu.Unlock()
		list = append(list, vm)
	}
	h.forget(seen)
	sort.Slice(list, func(i, j int) bool { return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name) })
	return list, nil
}

func stateName(s uint8) string {
	switch libvirt.DomainState(s) {
	case libvirt.DomainRunning, libvirt.DomainBlocked:
		return Running
	case libvirt.DomainPaused, libvirt.DomainPmsuspended:
		return Paused
	case libvirt.DomainShutdown:
		return Stopping
	case libvirt.DomainCrashed:
		return Crashed
	}
	return Off
}

func (h *Host) forget(seen map[string]bool) {
	h.loadMu.Lock()
	defer h.loadMu.Unlock()
	for id := range h.last {
		if !seen[id] {
			delete(h.last, id)
		}
	}
}

func (h *Host) find(id string) (*libvirt.Libvirt, libvirt.Domain, error) {
	var uuid libvirt.UUID
	raw, err := hex.DecodeString(id)
	if err != nil || len(raw) != len(uuid) {
		return nil, libvirt.Domain{}, ErrNotFound
	}
	copy(uuid[:], raw)
	l, err := h.connect()
	if err != nil {
		return nil, libvirt.Domain{}, err
	}
	d, err := l.DomainLookupByUUID(uuid)
	if libvirt.IsNotFound(err) {
		err = ErrNotFound
	}
	return l, d, err
}

// Do starts, stops or restarts a virtual machine. shutdown and restart only ask the system
// inside, which may ignore it; off is like pulling the plug, reset like the button on the case.
func (h *Host) Do(id, action string) error {
	l, d, err := h.find(id)
	if err != nil {
		return err
	}
	if action == "start" || action == "start-iso" {
		h.startMu.RLock()
		defer h.startMu.RUnlock()
		if err := h.exporting(id); err != nil {
			return err
		}
	}
	switch action {
	case "start":
		return l.DomainCreate(d)
	case "start-iso":
		return h.startFromISO(l, d)
	case "resume":
		return l.DomainResume(d)
	case "shutdown":
		return l.DomainShutdown(d)
	case "restart":
		return l.DomainReboot(d, 0)
	case "reset":
		return l.DomainReset(d, 0)
	case "off":
		return l.DomainDestroy(d)
	}
	return ErrAction
}

// Screen connects to the VNC server of a running virtual machine.
func (h *Host) Screen(id string) (net.Conn, error) {
	l, d, err := h.find(id)
	if err != nil {
		return nil, err
	}
	desc, err := l.DomainGetXMLDesc(d, 0)
	if err != nil {
		return nil, err
	}
	s, err := findScreen(desc)
	if err != nil {
		return nil, err
	}
	conn, err := net.DialTimeout(s.network, s.address, 5*time.Second)
	if err != nil && s.network == "tcp" {
		return nil, errors.New("the screen uses a port on the host, which a container cannot reach. Change its VNC listen type to socket")
	}
	return conn, err
}
