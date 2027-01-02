package catalog

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"net/url"
	"strconv"
	"strings"
)

// These decoders accept bounded response bodies supplied by a future trusted
// adapter. They perform no network requests and do not authorize operations.
const maxResponseBytes = 16 << 20

func readResponse(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxResponseBytes+1))
	if err != nil || len(b) > maxResponseBytes {
		return nil, errors.New("invalid or oversized response")
	}
	return b, nil
}

type PlexPart struct {
	Path string `xml:"file,attr"`
	Size int64  `xml:"size,attr"`
}
type PlexMedia struct {
	Parts []PlexPart `xml:"Part"`
}
type PlexItem struct {
	RatingKey  string `xml:"ratingKey,attr"`
	SeriesKey  string `xml:"grandparentRatingKey,attr"`
	Type       string `xml:"type,attr"`
	GUID       string `xml:"guid,attr"`
	SeriesGUID string `xml:"grandparentGuid,attr"`
	GUIDs      []struct {
		ID string `xml:"id,attr"`
	} `xml:"Guid"`
	Media []PlexMedia `xml:"Media"`
}

// PlexLibrary contains a single page. Pagination and library authorization
// remain the caller's responsibility.
type PlexLibrary struct {
	Total       int        `xml:"totalSize,attr"`
	Offset      int        `xml:"offset,attr"`
	Videos      []PlexItem `xml:"Video"`
	Directories []PlexItem `xml:"Directory"`
}

func ParsePlexLibrary(r io.Reader) (PlexLibrary, error) {
	b, err := readResponse(r)
	if err != nil {
		return PlexLibrary{}, err
	}
	var response struct {
		XMLName xml.Name `xml:"MediaContainer"`
		PlexLibrary
	}
	if err := xml.Unmarshal(b, &response); err != nil {
		return PlexLibrary{}, errors.New("invalid Plex library response")
	}
	return response.PlexLibrary, nil
}

// ExternalIDs extracts only recognized stable ID namespaces. Conflicts fail
// closed. Legacy Plex agent IDs and episode IDs are never treated as series IDs.
func (p PlexItem) ExternalIDs(series bool) (map[string]string, error) {
	values := make([]string, 0, len(p.GUIDs)+1)
	if series {
		values = append(values, p.SeriesGUID)
	} else {
		values = append(values, p.GUID)
		for _, id := range p.GUIDs {
			values = append(values, id.ID)
		}
	}
	return ParseExternalIDs(values)
}

// ParseExternalIDs accepts Plex GUID values from a single media identity.
func ParseExternalIDs(values []string) (map[string]string, error) {
	out := map[string]string{}
	for _, value := range values {
		u, err := url.Parse(value)
		if err != nil {
			continue
		}
		key := strings.ToLower(u.Scheme)
		if key != "tmdb" && key != "tvdb" && key != "imdb" {
			continue
		}
		id := u.Host
		if id == "" || u.Path != "" || u.User != nil {
			return nil, ErrIdentity
		}
		if key == "imdb" {
			if !strings.HasPrefix(id, "tt") || len(id) <= 2 {
				return nil, ErrIdentity
			}
			if _, err := strconv.ParseUint(id[2:], 10, 64); err != nil {
				return nil, ErrIdentity
			}
		} else if n, err := strconv.ParseUint(id, 10, 64); err != nil || n == 0 {
			return nil, ErrIdentity
		}
		if old := out[key]; old != "" && old != id {
			return nil, ErrIdentity
		}
		out[key] = id
	}
	if len(out) == 0 {
		return nil, ErrIdentity
	}
	return out, nil
}

type Playback struct {
	RatingKey, SeriesKey string
}

// ParseActivePlayback returns anonymous active item keys. Unknown session
// states fail closed. Viewer names and progress are intentionally discarded.
func ParseActivePlayback(r io.Reader) ([]Playback, error) {
	b, err := readResponse(r)
	if err != nil {
		return nil, err
	}
	var response struct {
		XMLName xml.Name `xml:"MediaContainer"`
		Entries []struct {
			XMLName   xml.Name
			RatingKey string `xml:"ratingKey,attr"`
			SeriesKey string `xml:"grandparentRatingKey,attr"`
			Player    struct {
				State string `xml:"state,attr"`
			} `xml:"Player"`
		} `xml:",any"`
	}
	if err := xml.Unmarshal(b, &response); err != nil {
		return nil, errors.New("invalid Plex session response")
	}
	var active []Playback
	for _, video := range response.Entries {
		// Unknown entries may represent an unsupported session format.
		if video.XMLName.Local != "Video" {
			return nil, ErrEvidence
		}
		switch video.Player.State {
		case "paused", "stopped":
			continue
		case "playing", "buffering":
			if video.RatingKey == "" {
				return nil, ErrEvidence
			}
			active = append(active, Playback{video.RatingKey, video.SeriesKey})
		default:
			return nil, ErrEvidence
		}
	}
	return active, nil
}

type RadarrMovie struct {
	ID        int64        `json:"id"`
	TMDBID    int64        `json:"tmdbId"`
	IMDBID    string       `json:"imdbId"`
	Path      string       `json:"path"`
	Monitored bool         `json:"monitored"`
	MovieFile *ManagerFile `json:"movieFile"`
}
type ManagerFile struct {
	ID       int64  `json:"id"`
	MovieID  int64  `json:"movieId"`
	SeriesID int64  `json:"seriesId"`
	Path     string `json:"path"`
	Size     int64  `json:"size"`
}
type SonarrSeries struct {
	ID        int64  `json:"id"`
	TVDBID    int64  `json:"tvdbId"`
	Path      string `json:"path"`
	Monitored bool   `json:"monitored"`
}
type SonarrEpisode struct {
	ID            int64 `json:"id"`
	SeriesID      int64 `json:"seriesId"`
	EpisodeFileID int64 `json:"episodeFileId"`
	TVDBID        int64 `json:"tvdbId"`
	SeasonNumber  int   `json:"seasonNumber"`
	EpisodeNumber int   `json:"episodeNumber"`
}

func parseJSON[T any](r io.Reader) ([]T, error) {
	b, err := readResponse(r)
	if err != nil {
		return nil, err
	}
	var result []T
	decoder := json.NewDecoder(bytes.NewReader(b))
	if err := decoder.Decode(&result); err != nil {
		return nil, errors.New("invalid manager response")
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return nil, errors.New("invalid manager response")
	}
	if result == nil {
		return nil, errors.New("invalid manager response")
	}
	return result, nil
}

func ParseRadarrMovies(r io.Reader) ([]RadarrMovie, error)     { return parseJSON[RadarrMovie](r) }
func ParseSonarrSeries(r io.Reader) ([]SonarrSeries, error)    { return parseJSON[SonarrSeries](r) }
func ParseSonarrFiles(r io.Reader) ([]ManagerFile, error)      { return parseJSON[ManagerFile](r) }
func ParseSonarrEpisodes(r io.Reader) ([]SonarrEpisode, error) { return parseJSON[SonarrEpisode](r) }
