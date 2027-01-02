package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
	_ "time/tzdata"
)

const dailyLimit = 100
const globalLimit int64 = 2000000000000

var pacific = func() *time.Location {
	l, e := time.LoadLocation("America/Los_Angeles")
	if e != nil {
		panic(e)
	}
	return l
}()

func day(t time.Time) string { return t.In(pacific).Format("2006-01-02") }
func reset(t time.Time) time.Time {
	p := t.In(pacific)
	return time.Date(p.Year(), p.Month(), p.Day()+1, 0, 0, 0, 0, pacific)
}
func sortedSet(m map[string]bool) []string {
	a := make([]string, 0, len(m))
	for k := range m {
		a = append(a, k)
	}
	sort.Strings(a)
	return a
}
func itemView(s *State, r *Record) Item {
	v := r.Item
	v.Stars = []Person{}
	for id, yes := range s.Stars[r.ID] {
		if yes {
			u, ok := s.Users[id]
			if ok {
				v.Stars = append(v.Stars, Person{id, u.Name})
			}
		}
	}
	sort.Slice(v.Stars, func(i, j int) bool { return v.Stars[i].Name < v.Stars[j].Name })
	v.Bytes = 0
	v.Files = 0
	for _, id := range r.Targets {
		if f := s.Files[id]; f != nil && f.PlexVisible {
			v.Bytes += f.Bytes
			v.Files++
		}
	}
	if len(r.Targets) > 0 && v.Files == 0 {
		v.Monitoring = r.Monitoring
	}
	if len(v.Versions) > 0 {
		v.Versions = []Version{}
		for _, ver := range r.Versions {
			if f := s.Files[ver.ID]; f != nil && f.PlexVisible && !f.Removed {
				v.Versions = append(v.Versions, ver)
			}
		}
	}
	return v
}
func related(s *State, a, b string) bool {
	for x := a; x != ""; {
		if x == b {
			return true
		}
		r := s.Records[x]
		if r == nil || r.ParentID == x {
			break
		}
		x = r.ParentID
	}
	return false
}
func resolve(s *State, actor string, ids []string, mode string, now time.Time) (*Preview, error) {
	if mode != "files" && mode != "stop" {
		return nil, fmt.Errorf("Unknown removal mode")
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("Select at least one item")
	}
	if s.Frozen {
		return nil, fmt.Errorf("Writes are disabled")
	}
	u, ok := s.Users[actor]
	if !ok || !u.Approved || !u.Eligible {
		return nil, fmt.Errorf("Access is unavailable")
	}
	targets := map[string]bool{}
	seen := map[string]bool{}
	var items []Item
	series := false
	ongoing := false
	for _, id := range ids {
		if seen[id] {
			return nil, fmt.Errorf("Duplicate selection")
		}
		seen[id] = true
		if r := s.Records[id]; r != nil && !r.Removed {
			if r.Blocked != "" || !r.Managed {
				return nil, fmt.Errorf("%s has no verified manager match", r.Title)
			}
			if r.Type == "series" && mode != "stop" {
				return nil, fmt.Errorf("Whole series removal requires stopping future downloads")
			}
			if (r.Type == "season" || r.Type == "series") && (r.Completed == nil || !*r.Completed) {
				ongoing = true
			}
			if r.Type == "series" && mode == "stop" {
				series = true
			}
			items = append(items, itemView(s, r))
			for _, f := range r.Targets {
				file := s.Files[f]
				if file == nil {
					return nil, fmt.Errorf("File identity is unavailable")
				}
				if !file.Removed {
					targets[f] = true
				}
			}

		} else if f := s.Files[id]; f != nil && !f.Removed {
			if mode == "stop" {
				return nil, fmt.Errorf("Stop mode is unavailable for a single version")
			}
			r := s.Records[f.Parent]
			if r == nil || !r.Managed || r.Blocked != "" {
				return nil, fmt.Errorf("Unknown version")
			}
			valid := false
			for _, ver := range r.Versions {
				if ver.ID == id {
					valid = true
				}
			}
			if !valid {
				return nil, fmt.Errorf("Unknown version")
			}
			v := itemView(s, r)
			v.Bytes = f.Bytes
			v.Files = 1
			items = append(items, v)
			targets[id] = true
		} else {
			return nil, fmt.Errorf("Selection is unavailable")
		}
	}
	ts := sortedSet(targets)
	if len(ts) == 0 {
		return nil, fmt.Errorf("No files available")
	}
	warnings := []string{}
	for _, id := range ids {
		if f := s.Files[id]; f != nil {
			if r := s.Records[f.Parent]; r != nil {
				for _, v := range r.Versions {
					if v.ID == id {
						warnings = append(warnings, "Selected version: "+v.Label+" ("+v.Resolution+").")
					}
				}
			}
		}
	}
	stars := map[string]bool{}
	hard := false
	var bytes int64
	for _, id := range ts {
		f := s.Files[id]
		if f == nil || f.Removed || !f.Managed || !f.Safe || f.Identity == "" {
			return nil, fmt.Errorf("File identity or manager match is unsafe")
		}
		for _, sibling := range s.Files {
			if sibling.Parent == f.Parent && !sibling.Removed {
				if sibling.Playing {
					return nil, fmt.Errorf("Active playback protects this selection")
				}
				if sibling.Importing {
					return nil, fmt.Errorf("An import is active for this selection")
				}
			}
		}
		if f.Importing {
			return nil, fmt.Errorf("An import is active for this selection")
		}
		bytes += f.Bytes
		hard = hard || f.Hardlink
		for rid, people := range s.Stars {
			if related(s, f.Parent, rid) || related(s, rid, f.Parent) {
				for who, yes := range people {
					if yes {
						stars[who] = true
					}
				}
			}
		}
	}
	if len(stars) > 0 {
		names := []string{}
		for _, id := range sortedSet(stars) {
			if v, ok := s.Users[id]; ok {
				names = append(names, v.Name)
			}
		}
		verb := " want"
		if len(names) == 1 {
			verb = " wants"
		}
		warnings = append(warnings, strings.Join(names, ", ")+verb+" to keep this selection.")
	}
	if hard {
		warnings = append(warnings, "A verified hard link may remain. Storage savings may be zero.")
	}
	if mode == "files" {
		warnings = append(warnings, "Existing monitoring stays unchanged. Files may download again.")
	} else {
		warnings = append(warnings, "Future downloads for this scope will stop. A new request may be made later.")
	}
	if ongoing {
		warnings = append(warnings, "This season or series may still be airing. Review the effect on future episodes.")
	}
	if series && mode == "stop" {
		warnings = append(warnings, "The entire series and its manager record will be removed. Future seasons will stop.")
	}
	if len(ts) > 1 {
		warnings = append(warnings, fmt.Sprintf("%d unique media files affect everyone with library access.", len(ts)))
	}
	remaining, _, _, _ := quota(s, actor, now)
	required := "none"
	if len(ids) > 1 {
		required = "DELETE"
	} else if series && len(ids) == 1 {
		required = "title"
	}
	// Fingerprint includes current evidence, warnings and the complete target set.
	type evidence struct {
		ID, Identity         string
		Bytes                int64
		Monitoring, Hardlink bool
	}
	ev := []evidence{}
	for _, id := range ts {
		f := s.Files[id]
		ev = append(ev, evidence{id, f.Identity, f.Bytes, f.Monitoring, f.Hardlink})
	}
	raw, _ := json.Marshal([]any{ids, mode, ev, warnings})
	fp := fmt.Sprintf("%x", sha256.Sum256(raw))
	return &Preview{ID: uid(), Items: items, Files: len(ts), Bytes: bytes, Warnings: warnings, Required: required, Large: bytes > 250000000000, ExpiresAt: now.Add(5 * time.Minute), Remaining: remaining, ResetAt: reset(now), Actor: actor, Mode: mode, Targets: ts, Ids: append([]string{}, ids...), Fingerprint: fp}, nil
}

// quota counts successful or uncertain outcomes and all outstanding reservations.
func quota(s *State, actor string, now time.Time) (remaining int, usedBytes int64, usedFiles int, cooldown bool) {
	for _, j := range s.Jobs {
		live := j.Status == "pending" || j.Status == "executing"
		charged := map[string]bool{}
		unresolved := map[string]bool{}
		for _, r := range j.Results {
			if r.Status == "removed" || r.Status == "checking" {
				charged[r.ID] = true
			}
			if r.Status == "checking" {
				unresolved[r.ID] = true
			}
		}
		t := j.ExecutedAt
		if t.IsZero() {
			t = j.Deadline
		}
		if j.Series && j.Files > dailyLimit && !j.ExecutedAt.IsZero() && now.Before(j.ExecutedAt.Add(24*time.Hour)) && j.UserID == actor {
			cooldown = true
		}
		for _, id := range j.Targets {
			if !live && !charged[id] {
				continue
			}
			if live || unresolved[id] || now.Before(t.Add(24*time.Hour)) {
				if f := s.Files[id]; f != nil {
					usedBytes += f.Bytes
				}
			}
			if j.UserID == actor && (live || unresolved[id] || day(t) == day(now)) {
				usedFiles++
			}
		}
	}
	remaining = dailyLimit - usedFiles
	if remaining < 0 {
		remaining = 0
	}
	return
}
func overlaps(a, b []string) bool {
	m := map[string]bool{}
	for _, x := range a {
		m[x] = true
	}
	for _, x := range b {
		if m[x] {
			return true
		}
	}
	return false
}
func reserve(s *State, p *Preview, now time.Time) error {
	rem, bytes, used, cool := quota(s, p.Actor, now)
	if cool {
		return fmt.Errorf("Oversized series cooldown is active")
	}
	oversized := p.Files > dailyLimit && len(p.Ids) == 1 && s.Records[p.Ids[0]] != nil && s.Records[p.Ids[0]].Type == "series" && used == 0
	if p.Files > rem && !oversized {
		return fmt.Errorf("Daily allowance exceeded. %d files remain until %s", rem, reset(now).Format(time.RFC3339))
	}
	if p.Bytes > globalLimit-bytes {
		return fmt.Errorf("Rolling 24 hour storage allowance exceeded")
	}
	for _, j := range s.Jobs {
		if (j.Status == "pending" || j.Status == "executing" || j.Status == "checking" || j.Status == "waiting_plex") && overlaps(j.Targets, p.Targets) {
			return fmt.Errorf("A selection already has an active operation")
		}
	}
	return nil
}
func confirm(s *State, actor, id, phrase string, large bool, now time.Time) (*Job, error) {
	p := s.Previews[id]
	if p == nil || p.Actor != actor {
		return nil, fmt.Errorf("Preview unavailable")
	}
	if p.JobID != "" {
		if j := s.Jobs[p.JobID]; j != nil {
			return j, nil
		}
		return nil, fmt.Errorf("Preview already used")
	}
	if !now.Before(p.ExpiresAt) {
		return nil, fmt.Errorf("Preview expired")
	}
	if p.Required == "DELETE" && phrase != "DELETE" {
		return nil, fmt.Errorf("Type DELETE to confirm")
	}
	if p.Required == "title" && (len(p.Items) == 0 || phrase != p.Items[0].Title) {
		return nil, fmt.Errorf("Type the series title to confirm")
	}
	if p.Large && !large {
		return nil, fmt.Errorf("Confirm the large removal")
	}
	fresh, e := resolve(s, actor, p.Ids, p.Mode, now)
	if e != nil {
		return nil, e
	}
	if fresh.Fingerprint != p.Fingerprint {
		return nil, fmt.Errorf("Selection changed. Review it again")
	}
	if e = reserve(s, p, now); e != nil {
		return nil, e
	}
	j := &Job{ID: uid(), Actor: s.Users[actor].Name, UserID: actor, Items: p.Items, Files: p.Files, Bytes: p.Bytes, Status: "pending", Deadline: now.Add(60 * time.Second), IDs: p.Ids, Targets: p.Targets, Mode: p.Mode, Fingerprint: p.Fingerprint, Series: len(p.Ids) == 1 && s.Records[p.Ids[0]] != nil && s.Records[p.Ids[0]].Type == "series"}
	s.Jobs[j.ID] = j
	p.JobID = j.ID
	return j, nil
}
