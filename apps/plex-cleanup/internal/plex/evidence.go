package plex

import (
	"context"
	"io"
	"net/url"

	"chopra/plex-cleanup/internal/catalog"
)

// Evidence is server-side only. Never serialize it to a client.
type Evidence struct {
	Key, Library, Kind, Parent, Series string         `json:"-"`
	GUIDs, SeriesGUIDs                 []string       `json:"-"`
	Parts                              []EvidencePart `json:"-"`
	Season, Episode                    int            `json:"-"`
	Valid                              bool           `json:"-"`
}
type EvidencePart struct {
	Path string `json:"-"`
	Size int64  `json:"-"`
}

// FileEvidence reads the complete authorized hierarchy so shared episode files
// can be checked against the full set of episodes that reference them.
func (c *Client) FileEvidence(ctx context.Context, sections []string) ([]Evidence, error) {
	select {
	case catalogSlots <- struct{}{}:
		defer func() { <-catalogSlots }()
	case <-ctx.Done():
		return nil, ErrUnavailable
	}
	scope := c.scoped(sections)
	if len(scope) == 0 || len(scope) != len(sections) {
		return nil, ErrScope
	}
	var out []Evidence
	seen := map[string]bool{}
	add := func(e plexEntry, section, kind, series string, season int) error {
		if !numeric(e.Key) || e.Type != kind || (e.Section != "" && e.Section != section) || seen[e.Key] {
			return ErrResponse
		}
		seen[e.Key] = true
		v := Evidence{Key: e.Key, Library: section, Kind: kind, Parent: e.Parent, Series: series, Season: season, Valid: true}
		if e.Index != nil {
			v.Episode = *e.Index
		}
		if e.GUID != "" {
			v.GUIDs = append(v.GUIDs, e.GUID)
		}
		for _, g := range e.GUIDs {
			v.GUIDs = append(v.GUIDs, g.ID)
		}
		for _, m := range e.Media {
			// Unsupported versions remain visible as incomplete evidence. Preserve
			// their paths to detect shared files in other episodes.
			if len(m.Parts) != 1 {
				v.Valid = false
			}
			for _, p := range m.Parts {
				if p.File == "" || p.Size <= 0 {
					v.Valid = false
				}
				v.Parts = append(v.Parts, EvidencePart{Path: p.File, Size: p.Size})
			}
		}
		out = append(out, v)
		if len(out) > maxItems {
			return ErrResponse
		}
		return nil
	}
	for section := range scope {
		q := url.Values{"includeGuids": {"1"}}
		roots, err := c.page(ctx, "/library/sections/"+section+"/all", q)
		if err != nil {
			return nil, err
		}
		shows := map[string]plexEntry{}
		for _, r := range roots {
			switch r.Type {
			case "movie":
				if err = add(r, section, "movie", "", 0); err != nil {
					return nil, err
				}
			case "show":
				if !numeric(r.Key) || seen[r.Key] || (r.Section != "" && r.Section != section) {
					return nil, ErrResponse
				}
				seen[r.Key] = true
				shows[r.Key] = r
			default:
				return nil, ErrResponse
			}
		}
		if len(shows) == 0 {
			continue
		}
		seasons, err := c.page(ctx, "/library/sections/"+section+"/all", url.Values{"type": {"3"}, "includeGuids": {"1"}})
		if err != nil {
			return nil, err
		}
		type seasonInfo struct {
			show   string
			number int
			valid  bool
		}
		seasonMap := map[string]seasonInfo{}
		for _, s := range seasons {
			_, ok := shows[s.Parent]
			if !ok || s.Type != "season" || !numeric(s.Key) || seen[s.Key] || (s.Section != "" && s.Section != section) {
				return nil, ErrResponse
			}
			n := -1
			if s.Index != nil {
				n = *s.Index
			}
			seen[s.Key] = true
			seasonMap[s.Key] = seasonInfo{s.Parent, n, n >= 0}
		}
		episodes, err := c.page(ctx, "/library/sections/"+section+"/all", url.Values{"type": {"4"}, "includeGuids": {"1"}})
		if err != nil {
			return nil, err
		}
		for _, e := range episodes {
			s, ok := seasonMap[e.Parent]
			if !ok || e.Series != s.show {
				return nil, ErrResponse
			}
			if err = add(e, section, "episode", s.show, s.number); err != nil {
				return nil, err
			}
			i := len(out) - 1
			show := shows[s.show]
			if !s.valid || e.Index == nil || *e.Index <= 0 {
				out[i].Valid = false
			}
			if show.GUID != "" {
				out[i].SeriesGUIDs = append(out[i].SeriesGUIDs, show.GUID)
			}
			for _, g := range show.GUIDs {
				out[i].SeriesGUIDs = append(out[i].SeriesGUIDs, g.ID)
			}
		}
	}
	return out, nil
}

func (c *Client) ActivePlayback(ctx context.Context) ([]catalog.Playback, error) {
	resp, err := c.get(ctx, "/status/sessions", nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	active, err := catalog.ParseActivePlayback(io.LimitReader(resp.Body, maxXML+1))
	if err != nil {
		return nil, ErrResponse
	}
	for _, p := range active {
		if !numeric(p.RatingKey) || (p.SeriesKey != "" && !numeric(p.SeriesKey)) {
			return nil, ErrResponse
		}
	}
	return active, nil
}
