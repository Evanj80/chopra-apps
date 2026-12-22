package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAccess(t *testing.T) {
	const origin = "https://chat.example.test"
	path := filepath.Join(t.TempDir(), "hash")
	if _, e := readVerifier(path); e == nil {
		t.Fatal("missing verifier accepted")
	}
	os.WriteFile(path, []byte("invalid"), 0600)
	if _, e := readVerifier(path); e == nil {
		t.Fatal("bad verifier accepted")
	}
	secret := token()
	os.WriteFile(path, []byte(hashPassword(secret)), 0600)
	v, err := readVerifier(path)
	if err != nil {
		t.Fatal(err)
	}
	s := newSite("chat", origin, "https://share.example.test", v, nil)
	h := &service{host: "chat.example.test", sites: map[string]*site{"chat": s}}
	call := func(host, route, from string, cookie *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", host+route, strings.NewReader(`{"password":"`+secret+`"}`))
		r.Header.Set("Origin", from)
		r.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if call("https://other.test", "/chat/login", origin, nil).Code != 403 || call(origin, "/chat/login", "https://other.test", nil).Code != 403 {
		t.Fatal("host/origin")
	}
	if call(origin, "/share/login", origin, nil).Code != 404 {
		t.Fatal("wrong app")
	}
	w := call(origin, "/chat/login", origin, nil)
	if w.Code != 204 {
		t.Fatal("login")
	}
	cookie := w.Result().Cookies()[0]
	r := httptest.NewRequest("GET", origin+"/chat/check", nil)
	r.AddCookie(cookie)
	if !s.access.valid(r) || newAccess(v, "chopra-chat", true).valid(r) {
		t.Fatal("restart isolation")
	}
	s.access.mu.Lock()
	s.access.sessions[cookie.Value].expires = time.Now().Add(-time.Second)
	s.access.mu.Unlock()
	if s.access.valid(r) || call(origin, "/chat/take", origin, cookie).Code != 401 {
		t.Fatal("expired session")
	}
	var b bucket
	now := time.Now()
	if !b.allow(now, 1, time.Second) || b.allow(now, 1, time.Second) || !b.allow(now.Add(time.Second), 1, time.Second) {
		t.Fatal("rate limit")
	}
}
func TestSettings(t *testing.T) {
	t.Setenv("STUN_URLS", "")
	for _, o := range []string{"", "http://chat.example.test", "https://user@chat.example.test", "https://chat.example.test/", "https://chat.example.test#frag"} {
		if publicHost(o) != "" {
			t.Fatal("invalid origin accepted")
		}
	}
	key := token()
	file := filepath.Join(t.TempDir(), "key")
	os.WriteFile(file, []byte(key), 0600)
	if r, e := readICEConfig("turn:example.test:3478", file+"missing"); e == nil || r != nil {
		t.Fatal("missing key")
	}
	r, e := readICEConfig("turn:example.test:3478?transport=udp,turns:example.test:5349?transport=tcp", file)
	if e != nil {
		t.Fatal(e)
	}
	a, b := r.settings(""), r.settings("")
	if len(a.Servers) != 1 || len(a.Servers[0].URLs) != 2 || a.Servers[0].Credential == b.Servers[0].Credential || a.Servers[0].Credential == key {
		t.Fatal("TURN credentials")
	}
}

func TestDirectSTUN(t *testing.T) {
	for _, bad := range []string{"turn:example.org:3478", "stun:x:0", "stun:x:65536", "stun:user@host:3478"} {
		t.Setenv("STUN_URLS", bad)
		if _, err := readICEConfig("", ""); err == nil {
			t.Fatal("accepted invalid STUN")
		}
	}
	t.Setenv("STUN_URLS", "stun:example.org:3478,stun:example.org:443")
	r, err := readICEConfig("", "")
	if err != nil {
		t.Fatal(err)
	}
	servers := r.settings("").Servers
	if len(servers) != 1 || len(servers[0].URLs) != 2 || servers[0].Credential != "" || servers[0].Username != "" {
		t.Fatal("expected STUN only")
	}
}
