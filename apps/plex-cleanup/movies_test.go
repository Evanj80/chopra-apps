package main

import (
	"chopra/plex-cleanup/internal/plex"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

type movieTransport struct {
	t     *testing.T
	calls int
}

func (m *movieTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	m.calls++
	if r.URL.Query().Get("type") != "" {
		m.t.Fatal("movie browsing fetched TV seasons or episodes")
	}
	var body string
	switch r.URL.Path {
	case "/library/sections/1/all":
		body = `<Video type="movie" ratingKey="10" title="Film"/>`
	case "/library/sections/2/all":
		body = `<Directory type="show" ratingKey="20" title="Series"/>`
	default:
		m.t.Fatal("unexpected request outside member scope")
	}
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`<MediaContainer totalSize="1">` + body + "</MediaContainer>"))}, nil
}
func TestMoviesSkipEpisodesAndExcludeUnauthorizedLibraries(t *testing.T) {
	tr := &movieTransport{t: t}
	c, err := plex.New("https://plex.example", "test", []string{"1", "2", "3"}, &http.Client{Transport: tr})
	if err != nil {
		t.Fatal(err)
	}
	items, err := c.Movies(context.Background(), []string{"1", "2"})
	if err != nil || len(items) != 1 || items[0].Key != "10" || tr.calls != 2 {
		t.Fatalf("movie page: %v %v, %d requests", items, err, tr.calls)
	}
}
