package main

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	sessionCookie = "bb_session"
	sessionTTL    = 30 * 24 * time.Hour // "remember me"
	shortTTL      = 12 * time.Hour      // otherwise: also ends when the browser closes
	failureDelay  = time.Second
)

// Auth guards the endpoints that change things with a single admin password.
// A browser logs in once and gets a session cookie; scripts can send the
// password as a bearer token instead. With no password configured, every
// protected endpoint is refused.
type Auth struct {
	passwordHash [sha256.Size]byte
	enabled      bool

	loginMu sync.Mutex // serialises login attempts, so guesses are limited to one per failureDelay

	// A wrong password sent as a bearer token shuts that way in for
	// failureDelay, so it can't be used to guess faster than the login can.
	bearerMu    sync.Mutex
	bearerShut  time.Time // no bearer password is looked at before this
	bearerClock func() time.Time

	mu       sync.Mutex
	sessions map[string]time.Time // token -> expiry
	now      func() time.Time
}

func NewAuth(password string) *Auth {
	a := &Auth{sessions: map[string]time.Time{}, now: time.Now, bearerClock: time.Now}
	if password != "" {
		a.enabled = true
		a.passwordHash = sha256.Sum256([]byte(password))
	}
	return a
}

func (a *Auth) Enabled() bool { return a.enabled }

// checkPassword compares in constant time; hashing first makes the
// comparison independent of the password's length too.
func (a *Auth) checkPassword(pw string) bool {
	if !a.enabled {
		return false
	}
	h := sha256.Sum256([]byte(pw))
	return subtle.ConstantTimeCompare(h[:], a.passwordHash[:]) == 1
}

func (a *Auth) newSession(ttl time.Duration) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	token := hex.EncodeToString(b)

	a.mu.Lock()
	defer a.mu.Unlock()
	now := a.now()
	for t, exp := range a.sessions {
		if now.After(exp) {
			delete(a.sessions, t)
		}
	}
	a.sessions[token] = now.Add(ttl)
	return token, nil
}

func (a *Auth) validSession(token string) bool {
	if token == "" {
		return false
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	exp, ok := a.sessions[token]
	if !ok {
		return false
	}
	if a.now().After(exp) {
		delete(a.sessions, token)
		return false
	}
	return true
}

func (a *Auth) endSession(token string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.sessions, token)
}

// Authenticated reports whether the request carries a valid session cookie
// or the admin password as a bearer token.
func (a *Auth) Authenticated(r *http.Request) bool {
	if !a.enabled {
		return false
	}
	if c, err := r.Cookie(sessionCookie); err == nil && a.validSession(c.Value) {
		return true
	}
	if token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
		return a.checkBearer(token, r.RemoteAddr)
	}
	return false
}

// checkBearer checks a password sent as a bearer token. After a wrong one,
// every bearer password (right or wrong) is refused unread for
// failureDelay: at most one guess a second overall, as with the login, and
// without holding requests open.
func (a *Auth) checkBearer(token, remote string) bool {
	a.bearerMu.Lock()
	defer a.bearerMu.Unlock()
	now := a.bearerClock()
	if now.Before(a.bearerShut) {
		return false
	}
	if a.checkPassword(token) {
		return true
	}
	a.bearerShut = now.Add(failureDelay)
	slog.Warn("wrong password sent as a bearer token", "remote", remote)
	return false
}

// Require wraps a handler so it only runs for authenticated requests.
func (a *Auth) Require(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !a.enabled {
			http.Error(w, "Admin access is disabled. Set ADMIN_PASSWORD on the server to enable it.", http.StatusForbidden)
			return
		}
		if !a.Authenticated(r) {
			http.Error(w, "Sign in required.", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

func (a *Auth) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !a.enabled {
		http.Error(w, "Admin access is disabled. Set ADMIN_PASSWORD on the server to enable it.", http.StatusForbidden)
		return
	}
	var body struct {
		Password string `json:"password"`
		Remember bool   `json:"remember"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "Expected JSON: {\"password\": \"...\"}", http.StatusBadRequest)
		return
	}

	a.loginMu.Lock()
	ok := a.checkPassword(body.Password)
	if !ok {
		time.Sleep(failureDelay) // held under loginMu: at most one guess per second overall
	}
	a.loginMu.Unlock()

	if !ok {
		slog.Warn("failed login", "remote", r.RemoteAddr)
		http.Error(w, "Wrong password.", http.StatusUnauthorized)
		return
	}

	ttl := shortTTL
	if body.Remember {
		ttl = sessionTTL
	}
	token, err := a.newSession(ttl)
	if err != nil {
		slog.Error("creating session", "err", err)
		http.Error(w, "Couldn't create a session.", http.StatusInternalServerError)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    token,
		Path:     "/",
		MaxAge:   maxAge(body.Remember),
		HttpOnly: true,
		Secure:   r.TLS != nil,
		SameSite: http.SameSiteStrictMode,
	})
	writeJSON(w, map[string]bool{"authenticated": true})
}

func (a *Auth) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		a.endSession(c.Value)
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookie,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   r.TLS != nil,
		SameSite: http.SameSiteStrictMode,
	})
	w.WriteHeader(http.StatusNoContent)
}

// handleSession tells the dashboard whether sign-in is available and whether
// this browser is signed in.
func (a *Auth) handleSession(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, map[string]bool{"enabled": a.enabled, "authenticated": a.Authenticated(r)})
}

// maxAge keeps a remembered session's cookie for its lifetime; otherwise the
// cookie has no expiry, so the browser drops it when it closes.
func maxAge(remember bool) int {
	if remember {
		return int(sessionTTL.Seconds())
	}
	return 0
}
