// Package api serves the HTTP API and the embedded page.
package api

import (
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"yrm_vm/internal/auth"
	"yrm_vm/internal/db"
	"yrm_vm/internal/version"
	"yrm_vm/internal/virt"
)

// Host is what the API needs from libvirt.
type Host interface {
	Version() (string, error)
	List() ([]virt.VM, error)
	Do(id, action string) error
	Screen(id string) (net.Conn, error)
	Picture(id string) ([]byte, error)
	Options() (virt.Options, error)
	Create(virt.Spec) (id string, err error)
	Config(id string) (virt.Config, error)
	Edit(id string, want virt.Config) error
	Disks(id string) ([]virt.Disk, error)
	Delete(id string, confirmed []string) error
	Snapshots(id string) ([]virt.Snapshot, error)
	CreateSnapshot(id, name string) error
	RestoreSnapshot(id, name string) error
	DeleteSnapshot(id, name string) error
	Job() *virt.Job
	Cancel(id int) error
	OpenPlace(dir string) (virt.Place, error)
	MakeFolder(dir, name string) (string, error)
	ExportSize(id string) (int64, error)
	Export(id, dir string) error
	Inspect(file string) (virt.Package, error)
	Import(file, name string) error
}

// Server holds the dependencies of the handlers.
type Server struct {
	http.Handler
	store *db.Store
	auth  *auth.Manager
	host  Host
	webFS fs.FS
	hub   *hub
	wake  chan struct{}
	done  chan struct{}
}

// New builds the server. connect gets a function to call when a virtual machine changed.
func New(store *db.Store, authMgr *auth.Manager, webDist fs.FS, connect func(changed func()) Host) *Server {
	s := &Server{
		store: store, auth: authMgr, webFS: webDist, hub: newHub(),
		wake: make(chan struct{}, 1), done: make(chan struct{}),
	}
	s.host = connect(s.refresh)

	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Use(securityHeaders)
	r.Route("/api", func(api chi.Router) {
		api.Get("/health", s.handleHealth)
		api.Get("/bootstrap", s.handleBootstrap)
		api.Post("/auth/setup", s.handleSetup)
		api.Post("/auth/login", s.handleLogin)

		api.Group(func(p chi.Router) {
			p.Use(s.auth.RequireAdmin)
			p.Post("/auth/password", s.handleChangePassword)
			p.Post("/auth/logout", s.handleLogout)
			p.Post("/auth/logout-all", s.handleLogoutAll)

			p.Get("/events", s.handleEvents)
			p.Get("/options", s.handleOptions)
			p.Get("/places", s.handlePlace)
			p.Post("/places", s.handleMakeFolder)
			p.Get("/import", s.handleInspect)
			p.Post("/import", s.handleImport)
			p.Post("/job/cancel", s.handleCancel)
			p.Post("/vms", s.handleCreate)
			p.Get("/vms/{id}/config", s.handleConfig)
			p.Put("/vms/{id}/config", s.handleEdit)
			p.Get("/vms/{id}/disks", s.handleDisks)
			p.Delete("/vms/{id}", s.handleDelete)
			p.Get("/vms/{id}/snapshots", s.handleSnapshots)
			p.Post("/vms/{id}/snapshots", s.snapshotHandler("create", s.host.CreateSnapshot))
			p.Delete("/vms/{id}/snapshots", s.snapshotHandler("delete", s.host.DeleteSnapshot))
			p.Post("/vms/{id}/snapshots/restore", s.snapshotHandler("restore", s.host.RestoreSnapshot))
			p.Get("/vms/{id}/export", s.handleExportSize)
			p.Post("/vms/{id}/export", s.handleExport)
			p.Post("/vms/{id}/{action}", s.handleAction)
			p.Get("/vms/{id}/screen", s.handleScreen)
			p.Get("/vms/{id}/picture", s.handlePicture)
		})
		api.NotFound(func(w http.ResponseWriter, _ *http.Request) {
			writeError(w, http.StatusNotFound, "not found")
		})
	})
	r.Get("/*", s.handlePage)
	s.Handler = r

	go s.watch()
	return s
}

// Close ends the open event streams and the watching.
func (s *Server) Close() {
	close(s.done)
	s.hub.close()
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func readJSON(w http.ResponseWriter, r *http.Request, limit int64, into any) bool {
	if err := json.NewDecoder(io.LimitReader(r.Body, limit)).Decode(into); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request")
		return false
	}
	return true
}

// handleHealth is what Docker's HEALTHCHECK asks. libvirt is not part of it: when it is
// down the panel is still fine and says so on the page.
func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Second)
	defer cancel()
	if err := s.store.DB.PingContext(ctx); err != nil {
		log.Printf("[health] database: %v", err)
		writeError(w, http.StatusServiceUnavailable, "database unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleBootstrap(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.auth.CheckAndRenew(w, r)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"authenticated": false, "setupRequired": s.auth.IsSetupRequired()})
		return
	}
	s.writeSession(w, sess)
}

func (s *Server) writeSession(w http.ResponseWriter, sess *auth.Session) {
	writeJSON(w, http.StatusOK, map[string]any{
		"authenticated": true,
		"csrfToken":     sess.CSRFToken,
		"username":      s.auth.Username(),
		"version":       version.Short(),
		"build":         version.Build(),
	})
}

func (s *Server) handlePage(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/")
	if info, err := fs.Stat(s.webFS, name); name != "" && err == nil && !info.IsDir() {
		if strings.HasPrefix(name, "assets/") {
			// Their names change with their content.
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		http.FileServerFS(s.webFS).ServeHTTP(w, r)
		return
	}
	data, err := fs.ReadFile(s.webFS, "index.html")
	if err != nil {
		http.Error(w, "the page was not built", http.StatusServiceUnavailable)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache") // an update must show up on the next visit
	_, _ = w.Write(data)
}
