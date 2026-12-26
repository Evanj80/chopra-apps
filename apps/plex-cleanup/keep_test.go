package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"chopra/plex-cleanup/internal/plexauth"
)

func TestProductionKeepScopeAndPersistence(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/library/sections/1/all" && r.URL.Query().Get("type") == "" {
			fmt.Fprint(w, `<MediaContainer totalSize="1"><Video ratingKey="10" type="movie" title="Film"/></MediaContainer>`)
			return
		}
		if r.URL.Path == "/library/sections/1/all" {
			fmt.Fprint(w, `<MediaContainer totalSize="0"/>`)
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()
	dir := t.TempDir()
	store, e := openKeepStore(dir)
	if e != nil {
		t.Fatal(e)
	}
	auth := &testAuth{id: plexauth.Identity{ID: "2", Name: "Member", Approved: true, Eligible: true, Sections: []string{"1"}, ServerToken: "secret"}}
	p := &production{auth: auth, config: plexauth.Config{Origin: "https://purge.example", ServerURL: srv.URL, ServerID: "server", Libraries: []string{"1"}}, keep: store, cache: map[string]catalogCache{}}
	call := func(method, path, body, session, origin string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "https://purge.example"+path, strings.NewReader(body))
		if session != "" {
			r.AddCookie(&http.Cookie{Name: "purge_session", Value: session})
		}
		if method == "POST" {
			r.Header.Set("Origin", origin)
			r.Header.Set("Content-Type", "application/json")
		}
		w := httptest.NewRecorder()
		p.ServeHTTP(w, r)
		return w
	}
	post := func(body string) *httptest.ResponseRecorder {
		return call("POST", "/api/keep", body, "session", "https://purge.example")
	}
	if w := post(`{"id":"10","starred":true}`); w.Code != 404 {
		t.Fatal("uncached", w.Code, w.Body.String())
	}
	if w := call("GET", "/api/catalog", "", "session", ""); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if w := call("POST", "/api/keep", `{"id":"10","starred":true}`, "session", "https://evil.example"); w.Code != 403 {
		t.Fatal("origin", w.Code)
	}
	if w := call("POST", "/api/keep", `{"id":"10","starred":true}`, "other", "https://purge.example"); w.Code != 404 {
		t.Fatal("session", w.Code)
	}
	if w := post(`{"id":"10","starred":true,"userId":"3"}`); w.Code != 400 {
		t.Fatal("spoof", w.Code)
	}
	if w := post(`{"id":"10"}`); w.Code != 400 {
		t.Fatal("missing value", w.Code)
	}
	auth.id.Sections = []string{"2"}
	if w := post(`{"id":"10","starred":true}`); w.Code != 404 {
		t.Fatal("changed sections", w.Code)
	}
	auth.id.Sections = []string{"1"}
	auth.id.Approved = false
	if w := post(`{"id":"10","starred":true}`); w.Code != 403 {
		t.Fatal("revoked", w.Code)
	}
	auth.id.Approved = true
	w := post(`{"id":"10","starred":true}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"id":"2"`) {
		t.Fatal(w.Code, w.Body.String())
	}
	st, e := os.Stat(filepath.Join(dir, "keep.json"))
	if e != nil || st.Mode().Perm() != 0600 {
		t.Fatal(st, e)
	}
	p.keep, e = openKeepStore(dir)
	if e != nil {
		t.Fatal(e)
	}
	w = call("GET", "/api/catalog", "", "session", "")
	var catalog struct {
		Items []Item `json:"items"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &catalog) != nil || len(catalog.Items) != 1 || len(catalog.Items[0].KeepBy) != 1 {
		t.Fatal(w.Code, w.Body.String())
	}
	auth.id.ID = "3"
	auth.id.Name = "Other"
	if w := post(`{"id":"10","starred":true}`); w.Code != 200 {
		t.Fatal(w.Code)
	}
	if w := post(`{"id":"10","starred":false}`); w.Code != 200 || !strings.Contains(w.Body.String(), `"id":"2"`) || strings.Contains(w.Body.String(), `"id":"3"`) {
		t.Fatal(w.Code, w.Body.String())
	}
}
func TestKeepStoreServerIsolationAndConcurrentWrites(t *testing.T) {
	dir := t.TempDir()
	s, e := openKeepStore(dir)
	if e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	for i := 1; i <= 20; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, err := s.set("server1", "10", Person{ID: fmt.Sprint(i), Name: "Name"}, true)
			if err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	if len(s.snapshot("server1")["10"]) != 20 || len(s.snapshot("server2")["10"]) != 0 {
		t.Fatal("server isolation or lost update")
	}
	s, e = openKeepStore(dir)
	if e != nil || len(s.snapshot("server1")["10"]) != 20 {
		t.Fatal("restart", e)
	}
	if e = os.Chmod(filepath.Join(dir, "keep.json"), 0644); e != nil {
		t.Fatal(e)
	}
	if _, e = openKeepStore(dir); e == nil {
		t.Fatal("public state accepted")
	}
}
