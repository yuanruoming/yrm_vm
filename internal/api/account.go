package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"yrm_vm/internal/auth"
)

// locked answers the request when this client failed too often.
func (s *Server) locked(w http.ResponseWriter, key string) bool {
	rem, yes := s.auth.CheckRateLimit(key)
	if yes {
		writeError(w, http.StatusTooManyRequests, fmt.Sprintf("too many failed attempts, try again in %ds", int(rem.Seconds())+1))
	}
	return yes
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request, remember bool) {
	sess, err := s.auth.CreateSession(w, r, remember)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to create session")
		return
	}
	s.writeSession(w, sess)
}

func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) {
	var body struct{ Username, Password string }
	if !readJSON(w, r, 64*1024, &body) {
		return
	}
	user := strings.TrimSpace(body.Username)
	if msg := auth.ValidateCredentialsInput(user, body.Password); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if err := s.auth.SetupAdmin(user, body.Password); errors.Is(err, auth.ErrAlreadyInitialized) {
		writeError(w, http.StatusForbidden, "already set up, sign in instead")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save the account")
		return
	}
	s.startSession(w, r, true)
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	key := clientIP(r)
	if s.locked(w, key) {
		return
	}
	var body struct {
		Username, Password string
		Remember           bool
	}
	if !readJSON(w, r, 64*1024, &body) {
		return
	}
	if !s.auth.VerifyCredentials(strings.TrimSpace(body.Username), body.Password) {
		s.auth.RecordLoginFailure(key)
		writeError(w, http.StatusUnauthorized, "wrong username or password")
		return
	}
	s.auth.ClearLoginFailures(key)
	s.startSession(w, r, body.Remember)
}

// handleLogout signs this browser out, other devices stay signed in.
func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	s.finishLogout(w, s.auth.DestroySession(w, r))
}

func (s *Server) handleLogoutAll(w http.ResponseWriter, r *http.Request) {
	s.finishLogout(w, s.auth.DestroyAllSessions(w, r))
}

func (s *Server) finishLogout(w http.ResponseWriter, err error) {
	if err != nil {
		writeError(w, http.StatusInternalServerError, "sign out failed")
		return
	}
	s.hub.send("", nil) // open pages of the ended sessions stop receiving changes now
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// handleChangePassword needs the current password and signs every other device out.
func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	key := "pw:" + clientIP(r)
	if s.locked(w, key) {
		return
	}
	var body struct{ CurrentPassword, NewPassword string }
	if !readJSON(w, r, 64*1024, &body) {
		return
	}
	if !s.auth.VerifyPassword(body.CurrentPassword) {
		s.auth.RecordLoginFailure(key)
		// Not 401: the page would take that for an ended session.
		writeError(w, http.StatusForbidden, "current password is wrong")
		return
	}
	s.auth.ClearLoginFailures(key)
	if msg := auth.ValidateCredentialsInput(s.auth.Username(), body.NewPassword); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if err := s.auth.UpdateCredentials("", body.NewPassword); err != nil {
		writeError(w, http.StatusInternalServerError, "failed to save the password")
		return
	}
	s.finishLogout(w, s.auth.DestroyOtherSessions(r))
}
