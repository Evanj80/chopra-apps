// Package plex provides scoped, read-only Plex catalog access.
package plex

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/xml"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	ErrScope       = errors.New("Plex library or item is outside the authorized scope")
	ErrResponse    = errors.New("Plex returned an invalid response")
	ErrUnavailable = errors.New("Plex is unavailable")
)

const pageSize = 100
const maxPages = 500
const maxItems = 50000
const maxXML = 8 << 20
const maxImage = 6 << 20

// Bound aggregate work across all authenticated clients.
var catalogSlots = make(chan struct{}, 1)
var imageSlots = make(chan struct{}, 2)
var directTransport = func() *http.Transport {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.Proxy = nil
	return tr
}()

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
	PartSizes     map[string]int64 `json:"-"`
	ViewCount     int              `json:"-"`
	LastViewed    int64            `json:"-"`
	External      []string         `json:"-"`
	Bytes         int64            `json:"bytes,omitempty"`
	Files         int              `json:"files,omitempty"`
	Resolution    string           `json:"resolution,omitempty"`
	Codec         string           `json:"codec,omitempty"`
	Bitrate       int              `json:"bitrate,omitempty"`
	Audio         []string         `json:"audio,omitempty"`
	Languages     []string         `json:"languages,omitempty"`
	AddedAt       string           `json:"addedAt,omitempty"`
	MediaVersions []MediaVersion   `json:"mediaVersions,omitempty"`

	Key         string   `json:"key"`
	Library     string   `json:"library"`
	Type        string   `json:"type"`
	ParentKey   string   `json:"parentKey,omitempty"`
	SeriesKey   string   `json:"seriesKey,omitempty"`
	Title       string   `json:"title"`
	Year        int      `json:"year,omitempty"`
	Summary     string   `json:"summary,omitempty"`
	Genres      []string `json:"genres,omitempty"`
	Duration    int64    `json:"duration,omitempty"`
	Index       int      `json:"index,omitempty"`
	HasPoster   bool     `json:"hasPoster"`
	HasBackdrop bool     `json:"hasBackdrop"`
}

type imagePaths struct{ poster, backdrop string }
type Client struct {
	base    *url.URL
	token   string
	allowed map[string]bool
	http    *http.Client
	mu      sync.RWMutex
	images  map[string]map[string]imagePaths
}

// New accepts a server URL and server-side token. Redirects are always denied,
// including redirects to the same host, so credentials cannot be forwarded.
func New(baseURL, token string, libraries []string, client *http.Client) (*Client, error) {
	u, err := url.Parse(baseURL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") || strings.TrimSpace(token) == "" || strings.ContainsAny(token, "\r\n") {
		return nil, ErrScope
	}
	allowed := map[string]bool{}
	for _, id := range libraries {
		if !numeric(id) {
			return nil, ErrScope
		}
		allowed[id] = true
	}
	if len(allowed) == 0 {
		return nil, ErrScope
	}
	// Plex credentials must go directly to the configured server, never to
	// an environment-configured HTTP proxy.
	hc := http.Client{Timeout: 20 * time.Second, Transport: directTransport}
	if client != nil {
		hc = *client
		// Preserve test transports and custom certificate roots, while ensuring
		// standard transports cannot forward credentials through a proxy.
		if hc.Transport == nil {
			hc.Transport = directTransport
		} else if tr, ok := hc.Transport.(*http.Transport); ok {
			direct := tr.Clone()
			direct.Proxy = nil
			if direct.TLSClientConfig != nil {
				direct.TLSClientConfig.InsecureSkipVerify = false
			}
			hc.Transport = direct
		}
		if hc.Timeout <= 0 || hc.Timeout > 20*time.Second {
			hc.Timeout = 20 * time.Second
		}
	}
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Client{base: u, token: token, allowed: allowed, http: &hc, images: map[string]map[string]imagePaths{}}, nil
}
func numeric(s string) bool {
	if s == "" || len(s) > 20 || s[0] == '0' {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}
func (c *Client) scoped(sections []string) map[string]bool {
	result := map[string]bool{}
	for _, s := range sections {
		if c.allowed[s] {
			result[s] = true
		}
	}
	return result
}
func (c *Client) get(ctx context.Context, path string, query url.Values) (*http.Response, error) {
	u := *c.base
	u.Path = path
	u.RawPath = ""
	u.RawQuery = query.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, ErrUnavailable
	}
	req.Header.Set("X-Plex-Token", c.token)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, ErrUnavailable
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, ErrUnavailable
	}
	return resp, nil
}

type plexPart struct {
	ID      string `xml:"id,attr"`
	File    string `xml:"file,attr"`
	Size    int64  `xml:"size,attr"`
	Streams []struct {
		Type     int    `xml:"streamType,attr"`
		Codec    string `xml:"codec,attr"`
		Language string `xml:"language,attr"`
	} `xml:"Stream"`
}
type plexMedia struct {
	Resolution string     `xml:"videoResolution,attr"`
	Codec      string     `xml:"videoCodec,attr"`
	AudioCodec string     `xml:"audioCodec,attr"`
	Bitrate    int        `xml:"bitrate,attr"`
	Parts      []plexPart `xml:"Part"`
}
type plexEntry struct {
	ViewCount  int    `xml:"viewCount,attr"`
	LastViewed int64  `xml:"lastViewedAt,attr"`
	Account    string `xml:"accountID,attr"`
	HistoryKey string `xml:"historyKey,attr"`
	Viewed     int64  `xml:"viewedAt,attr"`
	GUID       string `xml:"guid,attr"`
	GUIDs      []struct {
		ID string `xml:"id,attr"`
	} `xml:"Guid"`
	AddedAt int64       `xml:"addedAt,attr"`
	Media   []plexMedia `xml:"Media"`

	Key      string `xml:"ratingKey,attr"`
	Type     string `xml:"type,attr"`
	Section  string `xml:"librarySectionID,attr"`
	Parent   string `xml:"parentRatingKey,attr"`
	Series   string `xml:"grandparentRatingKey,attr"`
	Title    string `xml:"title,attr"`
	Year     int    `xml:"year,attr"`
	Summary  string `xml:"summary,attr"`
	Duration int64  `xml:"duration,attr"`
	Index    *int   `xml:"index,attr"`
	Thumb    string `xml:"thumb,attr"`
	Art      string `xml:"art,attr"`
	Genres   []struct {
		Tag string `xml:"tag,attr"`
	} `xml:"Genre"`
}

// Part identity is used only inside the reader and never returned to callers.
// A path digest also identifies a shared multi-episode file when Plex assigns
// separate part IDs. Missing identity is excluded from counts.
func partKey(p plexPart) string {
	if p.File != "" {
		h := sha256.Sum256([]byte(p.File))
		return string(h[:])
	}
	if numeric(p.ID) {
		return "id:" + p.ID
	}
	return ""
}
func appendUnique(a []string, value string) []string {
	if value == "" {
		return a
	}
	for _, v := range a {
		if v == value {
			return a
		}
	}
	return append(a, value)
}
func mediaMetadata(e plexEntry, item *Item) map[string]int64 {
	parts := map[string]int64{}
	if e.AddedAt > 0 {
		item.AddedAt = time.Unix(e.AddedAt, 0).UTC().Format(time.RFC3339)
	}
	for _, m := range e.Media {
		v := MediaVersion{Resolution: m.Resolution, Codec: m.Codec, Bitrate: m.Bitrate}
		v.Audio = appendUnique(v.Audio, m.AudioCodec)
		seen := map[string]bool{}
		for _, p := range m.Parts {
			k := partKey(p)
			if k != "" && !seen[k] {
				seen[k] = true
				v.Parts++
				if p.Size > 0 {
					v.Bytes += p.Size
				}
				if old, ok := parts[k]; !ok || old == 0 {
					if p.Size > 0 {
						parts[k] = p.Size
					} else {
						parts[k] = 0
					}
				}
			}
			for _, stream := range p.Streams {
				if stream.Type == 2 {
					v.Audio = appendUnique(v.Audio, stream.Codec)
					v.Languages = appendUnique(v.Languages, stream.Language)
				}
			}
		}
		item.MediaVersions = append(item.MediaVersions, v)
		for _, a := range v.Audio {
			item.Audio = appendUnique(item.Audio, a)
		}
		for _, l := range v.Languages {
			item.Languages = appendUnique(item.Languages, l)
		}
	}
	if len(item.MediaVersions) == 1 {
		v := item.MediaVersions[0]
		item.Resolution = v.Resolution
		item.Codec = v.Codec
		item.Bitrate = v.Bitrate
	}
	return parts
}

type container struct {
	XMLName     xml.Name    `xml:"MediaContainer"`
	Total       *int        `xml:"totalSize,attr"`
	Offset      *int        `xml:"offset,attr"`
	Videos      []plexEntry `xml:"Video"`
	Directories []plexEntry `xml:"Directory"`
}

func imagePath(raw, key, kind string) string {
	// Plex artwork references must be canonical paths for this exact item.
	parts := strings.Split(raw, "/")
	if len(parts) != 6 || parts[0] != "" || parts[1] != "library" || parts[2] != "metadata" || parts[3] != key || parts[4] != kind || !numeric(parts[5]) {
		return ""
	}
	return raw
}
func (c *Client) page(ctx context.Context, path string, extra url.Values) ([]plexEntry, error) {
	var all []plexEntry
	expectedTotal := -1
	for page := 0; page < maxPages; page++ {
		start := page * pageSize
		query := url.Values{"X-Plex-Container-Start": {strconv.Itoa(start)}, "X-Plex-Container-Size": {strconv.Itoa(pageSize)}}
		for k, v := range extra {
			query[k] = v
		}
		resp, err := c.get(ctx, path, query)
		if err != nil {
			return nil, err
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, maxXML+1))
		resp.Body.Close()
		if err != nil || len(b) > maxXML {
			return nil, ErrResponse
		}
		var body container
		if err = xml.Unmarshal(b, &body); err != nil {
			return nil, ErrResponse
		}
		if body.Total != nil {
			if expectedTotal != -1 && expectedTotal != *body.Total {
				return nil, ErrResponse
			}
			expectedTotal = *body.Total
		} else if expectedTotal != -1 {
			return nil, ErrResponse
		}
		entries := append(body.Videos, body.Directories...)
		if len(entries) > pageSize || (body.Offset != nil && *body.Offset != start) || (body.Total != nil && (*body.Total < 0 || *body.Total > maxItems)) {
			return nil, ErrResponse
		}
		all = append(all, entries...)
		if len(all) > maxItems {
			return nil, ErrResponse
		}
		if body.Total != nil {
			if len(all) > *body.Total {
				return nil, ErrResponse
			}
			if len(all) == *body.Total {
				return all, nil
			}
			if len(entries) != pageSize {
				return nil, ErrResponse
			}
		} else if len(entries) < pageSize {
			return all, nil
		}
	}
	return nil, ErrResponse
}

// Catalog fetches only the intersection of verified user sections and the
// configured allowlist. The caller must obtain sections from current auth.
func (c *Client) Catalog(ctx context.Context, sections []string) ([]Item, error) {
	return c.catalog(ctx, sections, false)
}

// Movies is a first paint for browsing only. No incomplete series are returned.
func (c *Client) Movies(ctx context.Context, sections []string) ([]Item, error) {
	return c.catalog(ctx, sections, true)
}
func (c *Client) catalog(ctx context.Context, sections []string, moviesOnly bool) ([]Item, error) {
	select {
	case catalogSlots <- struct{}{}:
		defer func() { <-catalogSlots }()
	case <-ctx.Done():
		return nil, ErrUnavailable
	}
	scope := c.scoped(sections)
	if len(scope) == 0 {
		return nil, ErrScope
	}
	c.mu.Lock()
	for section := range scope {
		delete(c.images, section)
	}
	c.mu.Unlock()
	var items []Item
	pics := map[string]map[string]imagePaths{}
	seen := map[string]bool{}
	partsByItem := map[string]map[string]int64{}
	add := func(e plexEntry, section, typ, parent, series string) error {
		if !numeric(e.Key) || e.Type != typ || (e.Section != "" && e.Section != section) || seen[e.Key] {
			return ErrResponse
		}
		if parent != "" && e.Parent != parent {
			return ErrResponse
		}
		if typ == "episode" && e.Series != series {
			return ErrResponse
		}
		seen[e.Key] = true
		item := Item{Key: e.Key, Library: section, Type: typ, ParentKey: parent, SeriesKey: series, Title: e.Title, Year: e.Year, Summary: e.Summary, Duration: e.Duration}
		if e.Index != nil {
			item.Index = *e.Index
		}
		if e.Type == "movie" || e.Type == "episode" {
			item.ViewCount = max(0, e.ViewCount)
			item.LastViewed = e.LastViewed
		}
		item.External = []string{e.GUID}
		for _, g := range e.GUIDs {
			item.External = append(item.External, g.ID)
		}
		partsByItem[e.Key] = mediaMetadata(e, &item)
		for _, g := range e.Genres {
			if g.Tag != "" {
				item.Genres = append(item.Genres, g.Tag)
			}
		}
		p := imagePath(e.Thumb, e.Key, "thumb")
		a := imagePath(e.Art, e.Key, "art")
		item.HasPoster = p != ""
		item.HasBackdrop = a != ""
		if pics[section] == nil {
			pics[section] = map[string]imagePaths{}
		}
		pics[section][e.Key] = imagePaths{p, a}
		items = append(items, item)
		if len(items) > maxItems {
			return ErrResponse
		}
		return nil
	}
	for section := range scope {
		roots, err := c.page(ctx, "/library/sections/"+section+"/all", url.Values{"includeGuids": {"1"}})
		if err != nil {
			return nil, err
		}
		shows := map[string]bool{}
		for _, root := range roots {
			if root.Type != "movie" && root.Type != "show" {
				return nil, ErrResponse
			}
			if moviesOnly && root.Type == "show" {
				continue
			}
			if err = add(root, section, root.Type, "", ""); err != nil {
				return nil, err
			}
			if root.Type == "show" {
				shows[root.Key] = true
			}
		}
		if len(shows) == 0 {
			continue
		}
		// Plex type 3 is season and type 4 is episode. Fetch each level once
		// per section, with bounded pagination, then verify every relationship.
		seasons, err := c.page(ctx, "/library/sections/"+section+"/all", url.Values{"type": {"3"}})
		if err != nil {
			return nil, err
		}
		seasonShows := map[string]string{}
		for _, season := range seasons {
			if !shows[season.Parent] {
				return nil, ErrResponse
			}
			if err = add(season, section, "season", season.Parent, season.Parent); err != nil {
				return nil, err
			}
			seasonShows[season.Key] = season.Parent
		}
		episodes, err := c.page(ctx, "/library/sections/"+section+"/all", url.Values{"type": {"4"}})
		if err != nil {
			return nil, err
		}
		for _, episode := range episodes {
			show, ok := seasonShows[episode.Parent]
			if !ok || episode.Series != show {
				return nil, ErrResponse
			}
			if err = add(episode, section, "episode", episode.Parent, show); err != nil {
				return nil, err
			}
		}
	}

	// Aggregate unique parts up the verified hierarchy. Shared episode files
	// contribute once to each ancestor, even across seasons.
	index := map[string]int{}
	for i := range items {
		index[items[i].Key] = i
	}
	for i := range items {
		if items[i].Type != "episode" {
			continue
		}
		for _, parent := range []string{items[i].ParentKey, items[i].SeriesKey} {
			if parent == "" {
				continue
			}
			for k, size := range partsByItem[items[i].Key] {
				if old, ok := partsByItem[parent][k]; !ok || old == 0 {
					partsByItem[parent][k] = size
				}
			}
			j := index[parent]
			items[j].ViewCount += items[i].ViewCount
			items[j].LastViewed = max(items[j].LastViewed, items[i].LastViewed)
			for _, a := range items[i].Audio {
				items[j].Audio = appendUnique(items[j].Audio, a)
			}
			for _, l := range items[i].Languages {
				items[j].Languages = appendUnique(items[j].Languages, l)
			}
		}
	}
	for i := range items {
		if items[i].Type == "movie" || items[i].Type == "episode" {
			items[i].PartSizes = partsByItem[items[i].Key]
		}
		for _, size := range partsByItem[items[i].Key] {
			items[i].Files++
			items[i].Bytes += size
		}
	}
	c.mu.Lock()
	for section, p := range pics {
		c.images[section] = p
	}
	c.mu.Unlock()
	return items, nil
}

// Artwork only fetches an exact path recorded by a successful scoped catalog
// fetch. No browser-controlled URL, upstream redirect or token is returned.
func (c *Client) Artwork(ctx context.Context, sections []string, itemKey, kind string) (io.ReadCloser, string, error) {
	if !numeric(itemKey) || (kind != "poster" && kind != "backdrop") {
		return nil, "", ErrScope
	}
	scope := c.scoped(sections)
	path := ""
	c.mu.RLock()
	for section := range scope {
		if p, ok := c.images[section][itemKey]; ok {
			if kind == "poster" {
				path = p.poster
			} else {
				path = p.backdrop
			}
			break
		}
	}
	c.mu.RUnlock()
	if path == "" {
		return nil, "", ErrScope
	}
	select {
	case imageSlots <- struct{}{}:
		defer func() { <-imageSlots }()
	case <-ctx.Done():
		return nil, "", ErrUnavailable
	}
	resp, err := c.get(ctx, path, nil)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	contentType, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil {
		return nil, "", ErrResponse
	}
	switch contentType {
	case "image/jpeg", "image/png", "image/webp", "image/avif":
	default:
		return nil, "", ErrResponse
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxImage+1))
	if err != nil || len(b) == 0 || len(b) > maxImage {
		return nil, "", ErrResponse
	}
	// Validate the file signature too, preventing HTML served as an image.
	if detected := http.DetectContentType(b); detected != contentType && !(contentType == "image/avif" && len(b) > 12 && string(b[4:12]) == "ftypavif") {
		return nil, "", ErrResponse
	}
	return io.NopCloser(bytes.NewReader(b)), contentType, nil
}

// History is only called with the server credential. The caller must intersect
// rating keys with the signed in member's catalog before returning any data.
type Play struct {
	Key, Account string
	At           int64
}

func (c *Client) History(ctx context.Context) ([]Play, map[string]string, error) {
	rows, err := c.page(ctx, "/status/sessions/history/all", nil)
	if err != nil {
		return nil, nil, err
	}
	plays := []Play{}
	seen := map[string]bool{}
	for _, r := range rows {
		if r.HistoryKey != "" && seen[r.HistoryKey] {
			return nil, nil, ErrResponse
		}
		seen[r.HistoryKey] = true
		if r.Key == "" {
			continue
		}
		if !numeric(r.Account) || r.Viewed <= 0 {
			return nil, nil, ErrResponse
		}
		plays = append(plays, Play{r.Key, r.Account, r.Viewed})
	}
	names := map[string]string{}
	resp, e := c.get(ctx, "/accounts", nil)
	if e == nil {
		defer resp.Body.Close()
		var a struct {
			Accounts []struct {
				ID       string `xml:"id,attr"`
				Name     string `xml:"name,attr"`
				Title    string `xml:"title,attr"`
				Username string `xml:"username,attr"`
			} `xml:"Account"`
		}
		if xml.NewDecoder(io.LimitReader(resp.Body, maxXML)).Decode(&a) == nil {
			for _, v := range a.Accounts {
				for _, n := range []string{v.Title, v.Name, v.Username} {
					if n != "" && n != v.ID && !strings.Contains(n, "@") {
						names[v.ID] = n
						break
					}
				}
			}
		}
	}
	return plays, names, nil
}
