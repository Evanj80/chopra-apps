package plexauth

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"unicode"
)

var (
	ErrForbidden   = errors.New("member action forbidden")
	ErrMemberInput = errors.New("invalid member action")
	ErrMemberState = errors.New("member state unavailable")
)

type Member struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Status        string `json:"status"`
	DeletionAdmin bool   `json:"deletionAdmin"`
}
type memberStore struct {
	mu      sync.Mutex
	dir     string
	entries map[string]Member
}
type memberFile struct {
	Version int               `json:"version"`
	Members map[string]Member `json:"members"`
}

func openMemberStore(dir string) (*memberStore, error) {
	if !filepath.IsAbs(dir) {
		return nil, ErrMemberState
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, ErrMemberState
	}
	st, err := os.Lstat(dir)
	if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 || st.Mode().Perm()&0022 != 0 {
		return nil, ErrMemberState
	}
	s := &memberStore{dir: dir, entries: map[string]Member{}}
	path := filepath.Join(dir, "members.json")
	st, err = os.Lstat(path)
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 || st.Size() > 1<<20 {
		return nil, ErrMemberState
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, ErrMemberState
	}
	defer f.Close()
	var data memberFile
	d := json.NewDecoder(io.LimitReader(f, (1<<20)+1))
	d.DisallowUnknownFields()
	var extra any
	if d.Decode(&data) != nil || d.Decode(&extra) != io.EOF || data.Version != 1 || data.Members == nil || len(data.Members) > 1000 {
		return nil, ErrMemberState
	}
	for id, m := range data.Members {
		if !validID(id) || m.ID != id || !validStatus(m.Status) || (m.DeletionAdmin && m.Status != "approved") || cleanName(m.Name) != m.Name || m.Name == "" {
			return nil, ErrMemberState
		}
	}
	s.entries = data.Members
	return s, nil
}
func validStatus(s string) bool {
	return s == "available" || s == "pending" || s == "approved" || s == "revoked"
}
func cleanName(s string) string {
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s))
	r := []rune(s)
	if len(r) > 100 {
		s = strings.TrimSpace(string(r[:100]))
	}
	return s
}
func (s *memberStore) saveLocked(entries map[string]Member) error {
	if len(entries) > 1000 {
		return ErrMemberState
	}
	f, err := os.CreateTemp(s.dir, ".members-*")
	if err != nil {
		return ErrMemberState
	}
	name := f.Name()
	defer os.Remove(name)
	if err = f.Chmod(0600); err == nil {
		err = json.NewEncoder(f).Encode(memberFile{Version: 1, Members: entries})
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil || closeErr != nil {
		return ErrMemberState
	}
	if os.Rename(name, filepath.Join(s.dir, "members.json")) != nil {
		return ErrMemberState
	}
	s.entries = entries
	dir, err := os.Open(s.dir)
	if err != nil {
		return ErrMemberState
	}
	defer dir.Close()
	if dir.Sync() != nil {
		return ErrMemberState
	}
	return nil
}
func copyMembers(src map[string]Member) map[string]Member {
	dst := make(map[string]Member, len(src)+1)
	for k, v := range src {
		dst[k] = v
	}
	return dst
}
func baseApproved(a approvals, id string) bool {
	if id == a.Owner {
		return true
	}
	for _, v := range a.Approved {
		if id == v {
			return true
		}
	}
	return false
}
func (a *Auth) applyApproval(id Identity, base approvals) Identity {
	id.Owner = id.ID == base.Owner
	id.Approved = baseApproved(base, id.ID)
	id.DeletionAdmin = false
	id.AccessRequested = false
	if a.store != nil && !id.Owner {
		a.store.mu.Lock()
		m, ok := a.store.entries[id.ID]
		a.store.mu.Unlock()
		if ok {
			id.DeletionAdmin = m.DeletionAdmin && m.Status == "approved"
			switch m.Status {
			case "approved":
				id.Approved = true
			case "revoked":
				id.Approved = false
			case "pending":
				id.Approved = false
				id.AccessRequested = true
			case "available":
				// An imported account never grants access.
				id.Approved = baseApproved(base, id.ID)
			}
		}
	}
	return id
}
func (a *Auth) MemberManagement() bool { return a.store != nil }

// Members returns the configured approvals and verified requests, with durable overrides.
func (a *Auth) Members(r *http.Request) ([]Member, error) {
	id, err := a.Check(r)
	if err != nil {
		return nil, ErrAuth
	}
	if !id.Owner || a.store == nil {
		return nil, ErrForbidden
	}
	base, err := readApprovals(a.cfg.ApprovalFile)
	if err != nil {
		return nil, ErrAuth
	}
	a.store.mu.Lock()
	defer a.store.mu.Unlock()
	if id.ID != base.Owner {
		return nil, ErrForbidden
	}
	all := map[string]Member{}
	for _, v := range append(append([]string{}, base.Approved...), base.Owner) {
		all[v] = Member{ID: v, Name: "Name unavailable", Status: "approved"}
	}
	for k, m := range a.store.entries {

		all[k] = m
	}
	if m, ok := all[base.Owner]; ok {
		m.Status = "approved"
		m.Name = id.Name
		all[base.Owner] = m
	}
	out := make([]Member, 0, len(all))
	for _, m := range all {
		if m.Name == m.ID || m.Name == "Plex member "+m.ID || strings.Contains(m.Name, "@") {
			m.Name = "Name unavailable"
		}
		out = append(out, m)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}
func (a *Auth) RequestAccess(r *http.Request) error {
	id, err := a.Check(r)
	if err != nil {
		return ErrAuth
	}
	if !id.Eligible || a.store == nil {
		return ErrForbidden
	}
	base, err := readApprovals(a.cfg.ApprovalFile)
	if err != nil {
		return ErrAuth
	}
	a.store.mu.Lock()
	defer a.store.mu.Unlock()
	status := ""
	if m, ok := a.store.entries[id.ID]; ok {
		status = m.Status
	}
	if id.ID == base.Owner || status == "approved" || (status == "" && baseApproved(base, id.ID)) || status == "pending" {
		return nil
	}
	name := cleanName(id.Name)
	if name == "" {
		name = "Name unavailable"
	}
	next := copyMembers(a.store.entries)
	next[id.ID] = Member{ID: id.ID, Name: name, Status: "pending"}

	return a.store.saveLocked(next)
}
func (a *Auth) SetMember(r *http.Request, target, status string) error {
	if !validID(target) || (status != "approved" && status != "revoked") {
		return ErrMemberInput
	}
	id, err := a.Check(r)
	if err != nil {
		return ErrAuth
	}
	if !id.Owner || a.store == nil {
		return ErrForbidden
	}
	base, err := readApprovals(a.cfg.ApprovalFile)
	if err != nil {
		return ErrAuth
	}
	a.store.mu.Lock()
	defer a.store.mu.Unlock()
	if id.ID != base.Owner || target == base.Owner {
		return ErrForbidden
	}
	m, ok := a.store.entries[target]
	if !ok {
		if !baseApproved(base, target) {
			return ErrMemberInput
		}
		m = Member{ID: target, Name: "Name unavailable"}
	}
	if status != "approved" || m.Status != "approved" {
		m.DeletionAdmin = false
	}
	m.Status = status
	next := copyMembers(a.store.entries)
	next[target] = m
	return a.store.saveLocked(next)
}
