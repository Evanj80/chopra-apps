package main

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

const hashPrefix = "pbkdf2-sha256$600000$"
const loginLifetime = 4 * time.Hour

type verifier struct{ salt, digest []byte }

func derive(password string, salt []byte) []byte {
	key, err := pbkdf2.Key(sha256.New, password, salt, 600000, 32)
	if err != nil {
		panic(err)
	}
	return key
}

func hashPassword(password string) string {
	salt := make([]byte, 16)
	rand.Read(salt)
	encode := base64.RawStdEncoding.EncodeToString
	return hashPrefix + encode(salt) + "$" + encode(derive(password, salt))
}

func readVerifier(path string) (*verifier, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.New("password hash file unavailable")
	}
	body, ok := strings.CutPrefix(strings.TrimSpace(string(raw)), hashPrefix)
	a, b, sep := strings.Cut(body, "$")
	salt, e1 := base64.RawStdEncoding.Strict().DecodeString(a)
	digest, e2 := base64.RawStdEncoding.Strict().DecodeString(b)
	if !ok || !sep || e1 != nil || e2 != nil || len(salt) != 16 || len(digest) != 32 {
		return nil, errors.New("invalid password hash file")
	}
	return &verifier{salt, digest}, nil
}

// Both buckets are process-wide. There is no IP history or forwarded-header trust.
type bucket struct {
	mu   sync.Mutex
	next time.Time
}

func (b *bucket) allow(now time.Time, burst int, period time.Duration) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.next.Before(now) {
		b.next = now
	}
	if !b.next.Before(now.Add(time.Duration(burst) * period)) {
		return false
	}
	b.next = b.next.Add(period)
	return true
}

// A login is also a handle for canceling pending invitations. Rooms never need
// to store the cookie. Established WebRTC streams have no dependency on it.
type login struct {
	expires time.Time
	timer   *time.Timer
}

type access struct {
	v          *verifier
	name       string
	secure     bool
	login, api bucket
	mu         sync.Mutex
	sessions   map[string]*login
	onRevoke   func(*login)
}

func newAccess(v *verifier, name string, secure bool) *access {
	if secure {
		name = "__Host-" + name
	}
	return &access{v: v, name: name, secure: secure, sessions: make(map[string]*login)}
}

func (a *access) cookie(value string, age int) *http.Cookie {
	return &http.Cookie{Name: a.name, Value: value, Path: "/", HttpOnly: true, Secure: a.secure, SameSite: http.SameSiteStrictMode, MaxAge: age}
}

func (a *access) current(r *http.Request) *login {
	c, err := r.Cookie(a.name)
	if err != nil || len(c.Value) != 32 {
		return nil
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	l := a.sessions[c.Value]
	if l == nil || !time.Now().Before(l.expires) {
		return nil
	}
	return l
}

func (a *access) valid(r *http.Request) bool { return a.current(r) != nil }

func (a *access) revoke(key string) {
	a.mu.Lock()
	l := a.sessions[key]
	delete(a.sessions, key)
	a.mu.Unlock()
	// Never acquire the room lock while holding the login lock.
	if l != nil {
		l.timer.Stop()
		if a.onRevoke != nil {
			a.onRevoke(l)
		}
	}
}

func (a *access) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(a.name); err == nil {
		a.revoke(c.Value)
	}
	http.SetCookie(w, a.cookie("", -1))
	w.WriteHeader(http.StatusNoContent)
}

func (a *access) unlock(w http.ResponseWriter, r *http.Request) {
	if !a.login.allow(time.Now(), 8, 6*time.Second) {
		w.Header().Set("Retry-After", "6")
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	var input struct{ Password string }
	if !decode(w, r, &input, 2048) || len(input.Password) > 512 || input.Password == "" {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if subtle.ConstantTimeCompare(derive(input.Password, a.v.salt), a.v.digest) != 1 {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	// Invalidate an old cookie only after checking the new password.
	if c, err := r.Cookie(a.name); err == nil {
		a.revoke(c.Value)
	}
	key := token()
	a.mu.Lock()
	if len(a.sessions) >= 256 {
		a.mu.Unlock()
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	l := &login{expires: time.Now().Add(loginLifetime)}
	a.sessions[key] = l
	l.timer = time.AfterFunc(loginLifetime, func() { a.revoke(key) })
	a.mu.Unlock()
	// No Expires / Max-Age attribute. A closed browser need not retain the cookie.
	http.SetCookie(w, a.cookie(key, 0))
	w.WriteHeader(http.StatusNoContent)
}
