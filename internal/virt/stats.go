package virt

import (
	"encoding/hex"
	"log"
	"path"
	"strings"
	"time"

	"github.com/digitalocean/go-libvirt"
)

// counters only ever grow while a virtual machine is on.
type counters struct {
	cpu    uint64 // nanoseconds
	rx, tx uint64 // bytes, as the virtual machine sees them
}

type rates struct {
	load     float64
	down, up int64
}

// sample is what was counted at a moment, and the rates up to then.
type sample struct {
	at time.Time
	counters
	rates
}

type usage struct {
	counters
	memoryUsed, disk, diskUsed int64
	diskFull                   bool
}

// memoryPeriod is how often, in seconds, a virtual machine reports its memory.
const memoryPeriod = 5

// stats asks for all virtual machines at once. One that is busy is not waited for.
func (h *Host) stats(l *libvirt.Libvirt, doms []libvirt.Domain) map[string]usage {
	out := map[string]usage{}
	if len(doms) == 0 {
		return out
	}
	records, err := l.ConnectGetAllDomainStats(doms,
		uint32(libvirt.DomainStatsState|libvirt.DomainStatsBalloon|libvirt.DomainStatsInterface|libvirt.DomainStatsBlock),
		uint32(libvirt.ConnectGetAllDomainsStatsNowait))
	if err != nil {
		log.Printf("[libvirt] no usage: %v", err)
		return out
	}
	for _, r := range records {
		out[hex.EncodeToString(r.Dom.UUID[:])] = readStats(r.Params)
	}
	return out
}

func readStats(params []libvirt.TypedParam) usage {
	var u usage
	number := map[string]uint64{}
	text := map[string]string{}
	state := map[string]int32{}
	for _, p := range params {
		switch v := p.Value.I.(type) {
		case uint64:
			number[p.Field] = v
			if strings.HasPrefix(p.Field, "net.") {
				if strings.HasSuffix(p.Field, ".rx.bytes") {
					u.rx += v
				} else if strings.HasSuffix(p.Field, ".tx.bytes") {
					u.tx += v
				}
			}
		case string:
			text[p.Field] = v
		case int32:
			state[p.Field] = v
		}
	}
	for field, file := range text {
		disk, ok := strings.CutSuffix(field, ".path")
		if !ok || !strings.HasPrefix(field, "block.") || strings.EqualFold(path.Ext(file), ".iso") {
			continue
		}
		u.disk += int64(number[disk+".capacity"])
		// Not "allocation": while it runs that is the highest place written since the start.
		u.diskUsed += int64(number[disk+".physical"])
	}
	// QEMU stops a virtual machine at a failed write only when there is no space left on
	// the host. All other errors go to the system in it.
	u.diskFull = state["state.state"] == int32(libvirt.DomainPaused) && state["state.reason"] == int32(libvirt.DomainPausedIoerror)
	// "usable" counts the cache as free, older systems only report "unused".
	total, free := number["balloon.available"], number["balloon.usable"]
	if free == 0 {
		free = number["balloon.unused"]
	}
	if free > 0 && total > free {
		u.memoryUsed = int64(total-free) << 10
	}
	return u
}

// reportMemory makes a virtual machine report its memory, once each time it is started.
func (h *Host) reportMemory(l *libvirt.Libvirt, d libvirt.Domain, id string) {
	h.loadMu.Lock()
	known := h.polled[id] == d.ID
	h.polled[id] = d.ID
	h.loadMu.Unlock()
	if known {
		return
	}
	if err := l.DomainSetMemoryStatsPeriod(d, memoryPeriod, libvirt.DomainMemLive); err != nil {
		log.Printf("[vm] %s does not report its memory: %v", d.Name, err)
	}
}

// measure compares with the previous sample. Asked again within a second it repeats the
// last answer: over such a short time the result would jump.
func (h *Host) measure(id string, on bool, cpus int, now counters, at time.Time) rates {
	h.loadMu.Lock()
	defer h.loadMu.Unlock()
	if !on || cpus < 1 {
		delete(h.last, id)
		return rates{}
	}
	old, ok := h.last[id]
	var r rates
	if ok && now.cpu >= old.cpu {
		passed := at.Sub(old.at)
		if passed < time.Second {
			return old.rates
		}
		percent := float64(now.cpu-old.cpu) / float64(passed) / float64(cpus) * 100
		r.load = float64(int(min(percent, 100)*10+0.5)) / 10
		perSecond := func(now, old uint64) int64 {
			if now < old {
				return 0
			}
			return int64(float64(now-old) / passed.Seconds())
		}
		r.down, r.up = perSecond(now.rx, old.rx), perSecond(now.tx, old.tx)
	}
	h.last[id] = sample{at, now, r}
	return r
}
