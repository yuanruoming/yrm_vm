package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"errors"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
	"yrm_vm/internal/db"
)

const (
	// Cookies ignore the port, so YRM Docker on the same host must not share this name.
	SessionCookieName = "yrm_vm_session"
	// SessionTTL is the sliding lifetime of a "Remember me" session.
	SessionTTL = 90 * 24 * time.Hour
	// ShortSessionTTL applies when "Remember me" is off; the cookie also ends with the browser.
	ShortSessionTTL   = 12 * time.Hour
	MaxLoginFailures  = 5
	LockoutDuration   = 60 * time.Second
	MinPasswordLength = 8
	MaxUsernameLength = 64
)

// ErrAlreadyInitialized is returned when setup is attempted after an admin exists.
var ErrAlreadyInitialized = errors.New("already initialized")

// dummyHash is compared against when the username does not match, so a wrong
// username takes the same time as a wrong password.
var dummyHash, _ = bcrypt.GenerateFromPassword([]byte("yrm_vm-timing-equalizer"), bcrypt.DefaultCost)

// Session represents an authenticated admin session.
type Session struct {
	Token     string
	CSRFToken string
	ExpiresAt time.Time
}

type failRecord struct {
	count       int
	lastFail    time.Time
	lockedUntil time.Time
}

// Manager handles admin credential verification, login rate limiting and sliding sessions.
type Manager struct {
	store   *db.Store
	mu      sync.Mutex
	fails   map[string]*failRecord
	setupMu sync.Mutex
}

// NewManager creates a new auth Manager.
func NewManager(store *db.Store) *Manager {
	m := &Manager{
		store: store,
		fails: make(map[string]*failRecord),
	}
	if m.IsSetupRequired() {
		log.Printf("[setup] no account yet. Open the page and create it now.")
	}
	return m
}

// HashToken returns the SHA-256 hex digest under which a session token is stored.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func randomHex(bytesLen int) (string, error) {
	buf := make([]byte, bytesLen)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// CheckRateLimit returns remaining lockout duration if the client key is currently locked out.
func (m *Manager) CheckRateLimit(clientKey string) (time.Duration, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	rec, ok := m.fails[clientKey]
	if !ok {
		return 0, false
	}
	if time.Now().Before(rec.lockedUntil) {
		return time.Until(rec.lockedUntil), true
	}
	return 0, false
}

// RecordLoginFailure increments the failure count and locks out after MaxLoginFailures.
func (m *Manager) RecordLoginFailure(clientKey string) {
	m.mu.Lock()
	defer m.mu.Unlock()

	now := time.Now()
	// Drop stale records so the map cannot grow without bound.
	if len(m.fails) > 256 {
		for k, r := range m.fails {
			if now.After(r.lockedUntil.Add(5*time.Minute)) && now.After(r.lastFail.Add(5*time.Minute)) {
				delete(m.fails, k)
			}
		}
	}

	rec, ok := m.fails[clientKey]
	if !ok || (now.After(rec.lockedUntil.Add(5*time.Minute)) && now.After(rec.lastFail.Add(5*time.Minute))) {
		rec = &failRecord{}
		m.fails[clientKey] = rec
	}
	rec.count++
	rec.lastFail = now
	if rec.count >= MaxLoginFailures {
		rec.lockedUntil = time.Now().Add(LockoutDuration)
		rec.count = 0
	}
}

// ClearLoginFailures resets failure tracking after a successful login.
func (m *Manager) ClearLoginFailures(clientKey string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.fails, clientKey)
}

func (m *Manager) readCredentials() (username, hash string) {
	_ = m.store.DB.QueryRow(`SELECT value FROM settings WHERE key = 'admin_username'`).Scan(&username)
	_ = m.store.DB.QueryRow(`SELECT value FROM settings WHERE key = 'admin_password_hash'`).Scan(&hash)
	return username, hash
}

// IsSetupRequired returns true until an admin username and password both exist.
func (m *Manager) IsSetupRequired() bool {
	user, hash := m.readCredentials()
	return user == "" || hash == ""
}

// ValidateCredentialsInput checks username and password rules shared by setup and change.
func ValidateCredentialsInput(username, password string) string {
	if username == "" {
		return "username required"
	}
	if len(username) > MaxUsernameLength || strings.ContainsAny(username, " \t\r\n") {
		return "username must be 1-64 characters without spaces"
	}
	if len(password) < MinPasswordLength {
		return "password must be at least 8 characters"
	}
	if len(password) > 72 {
		return "password must be at most 72 characters"
	}
	return ""
}

// SetupAdmin stores the initial admin username and bcrypt hash, only while setup is required.
func (m *Manager) SetupAdmin(username, password string) error {
	m.setupMu.Lock()
	defer m.setupMu.Unlock()
	if !m.IsSetupRequired() {
		return ErrAlreadyInitialized
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	tx, err := m.store.DB.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	upsert := `INSERT INTO settings(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`
	if _, err := tx.Exec(upsert, "admin_username", username); err != nil {
		return err
	}
	if _, err := tx.Exec(upsert, "admin_password_hash", string(hash)); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM sessions`); err != nil {
		return err
	}
	return tx.Commit()
}

// Username returns the configured admin username.
func (m *Manager) Username() string {
	user, _ := m.readCredentials()
	return user
}

// VerifyCredentials checks username and password against the stored admin credentials.
func (m *Manager) VerifyCredentials(username, password string) bool {
	storedUser, hash := m.readCredentials()
	if storedUser == "" || hash == "" {
		return false
	}
	userOK := subtle.ConstantTimeCompare([]byte(username), []byte(storedUser)) == 1
	if !userOK {
		_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// VerifyPassword checks the plaintext password against the stored bcrypt hash.
func (m *Manager) VerifyPassword(password string) bool {
	_, hash := m.readCredentials()
	if hash == "" {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

// UpdateCredentials replaces the admin username and/or password.
// An empty newPassword keeps the current password.
func (m *Manager) UpdateCredentials(newUsername, newPassword string) error {
	upsert := `INSERT INTO settings(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`
	if newUsername != "" {
		if _, err := m.store.DB.Exec(upsert, "admin_username", newUsername); err != nil {
			return err
		}
	}
	if newPassword != "" {
		hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
		if err != nil {
			return err
		}
		if _, err := m.store.DB.Exec(upsert, "admin_password_hash", string(hash)); err != nil {
			return err
		}
	}
	return nil
}

func sessionTTL(remember bool) time.Duration {
	if remember {
		return SessionTTL
	}
	return ShortSessionTTL
}

// CreateSession creates a session in SQLite and sets the session cookie.
// remember=true: persistent 90-day sliding session; false: browser-session cookie, 12h on the server.
func (m *Manager) CreateSession(w http.ResponseWriter, r *http.Request, remember bool) (*Session, error) {
	token, err := randomHex(32)
	if err != nil {
		return nil, err
	}
	csrf, err := randomHex(24)
	if err != nil {
		return nil, err
	}

	now := time.Now()
	expires := now.Add(sessionTTL(remember))
	_, _ = m.store.DB.Exec(`DELETE FROM sessions WHERE expires_at < ?`, now.Unix())
	_, err = m.store.DB.Exec(
		`INSERT INTO sessions(token, csrf_token, expires_at, created_at, last_seen_at, remember) VALUES(?, ?, ?, ?, ?, ?)`,
		HashToken(token), csrf, expires.Unix(), now.Unix(), now.Unix(), boolInt(remember),
	)
	if err != nil {
		return nil, err
	}

	sess := &Session{Token: token, CSRFToken: csrf, ExpiresAt: expires}
	setSessionCookie(w, r, token, expires, remember)
	return sess, nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// CheckAndRenew validates the cookie, deletes expired sessions, and slides the expiry forward.
func (m *Manager) CheckAndRenew(w http.ResponseWriter, r *http.Request) (*Session, bool) {
	c, err := r.Cookie(SessionCookieName)
	if err != nil || c.Value == "" {
		return nil, false
	}

	key := HashToken(c.Value)
	var csrf string
	var expiresUnix int64
	var remember int
	err = m.store.DB.QueryRow(
		`SELECT csrf_token, expires_at, remember FROM sessions WHERE token = ?`,
		key,
	).Scan(&csrf, &expiresUnix, &remember)
	if err == sql.ErrNoRows || err != nil {
		return nil, false
	}

	now := time.Now()
	if now.Unix() > expiresUnix {
		_, _ = m.store.DB.Exec(`DELETE FROM sessions WHERE token = ?`, key)
		clearSessionCookie(w, r)
		return nil, false
	}

	newExpiry := now.Add(sessionTTL(remember == 1))
	_, _ = m.store.DB.Exec(
		`UPDATE sessions SET expires_at = ?, last_seen_at = ? WHERE token = ?`,
		newExpiry.Unix(), now.Unix(), key,
	)
	setSessionCookie(w, r, c.Value, newExpiry, remember == 1)

	return &Session{Token: c.Value, CSRFToken: csrf, ExpiresAt: newExpiry}, true
}

// Alive reports whether the session of r still exists. It writes no cookie, so it can be
// used while a response is already streaming.
func (m *Manager) Alive(r *http.Request) bool {
	c, err := r.Cookie(SessionCookieName)
	if err != nil {
		return false
	}
	var n int
	err = m.store.DB.QueryRow(`SELECT COUNT(*) FROM sessions WHERE token = ? AND expires_at >= ?`, HashToken(c.Value), time.Now().Unix()).Scan(&n)
	return err == nil && n == 1
}

// DestroyOtherSessions removes every session except the one making this request.
func (m *Manager) DestroyOtherSessions(r *http.Request) error {
	c, err := r.Cookie(SessionCookieName)
	if err != nil || c.Value == "" {
		_, err := m.store.DB.Exec(`DELETE FROM sessions`)
		return err
	}
	_, err = m.store.DB.Exec(`DELETE FROM sessions WHERE token != ?`, HashToken(c.Value))
	return err
}

// DestroySession signs this browser out: its session row and cookie are removed.
// Other devices stay signed in.
func (m *Manager) DestroySession(w http.ResponseWriter, r *http.Request) error {
	clearSessionCookie(w, r)
	c, err := r.Cookie(SessionCookieName)
	if err != nil || c.Value == "" {
		return nil
	}
	_, err = m.store.DB.Exec(`DELETE FROM sessions WHERE token = ?`, HashToken(c.Value))
	return err
}

// DestroyAllSessions signs every browser out, this one included.
func (m *Manager) DestroyAllSessions(w http.ResponseWriter, r *http.Request) error {
	clearSessionCookie(w, r)
	_, err := m.store.DB.Exec(`DELETE FROM sessions`)
	return err
}

// RequireAdmin enforces a valid session and CSRF token on state-changing HTTP methods.
func (m *Manager) RequireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sess, ok := m.CheckAndRenew(w, r)
		if !ok {
			http.Error(w, `{"error":"authentication required"}`, http.StatusUnauthorized)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			provided := r.Header.Get("X-CSRF-Token")
			if provided == "" || subtle.ConstantTimeCompare([]byte(provided), []byte(sess.CSRFToken)) != 1 {
				http.Error(w, `{"error":"invalid csrf token"}`, http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// TrustProxyHeaders reports whether X-Forwarded-* headers on r may be believed.
// It is set by the api package, which knows the TRUSTED_PROXIES configuration.
var TrustProxyHeaders = func(r *http.Request) bool { return false }

func isHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return TrustProxyHeaders(r) && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func setSessionCookie(w http.ResponseWriter, r *http.Request, token string, expires time.Time, persistent bool) {
	c := &http.Cookie{
		Name:     SessionCookieName,
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		Secure:   isHTTPS(r),
		SameSite: http.SameSiteLaxMode,
	}
	if persistent {
		c.Expires = expires
		c.MaxAge = int(time.Until(expires).Seconds())
	}
	http.SetCookie(w, c)
}

func clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   isHTTPS(r),
		SameSite: http.SameSiteLaxMode,
	})
}
