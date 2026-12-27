package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"chopra/plex-cleanup/internal/plex"
	"chopra/plex-cleanup/internal/plexauth"
)

var errLiveRemoval = errors.New("live removal unavailable")

type liveRemoval struct {
	plex     *plex.Client
	managers *managerPreview
}

func newRemovalExecutor(c plexauth.Config, managers *managerPreview) (removalExecutor, error) {
	if os.Getenv("PURGE_LIVE_REMOVALS") != "true" {
		return nil, nil
	}
	if managers == nil || len(managers.libraries) == 0 {
		return nil, errLiveRemoval
	}
	for id := range managers.libraries {
		if managers.localRoots[id] == "" {
			return nil, errLiveRemoval
		}
	}
	client, err := servicePlex(c)
	if err != nil {
		return nil, err
	}
	return &liveRemoval{plex: client, managers: managers}, nil
}
func servicePlex(c plexauth.Config) (*plex.Client, error) {
	filename := os.Getenv("PURGE_PLEX_TOKEN_FILE")
	if !filepath.IsAbs(filename) {
		return nil, errLiveRemoval
	}
	st, err := os.Lstat(filename)
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 || st.Size() > 8192 {
		return nil, errLiveRemoval
	}
	stat, ok := st.Sys().(*syscall.Stat_t)
	if !ok || int(stat.Uid) != os.Geteuid() {
		return nil, errLiveRemoval
	}
	f, err := os.Open(filename)
	if err != nil {
		return nil, errLiveRemoval
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(st, opened) || opened.Mode().Perm()&0077 != 0 {
		return nil, errLiveRemoval
	}
	b, err := io.ReadAll(io.LimitReader(f, 8193))
	if err != nil || len(b) > 8192 {
		return nil, errLiveRemoval
	}
	token := string(b)
	if len(token) > 0 && token[len(token)-1] == '\n' {
		token = token[:len(token)-1]
	}
	if token == "" {
		return nil, errLiveRemoval
	}
	for _, r := range token {
		if r <= 32 || r >= 127 {
			return nil, errLiveRemoval
		}
	}
	client, err := plex.New(c.ServerURL, token, c.Libraries, nil)
	if err != nil {
		return nil, errLiveRemoval
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if client.VerifyServer(ctx, c.ServerID) != nil {
		return nil, errLiveRemoval
	}
	return client, nil
}
func (x *liveRemoval) Catalog(ctx context.Context, sections []string) ([]plex.Item, error) {
	if x == nil {
		return nil, errLiveRemoval
	}
	for _, s := range sections {
		if _, ok := x.managers.libraries[s]; !ok {
			return nil, errLiveRemoval
		}
	}
	return x.plex.Catalog(ctx, sections)
}
func (x *liveRemoval) Inspect(ctx context.Context, sections, ids []string) (map[string][]File, error) {
	if x == nil {
		return nil, errLiveRemoval
	}
	out, err := x.managers.inspect(ctx, x.plex, sections, ids)
	if err != nil {
		return nil, errLiveRemoval
	}
	for _, fs := range out {
		for _, f := range fs {
			if f.LinkUnknown || f.FilesystemIdentity == "" || f.Hardlink {
				return nil, errLiveRemoval
			}
		}
	}
	return out, nil
}

type stopScope struct {
	records  map[string]map[int64]bool
	seasons  map[int64]map[int]bool
	episodes map[int64]bool
}

func newStopScope() *stopScope {
	return &stopScope{records: map[string]map[int64]bool{"radarr": {}, "sonarr": {}}, seasons: map[int64]map[int]bool{}, episodes: map[int64]bool{}}
}

// Execute independently reconstructs the selected scope and verifies the
// complete file set. Mutation requests are never retried.
func (x *liveRemoval) Execute(ctx context.Context, plan RemovalExecutionPlan) ([]Result, error) {
	if x == nil || (plan.Mode != "files" && plan.Mode != "stop") || len(plan.IDs) == 0 || len(plan.Files) == 0 || len(plan.Files) > maxRemovalFiles {
		return nil, errLiveRemoval
	}
	sectionsSet := map[string]bool{}
	expected := map[string]File{}
	for _, f := range plan.Files {
		if f.ID == "" || !f.Safe || !f.Managed || f.LinkUnknown || f.Hardlink || f.Playing || f.Importing || f.FilesystemIdentity == "" || f.Identity == "" || f.Library == "" || f.ManagerRecordID <= 0 || f.ManagerFileID <= 0 {
			return nil, errLiveRemoval
		}
		if _, ok := expected[f.ID]; ok {
			return nil, errLiveRemoval
		}
		expected[f.ID] = f
		sectionsSet[f.Library] = true
	}
	sections := sortedSet(sectionsSet)
	cat, err := x.Catalog(ctx, sections)
	if err != nil {
		return nil, errLiveRemoval
	}
	byID := map[string]plex.Item{}
	children := map[string][]string{}
	for _, v := range cat {
		if _, ok := byID[v.Key]; ok {
			return nil, errLiveRemoval
		}
		byID[v.Key] = v
		if v.ParentKey != "" {
			children[v.ParentKey] = append(children[v.ParentKey], v.Key)
		}
	}
	leaves := map[string]bool{}
	var visit func(string, int) bool
	visit = func(id string, depth int) bool {
		if depth > 3 {
			return false
		}
		v, ok := byID[id]
		if !ok {
			return false
		}
		if v.Type == "movie" || v.Type == "episode" {
			leaves[id] = true
			return true
		}
		if (v.Type != "show" && v.Type != "season") || len(children[id]) == 0 {
			return false
		}
		for _, c := range children[id] {
			if !visit(c, depth+1) {
				return false
			}
		}
		return true
	}
	seen := map[string]bool{}
	for _, id := range plan.IDs {
		if seen[id] || !visit(id, 0) {
			return nil, errLiveRemoval
		}
		seen[id] = true
	}
	fresh, err := x.Inspect(ctx, sections, sortedSet(leaves))
	if err != nil {
		return nil, errLiveRemoval
	}
	files := map[string]File{}
	for _, fs := range fresh {
		for _, f := range fs {
			old, ok := expected[f.ID]
			if !ok || f.Identity != old.Identity || f.Bytes != old.Bytes || f.Manager != old.Manager ||
				f.ManagerRecordID != old.ManagerRecordID || f.ManagerFileID != old.ManagerFileID || f.Playing || f.Importing {
				return nil, errLiveRemoval
			}
			files[f.ID] = f
		}
	}
	if len(files) != len(expected) {
		return nil, errLiveRemoval
	}
	stop := newStopScope()
	if plan.Mode == "stop" {
		for _, id := range plan.IDs {
			item := byID[id]
			scopeLeaves := map[string]bool{}
			old := leaves
			leaves = scopeLeaves
			valid := visit(id, 0)
			leaves = old
			if !valid {
				return nil, errLiveRemoval
			}
			records := map[int64]bool{}
			fileIDs := map[int64]bool{}
			for leaf := range scopeLeaves {
				for _, f := range fresh[leaf] {
					records[f.ManagerRecordID] = true
					fileIDs[f.ManagerFileID] = true
				}
			}
			if len(records) != 1 || len(fileIDs) == 0 {
				return nil, errLiveRemoval
			}
			var record int64
			for r := range records {
				record = r
			}
			switch item.Type {
			case "movie":
				stop.records["radarr"][record] = true
			case "show":
				stop.records["sonarr"][record] = true
			case "season":
				if stop.seasons[record] == nil {
					stop.seasons[record] = map[int]bool{}
				}
				stop.seasons[record][item.Index] = true
			case "episode":
				c := x.managers.clients["sonarr"]
				if c == nil {
					return nil, errLiveRemoval
				}
				eps, e := c.SonarrEpisodes(ctx, record)
				if e != nil {
					return nil, errLiveRemoval
				}
				for _, ep := range eps {
					if fileIDs[ep.EpisodeFileID] {
						stop.episodes[ep.ID] = true
					}
				}
			default:
				return nil, errLiveRemoval
			}
		}
		// Whole-record deletion and season unmonitoring must cover every
		// manager file in that scope, including files absent from Plex.
		for service, records := range stop.records {
			for record := range records {
				if !x.recordCovered(ctx, service, record, -1, files) {
					return nil, errLiveRemoval
				}
			}
		}
		for record, seasons := range stop.seasons {
			for season := range seasons {
				if !x.recordCovered(ctx, "sonarr", record, season, files) {
					return nil, errLiveRemoval
				}
			}
		}
	}
	ids := make([]string, 0, len(files))
	for id := range files {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	result := make([]Result, len(ids))
	for i, id := range ids {
		result[i] = Result{ID: id, Status: "blocked"}
	}
	if plan.Mode == "stop" {
		for record, seasons := range stop.seasons {
			if stop.records["sonarr"][record] {
				continue
			}
			for season := range seasons {
				if x.managers.clients["sonarr"].UnmonitorSeason(ctx, record, season) != nil {
					return result, errLiveRemoval
				}
			}
		}
		if len(stop.episodes) > 0 {
			epIDs := make([]int64, 0, len(stop.episodes))
			for id := range stop.episodes {
				epIDs = append(epIDs, id)
			}
			if x.managers.clients["sonarr"].UnmonitorEpisodes(ctx, epIDs) != nil {
				return result, errLiveRemoval
			}
		}
	}
	for i, id := range ids {
		f := files[id]
		if !x.recheckFile(ctx, f) {
			return result, errLiveRemoval
		}
		c := x.managers.clients[f.Manager]
		// An error after sending a mutation is ambiguous. Never retry it.
		if c.DeleteFile(ctx, f.Manager, f.ManagerFileID) != nil {
			result[i].Status = "checking"
			return result, errLiveRemoval
		}
		if !x.fileGone(ctx, f) {
			result[i].Status = "checking"
			return result, errLiveRemoval
		}
		result[i].Status = "removed"
	}
	if plan.Mode == "stop" {
		for service, records := range stop.records {
			for record := range records {
				// Check that no files remain before deleting the record without files.
				if !x.recordEmpty(ctx, service, record) {
					return markChecking(result, files, service, record), errLiveRemoval
				}
				if x.managers.clients[service].DeleteRecord(ctx, service, record) != nil || !x.recordGone(ctx, service, record) {
					return markChecking(result, files, service, record), errLiveRemoval
				}
			}
		}
	}
	return result, nil
}
func markChecking(rs []Result, fs map[string]File, service string, record int64) []Result {
	for i := range rs {
		f := fs[rs[i].ID]
		if f.Manager == service && f.ManagerRecordID == record {
			rs[i].Status = "checking"
		}
	}
	return rs
}
func (x *liveRemoval) recheckFile(ctx context.Context, f File) bool {
	c := x.managers.clients[f.Manager]
	if c == nil {
		return false
	}
	mf, e := c.File(ctx, f.Manager, f.ManagerFileID)
	if e != nil || mf.Path != f.ManagerPath || mf.Size != f.Bytes ||
		(f.Manager == "radarr" && mf.MovieID != f.ManagerRecordID) ||
		(f.Manager == "sonarr" && mf.SeriesID != f.ManagerRecordID) {
		return false
	}
	identity, e := x.managers.fileIdentity(f.Library, mf.Path, mf.Size)
	if e != nil || identity != f.FilesystemIdentity {
		return false
	}
	queue, e := c.Queue(ctx, f.Manager)
	if e != nil {
		return false
	}
	for _, q := range queue {
		if (f.Manager == "radarr" && q.MovieID == f.ManagerRecordID) || (f.Manager == "sonarr" && q.SeriesID == f.ManagerRecordID) {
			return false
		}
	}
	playback, e := x.plex.ActivePlayback(ctx)
	if e != nil {
		return false
	}
	// Inspect already checks all sibling playback. For the last check, match
	// the selected leaf or its series using a fresh catalog relationship.
	cat, e := x.plex.Catalog(ctx, []string{f.Library})
	if e != nil {
		return false
	}
	series := ""
	for _, v := range cat {
		if v.Key == f.Parent {
			series = v.SeriesKey
			break
		}
	}
	for _, p := range playback {
		if p.RatingKey == f.Parent || (series != "" && p.SeriesKey == series) {
			return false
		}
	}
	return true
}
func (x *liveRemoval) fileGone(ctx context.Context, f File) bool {
	c := x.managers.clients[f.Manager]
	if f.Manager == "sonarr" {
		files, e := c.SonarrFiles(ctx, f.ManagerRecordID)
		if e != nil {
			return false
		}
		for _, v := range files {
			if v.ID == f.ManagerFileID {
				return false
			}
		}
		return true
	}
	movies, e := c.RadarrMovies(ctx)
	if e != nil {
		return false
	}
	for _, m := range movies {
		if m.MovieFile != nil && m.MovieFile.ID == f.ManagerFileID {
			return false
		}
	}
	return true
}
func (x *liveRemoval) recordCovered(ctx context.Context, service string, record int64, season int, files map[string]File) bool {
	c := x.managers.clients[service]
	if c == nil {
		return false
	}
	covered := map[int64]bool{}
	for _, f := range files {
		if f.Manager == service && f.ManagerRecordID == record {
			covered[f.ManagerFileID] = true
		}
	}
	if service == "radarr" {
		movies, e := c.RadarrMovies(ctx)
		if e != nil {
			return false
		}
		for _, m := range movies {
			if m.ID == record {
				return m.MovieFile != nil && covered[m.MovieFile.ID]
			}
		}
		return false
	}
	filesNow, e := c.SonarrFiles(ctx, record)
	if e != nil {
		return false
	}
	if season < 0 {
		for _, f := range filesNow {
			if !covered[f.ID] {
				return false
			}
		}
		return len(filesNow) > 0
	}
	eps, e := c.SonarrEpisodes(ctx, record)
	if e != nil {
		return false
	}
	known := map[int64]bool{}
	found := false
	for _, ep := range eps {
		if ep.EpisodeFileID > 0 {
			known[ep.EpisodeFileID] = true
		}
		if ep.SeasonNumber == season && ep.EpisodeFileID > 0 {
			found = true
			if !covered[ep.EpisodeFileID] {
				return false
			}
		}
	}
	for _, f := range filesNow {
		if !known[f.ID] {
			return false
		}
	}
	return found
}
func (x *liveRemoval) recordEmpty(ctx context.Context, service string, record int64) bool {
	c := x.managers.clients[service]
	if service == "sonarr" {
		files, e := c.SonarrFiles(ctx, record)
		return e == nil && len(files) == 0
	}
	movies, e := c.RadarrMovies(ctx)
	if e != nil {
		return false
	}
	for _, m := range movies {
		if m.ID == record {
			return m.MovieFile == nil || m.MovieFile.ID == 0
		}
	}
	return false
}
func (x *liveRemoval) recordGone(ctx context.Context, service string, record int64) bool {
	c := x.managers.clients[service]
	if service == "sonarr" {
		series, e := c.SonarrSeries(ctx)
		if e != nil {
			return false
		}
		for _, s := range series {
			if s.ID == record {
				return false
			}
		}
		return true
	}
	movies, e := c.RadarrMovies(ctx)
	if e != nil {
		return false
	}
	for _, m := range movies {
		if m.ID == record {
			return false
		}
	}
	return true
}
