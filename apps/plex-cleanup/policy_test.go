package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func stamp() time.Time { return time.Date(2026, 3, 8, 9, 0, 0, 0, time.UTC) }
func addSeries(s *State, n int, size int64) {
	r := &Record{Item: Item{ID: "big", Title: "Long Series", Type: "series", Managed: true, Monitoring: true}}
	for i := 0; i < n; i++ {
		id := fmt.Sprintf("big-%d", i)
		fid := "f-" + id
		s.Files[fid] = &File{ID: fid, Bytes: size, Parent: id, Identity: fid, Managed: true, Safe: true, Monitoring: true, PlexVisible: true}
		s.Records[id] = &Record{Item: Item{ID: id, Title: id, Type: "episode", ParentID: "big", Managed: true, Monitoring: true}, Targets: []string{fid}}
		r.Targets = append(r.Targets, fid)
	}
	s.Records["big"] = r
}
func makeJob(t *testing.T, s *State, actor string, ids []string, mode, phrase string, now time.Time) *Job {
	t.Helper()
	p, e := resolve(s, actor, ids, mode, now)
	if e != nil {
		t.Fatal(e)
	}
	s.Previews[p.ID] = p
	j, e := confirm(s, actor, p.ID, phrase, true, now)
	if e != nil {
		t.Fatal(e)
	}
	return j
}
func TestScopeAndSafety(t *testing.T) {
	s := fixture()
	now := stamp()
	if _, e := resolve(s, "taylor", []string{"m1"}, "files", now); e == nil {
		t.Fatal("unapproved access")
	}
	if _, e := resolve(s, "riley", []string{"m6"}, "files", now); e == nil {
		t.Fatal("unmanaged")
	}
	if _, e := resolve(s, "riley", []string{"file-m1"}, "files", now); e == nil {
		t.Fatal("forged raw file")
	}
	s.Files["file-m2-hd"].Playing = true
	if _, e := resolve(s, "riley", []string{"file-m2"}, "files", now); e == nil {
		t.Fatal("sibling version playing")
	}
	s.Files["file-m2-hd"].Playing = false
	s.Files["file-s1-e2"].Playing = true
	if _, e := resolve(s, "riley", []string{"s1"}, "stop", now); e == nil {
		t.Fatal("series playback")
	}
	s.Files["file-s1-e2"].Playing = false
	s.Files["file-m1"].Importing = true
	if _, e := resolve(s, "riley", []string{"m1"}, "files", now); e == nil {
		t.Fatal("import")
	}
	s.Files["file-m1"].Importing = false
	p, e := resolve(s, "riley", []string{"m8"}, "files", now)
	if e != nil || !strings.Contains(strings.Join(p.Warnings, " "), "hard link") {
		t.Fatal("hard link warning", e)
	}
	p, e = resolve(s, "riley", []string{"s2"}, "stop", now)
	if e != nil || !strings.Contains(strings.Join(p.Warnings, " "), "Casey") {
		t.Fatal("descendant star", e)
	}
}
func TestPreviewReplayAndChangedEvidence(t *testing.T) {
	s := fixture()
	now := stamp()
	p, e := resolve(s, "riley", []string{"m1"}, "files", now)
	if e != nil {
		t.Fatal(e)
	}
	s.Previews[p.ID] = p
	s.Stars["m1"] = map[string]bool{"casey": true}
	if _, e = confirm(s, "riley", p.ID, "", false, now); e == nil {
		t.Fatal("stale star accepted")
	}
	p, e = resolve(s, "riley", []string{"m1"}, "files", now)
	if e != nil {
		t.Fatal(e)
	}
	s.Previews[p.ID] = p
	j, e := confirm(s, "riley", p.ID, "", false, now)
	if e != nil {
		t.Fatal(e)
	}
	again, e := confirm(s, "riley", p.ID, "", false, now)
	if e != nil || again.ID != j.ID {
		t.Fatal("replay", e)
	}
	if _, e = confirm(s, "casey", p.ID, "", false, now); e == nil {
		t.Fatal("wrong actor")
	}
	p2, _ := resolve(s, "casey", []string{"m1"}, "files", now)
	s.Previews[p2.ID] = p2
	if _, e = confirm(s, "casey", p2.ID, "", false, now); e == nil {
		t.Fatal("overlap")
	}
}
func TestCountdownRevalidationAndRestart(t *testing.T) {
	now := stamp()
	for _, change := range []string{"none", "play", "import", "identity", "star", "revoke", "freeze", "restart"} {
		t.Run(change, func(t *testing.T) {
			s := fixture()
			j := makeJob(t, s, "riley", []string{"s1"}, "stop", "Severance", now)
			tick(s, now.Add(59*time.Second))
			if j.Status != "pending" || s.Files["file-s1-e1"].Removed {
				t.Fatal("early execution")
			}
			switch change {
			case "play":
				s.Files["file-s1-e2"].Playing = true
			case "import":
				s.Files["file-s1-e2"].Importing = true
			case "identity":
				s.Files["file-s1-e2"].Identity = "replacement"
			case "star":
				s.Stars["s1-e1"] = map[string]bool{"casey": true}
			case "revoke":
				u := s.Users["riley"]
				u.Approved = false
				s.Users[u.ID] = u
			case "freeze":
				s.Frozen = true
			case "restart":
				recoverState(s, now.Add(61*time.Second))
			}
			tick(s, now.Add(60*time.Second))
			tick(s, now.Add(61*time.Second))
			tick(s, now.Add(62*time.Second))
			tick(s, now.Add(63*time.Second))
			if change == "none" {
				if j.Status != "complete" || !s.Files["file-s1-e1"].Removed {
					t.Fatal(j.Status)
				}
			} else if s.Files["file-s1-e1"].Removed {
				t.Fatal("unsafe removal", j.Status)
			}
		})
	}
}
func TestPartialVersionAndStop(t *testing.T) {
	now := stamp()
	s := fixture()
	j := makeJob(t, s, "riley", []string{"file-m2"}, "files", "", now)
	for i := 0; i < 4; i++ {
		tick(s, now.Add(time.Duration(60+i)*time.Second))
	}
	if j.Status != "complete" || s.Files["file-m2-hd"].Removed || !s.Files["file-m2"].Monitoring {
		t.Fatal("version scope")
	}
	p, e := resolve(s, "riley", []string{"m2"}, "files", now.Add(70*time.Second))
	if e != nil || p.Files != 1 {
		t.Fatal("remaining version", e)
	}
	s.Files["file-s2-e1"].Failure = "failed"
	j = makeJob(t, s, "riley", []string{"s2-s1"}, "stop", "", now.Add(70*time.Second))
	for i := 0; i < 4; i++ {
		tick(s, now.Add(time.Duration(130+i)*time.Second))
	}
	if j.Status != "partial" || s.Files["file-s2-e1"].Removed || !s.Files["file-s3-e1"].Monitoring {
		t.Fatal("partial stop scope", j.Status)
	}
}
func TestDailyAndGlobalBoundaries(t *testing.T) {
	now := stamp()
	s := fixture()
	addSeries(s, 101, 1)
	// A 100-file selection is ordinary, and an additional file is rejected.
	ids := []string{}
	for i := 0; i < 100; i++ {
		ids = append(ids, fmt.Sprintf("big-%d", i))
	}
	j := makeJob(t, s, "riley", ids, "files", "DELETE", now)
	if j.Files != 100 {
		t.Fatal(j.Files)
	}
	p, _ := resolve(s, "riley", []string{"big-100"}, "files", now)
	if e := reserve(s, p, now); e == nil {
		t.Fatal("101st file accepted")
	}
	j.Status = "cancelled"
	if e := reserve(s, p, now); e != nil {
		t.Fatal(e)
	}
	s = fixture()
	addSeries(s, 200, 1)
	j = makeJob(t, s, "riley", []string{"big"}, "stop", "Long Series", now)
	tick(s, now.Add(time.Minute))
	if j.Status != "executing" {
		t.Fatal(j.Status)
	}
	_, _, _, cool := quota(s, "riley", reset(now).Add(time.Minute))
	if !cool {
		t.Fatal("midnight cleared cooldown")
	}
	_, _, _, cool = quota(s, "riley", now.Add(time.Minute+24*time.Hour))
	if cool {
		t.Fatal("cooldown did not expire")
	}
	s = fixture()
	s.Files["file-m1"].Bytes = globalLimit
	p, _ = resolve(s, "riley", []string{"m1"}, "files", now)
	if e := reserve(s, p, now); e != nil {
		t.Fatal("exact limit", e)
	}
	s.Files["file-m1"].Bytes++
	p.Bytes++
	if e := reserve(s, p, now); e == nil {
		t.Fatal("global excess")
	}
}
func TestPacificResetDST(t *testing.T) {
	for _, tc := range []struct {
		start time.Time
		hours float64
	}{{time.Date(2026, 3, 8, 0, 0, 0, 0, pacific), 23}, {time.Date(2026, 11, 1, 0, 0, 0, 0, pacific), 25}} {
		if got := reset(tc.start).Sub(tc.start).Hours(); got != tc.hours {
			t.Fatalf("got %v want %v", got, tc.hours)
		}
	}
}
func TestHTTPAccessCancelAndPersistence(t *testing.T) {
	file := filepath.Join(t.TempDir(), "state.db")
	a, e := newService(file)
	if e != nil {
		t.Fatal(e)
	}
	now := time.Now()
	a.now = func() time.Time { return now }
	if _, e := newService(file); e == nil {
		t.Fatal("second writer accepted")
	}
	call := func(method, url string, body any, cookie *http.Cookie) (*httptest.ResponseRecorder, *http.Cookie) {
		b, _ := json.Marshal(body)
		r := httptest.NewRequest(method, url, bytes.NewReader(b))
		if method == "POST" {
			r.Header.Set("Content-Type", "application/json")
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		cs := w.Result().Cookies()
		if len(cs) > 0 {
			return w, cs[0]
		}
		return w, cookie
	}
	_, owner := call("GET", "/api/session", nil, nil)
	w, pending := call("POST", "/api/login", map[string]string{"id": "taylor"}, nil)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	w, _ = call("GET", "/api/catalog", nil, pending)
	if w.Code != 403 || strings.Contains(w.Body.String(), "Arrival") {
		t.Fatal("private catalog exposed")
	}
	w, _ = call("POST", "/api/access/request", map[string]any{}, pending)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	w, _ = call("POST", "/api/preview", map[string]any{"ids": []string{"m1"}, "mode": "files"}, owner)
	var p struct{ ID string }
	json.Unmarshal(w.Body.Bytes(), &p)
	if p.ID == "" {
		t.Fatal(w.Body.String())
	}
	w, _ = call("POST", "/api/confirm", map[string]any{"previewId": p.ID}, owner)
	var j struct{ Job struct{ ID string } }
	json.Unmarshal(w.Body.Bytes(), &j)
	if j.Job.ID == "" {
		t.Fatal(w.Body.String())
	}
	_, riley := call("POST", "/api/login", map[string]string{"id": "riley"}, nil)
	a.now = func() time.Time { return now.Add(59 * time.Second) }
	w, _ = call("POST", "/api/cancel", map[string]string{"id": j.Job.ID}, riley)
	if w.Code != 200 {
		t.Fatal("cross member cancel", w.Code)
	}
	tick(a.state, now.Add(time.Minute))
	if a.state.Files["file-m1"].Removed {
		t.Fatal("cancelled job executed")
	}
	a.db.close()
	a, e = newService(file)
	if e != nil {
		t.Fatal(e)
	}
	defer a.db.close()
	if a.state.Jobs[j.Job.ID].Status != "cancelled" || !a.state.Requests["taylor"] {
		t.Fatal("state not durable")
	}
}
func TestBindGuard(t *testing.T) {
	if !allowedBind("127.0.0.1:8788", false) || allowedBind("0.0.0.0:8788", false) || !allowedBind("0.0.0.0:8788", true) {
		t.Fatal("bind guard")
	}
}
func TestUncertainStopReconcilesBeforeMonitoringChange(t *testing.T) {
	s := fixture()
	s.Files["file-m1"].Failure = "uncertain"
	now := stamp()
	j := makeJob(t, s, "riley", []string{"m1"}, "stop", "", now)
	tick(s, now.Add(time.Minute))
	tick(s, now.Add(time.Minute+time.Second))
	if j.Status != "checking" || !s.Files["file-m1"].Monitoring || s.Records["m1"].ManagerRemoved {
		t.Fatal("uncertain stop applied early")
	}
	tick(s, now.Add(time.Minute+2*time.Second))
	if s.Files["file-m1"].Monitoring || !s.Records["m1"].ManagerRemoved || !s.Files["file-m3"].Monitoring {
		t.Fatal("stop reconciliation scope")
	}
}
func TestUnresolvedQuotaDoesNotAgeOut(t *testing.T) {
	s := fixture()
	now := stamp()
	s.Jobs["uncertain"] = &Job{ID: "uncertain", UserID: "riley", Status: "checking", ExecutedAt: now, Targets: []string{"file-m1"}, Results: []Result{{"file-m1", "checking"}}}
	_, b, n, _ := quota(s, "riley", now.Add(48*time.Hour))
	if b != s.Files["file-m1"].Bytes || n != 1 {
		t.Fatal("unresolved reservation expired", b, n)
	}
}
