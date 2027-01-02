package plexauth

import (
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
)

func (a *Auth) SetDeletionAdmin(r *http.Request, target string, enabled bool) error {
	if !validID(target) {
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
	if id.ID != base.Owner || target == base.Owner {
		return ErrForbidden
	}
	a.store.mu.Lock()
	defer a.store.mu.Unlock()
	m, ok := a.store.entries[target]
	if !ok {
		if !baseApproved(base, target) {
			return ErrMemberInput
		}
		m = Member{ID: target, Name: "Name unavailable", Status: "approved"}
	}
	if m.Status != "approved" {
		return ErrMemberInput
	}
	if m.DeletionAdmin == enabled {
		return nil
	}
	m.DeletionAdmin = enabled
	next := copyMembers(a.store.entries)
	next[target] = m
	return a.store.saveLocked(next)
}

type plexSharedUsers struct {
	XMLName xml.Name `xml:"MediaContainer"`
	Users   []struct {
		ID       int64  `xml:"id,attr"`
		Title    string `xml:"title,attr"`
		Username string `xml:"username,attr"`
		Servers  []struct {
			Machine string `xml:"machineIdentifier,attr"`
		} `xml:"Server"`
	} `xml:"User"`
}

// ImportMembers lists accounts shared with the configured server. Imported
// accounts remain available until the owner explicitly approves them.
func (a *Auth) ImportMembers(r *http.Request) (int, error) {
	id, err := a.Check(r)
	if err != nil {
		return 0, ErrAuth
	}
	if !id.Owner || a.store == nil {
		return 0, ErrForbidden
	}
	base, err := readApprovals(a.cfg.ApprovalFile)
	if err != nil || base.Owner != id.ID {
		return 0, ErrForbidden
	}
	c, err := r.Cookie("purge_session")
	if err != nil {
		return 0, ErrAuth
	}
	a.mu.Lock()
	s, ok := a.sessions[c.Value]
	a.mu.Unlock()
	if !ok || s.Identity.ID != base.Owner || s.Token == "" {
		return 0, ErrAuth
	}
	select {
	case a.requestSlots <- struct{}{}:
		defer func() { <-a.requestSlots }()
	default:
		return 0, ErrAuth
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, a.api+"/api/users", nil)
	if err != nil {
		return 0, ErrAuth
	}
	req.Header.Set("Accept", "application/xml")
	req.Header.Set("X-Plex-Token", s.Token)
	req.Header.Set("X-Plex-Client-Identifier", a.cfg.ClientID)
	resp, err := a.client.Do(req)
	if err != nil {
		return 0, ErrAuth
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, ErrAuth
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, (8<<20)+1))
	if err != nil || len(b) > 8<<20 {
		return 0, ErrAuth
	}
	var users plexSharedUsers
	if xml.Unmarshal(b, &users) != nil || len(users.Users) > 1000 {
		return 0, ErrAuth
	}
	found := map[string]string{}
	for _, u := range users.Users {
		shared := false
		for _, server := range u.Servers {
			if server.Machine == a.cfg.ServerID {
				shared = true
			}
		}
		if !shared || u.ID <= 0 {
			continue
		}
		key := fmt.Sprint(u.ID)
		if !validID(key) || key == base.Owner {
			continue
		}
		name := cleanName(u.Title)
		if name == "" {
			name = cleanName(u.Username)
		}
		if name == "" {
			name = "Name unavailable"
		}
		if old, exists := found[key]; exists && old != name {
			return 0, ErrAuth
		}
		found[key] = name
	}
	a.store.mu.Lock()
	defer a.store.mu.Unlock()
	next := copyMembers(a.store.entries)
	added := 0
	for key, name := range found {
		if m, exists := next[key]; exists {
			m.Name = name
			next[key] = m
			continue
		}
		status := "available"
		if baseApproved(base, key) {
			status = "approved"
		}
		next[key] = Member{ID: key, Name: name, Status: status}
		added++
	}
	if err = a.store.saveLocked(next); err != nil {
		return 0, err
	}
	return added, nil
}

// RemovalAccess resolves current durable permissions for a previously
// authenticated account. It does not establish Plex library eligibility.
func (a *Auth) RemovalAccess(userID string) (approved, deletionAdmin, owner bool, err error) {
	if !validID(userID) {
		return false, false, false, ErrMemberInput
	}
	base, err := readApprovals(a.cfg.ApprovalFile)
	if err != nil {
		return false, false, false, ErrAuth
	}
	id := a.applyApproval(Identity{ID: userID}, base)
	return id.Approved, id.DeletionAdmin, id.Owner, nil
}

func (a *Auth) OwnerID() string {
	base, err := readApprovals(a.cfg.ApprovalFile)
	if err != nil {
		return ""
	}
	return base.Owner
}
