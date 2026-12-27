package main

import (
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

//go:embed dist
var assets embed.FS

type Service struct {
	mu       sync.Mutex
	db       *database
	state    *State
	sessions map[string]string
	changes  chan struct{}
	now      func() time.Time
}

func clone(s *State) (*State, error) {
	b, e := json.Marshal(s)
	if e != nil {
		return nil, e
	}
	var v State
	e = json.Unmarshal(b, &v)
	return &v, e
}
func (a *Service) change(fn func(*State) error) error {
	s, e := clone(a.state)
	if e != nil {
		return e
	}
	if e = fn(s); e != nil {
		return e
	}
	if e = a.db.save(s); e != nil {
		return e
	}
	a.state = s
	a.signal()
	return nil
}
func newService(file string) (*Service, error) {
	d, e := openDB(file)
	if e != nil {
		return nil, e
	}
	a := &Service{db: d, sessions: map[string]string{}, changes: make(chan struct{}), now: time.Now}
	s := &State{}
	ok, e := d.load(s)
	if e != nil {
		d.close()
		return nil, e
	}
	if !ok {
		s = fixture()
	} else {
		recoverState(s, a.now())
	}
	if e = d.save(s); e != nil {
		d.close()
		return nil, e
	}
	a.state = s
	return a, nil
}
func respond(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}
func problem(w http.ResponseWriter, code int, msg string) {
	respond(w, code, map[string]string{"error": msg})
}
func decode(r *http.Request, v any) error {
	d := json.NewDecoder(io.LimitReader(r.Body, 65537))
	d.DisallowUnknownFields()
	if e := d.Decode(v); e != nil {
		return e
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return fmt.Errorf("invalid body")
	}
	return nil
}
func users(s *State) []User {
	v := []User{}
	for _, u := range s.Users {
		v = append(v, u)
	}
	sort.Slice(v, func(i, j int) bool {
		if v[i].Owner {
			return true
		}
		if v[j].Owner {
			return false
		}
		return v[i].Name < v[j].Name
	})
	return v
}
func catalog(s *State) []Item {
	v := []Item{}
	for _, r := range s.Records {
		item := itemView(s, r)
		if item.Files > 0 || (len(r.Targets) == 0 && r.Type != "movie" && r.Type != "episode") {
			v = append(v, item)
		}
	}
	sort.Slice(v, func(i, j int) bool {
		if v[i].Title == v[j].Title {
			return v[i].ID < v[j].ID
		}
		return v[i].Title < v[j].Title
	})
	return v
}
func (a *Service) session(w http.ResponseWriter, r *http.Request, id string) {
	token := uid()
	a.sessions[token] = id
	http.SetCookie(w, &http.Cookie{Name: "purge_session", Value: token, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil})
}
func (a *Service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'")
	if !strings.HasPrefix(r.URL.Path, "/api/") {
		a.static(w, r)
		return
	}
	if r.Method != "GET" && r.Method != "POST" {
		problem(w, 405, "Method not allowed")
		return
	}
	if r.Method == "POST" {
		if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			problem(w, 403, "Invalid origin")
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			u, e := url.Parse(origin)
			if e != nil || u.Host != r.Host || (u.Scheme != "http" && u.Scheme != "https") {
				problem(w, 403, "Invalid origin")
				return
			}
		}
		if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
			problem(w, 415, "JSON required")
			return
		}
	}
	if r.URL.Path == "/api/events" && r.Method == "GET" {
		a.events(w, r)
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	token := ""
	if c, e := r.Cookie("purge_session"); e == nil {
		token = c.Value
	}
	id := a.sessions[token]
	u, ok := a.state.Users[id]
	if r.URL.Path == "/api/session" && r.Method == "GET" {
		if token == "" {
			id = "morgan"
			u = a.state.Users[id]
			ok = true
			a.session(w, r, id)
		}
		var user any
		if ok {
			user = u
		}
		respond(w, 200, map[string]any{"user": user, "users": users(a.state), "fixture": true})
		return
	}
	if r.URL.Path == "/api/login" && r.Method == "POST" {
		var b struct {
			ID string `json:"id"`
		}
		if decode(r, &b) != nil {
			problem(w, 400, "Invalid request")
			return
		}
		if _, ok := a.state.Users[b.ID]; !ok {
			problem(w, 403, "Unknown fixture account")
			return
		}
		delete(a.sessions, token)
		a.signal()
		a.session(w, r, b.ID)
		respond(w, 200, map[string]any{"user": a.state.Users[b.ID]})
		return
	}
	if r.URL.Path == "/api/logout" && r.Method == "POST" {
		delete(a.sessions, token)
		a.signal()
		http.SetCookie(w, &http.Cookie{Name: "purge_session", Value: "signed-out", Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: r.TLS != nil})
		respond(w, 200, map[string]bool{"ok": true})
		return
	}
	if !ok {
		problem(w, 401, "Sign in required")
		return
	}
	if r.URL.Path == "/api/access/request" && r.Method == "POST" {
		if !u.Eligible {
			problem(w, 403, "Current membership required")
			return
		}
		e := a.change(func(s *State) error {
			if !s.Users[id].Approved {
				s.Requests[id] = true
			}
			return nil
		})
		if e != nil {
			problem(w, 500, "Unable to save request")
			return
		}
		respond(w, 200, map[string]bool{"ok": true})
		return
	}
	if !u.Approved || !u.Eligible {
		problem(w, 403, "Approval and current membership required")
		return
	}
	s := a.state
	if r.Method == "GET" {
		switch r.URL.Path {
		case "/api/catalog":
			respond(w, 200, map[string]any{"items": catalog(s)})
		case "/api/storage":
			var logical int64
			for _, f := range s.Files {
				if f.PlexVisible {
					logical += f.Bytes
				}
			}
			var pending int64
			for _, j := range s.Jobs {
				if j.Status == "pending" || j.Status == "executing" {
					pending += j.Bytes
				}
			}
			const capacity int64 = 8000000000000
			used := int64(4200000000000)
			respond(w, 200, map[string]any{"capacity": capacity, "used": used, "free": capacity - used, "logical": logical, "pending": pending, "reclaimed": nil, "measuredAt": a.now()})
		case "/api/activity":
			jobs := []*Job{}
			for _, j := range s.Jobs {
				jobs = append(jobs, j)
			}
			sort.Slice(jobs, func(i, j int) bool { return jobs[i].Deadline.After(jobs[j].Deadline) })
			out := []map[string]any{}
			for _, j := range jobs {
				out = append(out, jobPublic(j))
			}
			respond(w, 200, map[string]any{"jobs": out})
		case "/api/admin":
			if !u.Owner {
				problem(w, 403, "Owner access required")
				return
			}
			requests := []User{}
			for id := range s.Requests {
				if s.Requests[id] {
					requests = append(requests, s.Users[id])
				}
			}
			reviews := []Item{}
			for id := range s.Reviews {
				if s.Reviews[id] && s.Records[id] != nil {
					reviews = append(reviews, itemView(s, s.Records[id]))
				}
			}
			health := []map[string]string{}
			for _, name := range []string{"Plex", "Radarr", "Sonarr", "Overseerr"} {
				health = append(health, map[string]string{"name": name, "status": "simulated", "detail": "Synthetic fixture only"})
			}
			respond(w, 200, map[string]any{"users": users(s), "requests": requests, "reviews": reviews, "frozen": s.Frozen, "health": health})
		default:
			problem(w, 404, "Unknown endpoint")
		}
		return
	}
	var response any = map[string]bool{"ok": true}
	var action func(*State) error
	invalidate := ""
	switch r.URL.Path {
	case "/api/star":
		var b struct {
			ID      string `json:"id"`
			Starred bool   `json:"starred"`
		}
		if decode(r, &b) != nil {
			problem(w, 400, "Invalid request")
			return
		}
		action = func(s *State) error {
			if s.Records[b.ID] == nil {
				return fmt.Errorf("Unknown item")
			}
			if s.Stars[b.ID] == nil {
				s.Stars[b.ID] = map[string]bool{}
			}
			s.Stars[b.ID][id] = b.Starred
			return nil
		}
	case "/api/preview":
		var b struct {
			IDs  []string `json:"ids"`
			Mode string   `json:"mode"`
		}
		if decode(r, &b) != nil {
			problem(w, 400, "Invalid request")
			return
		}
		action = func(s *State) error {
			p, e := resolve(s, id, b.IDs, b.Mode, a.now())
			if e != nil {
				return e
			}
			if e = reserve(s, p, a.now()); e != nil {
				return e
			}
			s.Previews[p.ID] = p
			response = previewPublic(p)
			return nil
		}
	case "/api/confirm":
		var b struct {
			PreviewID string `json:"previewId"`
			Phrase    string `json:"phrase"`
			Large     bool   `json:"largeConfirmed"`
		}
		if decode(r, &b) != nil {
			problem(w, 400, "Invalid request")
			return
		}
		action = func(s *State) error {
			j, e := confirm(s, id, b.PreviewID, b.Phrase, b.Large, a.now())
			if e != nil {
				return e
			}
			response = map[string]any{"job": jobPublic(j)}
			return nil
		}
	case "/api/cancel":
		var b struct {
			ID string `json:"id"`
		}
		if decode(r, &b) != nil {
			problem(w, 400, "Invalid request")
			return
		}
		action = func(s *State) error {
			j := s.Jobs[b.ID]
			if j == nil || j.Status != "pending" || !a.now().Before(j.Deadline) {
				return fmt.Errorf("Cancellation window has ended")
			}
			j.Status = "cancelled"
			return nil
		}
	case "/api/review":
		var b struct {
			ID string `json:"id"`
		}
		if decode(r, &b) != nil {
			problem(w, 400, "Invalid request")
			return
		}
		action = func(s *State) error {
			if s.Records[b.ID] == nil {
				return fmt.Errorf("Unknown item")
			}
			s.Reviews[b.ID] = true
			return nil
		}
	case "/api/admin/access":
		if !u.Owner {
			problem(w, 403, "Owner access required")
			return
		}
		var b struct {
			ID       string `json:"id"`
			Approved bool   `json:"approved"`
		}
		if decode(r, &b) != nil {
			problem(w, 400, "Invalid request")
			return
		}
		action = func(s *State) error {
			v, ok := s.Users[b.ID]
			if !ok || v.Owner || (b.Approved && !v.Eligible) {
				return fmt.Errorf("Account cannot be changed")
			}
			v.Approved = b.Approved
			if !b.Approved {
				invalidate = b.ID
			}
			s.Users[b.ID] = v
			delete(s.Requests, b.ID)
			if !b.Approved {
				for _, j := range s.Jobs {
					if j.UserID == b.ID && j.Status == "pending" {
						j.Status = "cancelled"
					}
				}
			}
			return nil
		}
	case "/api/admin/freeze":
		if !u.Owner {
			problem(w, 403, "Owner access required")
			return
		}
		var b struct {
			Frozen bool `json:"frozen"`
		}
		if decode(r, &b) != nil {
			problem(w, 400, "Invalid request")
			return
		}
		action = func(s *State) error {
			s.Frozen = b.Frozen
			if b.Frozen {
				for _, j := range s.Jobs {
					if j.Status == "pending" {
						j.Status = "cancelled"
					}
				}
			}
			return nil
		}
	default:
		problem(w, 404, "Unknown endpoint")
		return
	}
	if e := a.change(action); e != nil {
		problem(w, 409, e.Error())
		return
	}
	if invalidate != "" {
		for token, uid := range a.sessions {
			if uid == invalidate {
				delete(a.sessions, token)
			}
		}
	}
	respond(w, 200, response)
}
func (a *Service) static(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" && r.Method != "HEAD" {
		http.NotFound(w, r)
		return
	}
	root, _ := fs.Sub(assets, "dist")
	name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
	if name == "" {
		name = "index.html"
	}
	b, e := fs.ReadFile(root, name)
	if e != nil {
		name = "index.html"
		b, e = fs.ReadFile(root, name)
	}
	if e != nil {
		http.NotFound(w, r)
		return
	}
	http.ServeContent(w, r, name, time.Time{}, strings.NewReader(string(b)))
}
func allowedBind(addr string, demoNetwork bool) bool {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return (ip != nil && ip.IsLoopback()) || demoNetwork
}
func main() {
	mode := os.Getenv("PURGE_MODE")
	if mode == "" {
		for _, key := range []string{"PURGE_ORIGIN", "PURGE_PLEX_URL", "PURGE_PLEX_SERVER_ID", "PURGE_PLEX_CLIENT_ID", "PURGE_PLEX_LIBRARIES", "PURGE_APPROVAL_FILE"} {
			if os.Getenv(key) != "" {
				log.Fatal("PURGE_MODE must be explicitly set for Plex configuration")
			}
		}
	}
	if mode == "plex" {
		p, e := newProduction()
		if e != nil {
			log.Fatal("Invalid Plex configuration")
		}
		stop, err := p.startRemovalWorker()
		if err != nil {
			log.Fatal("Removal worker unavailable")
		}
		defer stop()
		addr := os.Getenv("PURGE_ADDR")
		if addr == "" {
			addr = "127.0.0.1:8788"
		}
		srv := &http.Server{Addr: addr, Handler: p, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 50 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10}
		log.Print("Plex service listening")
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Print(err)
		}
		return
	}
	if mode != "" && mode != "demo" {
		log.Fatal("Invalid PURGE_MODE")
	}
	addr := os.Getenv("PURGE_ADDR")
	if addr == "" {
		addr = "127.0.0.1:8788"
	}
	if !allowedBind(addr, os.Getenv("PURGE_DEMO_NETWORK") == "1") {
		log.Fatal("Synthetic fixture service requires loopback. Set PURGE_DEMO_NETWORK=1 only in an isolated demo network.")
	}
	db := os.Getenv("PURGE_DB")
	if db == "" {
		db = "./data/purge.db"
	}
	if e := os.MkdirAll(filepath.Dir(db), 0700); e != nil {
		log.Fatal(e)
	}
	a, e := newService(db)
	if e != nil {
		log.Fatal(e)
	}
	defer a.db.close()
	go func() {
		t := time.NewTicker(time.Second)
		defer t.Stop()
		for now := range t.C {
			a.mu.Lock()
			if needsTick(a.state, now) {
				e := a.change(func(s *State) error { tick(s, now); return nil })
				if e != nil {
					log.Print("Unable to persist worker state")
				}
			}
			a.mu.Unlock()
		}
	}()
	srv := &http.Server{Addr: addr, Handler: a, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second}
	log.Printf("Synthetic Purge service listening on %s", addr)
	log.Fatal(srv.ListenAndServe())
}

func previewPublic(p *Preview) map[string]any {
	return map[string]any{"id": p.ID, "items": p.Items, "files": p.Files, "bytes": p.Bytes, "warnings": p.Warnings, "required": p.Required, "large": p.Large, "expiresAt": p.ExpiresAt, "remaining": p.Remaining, "resetAt": p.ResetAt}
}
func jobPublic(j *Job) map[string]any {
	v := map[string]any{"id": j.ID, "actor": j.Actor, "items": j.Items, "files": j.Files, "bytes": j.Bytes, "status": j.Status, "deadline": j.Deadline}
	if !j.ExecutedAt.IsZero() {
		v["executedAt"] = j.ExecutedAt
	}
	if len(j.Results) > 0 {
		v["results"] = j.Results
	}
	return v
}

// events sends only invalidation signals. Authorization is rechecked before every
// write, and the service mutex is never held during network I/O.
func (a *Service) events(w http.ResponseWriter, r *http.Request) {
	c, e := r.Cookie("purge_session")
	if e != nil {
		problem(w, 401, "Sign in required")
		return
	}
	subscribe := func() (chan struct{}, bool) {
		a.mu.Lock()
		defer a.mu.Unlock()
		id := a.sessions[c.Value]
		u, ok := a.state.Users[id]
		return a.changes, ok && u.Approved && u.Eligible
	}
	ch, ok := subscribe()
	if !ok {
		problem(w, 403, "Approval and current membership required")
		return
	}
	f, ok := w.(http.Flusher)
	if !ok {
		problem(w, 500, "Streaming unavailable")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("X-Accel-Buffering", "no")
	_, _ = io.WriteString(w, ": connected\n\n")
	f.Flush()
	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	for {
		changed := false
		select {
		case <-r.Context().Done():
			return
		case <-ch:
			changed = true
		case <-heartbeat.C:
		}
		ch, ok = subscribe()
		if !ok {
			return
		}
		var msg string
		if changed {
			msg = "event: change\ndata: \n\n"
		} else {
			msg = ": heartbeat\n\n"
		}
		if _, e = io.WriteString(w, msg); e != nil {
			return
		}
		f.Flush()
	}
}

func (a *Service) signal() { close(a.changes); a.changes = make(chan struct{}) }
