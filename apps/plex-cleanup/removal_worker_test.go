package main

import (
	"chopra/plex-cleanup/internal/plexauth"
	"strings"
	"testing"
	"time"
)

func TestRemovalReviewerScope(t *testing.T) {
	j := &removalJob{Job: Job{UserID: "1"}, Sections: []string{"3", "4"}}
	u := plexauth.Identity{ID: "1", DeletionAdmin: true, Sections: j.Sections}
	if removalCanReview(u, j) {
		t.Fatal("admin self approval")
	}
	u.ID = "2"
	if !removalCanReview(u, j) {
		t.Fatal("independent admin refused")
	}
	u.Owner = true
	u.Sections = []string{"3"}
	if removalCanReview(u, j) {
		t.Fatal("missing library access")
	}
}
func TestRemovalRecoveryAndLease(t *testing.T) {
	s, e := openRemovalStore(t.TempDir(), "test")
	if e != nil {
		t.Fatal(e)
	}
	id := strings.Repeat("a", 32)
	e = s.update(time.Now(), func(d *removalDisk) error {
		d.Jobs[id] = &removalJob{Job: Job{ID: id, UserID: "1", Files: 1, Bytes: 100, Targets: []string{"2"}, Status: "executing"}, Scope: "test", Sections: []string{"3"}}
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
	if s.update(time.Now(), func(d *removalDisk) error { d.Jobs[id].Status = "pending"; return nil }) == nil {
		t.Fatal("accepted missing deadline")
	}
	p := &production{removals: s}
	stop, e := p.startRemovalWorker()
	if e != nil {
		t.Fatal(e)
	}
	defer stop()
	if closeSecond, err := p.startRemovalWorker(); err == nil {
		closeSecond()
		t.Fatal("duplicate worker")
	}
	d, e := s.read()
	if e != nil || d.Jobs[id] == nil || d.Jobs[id].Status != "uncertain" {
		t.Fatal("interrupted dispatch must require manual reconciliation", e)
	}
}
