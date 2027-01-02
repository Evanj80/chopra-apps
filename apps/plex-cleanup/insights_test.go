package main

import (
	mgr "chopra/plex-cleanup/internal/catalog"
	"chopra/plex-cleanup/internal/plex"
	"chopra/plex-cleanup/internal/plexauth"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type insightTransport map[string]string

func (m insightTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	s, ok := m[r.URL.Path]
	if !ok || r.Method != "GET" {
		return nil, io.ErrUnexpectedEOF
	}
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(s))}, nil
}
func TestMemberLibraryInsights(t *testing.T) {
	h := &http.Client{Transport: insightTransport{
		"/status/sessions/history/all": `<MediaContainer totalSize="4"><Video ratingKey="2" viewedAt="100" accountID="1"/><Video ratingKey="3" viewedAt="101" accountID="1"/><Video ratingKey="3" viewedAt="102" accountID="2"/><Video ratingKey="999" viewedAt="103" accountID="3"/></MediaContainer>`,
		"/accounts":                    `<MediaContainer><Account id="1" name="1" title="A"/><Account id="2" name="2" username="B"/><Account id="3" name="C"/></MediaContainer>`,
		"/api/v1/request":              `{"pageInfo":{"pages":1,"pageSize":100,"results":2,"page":1},"results":[{"id":9,"type":"tv","media":{"tmdbId":4},"requestedBy":{"displayName":"Latest"}},{"id":5,"type":"tv","media":{"tmdbId":4},"requestedBy":{"displayName":"First","plexId":123}}]}`,
		"/api/v3/history":              `{"page":1,"totalRecords":2,"records":[{"id":2,"seriesId":12,"eventType":"downloadFolderImported","date":"2025-02-01T00:00:00Z"},{"id":1,"seriesId":12,"eventType":"downloadFolderImported","date":"2023-01-01T00:00:00Z"}]}`,
		"/api/v3/series":               `[{"id":12,"tvdbId":42}]`,
	}}
	c, e := plex.New("https://plex.example", "test", []string{"1"}, h)
	if e != nil {
		t.Fatal(e)
	}
	l := libraryInsights{client: c}
	m := &managerPreview{clients: map[string]*mgr.ManagerClient{}}
	for _, service := range []string{"sonarr", "overseerr"} {
		m.clients[service], e = mgr.NewManagerClient(service, "https://manager.example", "test", h)
		if e != nil {
			t.Fatal(e)
		}
	}
	items := []plex.Item{{Key: "1", Type: "show", External: []string{"tvdb://42", "tmdb://4"}}, {Key: "2", SeriesKey: "1"}, {Key: "3", SeriesKey: "1"}, {Key: "4", Type: "movie", External: []string{"tmdb://4"}}}
	out := make([]Item, len(items))
	unique := l.apply(context.Background(), m, items, out, "123")
	if l.requests["show:tmdb://4"].original != "123" {
		t.Fatal("wrong original requester")
	}
	v := out[0]
	if unique == nil || *unique != 2 || v.RequestCount != 2 || len(v.MyRequests) != 1 || v.Plays == nil || *v.Plays != 3 || *v.ViewerCount != 2 || strings.Join(v.Viewers, ",") != "A,B" || v.Requester != "First" || v.ImportedAt != "2023-01-01T00:00:00Z" || *out[3].Plays != 0 || out[3].Requester != "" {
		t.Fatalf("%+v", v)
	}
	subset := make([]Item, 1)
	l.apply(context.Background(), m, items[3:], subset, "456")
	if *subset[0].Plays != 0 || len(subset[0].Viewers) > 0 {
		t.Fatal("member scope leak")
	}
}
func TestUnavailableHistoryIsUnknown(t *testing.T) {
	l := libraryInsights{until: time.Now().Add(time.Minute)}
	out := make([]Item, 1)
	l.apply(context.Background(), nil, []plex.Item{{Key: "1"}}, out, "123")
	if out[0].Plays != nil || out[0].ViewerCount != nil {
		t.Fatal("unknown reported as zero")
	}
}

func TestEstimateOnlyUsesMatchingSession(t *testing.T) {
	now := time.Now()
	u := plexauth.Identity{ID: "7", ServerToken: "test", Sections: []string{"1"}}
	rows := []plex.Item{{Key: "10", Library: "1", Type: "movie", Title: "Example", Files: 1, Bytes: 500}}
	c := catalogCache{token: u.ServerToken, sections: u.Sections, expires: now.Add(time.Hour), previewUntil: now.Add(time.Minute), previewItems: previewSnapshot(rows)}
	p := production{cache: map[string]catalogCache{"session": c}}
	estimate := func(at time.Time) (*removalPreview, error) {
		return p.estimateRemoval(context.Background(), u, "session", []string{"10"}, "files", at)
	}
	v, err := estimate(now)
	if err != nil || v.Bytes != 500 {
		t.Fatal(err)
	}
	if _, err = estimate(now.Add(2 * time.Minute)); err == nil {
		t.Fatal("expired snapshot used")
	}
	u.Sections = []string{"2"}
	if _, err = estimate(now); err == nil {
		t.Fatal("changed scope accepted")
	}
	u.Sections = c.sections
	u.ServerToken = "different"
	if _, err = estimate(now); err == nil {
		t.Fatal("changed token accepted")
	}
}
