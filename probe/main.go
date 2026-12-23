// yrm_vm_probe checks, before the real panel is written, that a container can talk to
// libvirt on the host and show the screen of a virtual machine in a web page.
package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/digitalocean/go-libvirt"
	"github.com/digitalocean/go-libvirt/socket/dialers"
	"github.com/gorilla/websocket"
)

//go:embed web/index.html web/style.css web/app.js
var webFiles embed.FS

const cookieName = "yrm_vm_probe"

// Same as the panels, so that a problem with noVNC shows up now.
const csp = "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; connect-src 'self' ws: wss:; object-src 'none'; base-uri 'self'; frame-ancestors 'self'"

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

type probe struct {
	socket string
	mu     sync.Mutex
	conn   *libvirt.Libvirt
	events []string
}

// libvirt returns the shared connection and opens it again after libvirt was restarted.
func (p *probe) libvirt() (*libvirt.Libvirt, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.conn != nil && p.conn.IsConnected() {
		return p.conn, nil
	}
	l := libvirt.NewWithDialer(dialers.NewLocal(dialers.WithSocket(p.socket), dialers.WithLocalTimeout(5*time.Second)))
	if err := l.Connect(); err != nil {
		return nil, err
	}
	p.conn = l
	events, err := l.LifecycleEvents(context.Background())
	if err != nil {
		log.Printf("events: %v", err)
		return l, nil
	}
	go func() {
		for e := range events {
			p.addEvent(fmt.Sprintf("%s: %s", e.Dom.Name, eventName(e.Event)))
		}
	}()
	return l, nil
}

func (p *probe) addEvent(text string) {
	log.Printf("event: %s", text)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.events = append(p.events, time.Now().Format("15:04:05")+"  "+text)
	if len(p.events) > 20 {
		p.events = p.events[1:]
	}
}

func eventName(e int32) string {
	names := []string{"defined", "undefined", "started", "suspended", "resumed", "stopped", "shut down", "suspended by power management", "crashed"}
	if e >= 0 && int(e) < len(names) {
		return names[e]
	}
	return fmt.Sprint("event ", e)
}

func stateName(s int32) string {
	names := []string{"no state", "running", "blocked", "paused", "shutting down", "off", "crashed", "suspended"}
	if s >= 0 && int(s) < len(names) {
		return names[s]
	}
	return fmt.Sprint("state ", s)
}

// screen is where the VNC server of a running virtual machine listens.
type screen struct {
	network, address string
}

func findScreen(desc string) (screen, error) {
	var dom struct {
		Graphics []struct {
			Type   string `xml:"type,attr"`
			Port   int    `xml:"port,attr"`
			Socket string `xml:"socket,attr"`
			Listen []struct {
				Type    string `xml:"type,attr"`
				Address string `xml:"address,attr"`
				Socket  string `xml:"socket,attr"`
			} `xml:"listen"`
		} `xml:"devices>graphics"`
	}
	if err := xml.Unmarshal([]byte(desc), &dom); err != nil {
		return screen{}, err
	}
	for _, g := range dom.Graphics {
		if g.Type != "vnc" {
			continue
		}
		if g.Socket != "" {
			return screen{"unix", g.Socket}, nil
		}
		host := "127.0.0.1"
		for _, l := range g.Listen {
			if l.Type == "socket" && l.Socket != "" {
				return screen{"unix", l.Socket}, nil
			}
			if l.Address != "" && l.Address != "0.0.0.0" && l.Address != "::" {
				host = l.Address
			}
		}
		if g.Port > 0 {
			return screen{"tcp", net.JoinHostPort(host, fmt.Sprint(g.Port))}, nil
		}
	}
	return screen{}, errors.New("no VNC screen, is it running?")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, err error) {
	log.Printf("error: %v", err)
	writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
}

type vm struct {
	Name   string `json:"name"`
	State  string `json:"state"`
	Screen string `json:"screen"`
}

func (p *probe) handleState(w http.ResponseWriter, _ *http.Request) {
	l, err := p.libvirt()
	if err != nil {
		fail(w, err)
		return
	}
	v, err := l.ConnectGetLibVersion()
	if err != nil {
		fail(w, err)
		return
	}
	doms, _, err := l.ConnectListAllDomains(1, 0)
	if err != nil {
		fail(w, err)
		return
	}
	list := make([]vm, 0, len(doms))
	for _, d := range doms {
		state, _, err := l.DomainGetState(d, 0)
		if err != nil {
			continue // deleted meanwhile
		}
		item := vm{Name: d.Name, State: stateName(state)}
		if desc, err := l.DomainGetXMLDesc(d, 0); err == nil {
			if s, err := findScreen(desc); err == nil {
				item.Screen = s.network + " " + s.address
			}
		}
		list = append(list, item)
	}
	p.mu.Lock()
	events := append([]string{}, p.events...)
	p.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"libvirt": fmt.Sprintf("%d.%d.%d", v/1000000, v/1000%1000, v%1000), "vms": list, "events": events,
	})
}

func (p *probe) handleAction(w http.ResponseWriter, r *http.Request) {
	l, err := p.libvirt()
	if err != nil {
		fail(w, err)
		return
	}
	d, err := l.DomainLookupByName(r.PathValue("name"))
	if err != nil {
		fail(w, err)
		return
	}
	switch r.PathValue("action") {
	case "start":
		err = l.DomainCreate(d)
	case "off":
		err = l.DomainDestroy(d)
	default:
		err = errors.New("unknown action")
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (p *probe) dialScreen(name string) (net.Conn, error) {
	l, err := p.libvirt()
	if err != nil {
		return nil, err
	}
	d, err := l.DomainLookupByName(name)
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
	return net.DialTimeout(s.network, s.address, 5*time.Second)
}

var upgrader = websocket.Upgrader{ReadBufferSize: 32 << 10, WriteBufferSize: 32 << 10}

// handleScreen passes bytes between noVNC in the page and the VNC server.
func (p *probe) handleScreen(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	ws, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer ws.Close()
	vnc, err := p.dialScreen(name)
	if err != nil {
		p.addEvent(fmt.Sprintf("%s: screen failed: %v", name, err))
		return
	}
	defer vnc.Close()
	p.addEvent(fmt.Sprintf("%s: screen connected", name))

	go func() {
		defer ws.Close()
		buf := make([]byte, 32<<10)
		for {
			n, err := vnc.Read(buf)
			if n > 0 && ws.WriteMessage(websocket.BinaryMessage, buf[:n]) != nil {
				return
			}
			if err != nil {
				return
			}
		}
	}()
	for {
		_, data, err := ws.ReadMessage()
		if err != nil {
			return
		}
		if _, err := vnc.Write(data); err != nil {
			return
		}
	}
}

// guard lets in only who has opened the address from the log: libvirt is as good as root.
func guard(key string, next http.Handler) http.Handler {
	same := func(v string) bool { return subtle.ConstantTimeCompare([]byte(v), []byte(key)) == 1 }
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", csp)
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")
		if r.URL.Path == "/" && same(r.URL.Query().Get("key")) {
			http.SetCookie(w, &http.Cookie{Name: cookieName, Value: key, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
		if c, err := r.Cookie(cookieName); err != nil || !same(c.Value) {
			http.Error(w, "Open the address from the container log, it contains the key.", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func main() {
	addr := envOr("LISTEN_ADDR", ":10445")
	p := &probe{socket: envOr("LIBVIRT_SOCKET", "/var/run/libvirt/libvirt-sock")}
	raw := make([]byte, 12)
	_, _ = rand.Read(raw)
	key := hex.EncodeToString(raw)

	files, err := fs.Sub(webFiles, "web")
	if err != nil {
		log.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/state", p.handleState)
	mux.HandleFunc("POST /api/vm/{name}/{action}", p.handleAction)
	mux.HandleFunc("GET /api/vm/{name}/screen", p.handleScreen)
	mux.Handle("GET /", http.FileServerFS(files))

	if _, err := p.libvirt(); err != nil {
		log.Printf("libvirt: FAILED: %v", err)
	} else {
		log.Printf("libvirt: connected")
	}
	_, port, _ := net.SplitHostPort(addr)
	log.Printf("open http://<IP of this machine>:%s/?key=%s", port, key)
	srv := &http.Server{Addr: addr, Handler: guard(key, mux), ReadHeaderTimeout: 10 * time.Second}
	log.Fatal(srv.ListenAndServe())
}
