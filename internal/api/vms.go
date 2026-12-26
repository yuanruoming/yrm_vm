package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/gorilla/websocket"

	"yrm_vm/internal/virt"
)

const (
	pollInterval = 3 * time.Second // for the CPU use; everything else comes as an event
	pingInterval = 25 * time.Second
)

// state is everything the list shows.
type state struct {
	Error   string    `json:"error"` // libvirt cannot be reached
	Libvirt string    `json:"libvirt"`
	VMs     []virt.VM `json:"vms"`
}

func (s *Server) state() state {
	out := state{VMs: []virt.VM{}}
	list, err := s.host.List()
	if err == nil {
		out.VMs = list
		out.Libvirt, err = s.host.Version()
	}
	if err != nil {
		out.Error = err.Error()
	}
	return out
}

// refresh sends the list to the open pages soon.
func (s *Server) refresh() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// watch looks at libvirt only while a page is open.
func (s *Server) watch() {
	ticker := time.NewTicker(pollInterval)
	defer ticker.Stop()
	var last []byte
	for {
		select {
		case <-s.done:
			return
		case <-s.wake:
		case <-ticker.C:
		}
		if !s.hub.used() {
			last = nil
			continue
		}
		now := s.state()
		if data, err := json.Marshal(now); err == nil && !bytes.Equal(data, last) {
			last = data
			s.hub.send("state", now)
		}
	}
}

func (s *Server) handleAction(w http.ResponseWriter, r *http.Request) {
	id, action := chi.URLParam(r, "id"), chi.URLParam(r, "action")
	s.answer(w, action+" "+id, map[string]bool{"ok": true}, s.host.Do(id, action))
}

// answer sends the result of something that was asked of libvirt.
func (s *Server) answer(w http.ResponseWriter, what string, result any, err error) {
	var invalid virt.Invalid
	var blocked virt.Blocked
	switch {
	case errors.Is(err, virt.ErrNotFound), errors.Is(err, virt.ErrAction):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.As(err, &blocked):
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error(), "folder": blocked.Folder, "command": blocked.Command})
	case errors.As(err, &invalid):
		writeError(w, http.StatusBadRequest, err.Error())
	case err != nil:
		log.Printf("[vm] %s: %v", what, err)
		writeError(w, http.StatusBadGateway, err.Error())
	default:
		s.refresh()
		writeJSON(w, http.StatusOK, result)
	}
}

func (s *Server) handleOptions(w http.ResponseWriter, _ *http.Request) {
	o, err := s.host.Options()
	s.answer(w, "options", o, err)
}

func (s *Server) handleFolders(w http.ResponseWriter, _ *http.Request) {
	list, err := s.host.Folders()
	s.answer(w, "folders", map[string]any{"folders": list}, err)
}

func (s *Server) handleBrowse(w http.ResponseWriter, r *http.Request) {
	list, err := s.host.Browse(r.URL.Query().Get("path"))
	s.answer(w, "browse", map[string]any{"folders": list}, err)
}

func (s *Server) folderHandler(what string, do func(dir string) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Path string }
		if !readJSON(w, r, 64<<10, &body) {
			return
		}
		s.answer(w, what+" folder "+strconv.Quote(body.Path), map[string]bool{"ok": true}, do(body.Path))
	}
}

func (s *Server) handleCreate(w http.ResponseWriter, r *http.Request) {
	var spec virt.Spec
	if !readJSON(w, r, 64<<10, &spec) {
		return
	}
	id, err := s.host.Create(spec)
	s.answer(w, "create "+strconv.Quote(spec.Name), map[string]string{"id": id}, err)
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	c, err := s.host.Config(chi.URLParam(r, "id"))
	s.answer(w, "config", c, err)
}

func (s *Server) handleEdit(w http.ResponseWriter, r *http.Request) {
	var want virt.Config
	if !readJSON(w, r, 64<<10, &want) {
		return
	}
	id := chi.URLParam(r, "id")
	s.answer(w, "edit "+id, map[string]bool{"ok": true}, s.host.Edit(id, want))
}

func (s *Server) handleDisks(w http.ResponseWriter, r *http.Request) {
	disks, err := s.host.Disks(chi.URLParam(r, "id"))
	s.answer(w, "disks", map[string]any{"disks": disks}, err)
}

func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) {
	var body struct{ Disks []string }
	if !readJSON(w, r, 64<<10, &body) {
		return
	}
	id := chi.URLParam(r, "id")
	s.answer(w, "delete "+id, map[string]bool{"ok": true}, s.host.Delete(id, body.Disks))
}

func (s *Server) handleSnapshots(w http.ResponseWriter, r *http.Request) {
	list, err := s.host.Snapshots(chi.URLParam(r, "id"))
	s.answer(w, "snapshots", map[string]any{"snapshots": list}, err)
}

func (s *Server) snapshotHandler(what string, do func(id, name string) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Name string }
		if !readJSON(w, r, 64<<10, &body) {
			return
		}
		id := chi.URLParam(r, "id")
		s.answer(w, what+" snapshot "+strconv.Quote(body.Name)+" of "+id, map[string]bool{"ok": true}, do(id, body.Name))
	}
}

// handlePicture serves a small picture of the screen, for the list.
func (s *Server) handlePicture(w http.ResponseWriter, r *http.Request) {
	data, err := s.host.Picture(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	_, _ = w.Write(data)
}

var upgrader = websocket.Upgrader{ReadBufferSize: 32 << 10, WriteBufferSize: 32 << 10, CheckOrigin: checkWSOrigin}

// closeWith tells the page why; a control message holds 123 bytes of text.
func closeWith(ws *websocket.Conn, code int, reason string) {
	if len(reason) > 120 {
		reason = reason[:120]
	}
	_ = ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(code, reason), time.Now().Add(time.Second))
}

// handleScreen passes bytes between noVNC in the page and the VNC server.
func (s *Server) handleScreen(w http.ResponseWriter, r *http.Request) {
	ws, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer ws.Close()
	ws.SetReadLimit(1 << 20)
	vnc, err := s.host.Screen(chi.URLParam(r, "id"))
	if err != nil {
		log.Printf("[screen] %v", err)
		closeWith(ws, websocket.CloseInternalServerErr, err.Error())
		return
	}
	defer vnc.Close()

	ended := make(chan struct{})
	defer close(ended)
	go func() {
		ping := time.NewTicker(pingInterval)
		defer ping.Stop()
		for {
			select {
			case <-ended:
				return
			case <-s.done:
				closeWith(ws, websocket.CloseGoingAway, "the panel is restarting")
				_ = ws.Close()
				return
			case <-ping.C:
				// Signed out elsewhere, or the browser is gone without a word.
				if !s.auth.Alive(r) || ws.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second)) != nil {
					_ = ws.Close()
					return
				}
			}
		}
	}()
	go func() {
		defer ws.Close()
		buf := make([]byte, 32<<10)
		for {
			n, err := vnc.Read(buf)
			if n > 0 && ws.WriteMessage(websocket.BinaryMessage, buf[:n]) != nil {
				return
			}
			if err != nil {
				closeWith(ws, websocket.CloseNormalClosure, "")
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
