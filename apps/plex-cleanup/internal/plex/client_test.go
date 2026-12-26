package plex

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCatalogAndArtwork(t *testing.T) {
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("X-Plex-Token") != "secret" {
			t.Error("missing server token")
		}
		if strings.Contains(r.URL.String(), "secret") {
			t.Error("token in URL")
		}
		switch r.URL.Path {
		case "/library/sections/1/all":
			switch r.URL.Query().Get("type") {
			case "":
				fmt.Fprint(w, `<MediaContainer totalSize="2" offset="0"><Video ratingKey="10" type="movie" title="Film" year="2024" thumb="/library/metadata/10/thumb/123" art="/library/metadata/10/art/124"><Genre tag="Drama"/></Video><Directory ratingKey="20" type="show" title="Series"/></MediaContainer>`)
			case "3":
				fmt.Fprint(w, `<MediaContainer totalSize="1" offset="0"><Directory ratingKey="21" type="season" parentRatingKey="20" title="Season 1"/></MediaContainer>`)
			case "4":
				fmt.Fprint(w, `<MediaContainer totalSize="1" offset="0"><Video ratingKey="22" type="episode" parentRatingKey="21" grandparentRatingKey="20" title="Episode"/></MediaContainer>`)
			default:
				t.Error("unexpected type")
			}

		case "/library/metadata/10/thumb/123":
			w.Header().Set("Content-Type", "image/png")
			w.Write([]byte{137, 80, 78, 71, 13, 10, 26, 10})
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	c, err := New(server.URL, "secret", []string{"1"}, server.Client())
	if err != nil {
		t.Fatal(err)
	}
	items, err := c.Catalog(context.Background(), []string{"1", "2"})
	if err != nil || len(items) != 4 {
		t.Fatalf("%+v %v", items, err)
	}
	var episode Item
	for _, i := range items {
		if i.Key == "22" {
			episode = i
		}
	}
	if episode.ParentKey != "21" || episode.SeriesKey != "20" || episode.Library != "1" {
		t.Fatalf("%+v", episode)
	}
	body, typ, err := c.Artwork(context.Background(), []string{"1"}, "10", "poster")
	if err != nil || typ != "image/png" {
		t.Fatalf("%s %v", typ, err)
	}
	io.Copy(io.Discard, body)
	body.Close()
	before := calls
	for _, test := range []struct {
		sections  []string
		key, kind string
	}{
		{[]string{"2"}, "10", "poster"}, {[]string{"1"}, "999", "poster"}, {[]string{"1"}, "10", "../foo"}, {[]string{"1"}, "/etc/passwd", "poster"},
	} {
		if _, _, err = c.Artwork(context.Background(), test.sections, test.key, test.kind); !errors.Is(err, ErrScope) {
			t.Fatal(err)
		}
	}
	if calls != before {
		t.Fatal("unauthorized artwork reached upstream")
	}
}

func TestUnsafeArtworkAndRedirect(t *testing.T) {
	var targetCalls int
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { targetCalls++ }))
	defer target.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/library/sections/") {
			fmt.Fprint(w, `<MediaContainer totalSize="1"><Video ratingKey="10" type="movie" thumb="/library/metadata/10/thumb/123" art="/library/metadata/99/art/123"/></MediaContainer>`)
			return
		}
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer server.Close()
	c, _ := New(server.URL, "secret", []string{"1"}, nil)
	items, err := c.Catalog(context.Background(), []string{"1"})
	if err != nil || items[0].HasBackdrop {
		t.Fatal(items, err)
	}
	if _, _, err = c.Artwork(context.Background(), []string{"1"}, "10", "poster"); err == nil {
		t.Fatal("redirect accepted")
	}
	if targetCalls != 0 {
		t.Fatal("redirect followed")
	}
}

func TestCatalogRejectsWrongScopeAndBadHierarchy(t *testing.T) {
	for _, xml := range []string{
		`<MediaContainer totalSize="1"><Video ratingKey="10" type="movie" librarySectionID="2"/></MediaContainer>`,
		`<MediaContainer totalSize="2"><Video ratingKey="10" type="movie"/><Video ratingKey="10" type="movie"/></MediaContainer>`,
		`<MediaContainer totalSize="2"><Video ratingKey="10" type="movie"/></MediaContainer>`,
		`<Other/>`,
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, xml) }))
		c, _ := New(server.URL, "secret", []string{"1"}, nil)
		if _, err := c.Catalog(context.Background(), []string{"1"}); err == nil {
			t.Errorf("accepted %s", xml)
		}
		server.Close()
	}
}

func TestConfigAndImagePath(t *testing.T) {
	for _, base := range []string{"https://user:pass@example.org", "file:///tmp", "https://example.org/path", "https://example.org?x=1"} {
		if _, err := New(base, "secret", []string{"1"}, nil); err == nil {
			t.Error("accepted", base)
		}
	}
	for _, path := range []string{"/library/metadata/10/thumb/123?x=1", "//evil/", "/library/metadata/99/thumb/123", "/library/metadata/10/thumb/../123"} {
		if imagePath(path, "10", "thumb") != "" {
			t.Error("accepted", path)
		}
	}
}

func TestPaginationAndChangingTotals(t *testing.T) {
	for _, changing := range []bool{false, true} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := r.URL.Query().Get("X-Plex-Container-Start")
			if start == "0" {
				fmt.Fprint(w, `<MediaContainer totalSize="101" offset="0">`)
				for i := 1; i <= 100; i++ {
					fmt.Fprintf(w, `<Video ratingKey="%d" type="movie" title="Film"/>`, i)
				}
				fmt.Fprint(w, `</MediaContainer>`)
			} else if start == "100" {
				total := 101
				if changing {
					total = 102
				}
				fmt.Fprintf(w, `<MediaContainer totalSize="%d" offset="100"><Video ratingKey="101" type="movie"/></MediaContainer>`, total)
			} else {
				t.Error("unexpected offset", start)
				http.Error(w, "bad", 400)
			}
		}))
		c, _ := New(server.URL, "secret", []string{"1"}, server.Client())
		items, err := c.Catalog(context.Background(), []string{"1"})
		if changing && err == nil {
			t.Error("accepted changing total")
		}
		if !changing && (err != nil || len(items) != 101) {
			t.Errorf("got %d, %v", len(items), err)
		}
		server.Close()
	}
}

func TestMediaMetadataAndSharedParts(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Query().Get("type") {
		case "":
			fmt.Fprint(w, `<MediaContainer totalSize="2"><Video ratingKey="10" type="movie" title="Film" addedAt="1700000000"><Media videoResolution="4k" videoCodec="hevc" audioCodec="aac" bitrate="20000"><Part id="100" file="/private/film.mkv" size="1000"><Stream streamType="2" codec="aac" language="English"/><Stream streamType="1" codec="hevc"/></Part></Media><Media videoResolution="1080" videoCodec="h264"><Part id="101" file="/private/film-hd.mkv" size="500"/></Media></Video><Directory ratingKey="20" type="show" title="Series"/></MediaContainer>`)
		case "3":
			fmt.Fprint(w, `<MediaContainer totalSize="1"><Directory ratingKey="21" type="season" parentRatingKey="20"/></MediaContainer>`)
		case "4":
			fmt.Fprint(w, `<MediaContainer totalSize="2"><Video ratingKey="22" type="episode" parentRatingKey="21" grandparentRatingKey="20"><Media><Part id="200" file="/private/shared.mkv" size="800"/></Media></Video><Video ratingKey="23" type="episode" parentRatingKey="21" grandparentRatingKey="20"><Media><Part id="201" file="/private/shared.mkv" size="800"/></Media></Video></MediaContainer>`)
		}
	}))
	defer server.Close()
	c, _ := New(server.URL, "secret", []string{"1"}, server.Client())
	items, err := c.Catalog(context.Background(), []string{"1"})
	if err != nil {
		t.Fatal(err)
	}
	byKey := map[string]Item{}
	for _, item := range items {
		byKey[item.Key] = item
	}
	movie := byKey["10"]
	if movie.Bytes != 1500 || movie.Files != 2 || len(movie.MediaVersions) != 2 || movie.AddedAt == "" || len(movie.Languages) != 1 || movie.Languages[0] != "English" {
		t.Fatalf("movie metadata: %+v", movie)
	}
	for _, key := range []string{"20", "21"} {
		if byKey[key].Bytes != 800 || byKey[key].Files != 1 {
			t.Fatalf("shared part counted twice: %+v", byKey[key])
		}
	}
}
