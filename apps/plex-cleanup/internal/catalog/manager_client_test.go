package catalog

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestManagerClientReads(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.Header.Get("X-Api-Key") != "secret" || r.Header.Get("Accept") != "application/json" {
			t.Error("invalid request")
		}
		switch r.URL.Path {
		case "/api/v3/movie":
			fmt.Fprint(w, `[{"id":1,"tmdbId":123,"movieFile":{"id":2,"movieId":1,"path":"/movies/a.mkv","size":100}}]`)
		case "/api/v3/series":
			fmt.Fprint(w, `[{"id":3,"tvdbId":123}]`)
		case "/api/v3/episodefile":
			if r.URL.Query().Get("seriesId") != "3" {
				t.Error("series query")
			}
			fmt.Fprint(w, `[{"id":5,"seriesId":3,"path":"/tv/a.mkv","size":100}]`)
		case "/api/v3/episode":
			if r.URL.Query().Get("seriesId") != "3" {
				t.Error("series query")
			}
			fmt.Fprint(w, `[{"id":6,"seriesId":3,"episodeFileId":5,"tvdbId":7}]`)
		case "/api/v1/status":
			fmt.Fprint(w, `{"version":"1.0"}`)
		case "/api/v1/request":
			if r.URL.Query().Get("skip") != "10" || r.URL.Query().Get("take") != "10" || r.URL.Query().Get("filter") != "all" {
				t.Error("page query")
			}
			fmt.Fprint(w, `{"pageInfo":{"pages":2,"pageSize":10,"results":11,"page":2},"results":[{"id":9,"media":{"tmdbId":123}}]}`)
		default:
			t.Error("unexpected path", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	newClient := func(service string) *ManagerClient {
		c, e := NewManagerClient(service, srv.URL, "secret", srv.Client())
		if e != nil {
			t.Fatal(e)
		}
		return c
	}
	ctx := context.Background()
	radarr := newClient("radarr")
	if out, e := radarr.RadarrMovies(ctx); e != nil || len(out) != 1 || out[0].MovieFile.ID != 2 {
		t.Fatal(out, e)
	}
	if _, e := radarr.SonarrSeries(ctx); !errors.Is(e, ErrScope) {
		t.Fatal(e)
	}
	sonarr := newClient("sonarr")
	if out, e := sonarr.SonarrSeries(ctx); e != nil || len(out) != 1 {
		t.Fatal(out, e)
	}
	if out, e := sonarr.SonarrFiles(ctx, 3); e != nil || len(out) != 1 {
		t.Fatal(out, e)
	}
	if out, e := sonarr.SonarrEpisodes(ctx, 3); e != nil || len(out) != 1 {
		t.Fatal(out, e)
	}
	if _, e := sonarr.SonarrFiles(ctx, 0); !errors.Is(e, ErrScope) {
		t.Fatal(e)
	}
	overseerr := newClient("overseerr")
	if out, e := overseerr.OverseerrStatus(ctx); e != nil || out.Version != "1.0" {
		t.Fatal(out, e)
	}
	if out, e := overseerr.OverseerrRequests(ctx, 1, 10); e != nil || len(out.Results) != 1 {
		t.Fatal(out, e)
	}
	if _, e := overseerr.OverseerrRequests(ctx, -1, 10); !errors.Is(e, ErrScope) {
		t.Fatal(e)
	}
}

func TestManagerClientBlocksRedirectAndRedactsErrors(t *testing.T) {
	var calls atomic.Int64
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	defer target.Close()
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, http.StatusFound) }))
	defer source.Close()
	c, e := NewManagerClient("radarr", source.URL, "secret", source.Client())
	if e != nil {
		t.Fatal(e)
	}
	_, e = c.RadarrMovies(context.Background())
	if !errors.Is(e, ErrManagerUnavailable) || strings.Contains(e.Error(), "secret") || calls.Load() != 0 {
		t.Fatal(e, calls.Load())
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, e = c.RadarrMovies(ctx)
	if !errors.Is(e, ErrManagerUnavailable) {
		t.Fatal(e)
	}
}

func TestManagerClientRejectsInvalidConfigAndEvidence(t *testing.T) {
	for _, base := range []string{"file:///tmp/a", "http://user:pass@example.com", "https://example.com/path", "http://example.com?key=secret", "http://example.com/#fragment", "http:///missing"} {
		if _, e := NewManagerClient("radarr", base, "secret", nil); e == nil {
			t.Errorf("accepted %q", base)
		}
	}
	if _, e := NewManagerClient("other", "http://localhost", "secret", nil); e == nil {
		t.Fatal("service")
	}
	if _, e := NewManagerClient("radarr", "http://localhost", "secret\n", nil); e == nil {
		t.Fatal("key")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v3/episodefile" {
			fmt.Fprint(w, `[{"id":1,"seriesId":999}]`)
			return
		}
		fmt.Fprint(w, `null`)
	}))
	defer srv.Close()
	c, _ := NewManagerClient("sonarr", srv.URL, "secret", srv.Client())
	if _, e := c.SonarrFiles(context.Background(), 3); !errors.Is(e, ErrEvidence) {
		t.Fatal(e)
	}
	if _, e := c.SonarrSeries(context.Background()); !errors.Is(e, ErrManagerUnavailable) {
		t.Fatal(e)
	}
}
