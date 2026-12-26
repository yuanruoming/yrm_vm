package api

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

func (s *Server) handleExports(w http.ResponseWriter, _ *http.Request) {
	list, err := s.host.Exports()
	s.answer(w, "exports", map[string]any{"files": list}, err)
}

// handleExport only starts it: how it goes on is part of the state.
func (s *Server) handleExport(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	s.answer(w, "export "+id, map[string]bool{"ok": true}, s.host.Export(id))
}

func (s *Server) handleInspect(w http.ResponseWriter, r *http.Request) {
	p, err := s.host.Inspect(r.URL.Query().Get("file"))
	s.answer(w, "import", p, err)
}

func (s *Server) handleImport(w http.ResponseWriter, r *http.Request) {
	var body struct{ File, Name string }
	if !readJSON(w, r, 64<<10, &body) {
		return
	}
	s.answer(w, "import", map[string]bool{"ok": true}, s.host.Import(body.File, body.Name))
}

func (s *Server) handleCancel(w http.ResponseWriter, r *http.Request) {
	var body struct{ ID int }
	if !readJSON(w, r, 64<<10, &body) {
		return
	}
	s.answer(w, "cancel", map[string]bool{"ok": true}, s.host.Cancel(body.ID))
}
