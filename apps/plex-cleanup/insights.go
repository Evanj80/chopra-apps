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
	client                   *plex.Client
	mu                       sync.Mutex
	until                    time.Time
	plays                    []plex.Play
	names, imports, requests map[string]string
}

func ext(kind string, id int64) string { return kind + strconv.FormatInt(id, 10) }
func requests(ctx context.Context, c *mgr.ManagerClient) map[string]string {
	out := map[string]string{}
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
			if first[key] != 0 && first[key] < r.ID {
				continue
			}
			first[key] = r.ID
			delete(out, key)
			for _, name := range []string{r.RequestedBy.DisplayName, r.RequestedBy.PlexUsername, r.RequestedBy.Username} {
				if name != "" && !strings.Contains(name, "@") {
					out[key] = name
					break
				}
			}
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
func (l *libraryInsights) apply(parent context.Context, m *managerPreview, items []plex.Item, out []Item) {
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
	index := map[string]int{}
	viewers := map[int]map[string]bool{}
	for i, v := range items {
		index[v.Key] = i
		if l.plays != nil {
			out[i].Plays = new(int)
			out[i].ViewerCount = new(int)
		}
		for _, g := range v.External {
			k := v.Type + ":" + g
			if name := l.requests[k]; name != "" {
				out[i].Requester = name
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
}
