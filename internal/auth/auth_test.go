package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"yrm_vm/internal/db"
)

// Signing out removes only this browser's session.
func TestDestroySessionKeepsOtherDevices(t *testing.T) {
	store, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	m := NewManager(store)

	cookieOf := func() string {
		rec := httptest.NewRecorder()
		if _, err := m.CreateSession(rec, httptest.NewRequest("POST", "/api/auth/login", nil), true); err != nil {
			t.Fatal(err)
		}
		for _, c := range rec.Result().Cookies() {
			if c.Name == SessionCookieName {
				return c.Value
			}
		}
		t.Fatal("no session cookie")
		return ""
	}
	mine, other := cookieOf(), cookieOf()

	req := httptest.NewRequest("POST", "/api/auth/logout", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: mine})
	rec := httptest.NewRecorder()
	if err := m.DestroySession(rec, req); err != nil {
		t.Fatal(err)
	}
	cleared := false
	for _, c := range rec.Result().Cookies() {
		if c.Name == SessionCookieName && c.MaxAge < 0 {
			cleared = true
		}
	}
	if !cleared {
		t.Error("cookie not cleared")
	}

	alive := func(token string) bool {
		r := httptest.NewRequest("GET", "/api/auth/me", nil)
		r.AddCookie(&http.Cookie{Name: SessionCookieName, Value: token})
		_, ok := m.CheckAndRenew(httptest.NewRecorder(), r)
		return ok
	}
	if alive(mine) {
		t.Error("signed-out session still valid")
	}
	if !alive(other) {
		t.Error("other device was signed out too")
	}
}

// Signing out everywhere removes every session, this browser's included.
func TestDestroyAllSessions(t *testing.T) {
	store, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	m := NewManager(store)

	var tokens []string
	for i := 0; i < 2; i++ {
		rec := httptest.NewRecorder()
		if _, err := m.CreateSession(rec, httptest.NewRequest("POST", "/api/auth/login", nil), true); err != nil {
			t.Fatal(err)
		}
		for _, c := range rec.Result().Cookies() {
			if c.Name == SessionCookieName {
				tokens = append(tokens, c.Value)
			}
		}
	}

	req := httptest.NewRequest("POST", "/api/auth/logout-all", nil)
	req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: tokens[0]})
	if err := m.DestroyAllSessions(httptest.NewRecorder(), req); err != nil {
		t.Fatal(err)
	}
	for _, tok := range tokens {
		r := httptest.NewRequest("GET", "/api/auth/me", nil)
		r.AddCookie(&http.Cookie{Name: SessionCookieName, Value: tok})
		if _, ok := m.CheckAndRenew(httptest.NewRecorder(), r); ok {
			t.Error("session still valid after signing out everywhere")
		}
	}
}
