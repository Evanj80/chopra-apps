package plexauth

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPinFlowAndEntitlement(t *testing.T) {
	var member atomic.Bool
	member.Store(true)
	var calls atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if strings.Contains(r.URL.String(), "secret") {
			t.Error("credential in URL")
		}
		switch r.URL.Path {
		case "/api/v2/pins":
			if r.Method != "POST" {
				t.Error(r.Method)
			}
			fmt.Fprint(w, `{"id":42,"code":"PIN"}`)
		case "/api/v2/pins/42":
			fmt.Fprint(w, `{"authToken":"account-secret"}`)
		case "/api/v2/user":
			if r.Header.Get("X-Plex-Token") != "account-secret" {
				t.Error("account token")
			}
			fmt.Fprint(w, `{"id":123,"title":"Member"}`)
		case "/api/v2/resources":
			if !member.Load() {
				fmt.Fprint(w, `[]`)
				return
			}
			fmt.Fprint(w, `[{"clientIdentifier":"server","provides":"server","accessToken":"user-server-secret"}]`)
		case "/identity":
			if r.Header.Get("X-Plex-Token") != "" {
				t.Error("identity request must be unauthenticated")
			}
			fmt.Fprint(w, `<MediaContainer machineIdentifier="server" />`)
		case "/library/sections":
			if r.Header.Get("X-Plex-Token") != "user-server-secret" {
				t.Error("server token")
			}
			fmt.Fprint(w, `{"MediaContainer":{"Directory":[{"key":"1"},{"key":"9"}]}}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	file := filepath.Join(t.TempDir(), "approvals.json")
	write := func(ids []string) {
		b, _ := json.Marshal(map[string]any{"ownerId": "999", "approvedIds": ids})
		if e := os.WriteFile(file, b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	write([]string{"123"})
	a, e := New(Config{Origin: "https://purge.example", ServerURL: srv.URL, ServerID: "server", ClientID: "client", ApprovalFile: file, Libraries: []string{"1", "2"}}, srv.Client())
	if e != nil {
		t.Fatal(e)
	}
	a.api = srv.URL
	w := httptest.NewRecorder()
	a.Start(w, httptest.NewRequest("GET", "https://purge.example/auth/start", nil))
	if w.Code != 303 {
		t.Fatal(w.Code, w.Body.String())
	}
	loc, e := url.Parse(w.Header().Get("Location"))
	if e != nil || loc.Host != "app.plex.tv" {
		t.Fatal(loc, e)
	}
	q, e := url.ParseQuery(strings.TrimPrefix(loc.Fragment, "?"))
	if e != nil {
		t.Fatal(e)
	}
	callback, e := url.Parse(q.Get("forwardUrl"))
	if e != nil {
		t.Fatal(e)
	}
	state := callback.Query().Get("state")
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].Secure || !cookies[0].HttpOnly {
		t.Fatal("state cookie")
	}
	req := httptest.NewRequest("GET", callback.String(), nil)
	req.AddCookie(cookies[0])
	w = httptest.NewRecorder()
	a.Callback(w, req)
	if w.Code != 303 {
		t.Fatal(w.Code, w.Body.String())
	}
	var session *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == "purge_session" {
			session = c
		}
	}
	if session == nil {
		t.Fatal("missing session")
	}
	w = httptest.NewRecorder()
	a.Callback(w, req)
	if w.Code != 400 {
		t.Fatal("replay accepted")
	}
	req = httptest.NewRequest("GET", "https://purge.example/api/catalog", nil)
	req.AddCookie(session)
	id, e := a.Check(req)
	if e != nil || id.ID != "123" || !id.Approved || id.Owner || len(id.Sections) != 1 || id.Sections[0] != "1" || id.ServerToken != "user-server-secret" {
		t.Fatal("identity scope", e)
	}
	b, _ := json.Marshal(id)
	if strings.Contains(string(b), "secret") {
		t.Fatal("token serialized")
	}
	before := calls.Load()
	if _, e = a.CheckArtwork(req); e != nil || calls.Load() != before {
		t.Fatal("art cache", e)
	}
	write([]string{"999"})
	if _, e = a.CheckArtwork(req); e == nil {
		t.Fatal("whitelist revocation accepted")
	}
	member.Store(false)
	if _, e = a.verify(req.Context(), "account-secret"); e == nil {
		t.Fatal("lost membership accepted")
	}
	if _, e = a.CheckArtwork(req); e == nil {
		t.Fatal("revoked session accepted")
	}
	_ = state
}

func TestApprovalIDs(t *testing.T) {
	file := filepath.Join(t.TempDir(), "approvals")
	for _, tc := range []struct {
		body  string
		valid bool
	}{
		{`{"ownerId":"123","approvedIds":["456"]}`, true},
		{`{"ownerId":"123","approvedIds":[]}`, true},
		{`{"ownerId":"0","approvedIds":["123"]}`, false},
		{`{"ownerId":"0123","approvedIds":["123"]}`, false},
		{`{"ownerId":"123","approvedIds":["1e2"]}`, false},
		{`{"ownerId":"123","approvedIds":[" 456"]}`, false},
		{`{"ownerId":"123","approvedIds":["456","456"]}`, false},
		{`{"ownerId":"9223372036854775808","approvedIds":[]}`, false},
		{`{"ownerId":"123","approvedIds":["456"]}{}`, false},
	} {
		if err := os.WriteFile(file, []byte(tc.body), 0600); err != nil {
			t.Fatal(err)
		}
		_, err := readApprovals(file)
		if (err == nil) != tc.valid {
			t.Errorf("approval %s: %v", tc.body, err)
		}
	}
}

func TestIdentityFormatsAndUnverifiedServer(t *testing.T) {
	for _, tc := range []struct {
		body  string
		valid bool
	}{
		{`<MediaContainer machineIdentifier="server"/>`, true},
		{`{"MediaContainer":{"machineIdentifier":"server"}}`, true},
		{`<MediaContainer machineIdentifier="other"/>`, false},
		{`{"MediaContainer":{"machineIdentifier":"other"}}`, false},
		{`<html>bad</html>`, false},
		{`{"MediaContainer":{}}`, false},
	} {
		t.Run(tc.body, func(t *testing.T) {
			var sections atomic.Int64
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.Path {
				case "/api/v2/user":
					fmt.Fprint(w, `{"id":123}`)
				case "/api/v2/resources":
					fmt.Fprint(w, `[{"clientIdentifier":"server","provides":"server","accessToken":"secret"}]`)
				case "/identity":
					if r.Header.Get("X-Plex-Token") != "" {
						t.Error("credential sent before server identity verified")
					}
					fmt.Fprint(w, tc.body)
				case "/library/sections":
					sections.Add(1)
					fmt.Fprint(w, `{"MediaContainer":{"Directory":[{"key":"1"}]}}`)
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			file := filepath.Join(t.TempDir(), "approvals")
			if err := os.WriteFile(file, []byte(`{"ownerId":"123","approvedIds":["123"]}`), 0600); err != nil {
				t.Fatal(err)
			}
			a, err := New(Config{Origin: "https://purge.example", ServerURL: srv.URL, ServerID: "server", ClientID: "client", ApprovalFile: file, Libraries: []string{"1"}}, srv.Client())
			if err != nil {
				t.Fatal(err)
			}
			a.api = srv.URL
			_, err = a.verify(t.Context(), "account")
			if (err == nil) != tc.valid || (sections.Load() > 0) != tc.valid {
				t.Fatalf("verify %v, sections %d", err, sections.Load())
			}
		})
	}
}

func TestConcurrentChecksCoalescePerSession(t *testing.T) {
	var users atomic.Int64
	entered, release := make(chan struct{}), make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/user":
			if users.Add(1) == 1 {
				close(entered)
			}
			<-release
			fmt.Fprint(w, `{"id":123}`)
		case "/api/v2/resources":
			fmt.Fprint(w, `[{"clientIdentifier":"server","provides":"server","accessToken":"secret"}]`)
		case "/identity":
			fmt.Fprint(w, `<MediaContainer machineIdentifier="server"/>`)
		case "/library/sections":
			fmt.Fprint(w, `{"MediaContainer":{"Directory":[{"key":"1"}]}}`)
		}
	}))
	defer srv.Close()
	file := filepath.Join(t.TempDir(), "approvals")
	if err := os.WriteFile(file, []byte(`{"ownerId":"123","approvedIds":["123"]}`), 0600); err != nil {
		t.Fatal(err)
	}
	a, err := New(Config{Origin: "https://purge.example", ServerURL: srv.URL, ServerID: "server", ClientID: "client", ApprovalFile: file, Libraries: []string{"1"}}, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	a.api = srv.URL
	a.sessions["session"] = session{Token: "account", Expires: time.Now().Add(time.Hour)}
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r := httptest.NewRequest("GET", "/", nil)
			r.AddCookie(&http.Cookie{Name: "purge_session", Value: "session"})
			if id, err := a.Check(r); err != nil || !id.Approved {
				t.Errorf("check: %v", err)
			}
		}()
	}
	<-entered
	// Let the remaining checks join the in-flight verification.
	time.Sleep(50 * time.Millisecond)
	close(release)
	wg.Wait()
	if users.Load() != 1 {
		t.Fatalf("verification calls: %d", users.Load())
	}
}

func TestDirectVerifiedTransportAndNoRedirect(t *testing.T) {
	file := filepath.Join(t.TempDir(), "approvals")
	if err := os.WriteFile(file, []byte(`{"ownerId":"123","approvedIds":["123"]}`), 0600); err != nil {
		t.Fatal(err)
	}
	var targetCalls atomic.Int64
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		targetCalls.Add(1)
	}))
	defer target.Close()
	source := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer source.Close()
	cfg := Config{Origin: "https://purge.example", ServerURL: source.URL, ServerID: "server", ClientID: "client", ApprovalFile: file, Libraries: []string{"1"}}
	a, err := New(cfg, nil)
	if err != nil {
		t.Fatal(err)
	}
	if tr, ok := a.client.Transport.(*http.Transport); !ok || tr.Proxy != nil {
		t.Fatal("default transport must not use a proxy")
	}
	var out machineIdentity
	if err := a.request(t.Context(), "GET", source.URL+"/identity", "", &out); err == nil {
		t.Fatal("untrusted TLS certificate accepted")
	}
	a, err = New(cfg, source.Client())
	if err != nil {
		t.Fatal(err)
	}
	if err := a.request(t.Context(), "GET", source.URL+"/identity", "secret", &out); err == nil || targetCalls.Load() != 0 {
		t.Fatal("redirect followed")
	}
}
func TestConfigAndRateLimits(t *testing.T) {
	f := filepath.Join(t.TempDir(), "approvals")
	os.WriteFile(f, []byte(`{"ownerId":"1","approvedIds":["1"]}`), 0644)
	c := Config{Origin: "https://purge.example", ServerURL: "http://localhost:32400", ServerID: "server", ClientID: "client", ApprovalFile: f, Libraries: []string{"1"}}
	if _, e := New(c, nil); e == nil {
		t.Fatal("public approval file accepted")
	}
	os.Chmod(f, 0600)
	c.Origin = "http://purge.example"
	if _, e := New(c, nil); e == nil {
		t.Fatal("insecure origin")
	}
	c.Origin = "https://purge.example"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `{"id":1,"code":"PIN"}`) }))
	defer srv.Close()
	a, e := New(c, srv.Client())
	if e != nil {
		t.Fatal(e)
	}
	a.api = srv.URL
	for i := 0; i < 6; i++ {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/auth/start", nil)
		a.Start(w, r)
		if i == 5 && w.Code != 429 {
			t.Fatal("rate limit", w.Code)
		}
	}
}
