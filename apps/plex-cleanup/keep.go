package main

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

var errKeepState = errors.New("keep state unavailable")

// Keep marks are namespaced by Plex server identifier and rating key.
type keepData struct {
	Version int                                     `json:"version"`
	Servers map[string]map[string]map[string]Person `json:"servers"`
}
type keepStore struct {
	mu   sync.Mutex
	dir  string
	data keepData
}

func keepNumeric(s string) bool {
	if s == "" || s[0] == '0' || len(s) > 19 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	_, err := strconv.ParseInt(s, 10, 64)
	return err == nil
}
func keepServerID(s string) bool {
	if len(s) == 0 || len(s) > 128 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return false
		}
	}
	return true
}
func keepName(s string) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s))
	rs := []rune(s)
	if len(rs) > 100 {
		s = strings.TrimSpace(string(rs[:100]))
	}
	return s
}
func openKeepStore(dir string) (*keepStore, error) {
	if !filepath.IsAbs(dir) {
		return nil, errKeepState
	}
	st, e := os.Lstat(dir)
	if e != nil || !st.IsDir() || st.Mode().Perm()&0022 != 0 {
		return nil, errKeepState
	}
	s := &keepStore{dir: dir, data: keepData{Version: 1, Servers: map[string]map[string]map[string]Person{}}}
	path := filepath.Join(dir, "keep.json")
	st, e = os.Lstat(path)
	if os.IsNotExist(e) {
		return s, nil
	}
	if e != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 || st.Size() > 32<<20 {
		return nil, errKeepState
	}
	f, e := os.Open(path)
	if e != nil {
		return nil, errKeepState
	}
	defer f.Close()
	d := json.NewDecoder(io.LimitReader(f, (32<<20)+1))
	d.DisallowUnknownFields()
	var data keepData
	if d.Decode(&data) != nil || d.Decode(new(any)) != io.EOF || data.Version != 1 || data.Servers == nil {
		return nil, errKeepState
	}
	count := 0
	for server, items := range data.Servers {
		if !keepServerID(server) || items == nil {
			return nil, errKeepState
		}
		for id, people := range items {
			if !keepNumeric(id) || people == nil {
				return nil, errKeepState
			}
			for uid, p := range people {
				count++
				if count > 200000 || !keepNumeric(uid) || uid != p.ID || p.Name == "" || keepName(p.Name) != p.Name {
					return nil, errKeepState
				}
			}
		}
	}
	s.data = data
	return s, nil
}
func (s *keepStore) snapshot(server string) map[string][]Person {
	out := map[string][]Person{}
	if s == nil {
		return out
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for id, people := range s.data.Servers[server] {
		out[id] = keepPeople(people)
	}
	return out
}
func keepPeople(people map[string]Person) []Person {
	out := make([]Person, 0, len(people))
	for _, p := range people {
		if p.Name == "Plex member "+p.ID || p.Name == p.ID || strings.Contains(p.Name, "@") {
			p.Name = "Name unavailable"
		}
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
func (s *keepStore) set(server, id string, person Person, starred bool) ([]Person, error) {
	if s == nil || !keepServerID(server) || !keepNumeric(id) || !keepNumeric(person.ID) {
		return nil, errKeepState
	}
	person.Name = keepName(person.Name)
	if person.Name == "" {
		person.Name = "Name unavailable"
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	// Copy the affected maps so a failed write leaves the old state intact.
	next := keepData{Version: 1, Servers: make(map[string]map[string]map[string]Person, len(s.data.Servers)+1)}
	for k, v := range s.data.Servers {
		next.Servers[k] = v
	}
	items := make(map[string]map[string]Person, len(next.Servers[server])+1)
	for k, v := range next.Servers[server] {
		items[k] = v
	}
	next.Servers[server] = items
	people := make(map[string]Person, len(items[id])+1)
	for k, v := range items[id] {
		people[k] = v
	}
	if starred {
		people[person.ID] = person
	} else {
		delete(people, person.ID)
	}
	if len(people) == 0 {
		delete(items, id)
	} else {
		items[id] = people
	}
	count := 0
	for _, items := range next.Servers {
		for _, people := range items {
			count += len(people)
		}
	}
	if count > 200000 {
		return nil, errKeepState
	}
	f, e := os.CreateTemp(s.dir, ".keep-*")
	if e != nil {
		return nil, errKeepState
	}
	name := f.Name()
	defer os.Remove(name)
	e = f.Chmod(0600)
	if e == nil {
		e = json.NewEncoder(f).Encode(next)
	}
	if e == nil {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e != nil || closeErr != nil {
		return nil, errKeepState
	}
	st, e := os.Stat(name)
	if e != nil || st.Size() > 32<<20 {
		return nil, errKeepState
	}
	if os.Rename(name, filepath.Join(s.dir, "keep.json")) != nil {
		return nil, errKeepState
	}
	s.data = next
	d, e := os.Open(s.dir)
	if e != nil {
		return nil, errKeepState
	}
	defer d.Close()
	if d.Sync() != nil {
		return nil, errKeepState
	}
	return keepPeople(people), nil
}

func (p *production) keepHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		problem(w, 405, "Method not allowed")
		return
	}
	if p.keep == nil {
		problem(w, 404, "Keep marks unavailable")
		return
	}
	u, err := p.auth.Check(r)
	if err != nil {
		problem(w, 401, "Sign in required")
		return
	}
	if !u.Approved || !u.Eligible {
		problem(w, 403, "Approval required")
		return
	}
	var input struct {
		ID      string `json:"id"`
		Starred *bool  `json:"starred"`
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	d.DisallowUnknownFields()
	if d.Decode(&input) != nil || d.Decode(new(any)) != io.EOF || !keepNumeric(input.ID) || input.Starred == nil {
		problem(w, 400, "Invalid keep action")
		return
	}
	c, err := r.Cookie("purge_session")
	if err != nil {
		problem(w, 404, "Catalog item unavailable")
		return
	}
	p.mu.Lock()
	p.pruneCacheLocked(time.Now())
	cached := p.cache[c.Value]
	section, ok := cached.itemSections[input.ID]
	p.mu.Unlock()
	if !ok || cached.token != u.ServerToken || !slices.Equal(cached.sections, u.Sections) || !slices.Contains(u.Sections, section) {
		problem(w, 404, "Catalog item unavailable")
		return
	}
	people, err := p.keep.set(p.config.ServerID, input.ID, Person{ID: u.ID, Name: u.Name}, *input.Starred)
	if err != nil {
		problem(w, 503, "Keep marks unavailable")
		return
	}
	if *input.Starred && p.removals != nil {
		if err := p.blockSaved(input.ID); err != nil {
			problem(w, 503, "Saved, but queue update failed. Refresh to check status.")
			return
		}
	}
	respond(w, 200, map[string]any{"keepBy": people})
}
