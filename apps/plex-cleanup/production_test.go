package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"chopra/plex-cleanup/internal/plexauth"
)

type testAuth struct{ id plexauth.Identity }

func (a *testAuth) Start(http.ResponseWriter, *http.Request)              {}
func (a *testAuth) Callback(http.ResponseWriter, *http.Request)           {}
func (a *testAuth) Logout(http.ResponseWriter, *http.Request)             {}
func (a *testAuth) Check(*http.Request) (plexauth.Identity, error)        { return a.id, nil }
func (a *testAuth) CheckArtwork(*http.Request) (plexauth.Identity, error) { return a.id, nil }
func TestProductionArtworkLinksAndScope(t *testing.T) {
	var catalogCalls atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Plex-Token") != "per-user-token" {
			t.Error("wrong token")
		}
		switch r.URL.Path {
		case "/library/sections/1/all":
			catalogCalls.Add(1)
			if r.URL.Query().Get("type") == "" {
				fmt.Fprint(w, `<MediaContainer totalSize="1"><Video ratingKey="10" type="movie" title="Film" thumb="/library/metadata/10/thumb/123" art="/library/metadata/10/art/124"/></MediaContainer>`)
			} else {
				fmt.Fprint(w, `<MediaContainer totalSize="0"/>`)
			}
		case "/library/metadata/10/thumb/123", "/library/metadata/10/art/124":
			w.Header().Set("Content-Type", "image/png")
			w.Write([]byte{137, 80, 78, 71, 13, 10, 26, 10})
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	auth := &testAuth{plexauth.Identity{ID: "1", Approved: true, Eligible: true, Sections: []string{"1"}, ServerToken: "per-user-token"}}
	p := &production{auth: auth, config: plexauth.Config{Origin: "https://purge.example", ServerURL: srv.URL, Libraries: []string{"1"}}, cache: map[string]catalogCache{}}
	call := func(path string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "https://purge.example"+path, nil)
		r.AddCookie(&http.Cookie{Name: "purge_session", Value: "session"})
		w := httptest.NewRecorder()
		p.ServeHTTP(w, r)
		return w
	}
	w := call("/api/catalog")
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	for _, path := range []string{"/api/art/10/poster", "/api/art/10/backdrop"} {
		if !strings.Contains(w.Body.String(), path) {
			t.Fatal("missing link", path)
		}
		art := call(path)
		if art.Code != 200 || art.Header().Get("Content-Type") != "image/png" {
			t.Fatal(path, art.Code, art.Body.String())
		}
	}
	before := catalogCalls.Load()
	if before != 1 {
		t.Fatal("art reloaded catalog", before)
	}
	auth.id.Sections = []string{"2"}
	if call("/api/art/10/poster").Code != 404 {
		t.Fatal("changed scope allowed")
	}
	auth.id.Approved = false
	if call("/api/catalog").Code != 403 {
		t.Fatal("unapproved catalog")
	}
	if call("/api/login").Code != 404 {
		t.Fatal("fixture login enabled")
	}
}
