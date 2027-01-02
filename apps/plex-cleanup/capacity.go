package main

import (
	"chopra/plex-cleanup/internal/plex"
	"chopra/plex-cleanup/internal/plexauth"
	"math"
	"syscall"
)

type diskUsage struct {
	Total      int64 `json:"total"`
	Used       int64 `json:"used"`
	Saved      int64 `json:"saved"`
	Requested  int64 `json:"requested"`
	Overlap    int64 `json:"overlap"`
	MarksKnown bool  `json:"marksKnown"`
}

func (p *production) capacity(u plexauth.Identity, items []plex.Item, keeps map[string][]Person) *diskUsage {
	if p.managers == nil {
		return nil
	}
	for _, section := range u.Sections {
		if p.managers.localRoots[section] != "/library" {
			return nil
		}
	}
	var stat syscall.Statfs_t
	if syscall.Statfs("/library", &stat) != nil || stat.Blocks == 0 || stat.Bfree > stat.Blocks || stat.Bsize <= 0 || stat.Blocks > math.MaxInt64/uint64(stat.Bsize) {
		return nil
	}
	usage := &diskUsage{Total: int64(stat.Blocks) * int64(stat.Bsize), Used: int64(stat.Blocks-stat.Bfree) * int64(stat.Bsize)}
	if p.removals == nil || p.keep == nil {
		return usage
	}
	queue, err := p.removals.read()
	if err != nil {
		return usage
	}
	usage.classify(u, items, keeps, queue)
	return usage
}

// Classify each distinct Plex part once, including marks on its ancestors.
// A pending removal takes precedence over gold, but keep conflicts are reported.
func (d *diskUsage) classify(u plexauth.Identity, items []plex.Item, keeps map[string][]Person, q *removalDisk) {
	requested := map[string]bool{}
	for _, job := range q.Jobs {
		if job.Status != "pending" && job.Status != "awaiting_review" && job.Status != "executing" {
			continue
		}
		if !removalCanSee(u, job) {
			continue
		}
		for _, id := range job.IDs {
			requested[id] = true
		}
	}
	type mark struct {
		size       int64
		saved, red bool
	}
	parts := map[string]mark{}
	for _, item := range items {
		if item.Type != "movie" && item.Type != "episode" {
			continue
		}
		saved, red := false, false
		for _, id := range []string{item.Key, item.ParentKey, item.SeriesKey} {
			if id != "" {
				saved = saved || len(keeps[id]) > 0
				red = red || requested[id]
			}
		}
		if !saved && !red {
			continue
		}
		for key, size := range item.PartSizes {
			m := parts[key]
			m.size = max(m.size, size)
			m.saved = m.saved || saved
			m.red = m.red || red
			parts[key] = m
		}
	}
	for _, m := range parts {
		if m.size > math.MaxInt64-d.Requested-d.Saved {
			return
		}
		if m.red {
			d.Requested += m.size
			if m.saved {
				d.Overlap += m.size
			}
		} else {
			d.Saved += m.size
		}
	}
	d.MarksKnown = true
}
