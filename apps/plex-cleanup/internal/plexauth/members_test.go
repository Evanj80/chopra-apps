package plexauth

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMemberLifecycle(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/user":
			switch r.Header.Get("X-Plex-Token") {
			case "owner":
				fmt.Fprint(w, `{"id":1,"title":"Owner"}`)
			case "member":
				fmt.Fprint(w, `{"id":2,"title":"Member"}`)
			default:
				http.Error(w, "unauthorized", 401)
			}
		case "/api/v2/resources":
			fmt.Fprint(w, `[{"clientIdentifier":"server","provides":"server","accessToken":"server-token"}]`)
		case "/identity":
			fmt.Fprint(w, `<MediaContainer machineIdentifier="server"/>`)
		case "/library/sections":
			fmt.Fprint(w, `{"MediaContainer":{"Directory":[{"key":"1"}]}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	file := filepath.Join(dir, "approvals.json")
	if err := os.WriteFile(file, []byte(`{"ownerId":"1","approvedIds":["3"]}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg := Config{Origin: "https://purge.example", ServerURL: srv.URL, ServerID: "server", ClientID: "client", ApprovalFile: file, StateDir: filepath.Join(dir, "state"), Libraries: []string{"1"}}
	newAuth := func() *Auth {
		a, err := New(cfg, srv.Client())
		if err != nil {
			t.Fatal(err)
		}
		a.api = srv.URL
		for _, token := range []string{"owner", "member"} {
			id, err := a.verify(httptest.NewRequest("GET", "/", nil).Context(), token)
			if err != nil {
				t.Fatal(err)
			}
			a.sessions[token] = session{Token: token, Expires: time.Now().Add(time.Hour), Identity: id, Checked: time.Now()}
		}
		return a
	}
	req := func(token string) *http.Request {
		r := httptest.NewRequest("GET", "https://purge.example/", nil)
		r.AddCookie(&http.Cookie{Name: "purge_session", Value: token})
		return r
	}
	a := newAuth()
	owner, member := req("owner"), req("member")
	if _, err := a.Members(member); !errors.Is(err, ErrForbidden) {
		t.Fatal("member listing", err)
	}
	if err := a.SetMember(member, "2", "approved"); !errors.Is(err, ErrForbidden) {
		t.Fatal("member approval", err)
	}
	if err := a.SetMember(owner, "777", "approved"); !errors.Is(err, ErrMemberInput) {
		t.Fatal("unknown approval", err)
	}
	if err := a.SetMember(owner, "1", "revoked"); !errors.Is(err, ErrForbidden) {
		t.Fatal("owner revoke", err)
	}
	if err := a.RequestAccess(member); err != nil {
		t.Fatal(err)
	}
	if err := a.RequestAccess(member); err != nil {
		t.Fatal(err)
	}
	id, err := a.Check(member)
	if err != nil || id.Approved || !id.AccessRequested {
		t.Fatal(id, err)
	}
	list, err := a.Members(owner)
	if err != nil || len(list) != 3 {
		t.Fatal(list, err)
	}
	if err := a.SetMember(owner, "2", "approved"); err != nil {
		t.Fatal(err)
	}
	id, err = a.Check(member)
	if err != nil || !id.Approved || id.AccessRequested {
		t.Fatal(id, err)
	}
	st, err := os.Stat(filepath.Join(cfg.StateDir, "members.json"))
	if err != nil || st.Mode().Perm() != 0600 {
		t.Fatal(st, err)
	}
	a = newAuth()
	id, err = a.Check(member)
	if err != nil || !id.Approved {
		t.Fatal("restart", id, err)
	}
	if err := a.SetMember(owner, "2", "revoked"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.CheckArtwork(member); err == nil {
		t.Fatal("revoked artwork")
	}
	a = newAuth()
	id, err = a.Check(member)
	if err != nil || id.Approved {
		t.Fatal("revocation restart", id, err)
	}
	if err := a.RequestAccess(member); err != nil {
		t.Fatal(err)
	}
	id, err = a.Check(member)
	if err != nil || id.Approved || !id.AccessRequested {
		t.Fatal("re-request", id, err)
	}
	// Revocation overrides the read-only source and survives a restart.
	if err := a.SetMember(owner, "3", "revoked"); err != nil {
		t.Fatal(err)
	}
	a = newAuth()
	id = a.applyApproval(Identity{ID: "3"}, approvals{Owner: "1", Approved: []string{"3"}})
	if id.Approved {
		t.Fatal("source approval bypassed revocation")
	}
}
func TestMemberStoreRejectsUnsafeState(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0777); err != nil {
		t.Fatal(err)
	}
	if _, err := openMemberStore(dir); err == nil {
		t.Fatal("writable directory accepted")
	}
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "members.json")
	if err := os.WriteFile(path, []byte(`{"version":1,"members":{}}`), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := openMemberStore(dir); err == nil {
		t.Fatal("public state accepted")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "other"), path); err != nil {
		t.Fatal(err)
	}
	if _, err := openMemberStore(dir); err == nil {
		t.Fatal("symlink accepted")
	}
}
