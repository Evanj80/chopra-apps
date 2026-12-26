package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestEventAuthorizationAndInvalidation(t *testing.T) {
	a, e := newService(filepath.Join(t.TempDir(), "db"))
	if e != nil {
		t.Fatal(e)
	}
	defer a.db.close()
	server := httptest.NewServer(a)
	defer server.Close()
	login := func(id string) *http.Cookie {
		b, _ := json.Marshal(map[string]string{"id": id})
		resp, e := http.Post(server.URL+"/api/login", "application/json", bytes.NewReader(b))
		if e != nil {
			t.Fatal(e)
		}
		defer resp.Body.Close()
		return resp.Cookies()[0]
	}
	pending := login("taylor")
	req, _ := http.NewRequest("GET", server.URL+"/api/events", nil)
	req.AddCookie(pending)
	resp, e := http.DefaultClient.Do(req)
	if e != nil {
		t.Fatal(e)
	}
	resp.Body.Close()
	if resp.StatusCode != 403 {
		t.Fatal(resp.StatusCode)
	}
	owner := login("morgan")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ = http.NewRequestWithContext(ctx, "GET", server.URL+"/api/events", nil)
	req.AddCookie(owner)
	resp, e = http.DefaultClient.Do(req)
	if e != nil {
		t.Fatal(e)
	}
	defer resp.Body.Close()
	if resp.Header.Get("Content-Type") != "text/event-stream" {
		t.Fatal(resp.Header)
	}
	reader := bufio.NewReader(resp.Body)
	line, e := reader.ReadString('\n')
	if e != nil || !strings.Contains(line, "connected") {
		t.Fatal(line, e)
	}
	_, _ = reader.ReadString('\n')
	b, _ := json.Marshal(map[string]any{"id": "m1", "starred": true})
	req, _ = http.NewRequest("POST", server.URL+"/api/star", bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(owner)
	out, e := http.DefaultClient.Do(req)
	if e != nil {
		t.Fatal(e)
	}
	out.Body.Close()
	if out.StatusCode != 200 {
		t.Fatal(out.StatusCode)
	}
	event := ""
	for i := 0; i < 3; i++ {
		line, e = reader.ReadString('\n')
		if e != nil {
			t.Fatal(e)
		}
		event += line
	}
	if event != "event: change\ndata: \n\n" {
		t.Fatalf("unexpected event %q", event)
	}
	req, _ = http.NewRequest("POST", server.URL+"/api/logout", strings.NewReader("{}"))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(owner)
	out, e = http.DefaultClient.Do(req)
	if e != nil {
		t.Fatal(e)
	}
	out.Body.Close()
	rest, e := io.ReadAll(reader)
	if e != nil || len(rest) != 0 {
		t.Fatal("stream not closed after logout", string(rest), e)
	}
}
func TestConcurrentConfirmAndCancelDeadline(t *testing.T) {
	a, e := newService(filepath.Join(t.TempDir(), "db"))
	if e != nil {
		t.Fatal(e)
	}
	defer a.db.close()
	now := time.Now()
	a.now = func() time.Time { return now }
	invoke := func(method, url string, v any, c *http.Cookie) *httptest.ResponseRecorder {
		b, _ := json.Marshal(v)
		r := httptest.NewRequest(method, url, bytes.NewReader(b))
		if method == "POST" {
			r.Header.Set("Content-Type", "application/json")
		}
		if c != nil {
			r.AddCookie(c)
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		return w
	}
	w := invoke("GET", "/api/session", nil, nil)
	c := w.Result().Cookies()[0]
	previews := []string{}
	for i := 0; i < 2; i++ {
		w = invoke("POST", "/api/preview", map[string]any{"ids": []string{"m1"}, "mode": "files"}, c)
		var p struct{ ID string }
		_ = json.Unmarshal(w.Body.Bytes(), &p)
		if p.ID == "" {
			t.Fatal(w.Body.String())
		}
		previews = append(previews, p.ID)
	}
	var wg sync.WaitGroup
	codes := make(chan int, 2)
	jobs := make(chan string, 2)
	for _, p := range previews {
		wg.Add(1)
		go func(p string) {
			defer wg.Done()
			w := invoke("POST", "/api/confirm", map[string]string{"previewId": p}, c)
			codes <- w.Code
			if w.Code == 200 {
				var j struct{ Job struct{ ID string } }
				_ = json.Unmarshal(w.Body.Bytes(), &j)
				jobs <- j.Job.ID
			}
		}(p)
	}
	wg.Wait()
	close(codes)
	close(jobs)
	accepted := 0
	for code := range codes {
		if code == 200 {
			accepted++
		}
	}
	if accepted != 1 {
		t.Fatalf("accepted %d", accepted)
	}
	id := <-jobs
	a.now = func() time.Time { return now.Add(time.Minute) }
	w = invoke("POST", "/api/cancel", map[string]string{"id": id}, c)
	if w.Code != 409 {
		t.Fatal("late cancellation accepted")
	}
	a.mu.Lock()
	e = a.change(func(s *State) error { tick(s, now.Add(time.Minute)); return nil })
	a.mu.Unlock()
	if e != nil {
		t.Fatal(e)
	}
	if a.state.Jobs[id].Status != "executing" || a.state.Files["file-m1"].Removed {
		t.Fatal("claim failed")
	}
}
