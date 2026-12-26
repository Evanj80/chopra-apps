package main

import "time"

func recoverState(s *State, now time.Time) {
	for _, j := range s.Jobs {
		switch j.Status {
		case "pending":
			j.Status = "cancelled"
		case "executing":
			// Never repeat a possibly accepted operation after a restart.
			for _, id := range j.Targets {
				f := s.Files[id]
				status := "blocked"
				if f != nil && f.Removed {
					status = "removed"
				}
				j.Results = append(j.Results, Result{id, status})
			}
			j.Status = "checking"
		}
	}
	prune(s, now)
}
func prune(s *State, now time.Time) {
	for id, p := range s.Previews {
		if now.After(p.ExpiresAt) {
			delete(s.Previews, id)
		}
	}
	for id, j := range s.Jobs {
		t := j.ExecutedAt
		if t.IsZero() {
			t = j.Deadline
		}
		if now.Sub(t) > 30*24*time.Hour && j.Status != "pending" && j.Status != "executing" && j.Status != "checking" && j.Status != "waiting_plex" {
			delete(s.Jobs, id)
		}
	}
}
func tick(s *State, now time.Time) {
	prune(s, now)
	for _, j := range s.Jobs {
		switch j.Status {
		case "pending":
			if now.Before(j.Deadline) {
				continue
			}
			if s.Frozen {
				j.Status = "blocked"
				continue
			}
			p, e := resolve(s, j.UserID, j.IDs, j.Mode, now)
			if e != nil || p.Fingerprint != j.Fingerprint {
				j.Status = "blocked"
				continue
			}
			rem, _, used, cool := quota(s, j.UserID, now)
			if cool || (used > dailyLimit && !(j.Series && j.Files > dailyLimit && rem == 0 && used == j.Files)) {
				j.Status = "blocked"
				continue
			}
			j.Status = "executing"
			j.ExecutedAt = now
		case "executing":
			// All effects are confined to the synthetic in-memory manager fixture.
			if s.Frozen {
				j.Status = "blocked"
				continue
			}
			p, e := resolve(s, j.UserID, j.IDs, j.Mode, now)
			if e != nil || p.Fingerprint != j.Fingerprint {
				j.Status = "blocked"
				continue
			}
			for _, id := range j.Targets {
				f := s.Files[id]
				if f == nil || f.Removed || f.Playing || f.Importing || !f.Safe || !f.Managed {
					j.Results = append(j.Results, Result{id, "blocked"})
					continue
				}
				switch f.Failure {
				case "failed":
					j.Results = append(j.Results, Result{id, "failed"})
				case "uncertain":
					f.Removed = true
					j.Results = append(j.Results, Result{id, "checking"})
				default:
					f.Removed = true
					j.Results = append(j.Results, Result{id, "removed"})
				}
			}
			applyStop(s, j)
			j.Status = "checking"
		case "checking":
			for i, r := range j.Results {
				if r.Status == "checking" {
					if f := s.Files[r.ID]; f != nil && f.Removed {
						j.Results[i].Status = "removed"
					} else {
						j.Results[i].Status = "failed"
					}
				}
			}
			applyStop(s, j)
			j.Status = "waiting_plex"
		case "waiting_plex":
			removed, failed := 0, 0
			for _, r := range j.Results {
				if r.Status == "removed" {
					removed++
					if f := s.Files[r.ID]; f != nil && f.Removed {
						f.PlexVisible = false
					}
				} else {
					failed++
				}
			}
			switch {
			case removed == 0:
				j.Status = "failed"
			case failed > 0:
				j.Status = "partial"
			default:
				j.Status = "complete"
			}
		}
	}
}

func needsTick(s *State, now time.Time) bool {
	for _, p := range s.Previews {
		if now.After(p.ExpiresAt) {
			return true
		}
	}
	for _, j := range s.Jobs {
		switch j.Status {
		case "pending":
			if !now.Before(j.Deadline) {
				return true
			}
		case "executing", "checking", "waiting_plex":
			return true
		default:
			t := j.ExecutedAt
			if t.IsZero() {
				t = j.Deadline
			}
			if now.Sub(t) > 30*24*time.Hour {
				return true
			}
		}
	}
	return false
}

func applyStop(s *State, j *Job) {
	if j.Mode != "stop" {
		return
	}
	for _, r := range j.Results {
		if r.Status == "removed" {
			if f := s.Files[r.ID]; f != nil {
				f.Monitoring = false
			}
		}
	}
	confirmed := map[string]bool{}
	for _, result := range j.Results {
		if result.Status == "removed" {
			confirmed[result.ID] = true
		}
	}
	for _, id := range j.IDs {
		if r := s.Records[id]; r != nil {
			all := true
			for _, fid := range r.Targets {
				if f := s.Files[fid]; f != nil && (!f.Removed || (overlaps(j.Targets, []string{fid}) && !confirmed[fid])) {
					all = false
				}
			}
			if all {
				r.Monitoring = false
				if r.Type == "movie" || r.Type == "series" {
					r.ManagerRemoved = true
				}
				for _, child := range s.Records {
					if related(s, child.ID, r.ID) {
						child.Monitoring = false
					}
				}
			}
		}
	}
}
