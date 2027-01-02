package main

import (
	mgr "chopra/plex-cleanup/internal/catalog"
	"chopra/plex-cleanup/internal/plex"
	"context"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type libraryInsights struct {
	client         *plex.Client
	mu             sync.Mutex
	until          time.Time
	plays          []plex.Play
	names, imports map[string]string
	requests       map[string]requestStats
}

func ext(kind string, id int64) string { return kind + strconv.FormatInt(id, 10) }

type requestStats struct {
	original string
	first    string
	count    int
	byMember map[string][]string
}

func requests(ctx context.Context, c *mgr.ManagerClient) map[string]requestStats {
	out := map[string]requestStats{}
	first := map[string]int64{}
	seen := map[int64]bool{}
	for page := 0; page < 500; page++ {
		b, e := c.OverseerrRequests(ctx, page, 100)
		if e != nil {
			return nil
		}
		for _, r := range b.Results {
			if seen[r.ID] {
				return nil
			}
			seen[r.ID] = true
			if r.Status == 3 {
				continue
			}
			key := ext("movie:tmdb://", r.Media.TMDBID)
			if r.Type == "tv" {
				key = ext("show:tmdb://", r.Media.TMDBID)
			} else if r.Type != "movie" {
				continue
			}
			stats := out[key]
			stats.count++
			if stats.byMember == nil {
				stats.byMember = map[string][]string{}
			}
			if r.RequestedBy.PlexID > 0 {
				id := strconv.FormatInt(r.RequestedBy.PlexID, 10)
				stamp := ""
				if d, e := time.Parse(time.RFC3339, r.CreatedAt); e == nil {
					stamp = d.UTC().Format(time.RFC3339)
				}
				stats.byMember[id] = append(stats.byMember[id], stamp)
			}
			out[key] = stats
			if first[key] != 0 && first[key] < r.ID {
				continue
			}
			first[key] = r.ID
			stats.first = ""
			stats.original = ""
			if r.RequestedBy.PlexID > 0 {
				stats.original = strconv.FormatInt(r.RequestedBy.PlexID, 10)
			}
			for _, name := range []string{r.RequestedBy.PlexUsername, r.RequestedBy.DisplayName, r.RequestedBy.Username} {
				if name != "" && name != strconv.FormatInt(r.RequestedBy.PlexID, 10) && !strings.Contains(name, "@") {
					stats.first = name
					break
				}
			}
			out[key] = stats
		}
		if page+1 >= b.PageInfo.Pages {
			if len(seen) != b.PageInfo.Results {
				return nil
			}
			return out
		}
	}
	return nil
}
func imports(ctx context.Context, c *mgr.ManagerClient, service string) map[string]string {
	dates, e := c.FirstImports(ctx)
	if e != nil {
		return nil
	}
	out := map[string]string{}
	add := func(key string, id int64) {
		if d, ok := dates[id]; ok {
			v := d.UTC().Format(time.RFC3339)
			if out[key] == "" || v < out[key] {
				out[key] = v
			}
		}
	}
	if service == "radarr" {
		movies, e := c.RadarrMovies(ctx)
		if e != nil {
			return nil
		}
		for _, m := range movies {
			add(ext("movie:tmdb://", m.TMDBID), m.ID)
		}
	} else {
		shows, e := c.SonarrSeries(ctx)
		if e != nil {
			return nil
		}
		for _, s := range shows {
			add(ext("show:tvdb://", s.TVDBID), s.ID)
		}
	}
	return out
}
func (l *libraryInsights) apply(parent context.Context, m *managerPreview, items []plex.Item, out []Item, member string) *int {
	l.mu.Lock()
	defer l.mu.Unlock()
	if time.Now().After(l.until) {
		ctx, cancel := context.WithTimeout(parent, 12*time.Second)
		defer cancel()
		var wg sync.WaitGroup
		if l.client != nil {
			wg.Go(func() { l.plays, l.names, _ = l.client.History(ctx) })
		}
		var movies, shows map[string]string
		if m != nil {
			if c := m.clients["overseerr"]; c != nil {
				wg.Go(func() { l.requests = requests(ctx, c) })
			}
			if c := m.clients["radarr"]; c != nil {
				wg.Go(func() { movies = imports(ctx, c, "radarr") })
			}
			if c := m.clients["sonarr"]; c != nil {
				wg.Go(func() { shows = imports(ctx, c, "sonarr") })
			}
		}
		wg.Wait()
		l.imports = map[string]string{}
		for k, v := range movies {
			l.imports[k] = v
		}
		for k, v := range shows {
			l.imports[k] = v
		}
		l.until = time.Now().Add(5 * time.Minute)
	}
	accounts := map[string]bool{}
	index := map[string]int{}
	viewers := map[int]map[string]bool{}
	for i, v := range items {
		index[v.Key] = i
		out[i].MyPlays = v.ViewCount
		if v.LastViewed > 0 {
			out[i].MyLast = time.Unix(v.LastViewed, 0).UTC().Format(time.RFC3339)
		}
		if l.plays != nil {
			out[i].Plays = new(int)
			out[i].ViewerCount = new(int)
		}
		for _, g := range v.External {
			k := v.Type + ":" + g
			if stats, ok := l.requests[k]; ok {
				out[i].Requester = stats.first
				out[i].RequestCount = stats.count
				out[i].MyRequests = stats.byMember[member]
			}
			if d := l.imports[k]; d != "" {
				out[i].ImportedAt = d
			}
		}
	}
	for _, r := range l.plays {
		i, ok := index[r.Key]
		if !ok {
			continue
		}
		accounts[r.Account] = true
		for _, key := range []string{r.Key, items[i].ParentKey, items[i].SeriesKey} {
			j, ok := index[key]
			if !ok || key == "" {
				continue
			}
			v := &out[j]
			*v.Plays++
			stamp := time.Unix(r.At, 0).UTC().Format(time.RFC3339)
			if stamp > v.LastPlayed {
				v.LastPlayed = stamp
			}
			if viewers[j] == nil {
				viewers[j] = map[string]bool{}
			}
			if !viewers[j][r.Account] {
				viewers[j][r.Account] = true
				*v.ViewerCount++
				if name := l.names[r.Account]; name != "" {
					v.Viewers = append(v.Viewers, name)
				}
			}
		}
	}
	for i := range out {
		sort.Strings(out[i].Viewers)
	}
	if l.plays == nil {
		return nil
	}
	n := len(accounts)
	return &n
}
