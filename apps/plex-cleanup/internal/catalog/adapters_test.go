package catalog

import (
	"errors"
	"strings"
	"testing"
)

func TestPlexLibrary(t *testing.T) {
	xml := `<MediaContainer totalSize="2" offset="0"><Video ratingKey="10" type="movie" guid="plex://movie/example"><Guid id="tmdb://123?lang=en"/><Guid id="imdb://tt0123456"/><Media><Part file="/plex/movies/Example/film.mkv" size="100"/></Media></Video></MediaContainer>`
	page, err := ParsePlexLibrary(strings.NewReader(xml))
	if err != nil || page.Total != 2 || len(page.Videos) != 1 {
		t.Fatalf("%+v, %v", page, err)
	}
	ids, err := page.Videos[0].ExternalIDs(false)
	if err != nil || ids["tmdb"] != "123" || ids["imdb"] != "tt0123456" {
		t.Fatalf("%v, %v", ids, err)
	}
	if page.Videos[0].Media[0].Parts[0].Size != 100 {
		t.Fatal("missing part")
	}
	if _, err := page.Videos[0].ExternalIDs(true); !errors.Is(err, ErrIdentity) {
		t.Fatal(err)
	}
	page.Videos[0].GUIDs = append(page.Videos[0].GUIDs, struct {
		ID string `xml:"id,attr"`
	}{"tmdb://456"})
	if _, err := page.Videos[0].ExternalIDs(false); !errors.Is(err, ErrIdentity) {
		t.Fatal(err)
	}
	if _, err := ParsePlexLibrary(strings.NewReader("<wrong/>")); err == nil {
		t.Fatal("accepted wrong root")
	}
}

func TestPlaybackPrivacyAndUnknownState(t *testing.T) {
	xml := `<MediaContainer><Video ratingKey="12" grandparentRatingKey="9"><User title="Private"/><Player state="playing"/></Video><Video ratingKey="13"><Player state="paused"/></Video></MediaContainer>`
	active, err := ParseActivePlayback(strings.NewReader(xml))
	if err != nil || len(active) != 1 || active[0].RatingKey != "12" || active[0].SeriesKey != "9" {
		t.Fatalf("%+v, %v", active, err)
	}
	if _, err := ParseActivePlayback(strings.NewReader(`<MediaContainer><Video ratingKey="12"><Player state="unknown"/></Video></MediaContainer>`)); !errors.Is(err, ErrEvidence) {
		t.Fatal(err)
	}
}

func TestManagerResponses(t *testing.T) {
	movies, err := ParseRadarrMovies(strings.NewReader(`[{"id":1,"tmdbId":123,"monitored":true,"movieFile":{"id":2,"movieId":1,"path":"/movies/film.mkv","size":100}}]`))
	if err != nil || len(movies) != 1 || movies[0].MovieFile == nil || movies[0].MovieFile.MovieID != 1 {
		t.Fatalf("%+v, %v", movies, err)
	}
	series, err := ParseSonarrSeries(strings.NewReader(`[{"id":3,"tvdbId":123}]`))
	if err != nil || series[0].TVDBID != 123 {
		t.Fatalf("%+v, %v", series, err)
	}
	files, err := ParseSonarrFiles(strings.NewReader(`[{"id":5,"seriesId":3,"size":100}]`))
	if err != nil || files[0].SeriesID != 3 {
		t.Fatalf("%+v, %v", files, err)
	}
	episodes, err := ParseSonarrEpisodes(strings.NewReader(`[{"id":6,"seriesId":3,"episodeFileId":5,"tvdbId":7}]`))
	if err != nil || episodes[0].EpisodeFileID != 5 {
		t.Fatalf("%+v, %v", episodes, err)
	}
	for _, invalid := range []string{"null", "{}", "[] []", "[", ""} {
		if _, err := ParseRadarrMovies(strings.NewReader(invalid)); err == nil {
			t.Fatalf("accepted %q", invalid)
		}
	}
}

func TestResponseLimit(t *testing.T) {
	if _, err := ParsePlexLibrary(strings.NewReader(strings.Repeat(" ", maxResponseBytes+1))); err == nil {
		t.Fatal("accepted oversized response")
	}
}
