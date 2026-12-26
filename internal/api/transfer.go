package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

func (s *Server) handlePlace(w http.ResponseWriter, r *http.Request) {
	p, err := s.host.OpenPlace(r.URL.Query().Get("path"))
	s.answer(w, "places", p, err)
}

func (s *Server) handleMakeFolder(w http.ResponseWriter, r *http.Request) {
	var body struct{ Path, Name string }
	if !readJSON(w, r, 64<<10, &body) {
		return
	}
	made, err := s.host.MakeFolder(body.Path, body.Name)
	s.answer(w, "new folder", map[string]string{"path": made}, err)
}

func (s *Server) handleExportSize(w http.ResponseWriter, r *http.Request) {
	size, err := s.host.ExportSize(chi.URLParam(r, "id"))
	s.answer(w, "export", map[string]int64{"size": size}, err)
}

// handleExport only starts it: how it goes on is part of the state.
func (s *Server) handleExport(w http.ResponseWriter, r *http.Request) {
	var body struct{ Path string }
	if !readJSON(w, r, 64<<10, &body) {
		return
	}
	id := chi.URLParam(r, "id")
	s.answer(w, "export "+id, map[string]bool{"ok": true}, s.host.Export(id, body.Path))
}

func (s *Server) handleInspect(w http.ResponseWriter, r *http.Request) {
	p, err := s.host.Inspect(r.URL.Query().Get("path"))
	s.answer(w, "import", p, err)
}

func (s *Server) handleImport(w http.ResponseWriter, r *http.Request) {
	var body struct{ Path, Name string }
	if !readJSON(w, r, 64<<10, &body) {
		return
	}
	s.answer(w, "import", map[string]bool{"ok": true}, s.host.Import(body.Path, body.Name))
}

func (s *Server) handleCancel(w http.ResponseWriter, r *http.Request) {
	var body struct{ ID int }
	if !readJSON(w, r, 64<<10, &body) {
		return
	}
	s.answer(w, "cancel", map[string]bool{"ok": true}, s.host.Cancel(body.ID))
}
