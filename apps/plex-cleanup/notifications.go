package main

import (
	"context"
	"net/http"
	"slices"
	"sort"
	"time"

	"chopra/plex-cleanup/internal/plexauth"
)

const reviewHold = 24 * time.Hour

// One private link per recipient per request. Only the recipient's selected
// items are resolved by the inbox, even when the request covers many titles.
type notice struct {
	Token, Recipient string
	Items            []string
	Owner            bool
	Created, Next    time.Time
	Attempts         int
}

func (p *production) originalRequesters(ctx context.Context, sources map[string][]string) map[string][]string {
	out := map[string][]string{}
	if len(sources) == 0 || p.managers == nil || p.managers.clients["overseerr"] == nil {
		return out
	}
	l := &p.insights
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.requests == nil || time.Now().After(l.until) {
		ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		l.requests = requests(ctx, p.managers.clients["overseerr"])
	}
	if l.requests == nil {
		return nil
	}
	for item, keys := range sources {
		for _, key := range keys {
			if id := l.requests[key].original; keepNumeric(id) {
				out[id] = append(out[id], item)
				break
			}
		}
	}
	return out
}
func (j *removalJob) addNotices(d *removalDisk, recipients map[string][]string, now time.Time) {
	for id, items := range recipients {
		if id == j.UserID {
			continue
		}
		j.addNotice(d, id, items, false, now)
	}
}
func (j *removalJob) addNotice(d *removalDisk, id string, items []string, owner bool, now time.Time) {
	n := notice{Token: uid(), Recipient: id, Items: items, Owner: owner, Created: now}
	if d.Emails[id] != "" {
		n.Next = now
	}
	j.Alerts = append(j.Alerts, n)
}
func (p *production) hasKeep(ids []string) bool {
	if p.keep == nil {
		return false
	}
	p.keep.mu.Lock()
	defer p.keep.mu.Unlock()
	for _, id := range ids {
		if len(p.keep.data.Servers[p.config.ServerID][id]) > 0 {
			return true
		}
	}
	return false
}
func (p *production) reviewAllowed(j *removalJob, now time.Time) error {
	if j.CreatedAt.IsZero() || now.Before(j.CreatedAt.Add(reviewHold)) {
		return removalError("The 24 hour review period is still open")
	}
	if p.hasKeep(j.Watch) {
		return removalError("Someone marked this selection to keep")
	}
	return nil
}
func (p *production) blockSaved(id string) error {
	now := time.Now()
	owner := ""
	if a, ok := p.auth.(interface{ OwnerID() string }); ok {
		owner = a.OwnerID()
	}
	return p.removals.update(now, func(d *removalDisk) error {
		for _, j := range d.Jobs {
			if (j.Status == "awaiting_review" || j.Status == "pending") && (slices.Contains(j.Watch, id) || slices.Contains(j.IDs, id)) {
				j.Status = "blocked"
				j.Failure = "Marked to keep."
				j.SavedID = id
				if keepNumeric(owner) {
					j.addNotice(d, owner, []string{id}, true, now)
				}
			}
		}
		return nil
	})
}
func (n notice) active(j *removalJob, now time.Time) bool {
	if n.Owner {
		return j.Status == "blocked" && j.SavedID != "" && now.Before(n.Created.Add(7*24*time.Hour))
	}
	return j.Status == "awaiting_review" || j.Status == "pending" && now.Before(j.Deadline)
}

type inboxEntry struct {
	Token string    `json:"token"`
	Items []string  `json:"items"`
	Saved bool      `json:"saved"`
	Until time.Time `json:"until"`
}

func (d *removalDisk) inbox(u plexauth.Identity, now time.Time) []inboxEntry {
	entries := []inboxEntry{}
	for _, j := range d.Jobs {
		if !removalCanSee(u, j) {
			continue
		}
		for _, n := range j.Alerts {
			if n.Recipient != u.ID || n.Owner && !u.Owner || !n.active(j, now) {
				continue
			}
			until := j.CreatedAt.Add(reviewHold)
			if n.Owner {
				until = n.Created
			} else if j.Status == "pending" {
				until = j.Deadline
			}
			entries = append(entries, inboxEntry{n.Token, n.Items, n.Owner, until})
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Until.After(entries[j].Until) })
	return entries
}
func (p *production) notificationsHTTP(w http.ResponseWriter, r *http.Request) {
	if p.keep == nil || p.removals == nil {
		problem(w, 404, "Notifications unavailable")
		return
	}
	u, _, ok := p.removalIdentity(w, r)
	if !ok {
		return
	}
	var b struct {
		Enabled *bool `json:"enabled"`
	}
	available := p.mailer != nil && validAddress(u.Email)
	switch r.Method {
	case "GET":
	case "POST":
		if !removalDecode(w, r, &b) || b.Enabled == nil || *b.Enabled && !available {
			problem(w, 400, "Email unavailable")
			return
		}
	default:
		problem(w, 405, "Method not allowed")
		return
	}
	now := time.Now()
	var result map[string]any
	err := p.removals.update(now, func(d *removalDisk) error {
		if d.Emails[u.ID] != "" && (d.Emails[u.ID] != u.Email || b.Enabled != nil && !*b.Enabled) {
			delete(d.Emails, u.ID)
			for _, j := range d.Jobs {
				for i, n := range j.Alerts {
					if n.Recipient == u.ID {
						j.Alerts[i].Next = time.Time{}
					}
				}
			}
		}
		if b.Enabled != nil && *b.Enabled {
			if d.Emails == nil {
				d.Emails = map[string]string{}
			}
			d.Emails[u.ID] = u.Email
		}
		result = map[string]any{"entries": d.inbox(u, now), "available": available, "enabled": d.Emails[u.ID] != ""}
		return nil
	})
	if err != nil {
		removalProblem(w, err)
		return
	}
	respond(w, 200, result)
}
