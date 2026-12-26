package catalog

import (
	"errors"
	"testing"
)

func fixture() (Mapping, File, File) {
	m := Mapping{Library: "movies", Service: "radarr", PlexRoot: "/plex/movies", ManagerRoot: "/manager/movies", Allowed: true}
	p := File{Library: "movies", Kind: "movie", Path: "/plex/movies/Example/film.mkv", ExternalIDs: map[string]string{"tmdb": "123"}, Size: 100}
	r := File{Library: "movies", Service: "radarr", Kind: "movie", Path: "/manager/movies/Example/film.mkv", ExternalIDs: map[string]string{"tmdb": "123"}, Size: 100, RecordID: 4, FileID: 9, LinkCount: 1}
	return m, p, r
}

func TestResolve(t *testing.T) {
	m, p, r := fixture()
	got, err := Resolve(m, p, []File{r})
	if err != nil || got.RecordID != 4 || got.FileID != 9 || got.RelativePath != "Example/film.mkv" {
		t.Fatalf("unexpected match: %+v, %v", got, err)
	}
}

func TestRejectUnsafeEvidence(t *testing.T) {
	tests := []struct {
		name   string
		change func(*Mapping, *File, *File)
		want   error
	}{
		{"scope", func(m *Mapping, p, r *File) { m.Allowed = false }, ErrScope},
		{"traversal", func(m *Mapping, p, r *File) { p.Path = "/plex/movies/Example/../film.mkv" }, ErrPath},
		{"prefix collision", func(m *Mapping, p, r *File) { p.Path = "/plex/movies-other/film.mkv" }, ErrPath},
		{"other library", func(m *Mapping, p, r *File) { r.Library = "other" }, ErrUnmatched},
		{"different version", func(m *Mapping, p, r *File) { r.Path = "/manager/movies/Example/other.mkv" }, ErrUnmatched},
		{"missing external id", func(m *Mapping, p, r *File) { r.ExternalIDs = nil }, ErrIdentity},
		{"conflicting external id", func(m *Mapping, p, r *File) { r.ExternalIDs = map[string]string{"tmdb": "456"} }, ErrIdentity},
		{"size", func(m *Mapping, p, r *File) { r.Size++ }, ErrEvidence},
		{"file id", func(m *Mapping, p, r *File) { r.FileID = 0 }, ErrEvidence},
		{"unknown links", func(m *Mapping, p, r *File) { r.LinkCount = 0 }, ErrEvidence},
		{"unsafe hardlink", func(m *Mapping, p, r *File) { r.LinkCount = 2 }, ErrEvidence},
		{"identity mismatch", func(m *Mapping, p, r *File) { p.Identity = "a"; r.Identity = "b" }, ErrEvidence},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			m, p, r := fixture()
			test.change(&m, &p, &r)
			_, err := Resolve(m, p, []File{r})
			if !errors.Is(err, test.want) {
				t.Fatalf("got %v, want %v", err, test.want)
			}
		})
	}
}

func TestDuplicatesAndHardlinks(t *testing.T) {
	m, p, r := fixture()
	duplicate := r
	duplicate.FileID++
	if _, err := Resolve(m, p, []File{r, duplicate}); !errors.Is(err, ErrAmbiguous) {
		t.Fatal(err)
	}
	duplicate.Path = "/manager/movies/other.mkv"
	duplicate.FileID = r.FileID
	if _, err := Resolve(m, p, []File{r, duplicate}); !errors.Is(err, ErrAmbiguous) {
		t.Fatal(err)
	}
	r.LinkCount, r.SafeOtherLinks = 2, true
	got, err := Resolve(m, p, []File{r})
	if err != nil || !got.Hardlinked {
		t.Fatalf("%+v, %v", got, err)
	}
}

func TestSharedEpisodeScope(t *testing.T) {
	m, p, r := fixture()
	m.Service = "sonarr"
	p.Kind, r.Kind, r.Service = "episode", "episode", "sonarr"
	p.Episodes, r.Episodes = []string{"1", "2"}, []string{"2", "1"}
	if _, err := Resolve(m, p, []File{r}); err != nil {
		t.Fatal(err)
	}
	r.Episodes = []string{"1"}
	if _, err := Resolve(m, p, []File{r}); !errors.Is(err, ErrEvidence) {
		t.Fatal(err)
	}
	p.Episodes, r.Episodes = nil, nil
	if _, err := Resolve(m, p, []File{r}); !errors.Is(err, ErrEvidence) {
		t.Fatal(err)
	}
}
