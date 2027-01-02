package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"chopra/plex-cleanup/internal/plex"
	"chopra/plex-cleanup/internal/plexauth"
)

// The executor is optional and must independently validate its inputs before
// making any manager mutation. Its credentials never enter the queue.
type removalExecutor interface {
	Catalog(context.Context, []string) ([]plex.Item, error)
	Inspect(context.Context, []string, []string) (map[string][]File, error)
	Execute(context.Context, RemovalExecutionPlan) ([]Result, error)
}
type RemovalExecutionPlan struct {
	IDs   []string
	Mode  string
	Files []File
	Items []Item
}

const maxRemovalSelection = 50000
const maxRemovalFiles = 50000

type removalPreview struct {
	watch   []string
	sources map[string][]string
	marked  bool
	Preview
	session   string
	series    bool
	scope     string
	sections  []string
	reviewJob string
	files     []File
}
type removalError string

func (e removalError) Error() string { return string(e) }
func removalID(s string) bool {
	if len(s) != 32 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
func removalHash(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }
func removalDecode(w http.ResponseWriter, r *http.Request, v any) bool {
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20))
	d.DisallowUnknownFields()
	return d.Decode(v) == nil && d.Decode(new(any)) == io.EOF
}
func (p *production) removalIdentity(w http.ResponseWriter, r *http.Request) (plexauth.Identity, string, bool) {
	u, e := p.auth.Check(r)
	if e != nil {
		p.evict(r)
		problem(w, 401, "Sign in required")
		return u, "", false
	}
	if !u.Approved || !u.Eligible {
		p.evict(r)
		problem(w, 403, "Approval required")
		return u, "", false
	}
	c, e := r.Cookie("purge_session")
	if e != nil || c.Value == "" || !keepNumeric(u.ID) {
		problem(w, 401, "Sign in required")
		return u, "", false
	}
	return u, c.Value, true
}
func (p *production) scopedRemovalClient(key string, u plexauth.Identity) (*plex.Client, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.pruneCacheLocked(time.Now())
	c, ok := p.cache[key]
	if !ok || c.client == nil || c.token != u.ServerToken || !slices.Equal(c.sections, u.Sections) {
		return nil, false
	}
	return c.client, true
}

// Keep only the fields required for a first estimate. Confirmations, reviews
// and execution always fetch new evidence, even within the cache lifetime.
func previewSnapshot(items []plex.Item) []plex.Item {
	out := make([]plex.Item, len(items))
	for i, v := range items {
		out[i] = plex.Item{Key: v.Key, Type: v.Type, ParentKey: v.ParentKey, SeriesKey: v.SeriesKey, Title: v.Title, Year: v.Year, Library: v.Library, Files: v.Files, Bytes: v.Bytes}
	}
	return out
}
func (p *production) estimateRemoval(ctx context.Context, u plexauth.Identity, key string, ids []string, mode string, now time.Time) (*removalPreview, error) {
	p.mu.Lock()
	c := p.cache[key]
	p.mu.Unlock()
	if key != "" && len(c.previewItems) > 0 && c.token == u.ServerToken && slices.Equal(c.sections, u.Sections) && now.Before(c.expires) && now.Before(c.previewUntil) {
		if len(ids) == 0 || len(ids) > maxRemovalSelection || (mode != "stop" && mode != "files") {
			return nil, removalError("Invalid selection or removal scope")
		}
		return p.buildRemoval(ctx, u, key, ids, mode, now, false, c.previewItems, nil)
	}
	return p.resolveRemoval(ctx, u, key, ids, mode, now, false)
}

// Resolve using a fresh scoped catalog and manager evidence. File paths and
// credentials never enter the preview, fingerprint payload on disk, or queue.
func (p *production) resolveRemoval(ctx context.Context, u plexauth.Identity, key string, ids []string, mode string, now time.Time, verify bool) (*removalPreview, error) {
	fail := func(s string) (*removalPreview, error) { return nil, removalError(s) }
	if mode != "files" && mode != "stop" {
		return fail("Choose files or stop")
	}
	if len(ids) == 0 || len(ids) > maxRemovalSelection {
		return fail("Select between 1 and 50,000 items")
	}
	client, ok := p.scopedRemovalClient(key, u)
	if !ok {
		return fail("Refresh your catalog before reviewing removals")
	}
	select {
	case productionCatalogSlots <- struct{}{}:
		defer func() { <-productionCatalogSlots }()
	default:
		return nil, errRemovalState
	}
	catalog, e := client.Catalog(ctx, u.Sections)
	if e != nil {
		return nil, errRemovalState
	}
	return p.buildRemoval(ctx, u, key, ids, mode, now, verify, catalog, func(ctx context.Context, sections, leaves []string) (map[string][]File, error) {
		if p.executor != nil {
			return p.executor.Inspect(ctx, sections, leaves)
		}
		if p.managers == nil {
			return nil, errRemovalState
		}
		return p.managers.inspect(ctx, client, sections, leaves)
	})
}

type removalInspect func(context.Context, []string, []string) (map[string][]File, error)

func (p *production) buildRemoval(ctx context.Context, u plexauth.Identity, key string, ids []string, mode string, now time.Time, verify bool, catalog []plex.Item, inspect removalInspect) (*removalPreview, error) {
	fail := func(s string) (*removalPreview, error) { return nil, removalError(s) }
	byID := make(map[string]plex.Item, len(catalog))
	children := map[string][]string{}
	for _, v := range catalog {
		if !keepNumeric(v.Key) || !slices.Contains(u.Sections, v.Library) {
			return nil, errRemovalState
		}
		if _, exists := byID[v.Key]; exists {
			return nil, errRemovalState
		}
		byID[v.Key] = v
		parent := v.ParentKey
		if parent == "" && v.Type == "episode" {
			parent = v.SeriesKey
		}
		if parent != "" {
			children[parent] = append(children[parent], v.Key)
		}
	}
	keeps := p.keep.snapshot(p.config.ServerID)
	selected := map[string]bool{}
	leaves := map[string]bool{}
	items := []Item{}
	series := false
	ongoing := false
	var visit func(string, map[string]bool) bool
	visit = func(id string, seen map[string]bool) bool {
		if seen[id] {
			return false
		}
		seen[id] = true
		defer delete(seen, id)
		v, exists := byID[id]
		if !exists {
			return false
		}
		switch v.Type {
		case "movie", "episode":
			leaves[id] = true
			return len(leaves) <= maxRemovalFiles
		case "show", "season":
			if len(children[id]) == 0 {
				return false
			}
			for _, child := range children[id] {
				if !visit(child, seen) {
					return false
				}
			}
			return true
		default:
			return false
		}
	}
	for _, id := range ids {
		v, ok := byID[id]
		if !ok || selected[id] || !keepNumeric(id) {
			return fail("Selection is unavailable or duplicated")
		}
		selected[id] = true
		if v.Type == "show" {
			series = true
			if mode != "stop" {
				return fail("Whole series requires the stop option")
			}
		}
		if v.Type == "show" || v.Type == "season" {
			ongoing = true
		}
		if !visit(id, map[string]bool{}) {
			return fail("Selection has no verified media or exceeds the limit")
		}
		typ := v.Type
		if typ == "show" {
			typ = "series"
		}
		item := Item{ID: id, Title: v.Title, Year: v.Year, Type: typ, ParentID: v.ParentKey, KeepBy: keeps[id], Stars: []Person{}}
		if item.KeepBy == nil {
			item.KeepBy = []Person{}
		}
		items = append(items, item)
	}
	leafIDs := sortedSet(leaves)
	sectionsSet := map[string]bool{}
	scopeRows := []any{}
	for _, id := range leafIDs {
		v := byID[id]
		sectionsSet[v.Library] = true
		scopeRows = append(scopeRows, []string{id, v.Type, v.Library, v.ParentKey, v.SeriesKey})
	}
	sections := sortedSet(sectionsSet)
	scopeRaw, _ := json.Marshal([]any{ids, mode, scopeRows})
	scope := fmt.Sprintf("%x", sha256.Sum256(scopeRaw))
	type evidence struct {
		ID, Identity                      string
		Bytes                             int64
		Monitoring, Hardlink, LinkUnknown bool
	}
	evidenceByID := map[string]evidence{}
	hard, unknown := false, false
	var total int64
	verified := verify && (p.managers != nil || p.executor != nil)
	planFiles := map[string]File{}
	if verified {
		files, e := inspect(ctx, sections, leafIDs)
		if e != nil {
			return fail("A verified manager match is unavailable")
		}
		for _, id := range leafIDs {
			fs := files[id]
			if len(fs) == 0 {
				return fail("A selected item has no verified media files")
			}
			for _, f := range fs {
				if !f.Managed || !f.Safe || f.Identity == "" || f.ID == "" || f.Bytes <= 0 || f.Playing || f.Importing || f.Removed {
					return fail("Playback, import, or unsafe manager evidence blocks this selection")
				}
				hash := removalHash(f.ID)
				ev := evidence{hash, removalHash(f.Identity), f.Bytes, f.Monitoring, f.Hardlink, f.LinkUnknown}
				if old, exists := evidenceByID[hash]; exists {
					if old != ev {
						return fail("Conflicting file evidence")
					}
					continue
				}
				if len(evidenceByID) >= maxRemovalFiles || total > math.MaxInt64-f.Bytes {
					return fail("Selection exceeds the file limit")
				}
				evidenceByID[hash] = ev
				planFiles[hash] = f
				total += f.Bytes
				hard = hard || f.Hardlink
				unknown = unknown || f.LinkUnknown
			}
		}
	} else {
		// Catalog counts are estimates until manager evidence is available.
		for _, id := range leafIDs {
			v := byID[id]
			count := v.Files
			if count < 1 {
				count = 1
			}
			if count > maxRemovalFiles-len(evidenceByID) || v.Bytes < 0 || total > math.MaxInt64-v.Bytes {
				return fail("Selection exceeds the file limit")
			}
			total += v.Bytes
			for n := 0; n < count; n++ {
				hash := removalHash(fmt.Sprintf("catalog:%s:%d", id, n))
				evidenceByID[hash] = evidence{ID: hash, Bytes: v.Bytes}
			}
		}
	}
	targets := make([]string, 0, len(evidenceByID))
	evs := make([]evidence, 0, len(evidenceByID))
	for id := range evidenceByID {
		targets = append(targets, id)
	}
	sort.Strings(targets)
	for _, id := range targets {
		evs = append(evs, evidenceByID[id])
	}
	// Include marks on the selected scope, its descendants and ancestors.
	marked := map[string]Person{}
	watch := map[string]bool{}
	for id := range leaves {
		for cur, n := id, 0; cur != "" && n <= len(byID); n++ {
			watch[cur] = true
			for _, person := range keeps[cur] {
				marked[person.ID] = person
			}
			v, ok := byID[cur]
			if !ok || v.ParentKey == cur {
				break
			}
			cur = v.ParentKey
			if cur == "" {
				cur = v.SeriesKey
			}
		}
	}
	warnings := []string{"Approval schedules permanent removal after the undo window. Files cannot be recovered by cancelling after execution begins."}
	if p.executor == nil {
		warnings = []string{"Execution is unavailable. Requests can be reviewed, but approval requires a live executor."}
	}
	if mode == "files" {
		warnings = append(warnings, "This plan leaves monitoring unchanged. Files could be downloaded again if this action were executed.")
	} else {
		warnings = append(warnings, "This plan includes stopping future downloads for the selected scope. Whole movies and series would also remove the manager record if executed.")
	}
	if ongoing {
		warnings = append(warnings, "A season or series may still be airing. Its completion status is unknown.")
	}
	if len(marked) > 0 {
		names := []string{}
		for _, person := range marked {
			names = append(names, person.Name)
		}
		sort.Strings(names)
		warnings = append(warnings, strings.Join(names, ", ")+" marked this selection to keep.")
	}
	if !verified {
		warnings = append(warnings, "Manager matches and playback are unverified. Catalog file counts and sizes are estimates.")
	}
	if hard {
		warnings = append(warnings, "A hard link may remain. Storage savings may be zero.")
	}
	if unknown {
		warnings = append(warnings, "Hard-link status is unverified. Actual storage savings are unknown.")
	}
	if len(targets) > 1 {
		warnings = append(warnings, fmt.Sprintf("%d unique media files affect everyone with library access.", len(targets)))
	}
	if len(targets) > dailyLimit {
		warnings = append(warnings, "Selections over 100 files require extra confirmation.")
	}
	required := "none"
	if series && len(ids) == 1 {
		required = "title"
	} else if len(ids) > 1 || len(targets) > dailyLimit {
		required = "DELETE"
	}
	raw, _ := json.Marshal([]any{ids, mode, items, evs, warnings})
	fp := fmt.Sprintf("%x", sha256.Sum256(raw))
	preview := Preview{ID: uid(), Items: items, Files: len(targets), Bytes: total, Warnings: warnings, Required: required, Large: len(targets) > dailyLimit || total > 250000000000, ExpiresAt: now.Add(5 * time.Minute), Actor: u.ID, Mode: mode, Targets: targets, Ids: append([]string{}, ids...), Fingerprint: fp}
	sources := map[string][]string{}
	for _, id := range ids {
		v := byID[id]
		if v.Type == "episode" || v.Type == "season" {
			root := v.SeriesKey
			if root == "" {
				root = v.ParentKey
				if v.Type == "episode" {
					root = byID[root].ParentKey
				}
			}
			v = byID[root]
		}
		for _, g := range v.External {
			if strings.HasPrefix(g, "tmdb://") && g != "tmdb://0" {
				sources[id] = append(sources[id], v.Type+":"+g)
			}
		}
	}
	result := &removalPreview{watch: sortedSet(watch), sources: sources, marked: len(marked) > 0, Preview: preview, session: key, series: series && len(ids) == 1, scope: scope, sections: sections}
	for _, target := range targets {
		if f, ok := planFiles[target]; ok {
			result.files = append(result.files, f)
		}
	}
	return result, nil
}

// Each approval has its own storage cap. Pending, in-flight and uncertain
// operations cannot overlap, even when they belong to different requesters.
func removalReserve(d *removalDisk, p *removalPreview, now time.Time) error {
	if p.Bytes <= 0 || p.Bytes > globalLimit {
		return removalError("Approval requires verified media within the 2 TB safety cap")
	}
	for _, j := range d.Jobs {
		if (j.Status == "pending" || j.Status == "executing" || j.Status == "uncertain" || j.Status == "partial") && overlaps(j.Targets, p.Targets) {
			return removalError("A selection overlaps an active or unresolved operation")
		}
	}
	return nil
}
func removalPublic(v any) map[string]any {
	b, _ := json.Marshal(v)
	m := map[string]any{}
	_ = json.Unmarshal(b, &m)
	for _, k := range []string{"userId", "ids", "targets", "fingerprint", "jobId", "watch", "alerts", "savedId", "sections", "scope", "session"} {
		delete(m, k)
	}
	if j, ok := v.(*removalJob); ok {
		m["reviewAfter"] = j.CreatedAt.Add(reviewHold)
	}
	return m
}
func (p *production) removalResponse(v any) map[string]any {
	result := removalPublic(v)
	result["dryRun"] = p.executor == nil
	result["executionEnabled"] = p.executor != nil
	return result
}
func removalProblem(w http.ResponseWriter, e error) {
	var msg removalError
	if errors.As(e, &msg) {
		problem(w, 409, string(msg))
		return
	}
	if errors.Is(e, errRemovalConflict) {
		problem(w, 409, "Removal request changed or is unavailable")
		return
	}
	problem(w, 503, "Removal queue unavailable")
}
func removalCanSee(u plexauth.Identity, j *removalJob) bool {
	for _, s := range j.Sections {
		if !slices.Contains(u.Sections, s) {
			return false
		}
	}
	return true
}
func removalCanReview(u plexauth.Identity, j *removalJob) bool {
	return (u.Owner || (u.DeletionAdmin && u.ID != j.UserID)) && removalCanSee(u, j)
}
func (p *production) saveRemovalPreview(v *removalPreview) bool {
	p.removalMu.Lock()
	defer p.removalMu.Unlock()
	if p.previews == nil {
		p.previews = map[string]*removalPreview{}
	}
	count := 0
	for id, old := range p.previews {
		if !time.Now().Before(old.ExpiresAt) {
			delete(p.previews, id)
		} else if old.Actor == v.Actor {
			count++
		}
	}
	if len(p.previews) >= 64 || count >= 20 {
		return false
	}
	p.previews[v.ID] = v
	return true
}
func (p *production) removalHTTP(w http.ResponseWriter, r *http.Request) {
	if p.removals == nil {
		problem(w, 404, "Removal requests unavailable")
		return
	}
	u, key, ok := p.removalIdentity(w, r)
	if !ok {
		return
	}
	now := time.Now()
	if r.URL.Path == "/api/removals" && r.Method == "GET" {
		out, queue := []map[string]any{}, []map[string]any{}
		e := p.removals.update(now, func(d *removalDisk) error {
			for _, j := range removalHistory(d, u.ID) {
				if removalCanSee(u, j) {
					entry := removalPublic(j)
					entry["own"] = true
					out = append(out, entry)
				}
			}
			if u.Owner || u.DeletionAdmin {
				for _, j := range d.Jobs {
					if removalCanSee(u, j) {
						entry := removalPublic(j)
						entry["own"] = j.UserID == u.ID
						queue = append(queue, entry)
					}
				}
			}
			return nil
		})
		if e != nil {
			removalProblem(w, e)
			return
		}
		respond(w, 200, map[string]any{"jobs": out, "queue": queue, "dryRun": p.executor == nil, "canReview": u.Owner || u.DeletionAdmin, "executionEnabled": p.executor != nil})
		return
	}
	if r.Method != "POST" {
		problem(w, 405, "Method not allowed")
		return
	}
	switch r.URL.Path {
	case "/api/removals/preview":
		var b struct {
			IDs  []string `json:"ids"`
			Mode string   `json:"mode"`
		}
		if !removalDecode(w, r, &b) {
			problem(w, 400, "Invalid request")
			return
		}
		v, e := p.estimateRemoval(r.Context(), u, key, b.IDs, b.Mode, now)
		if e != nil {
			removalProblem(w, e)
			return
		}
		if !p.saveRemovalPreview(v) {
			problem(w, 503, "Too many previews")
			return
		}
		respond(w, 200, p.removalResponse(v.Preview))
	case "/api/removals/confirm":
		var b struct {
			PreviewID string `json:"previewId"`
			Phrase    string `json:"phrase"`
			Large     bool   `json:"large"`
		}
		if !removalDecode(w, r, &b) || !removalID(b.PreviewID) {
			problem(w, 400, "Invalid request")
			return
		}
		p.removalMu.Lock()
		v := p.previews[b.PreviewID]
		p.removalMu.Unlock()
		if v == nil || v.Actor != u.ID || v.session != key || v.reviewJob != "" {
			problem(w, 404, "Preview unavailable")
			return
		}
		var existing *removalJob
		e := p.removals.update(now, func(d *removalDisk) error {
			if j := d.Jobs[v.ID]; j != nil && j.UserID == u.ID {
				existing = j
			}
			return nil
		})
		if e != nil {
			removalProblem(w, e)
			return
		}
		if existing != nil {
			respond(w, 200, p.removalResponse(existing))
			return
		}
		if !now.Before(v.ExpiresAt) || (v.Required == "DELETE" && b.Phrase != "DELETE") ||
			(v.Required == "title" && (len(v.Items) == 0 || b.Phrase != v.Items[0].Title)) || (v.Large && !b.Large) {
			problem(w, 409, "Preview expired or confirmation required")
			return
		}
		fresh, e := p.resolveRemoval(r.Context(), u, key, v.Ids, v.Mode, time.Now(), false)
		if e != nil {
			removalProblem(w, e)
			return
		}
		if fresh.Fingerprint != v.Fingerprint {
			removalProblem(w, errRemovalConflict)
			return
		}
		if !p.recheckRemovalIdentity(w, r, u, false) {
			return
		}
		if fresh.marked {
			problem(w, 409, "Someone marked this selection to keep")
			return
		}
		recipients := p.originalRequesters(r.Context(), fresh.sources)
		if recipients == nil {
			problem(w, 503, "Request history is unavailable. Try again later.")
			return
		}
		now = time.Now()
		var job *removalJob
		e = p.removals.update(now, func(d *removalDisk) error {
			if j := d.Jobs[v.ID]; j != nil && j.UserID == u.ID {
				job = j
				return nil
			}
			if !now.Before(v.ExpiresAt) {
				return errRemovalConflict
			}
			job = &removalJob{CreatedAt: now, Sections: v.sections, Scope: v.scope, Job: Job{ID: v.ID, Actor: keepName(u.Name), UserID: u.ID, Items: v.Items, Files: v.Files, Bytes: v.Bytes, Status: "awaiting_review", IDs: v.Ids, Targets: v.Targets, Mode: v.Mode, Fingerprint: v.Fingerprint, Series: v.series}}
			job.Watch = fresh.watch
			if p.hasKeep(job.Watch) {
				return removalError("Someone marked this selection to keep")
			}
			job.addNotices(d, recipients, now)
			d.Jobs[job.ID] = job
			return nil
		})
		if e != nil {
			removalProblem(w, e)
			return
		}
		respond(w, 200, p.removalResponse(job))
	case "/api/removals/review":
		var b struct {
			ID string `json:"id"`
		}
		if !removalDecode(w, r, &b) || !removalID(b.ID) {
			problem(w, 400, "Invalid request")
			return
		}
		var job *removalJob
		e := p.removals.update(now, func(d *removalDisk) error {
			j := d.Jobs[b.ID]
			if j == nil || j.Status != "awaiting_review" || !removalCanReview(u, j) {
				return errRemovalConflict
			}
			if err := p.reviewAllowed(j, now); err != nil {
				return err
			}
			job = j
			return nil
		})
		if e != nil {
			removalProblem(w, e)
			return
		}
		v, e := p.resolveRemoval(r.Context(), u, key, job.IDs, job.Mode, now, true)
		if e != nil {
			removalProblem(w, e)
			return
		}
		if v.scope != job.Scope {
			removalProblem(w, errRemovalConflict)
			return
		}
		v.reviewJob = job.ID
		if !p.saveRemovalPreview(v) {
			problem(w, 503, "Too many previews")
			return
		}
		result := removalPublic(v.Preview)
		result["executionEnabled"] = p.executor != nil
		result["dryRun"] = p.executor == nil
		respond(w, 200, result)
	case "/api/removals/approve":
		if p.executor == nil {
			problem(w, 409, "Live execution is unavailable")
			return
		}
		var b struct {
			ID       string `json:"id"`
			ReviewID string `json:"reviewId"`
			Phrase   string `json:"phrase"`
			Large    bool   `json:"large"`
		}
		if !removalDecode(w, r, &b) || !removalID(b.ID) || !removalID(b.ReviewID) {
			problem(w, 400, "Invalid request")
			return
		}
		p.removalMu.Lock()
		v := p.previews[b.ReviewID]
		p.removalMu.Unlock()
		if v == nil || v.Actor != u.ID || v.session != key || v.reviewJob != b.ID || !now.Before(v.ExpiresAt) {
			removalProblem(w, errRemovalConflict)
			return
		}
		if (v.Required == "DELETE" && b.Phrase != "DELETE") || (v.Required == "title" && (len(v.Items) == 0 || b.Phrase != v.Items[0].Title)) || (v.Large && !b.Large) {
			problem(w, 409, "Confirmation required")
			return
		}
		fresh, e := p.resolveRemoval(r.Context(), u, key, v.Ids, v.Mode, time.Now(), true)
		if e != nil {
			removalProblem(w, e)
			return
		}
		if fresh.Fingerprint != v.Fingerprint || len(fresh.files) == 0 || fresh.Bytes <= 0 {
			removalProblem(w, errRemovalConflict)
			return
		}
		current, ok := p.recheckRemovalIdentityValue(w, r, u, true)
		if !ok {
			return
		}
		now = time.Now()
		var job *removalJob
		e = p.removals.update(now, func(d *removalDisk) error {
			j := d.Jobs[b.ID]
			if j == nil || j.Status != "awaiting_review" || !removalCanReview(current, j) || j.Scope != fresh.scope || !now.Before(v.ExpiresAt) {
				return errRemovalConflict
			}
			if err := p.reviewAllowed(j, now); err != nil {
				return err
			}
			if fresh.marked || p.hasKeep(fresh.watch) {
				return removalError("Someone marked this selection to keep")
			}
			j.Watch = fresh.watch
			reservation := *fresh
			reservation.Actor = j.UserID
			if err := removalReserve(d, &reservation, now); err != nil {
				return err
			}
			j.Items = fresh.Items
			j.Files = fresh.Files
			j.Bytes = fresh.Bytes
			j.Targets = fresh.Targets
			j.Fingerprint = fresh.Fingerprint
			j.Status = "pending"
			j.Deadline = now.Add(60 * time.Second)
			j.ReviewerID = u.ID
			j.ReviewedAt = now
			job = j
			return nil
		})
		if e != nil {
			removalProblem(w, e)
			return
		}
		respond(w, 200, p.removalResponse(job))
	case "/api/removals/reject", "/api/removals/cancel":
		var b struct {
			ID string `json:"id"`
		}
		if !removalDecode(w, r, &b) || !removalID(b.ID) {
			problem(w, 400, "Invalid request")
			return
		}
		reject := r.URL.Path == "/api/removals/reject"
		if reject && !p.recheckRemovalIdentity(w, r, u, true) {
			return
		}
		var job *removalJob
		e := p.removals.update(now, func(d *removalDisk) error {
			j := d.Jobs[b.ID]
			if j == nil || !removalCanSee(u, j) {
				return errRemovalConflict
			}
			if reject {
				if j.Status != "awaiting_review" || !removalCanReview(u, j) {
					return errRemovalConflict
				}
				j.Status = "rejected"
				j.ReviewerID = u.ID
				j.ReviewedAt = now
			} else {
				if j.UserID != u.ID && !removalCanReview(u, j) {
					return errRemovalConflict
				}
				if j.Status != "awaiting_review" && !(j.Status == "pending" && now.Before(j.Deadline)) {
					return errRemovalConflict
				}
				j.Status = "cancelled"
			}
			job = j
			return nil
		})
		if e != nil {
			removalProblem(w, e)
			return
		}
		respond(w, 200, p.removalResponse(job))
	default:
		problem(w, 404, "Removal route unavailable")
	}
}
func (p *production) recheckRemovalIdentityValue(w http.ResponseWriter, r *http.Request, u plexauth.Identity, review bool) (plexauth.Identity, bool) {
	current, e := p.auth.Check(r)
	if e != nil || !current.Approved || !current.Eligible || current.ID != u.ID || current.ServerToken != u.ServerToken || !slices.Equal(current.Sections, u.Sections) || (review && !current.Owner && !current.DeletionAdmin) {
		problem(w, 403, "Approval, role, or catalog scope changed")
		return current, false
	}
	return current, true
}
func (p *production) recheckRemovalIdentity(w http.ResponseWriter, r *http.Request, u plexauth.Identity, review bool) bool {
	_, ok := p.recheckRemovalIdentityValue(w, r, u, review)
	return ok
}
