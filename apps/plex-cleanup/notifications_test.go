package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"chopra/plex-cleanup/internal/plexauth"
)

type alertAuth struct{ testAuth }

func (a *alertAuth) OwnerID() string { return "1" }
func (a *alertAuth) RemovalAccess(id string) (bool, bool, bool, error) {
	return true, false, id == "1", nil
}

type mailTransport func(*http.Request) (*http.Response, error)

func (f mailTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPrivateReview(t *testing.T) {
	dir := t.TempDir()
	q, e := openRemovalStore(dir, "test")
	if e != nil {
		t.Fatal(e)
	}
	k, e := openKeepStore(dir)
	if e != nil {
		t.Fatal(e)
	}
	u := plexauth.Identity{ID: "2", Name: "Private name", Email: "user@example.org", Approved: true, Eligible: true, Sections: []string{"3"}}
	a := &alertAuth{testAuth{u}}
	p := &production{auth: a, config: plexauth.Config{Origin: "https://test.example", ServerID: "test"}, removals: q, keep: k, mailer: &resendMailer{From: "alerts@example.org", origin: "https://test.example", Key: "secret"}}
	now := time.Now().UTC()
	j := &removalJob{Job: Job{ID: uid(), UserID: "4", Files: 1, Bytes: 10, Targets: []string{"5"}, IDs: []string{"6"}, Status: "awaiting_review", Items: []Item{{ID: "6", Title: "Private title"}}}, CreatedAt: now, Sections: u.Sections, Scope: "scope", Watch: []string{"5", "6"}}
	if p.reviewAllowed(j, now.Add(reviewHold-time.Nanosecond)) == nil || p.reviewAllowed(j, now.Add(reviewHold)) != nil {
		t.Fatal("hold boundary")
	}
	call := func(method, body string) string {
		r := httptest.NewRequest(method, p.config.Origin+"/api/notifications", strings.NewReader(body))
		r.Header.Set("Origin", p.config.Origin)
		r.Header.Set("Content-Type", "application/json")
		r.AddCookie(&http.Cookie{Name: "purge_session", Value: "test"})
		w := httptest.NewRecorder()
		p.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	if strings.Contains(call("GET", ""), `"enabled":true`) {
		t.Fatal("email must require opt in")
	}
	call("POST", `{"enabled":true}`)
	e = q.update(now, func(d *removalDisk) error {
		j.addNotices(d, map[string][]string{"2": {"6"}, "4": {"6"}}, now)
		d.Jobs[j.ID] = j
		return nil
	})
	if e != nil || len(j.Alerts) != 1 {
		t.Fatal("queue", e)
	}
	token := j.Alerts[0].Token
	public, _ := json.Marshal(removalPublic(j))
	profile, _ := json.Marshal(u)
	if strings.Contains(string(public), token) || strings.Contains(string(profile), u.Email) {
		t.Fatal("private metadata leak")
	}
	if !strings.Contains(call("GET", ""), token) {
		t.Fatal("no alert")
	}
	a.id.ID = "7"
	if strings.Contains(call("GET", ""), token) {
		t.Fatal("wrong account")
	}
	a.id = u
	a.id.Sections = nil
	if strings.Contains(call("GET", ""), token) {
		t.Fatal("wrong library")
	}
	a.id = u
	attempts := 0
	p.mailer.client = &http.Client{Transport: mailTransport(func(r *http.Request) (*http.Response, error) {
		attempts++
		b, _ := io.ReadAll(r.Body)
		if r.URL.String() != "https://api.resend.com/emails" || r.Header.Get("Idempotency-Key") != "review-"+token || !strings.Contains(string(b), "/#review="+token) || strings.Contains(string(b), "Private") || strings.Contains(string(b), j.ID) {
			t.Fatal("unexpected delivery")
		}
		code := 200
		if attempts == 1 {
			code = 503
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(""))}, nil
	})}
	p.mailTick(context.Background(), now)
	p.mailTick(context.Background(), now.Add(time.Second))
	p.mailTick(context.Background(), now.Add(2*time.Minute))
	p.mailTick(context.Background(), now.Add(4*time.Minute))
	if attempts != 2 {
		t.Fatal(attempts)
	}
	call("POST", `{"enabled":false}`)
	if _, e = k.set("test", "5", Person{ID: "2", Name: "member"}, true); e != nil {
		t.Fatal(e)
	}
	if p.reviewAllowed(j, now.Add(25*time.Hour)) == nil {
		t.Fatal("saved child bypassed")
	}
	if e = p.blockSaved("5"); e != nil {
		t.Fatal(e)
	}
	d, e := q.read()
	if e != nil || d.Jobs[j.ID].Status != "blocked" || len(d.inbox(u, now)) != 0 || len(d.Emails) != 0 {
		t.Fatal("block or preference", e)
	}
	owner := plexauth.Identity{ID: "1", Owner: true, Sections: u.Sections}
	if alerts := d.inbox(owner, now); len(alerts) != 1 || !alerts[0].Saved {
		t.Fatal("owner alert")
	}
}
