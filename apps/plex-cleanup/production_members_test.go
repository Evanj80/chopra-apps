package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"chopra/plex-cleanup/internal/plexauth"
)

type testMembers struct {
	testAuth
	calls int
}

func (s *testMembers) Members(*http.Request) ([]plexauth.Member, error) {
	s.calls++
	return []plexauth.Member{{ID: "2", Name: "Member", Status: "pending"}}, nil
}
func (s *testMembers) RequestAccess(*http.Request) error             { s.calls++; return nil }
func (s *testMembers) SetMember(*http.Request, string, string) error { s.calls++; return nil }

func TestMemberRoutesRequireOriginAndStrictInput(t *testing.T) {
	svc := &testMembers{}
	p := &production{auth: svc, config: plexauth.Config{Origin: "https://purge.example", StateDir: "/data"}}
	call := func(path, origin, site, ct, body string) int {
		r := httptest.NewRequest("POST", "https://purge.example"+path, strings.NewReader(body))
		r.Header.Set("Origin", origin)
		r.Header.Set("Sec-Fetch-Site", site)
		r.Header.Set("Content-Type", ct)
		w := httptest.NewRecorder()
		p.ServeHTTP(w, r)
		return w.Code
	}
	for _, tc := range []struct {
		origin, site, ct, body string
		code                   int
	}{
		{"", "same-origin", "application/json", `{"id":"2"}`, 403},
		{"https://evil.example", "cross-site", "application/json", `{"id":"2"}`, 403},
		{"https://purge.example", "same-site", "application/json", `{"id":"2"}`, 403},
		{"https://purge.example", "same-origin", "application/jsonx", `{"id":"2"}`, 403},
		{"https://purge.example", "same-origin", "application/json", `{"id":"2","other":true}`, 400},
		{"https://purge.example", "same-origin", "application/json", `{"id":"2"}{}`, 400},
		{"https://purge.example", "same-origin", "application/json; charset=utf-8", `{"id":"2"}`, 200},
	} {
		if code := call("/api/members/approve", tc.origin, tc.site, tc.ct, tc.body); code != tc.code {
			t.Errorf("%+v got %d", tc, code)
		}
	}
	if svc.calls != 1 {
		t.Fatal("unexpected calls", svc.calls)
	}
	p.config.StateDir = ""
	if code := call("/api/access-request", "https://purge.example", "same-origin", "application/json", `{}`); code != 404 {
		t.Fatal(code)
	}
}
