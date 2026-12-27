package main

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"time"
)

type User struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Owner    bool   `json:"owner"`
	Approved bool   `json:"approved"`
	Eligible bool   `json:"eligible"`
}
type Person struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}
type Version struct {
	ID         string `json:"id"`
	Label      string `json:"label"`
	Bytes      int64  `json:"bytes"`
	Resolution string `json:"resolution"`
}
type MediaVersion struct {
	Resolution string   `json:"resolution,omitempty"`
	Codec      string   `json:"codec,omitempty"`
	Bitrate    int      `json:"bitrate,omitempty"`
	Bytes      int64    `json:"bytes,omitempty"`
	Audio      []string `json:"audio,omitempty"`
	Languages  []string `json:"languages,omitempty"`
	Parts      int      `json:"parts,omitempty"`
}
type Item struct {
	MyPlays       int            `json:"myPlays,omitempty"`
	MyLast        string         `json:"myLast,omitempty"`
	RequestCount  int            `json:"requestCount,omitempty"`
	MyRequests    []string       `json:"myRequests,omitempty"`
	Plays         *int           `json:"plays,omitempty"`
	ViewerCount   *int           `json:"viewerCount,omitempty"`
	Viewers       []string       `json:"viewers,omitempty"`
	ImportedAt    string         `json:"importedAt,omitempty"`
	LastPlayed    string         `json:"lastPlayed,omitempty"`
	MediaVersions []MediaVersion `json:"mediaVersions,omitempty"`
	ID            string         `json:"id"`
	Title         string         `json:"title"`
	Year          int            `json:"year"`
	Type          string         `json:"type"`
	ParentID      string         `json:"parentId,omitempty"`
	Summary       string         `json:"summary"`
	Genres        []string       `json:"genres"`
	Bytes         int64          `json:"bytes"`
	Files         int            `json:"files"`
	Stars         []Person       `json:"stars"`
	KeepBy        []Person       `json:"keepBy"`
	Resolution    string         `json:"resolution,omitempty"`
	Codec         string         `json:"codec,omitempty"`
	Bitrate       int            `json:"bitrate,omitempty"`
	Monitoring    bool           `json:"monitoring"`
	Managed       bool           `json:"managed"`
	Blocked       string         `json:"blocked,omitempty"`
	Versions      []Version      `json:"versions,omitempty"`
	Completed     *bool          `json:"completed,omitempty"`
	Runtime       int            `json:"runtime,omitempty"`
	ImdbRating    float64        `json:"imdbRating,omitempty"`
	TmdbRating    float64        `json:"tmdbRating,omitempty"`
	Audio         []string       `json:"audio,omitempty"`
	Languages     []string       `json:"languages,omitempty"`
	AddedAt       string         `json:"addedAt,omitempty"`
	Requester     string         `json:"requester,omitempty"`
	PlexURL       string         `json:"plexUrl,omitempty"`
	OverseerrURL  string         `json:"overseerrUrl,omitempty"`
	Poster        string         `json:"poster,omitempty"`
	Backdrop      string         `json:"backdrop,omitempty"`
}
type Record struct {
	ManagerRemoved bool `json:"managerRemoved"`
	Item
	Targets []string `json:"targets"`
	Removed bool     `json:"removed"`
}
type File struct {
	Library             string  `json:"-"`
	ManagerPath         string  `json:"-"`
	FilesystemIdentity  string  `json:"-"`
	OverseerrRequestIDs []int64 `json:"-"`
	Manager             string  `json:"-"`
	ManagerRecordID     int64   `json:"-"`
	ManagerFileID       int64   `json:"-"`
	ID                  string
	Bytes               int64
	Parent              string
	Managed             bool
	Identity            string
	Playing             bool
	Importing           bool
	Safe                bool
	Hardlink            bool
	LinkUnknown         bool
	Removed             bool
	PlexVisible         bool
	Monitoring          bool
	Failure             string
}
type Preview struct {
	ID          string    `json:"id"`
	Items       []Item    `json:"items"`
	Files       int       `json:"files"`
	Bytes       int64     `json:"bytes"`
	Warnings    []string  `json:"warnings"`
	Required    string    `json:"required"`
	Large       bool      `json:"large"`
	ExpiresAt   time.Time `json:"expiresAt"`
	Remaining   int       `json:"remaining"`
	ResetAt     time.Time `json:"resetAt"`
	Actor       string    `json:"actor"`
	Mode        string    `json:"mode"`
	Targets     []string  `json:"targets"`
	Ids         []string  `json:"ids"`
	Fingerprint string    `json:"fingerprint"`
	JobID       string    `json:"jobId,omitempty"`
}
type Result struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}
type Job struct {
	ID          string    `json:"id"`
	Actor       string    `json:"actor"`
	Items       []Item    `json:"items"`
	Files       int       `json:"files"`
	Bytes       int64     `json:"bytes"`
	Status      string    `json:"status"`
	Deadline    time.Time `json:"deadline"`
	Results     []Result  `json:"results,omitempty"`
	UserID      string    `json:"userId"`
	IDs         []string  `json:"ids"`
	Targets     []string  `json:"targets"`
	Mode        string    `json:"mode"`
	Fingerprint string    `json:"fingerprint"`
	ExecutedAt  time.Time `json:"executedAt"`
	Series      bool      `json:"series"`
}
type State struct {
	Users    map[string]User
	Records  map[string]*Record
	Files    map[string]*File
	Stars    map[string]map[string]bool
	Previews map[string]*Preview
	Jobs     map[string]*Job
	Requests map[string]bool
	Reviews  map[string]bool
	Frozen   bool
}

func uid() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}
func fixture() *State {
	s := &State{Users: map[string]User{}, Records: map[string]*Record{}, Files: map[string]*File{}, Stars: map[string]map[string]bool{}, Previews: map[string]*Preview{}, Jobs: map[string]*Job{}, Requests: map[string]bool{}, Reviews: map[string]bool{}}
	for _, u := range []User{{"morgan", "Morgan", true, true, true}, {"riley", "Riley", false, true, true}, {"casey", "Casey", false, true, true}, {"taylor", "Taylor", false, false, true}, {"guest", "Guest", false, false, false}} {
		s.Users[u.ID] = u
	}
	const gb int64 = 1000000000
	add := func(id, title, typ, parent string, year int, genres []string, sz int64, managed bool) *Record {
		r := &Record{Item: Item{ID: id, Title: title, Year: year, Type: typ, ParentID: parent, Summary: "A synthetic library entry for exploring the Purge experience.", Genres: genres, Stars: []Person{}, Resolution: "4K", Codec: "HEVC", Bitrate: 24000, Monitoring: true, Managed: managed, Runtime: 120, ImdbRating: 8.2, TmdbRating: 8.0, Audio: []string{"Dolby Atmos"}, Languages: []string{"English"}, AddedAt: "2026-09-12T12:00:00Z"}}
		if sz > 0 {
			fid := "file-" + id
			r.Targets = []string{fid}
			r.Bytes = sz * gb
			r.Files = 1
			s.Files[fid] = &File{ID: fid, Bytes: sz * gb, Parent: id, Managed: managed, Identity: "fixture-" + fid, Safe: true, PlexVisible: true, Monitoring: true}
		}
		s.Records[id] = r
		return r
	}
	add("m1", "Arrival", "movie", "", 2016, []string{"Science Fiction", "Drama"}, 28, true)
	r := add("m2", "Blade Runner 2049", "movie", "", 2017, []string{"Science Fiction", "Thriller"}, 42, true)
	f := &File{ID: "file-m2-hd", Bytes: 12000000000, Parent: "m2", Managed: true, Identity: "fixture-m2-hd", Safe: true, PlexVisible: true, Monitoring: true}
	s.Files[f.ID] = f
	r.Targets = append(r.Targets, f.ID)
	r.Bytes += f.Bytes
	r.Files = 2
	r.Versions = []Version{{"file-m2", "4K theatrical", 42000000000, "4K"}, {"file-m2-hd", "1080p theatrical", 12000000000, "1080p"}}
	add("m3", "Dune", "movie", "", 2021, []string{"Adventure", "Science Fiction"}, 39, true)
	add("m4", "Everything Everywhere All at Once", "movie", "", 2022, []string{"Adventure", "Comedy"}, 23, true)
	add("m5", "Interstellar", "movie", "", 2014, []string{"Science Fiction", "Drama"}, 47, true)
	add("m6", "Moon", "movie", "", 2009, []string{"Drama", "Science Fiction"}, 14, false).Blocked = "No verified manager match"
	add("m7", "The Grand Budapest Hotel", "movie", "", 2014, []string{"Comedy", "Adventure"}, 17, true)
	add("m8", "The Matrix", "movie", "", 1999, []string{"Action", "Science Fiction"}, 31, true)
	s.Files["file-m8"].Hardlink = true
	for _, ser := range []struct {
		id, title string
		year      int
		count     int
		complete  bool
	}{{"s1", "Severance", 2022, 4, false}, {"s2", "The Expanse", 2015, 6, true}, {"s3", "Planet Earth", 2006, 3, true}} {
		sr := add(ser.id, ser.title, "series", "", ser.year, []string{"Drama"}, 0, true)
		c := ser.complete
		sr.Completed = &c
		season := add(ser.id+"-s1", "Season 1", "season", ser.id, ser.year, []string{"Drama"}, 0, true)
		season.Completed = &c
		for i := 1; i <= ser.count; i++ {
			id := fmt.Sprintf("%s-e%d", ser.id, i)
			ep := add(id, fmt.Sprintf("Episode %d", i), "episode", season.ID, ser.year, []string{"Drama"}, int64(4+i), true)
			season.Targets = append(season.Targets, ep.Targets...)
			season.Bytes += ep.Bytes
			season.Files++
			sr.Targets = append(sr.Targets, ep.Targets...)
			sr.Bytes += ep.Bytes
			sr.Files++
		}
	}
	s.Stars["m5"] = map[string]bool{"riley": true}
	s.Stars["s2-e2"] = map[string]bool{"casey": true}
	return s
}
