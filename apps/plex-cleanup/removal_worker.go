package main

import (
	"context"
	"errors"
	"log"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"chopra/plex-cleanup/internal/plexauth"
)

type removalAccessService interface {
	RemovalAccess(string) (approved, deletionAdmin, owner bool, err error)
}

func (p *production) removalAccessValid(j *removalJob) bool {
	auth, ok := p.auth.(removalAccessService)
	if !ok {
		return false
	}
	approved, _, _, err := auth.RemovalAccess(j.UserID)
	if err != nil || !approved {
		return false
	}
	approved, admin, owner, err := auth.RemovalAccess(j.ReviewerID)
	return err == nil && approved && (owner || (admin && j.ReviewerID != j.UserID))
}

// A single worker holds a process lease for the lifetime of the service.
// An interrupted dispatch is uncertain and is never retried automatically.
func (p *production) startRemovalWorker() (func(), error) {
	if p.removals == nil {
		return func() {}, nil
	}
	lease, e := removalPrivateFile(filepath.Join(p.removals.dir, p.removals.name+".worker"), syscall.O_CREAT|syscall.O_RDWR)
	if e != nil {
		return nil, errRemovalState
	}
	if syscall.Flock(int(lease.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		lease.Close()
		return nil, errRemovalState
	}
	e = p.removals.update(time.Now(), func(d *removalDisk) error {
		for _, j := range d.Jobs {
			if j.Status == "executing" {
				j.Status = "uncertain"
				j.Failure = "Dispatch was interrupted. Check manager state manually before any new request."
			}
		}
		return nil
	})
	if e != nil {
		syscall.Flock(int(lease.Fd()), syscall.LOCK_UN)
		lease.Close()
		return nil, e
	}
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	if p.mailer != nil {
		wg.Go(func() { p.mailLoop(ctx) })
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			if ctx.Err() != nil {
				return
			}
			p.removalTick(ctx)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	return func() { cancel(); wg.Wait(); syscall.Flock(int(lease.Fd()), syscall.LOCK_UN); lease.Close() }, nil
}
func (p *production) removalTick(ctx context.Context) {
	if p.removals == nil {
		return
	}
	due := []*removalJob{}
	e := p.removals.update(time.Now(), func(d *removalDisk) error {
		for _, j := range d.Jobs {
			if j.Status == "pending" && !time.Now().Before(j.Deadline) {
				due = append(due, j)
			}
		}
		return nil
	})
	if e != nil {
		log.Print("Removal queue unavailable")
		return
	}
	for _, j := range due {
		if ctx.Err() != nil {
			return
		}
		p.runRemoval(ctx, j)
	}
}
func (p *production) blockRemoval(id, reason string) {
	_ = p.removals.update(time.Now(), func(d *removalDisk) error {
		if j := d.Jobs[id]; j != nil && j.Status == "pending" {
			j.Status = "blocked"
			j.Failure = reason
		}
		return nil
	})
}
func (p *production) runRemoval(ctx context.Context, j *removalJob) {
	if p.executor == nil {
		p.blockRemoval(j.ID, "Live execution is unavailable.")
		return
	}
	if !p.removalAccessValid(j) {
		p.blockRemoval(j.ID, "Requester or reviewer access changed.")
		return
	}
	checkCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
	defer cancel()
	catalog, e := p.executor.Catalog(checkCtx, j.Sections)
	if e != nil {
		p.blockRemoval(j.ID, "Trusted catalog is unavailable.")
		return
	}
	u := plexauth.Identity{ID: j.UserID, Sections: j.Sections}
	v, e := p.buildRemoval(checkCtx, u, "", j.IDs, j.Mode, time.Now(), true, catalog, p.executor.Inspect)
	if e != nil || v.marked || v.ScopeMismatch(j.Scope) || v.Fingerprint != j.Fingerprint || len(v.files) == 0 || v.Bytes <= 0 || v.Bytes > globalLimit {
		p.blockRemoval(j.ID, "Selection, safety evidence, or keep marks changed.")
		return
	}
	if !p.removalAccessValid(j) {
		p.blockRemoval(j.ID, "Requester or reviewer access changed.")
		return
	}
	claimed := false
	e = p.removals.update(time.Now(), func(d *removalDisk) error {
		current := d.Jobs[j.ID]
		if current == nil || current.Status != "pending" || time.Now().Before(current.Deadline) || current.Fingerprint != v.Fingerprint || current.Scope != v.scope {
			return nil
		}
		if p.hasKeep(v.watch) {
			current.Status = "blocked"
			current.Failure = "Marked to keep."
			return nil
		}
		current.Status = "executing"
		current.ExecutedAt = time.Now()
		claimed = true
		return nil
	})
	if e != nil || !claimed {
		return
	}
	// Persisted claim precedes the only call that may mutate a manager.
	plan := RemovalExecutionPlan{IDs: append([]string{}, j.IDs...), Mode: j.Mode, Files: v.files, Items: v.Items}
	results, execErr := p.executor.Execute(checkCtx, plan)
	status := "complete"
	seen := map[string]bool{}
	expected := map[string]bool{}
	for _, f := range v.files {
		expected[f.ID] = true
	}
	safeResults := []Result{}
	for _, r := range results {
		if !expected[r.ID] || seen[r.ID] {
			status = "uncertain"
			continue
		}
		seen[r.ID] = true
		switch r.Status {
		case "removed":
		case "failed", "blocked":
			if status != "uncertain" {
				status = "partial"
			}
		default:
			status = "uncertain"
		}
		safeResults = append(safeResults, Result{ID: removalHash(r.ID), Status: r.Status})
	}
	if execErr != nil || len(seen) != len(expected) {
		status = "uncertain"
	}
	e = p.removals.update(time.Now(), func(d *removalDisk) error {
		current := d.Jobs[j.ID]
		if current == nil || current.Status != "executing" {
			return errRemovalConflict
		}
		current.Status = status
		current.Results = safeResults
		if status == "uncertain" {
			current.Failure = "Manager outcome is uncertain. Inspect the manager before any new request."
		}
		return nil
	})
	if e != nil && !errors.Is(e, errRemovalConflict) {
		log.Print("Removal result could not be persisted; dispatch remains unresolved")
	}
}

func (v *removalPreview) ScopeMismatch(scope string) bool { return v == nil || v.scope != scope }
