package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
)

var ErrManagerUnavailable = errors.New("manager read unavailable")

// ManagerClient reads a single configured service. Its credentials are sent
// only to the configured origin. Service URLs must come from trusted config.
type ManagerClient struct {
	service string
	base    string
	key     string
	client  *http.Client
}

// NewManagerClient accepts radarr, sonarr, or overseerr. A supplied HTTP
// client is copied so its redirect policy cannot forward credentials.
func NewManagerClient(service, baseURL, apiKey string, client *http.Client) (*ManagerClient, error) {
	if service != "radarr" && service != "sonarr" && service != "overseerr" {
		return nil, ErrScope
	}
	u, err := url.Parse(baseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" ||
		u.User != nil || (u.Path != "" && u.Path != "/") || u.RawPath != "" ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" ||
		strings.ContainsAny(baseURL, "\r\n") {
		return nil, ErrScope
	}
	if apiKey == "" || len(apiKey) > 4096 || strings.IndexFunc(apiKey, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) >= 0 {
		return nil, ErrScope
	}
	var cp http.Client
	if client != nil {
		cp = *client
	}
	if cp.Transport == nil {
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.Proxy = nil
		cp.Transport = tr
	} else if tr, ok := cp.Transport.(*http.Transport); ok {
		direct := tr.Clone()
		direct.Proxy = nil
		if direct.TLSClientConfig != nil {
			direct.TLSClientConfig.InsecureSkipVerify = false
		}
		cp.Transport = direct
	}
	if cp.Timeout <= 0 || cp.Timeout > 10*time.Second {
		cp.Timeout = 10 * time.Second
	}
	cp.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &ManagerClient{service: service, base: strings.TrimSuffix(u.String(), "/"), key: apiKey, client: &cp}, nil
}

// get is private. Callers supply only paths defined by the methods below.
func (c *ManagerClient) get(ctx context.Context, service, endpoint string, query url.Values, decode func(io.Reader) error) error {
	if c == nil || c.service != service {
		return ErrScope
	}
	u := c.base + endpoint
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return ErrManagerUnavailable
	}
	req.Header.Set("X-Api-Key", c.key)
	req.Header.Set("Accept", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return ErrManagerUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ErrManagerUnavailable
	}
	if err := decode(resp.Body); err != nil {
		return ErrManagerUnavailable
	}
	return nil
}
func (c *ManagerClient) RadarrMovies(ctx context.Context) ([]RadarrMovie, error) {
	var out []RadarrMovie
	err := c.get(ctx, "radarr", "/api/v3/movie", nil, func(r io.Reader) error { var err error; out, err = ParseRadarrMovies(r); return err })
	if err != nil {
		return nil, err
	}
	for _, m := range out {
		if m.ID <= 0 || m.TMDBID <= 0 || (m.MovieFile != nil && (m.MovieFile.ID <= 0 || m.MovieFile.MovieID != m.ID)) {
			return nil, ErrEvidence
		}
	}
	return out, nil
}
func (c *ManagerClient) SonarrSeries(ctx context.Context) ([]SonarrSeries, error) {
	var out []SonarrSeries
	err := c.get(ctx, "sonarr", "/api/v3/series", nil, func(r io.Reader) error { var err error; out, err = ParseSonarrSeries(r); return err })
	if err != nil {
		return nil, err
	}
	for _, s := range out {
		if s.ID <= 0 || s.TVDBID <= 0 {
			return nil, ErrEvidence
		}
	}
	return out, nil
}
func seriesQuery(id int64) (url.Values, error) {
	if id <= 0 {
		return nil, ErrScope
	}
	return url.Values{"seriesId": {strconv.FormatInt(id, 10)}}, nil
}
func (c *ManagerClient) SonarrFiles(ctx context.Context, seriesID int64) ([]ManagerFile, error) {
	q, err := seriesQuery(seriesID)
	if err != nil {
		return nil, err
	}
	var out []ManagerFile
	err = c.get(ctx, "sonarr", "/api/v3/episodefile", q, func(r io.Reader) error { var err error; out, err = ParseSonarrFiles(r); return err })
	if err != nil {
		return nil, err
	}
	for _, f := range out {
		if f.ID <= 0 || f.SeriesID != seriesID {
			return nil, ErrEvidence
		}
	}
	return out, nil
}
func (c *ManagerClient) SonarrEpisodes(ctx context.Context, seriesID int64) ([]SonarrEpisode, error) {
	q, err := seriesQuery(seriesID)
	if err != nil {
		return nil, err
	}
	var out []SonarrEpisode
	err = c.get(ctx, "sonarr", "/api/v3/episode", q, func(r io.Reader) error { var err error; out, err = ParseSonarrEpisodes(r); return err })
	if err != nil {
		return nil, err
	}
	for _, e := range out {
		if e.ID <= 0 || e.SeriesID != seriesID || e.EpisodeFileID < 0 {
			return nil, ErrEvidence
		}
	}
	return out, nil
}

type OverseerrStatus struct {
	Version         string `json:"version"`
	CommitTag       string `json:"commitTag"`
	UpdateAvailable bool   `json:"updateAvailable"`
}
type OverseerrMedia struct {
	ID        int64  `json:"id"`
	MediaType string `json:"mediaType"`
	TMDBID    int64  `json:"tmdbId"`
	TVDBID    int64  `json:"tvdbId"`
	Status    int    `json:"status"`
}
type OverseerrRequest struct {
	ID     int64           `json:"id"`
	Type   string          `json:"type"`
	Status int             `json:"status"`
	Media  *OverseerrMedia `json:"media"`
}
type OverseerrRequestPage struct {
	PageInfo struct {
		Pages    int `json:"pages"`
		PageSize int `json:"pageSize"`
		Results  int `json:"results"`
		Page     int `json:"page"`
	} `json:"pageInfo"`
	Results []OverseerrRequest `json:"results"`
}

func decodeManagerObject(r io.Reader, out any) error {
	b, err := readResponse(r)
	if err != nil {
		return err
	}
	dec := json.NewDecoder(strings.NewReader(string(b)))
	if err = dec.Decode(out); err != nil {
		return ErrManagerUnavailable
	}
	if dec.Decode(new(any)) != io.EOF {
		return ErrManagerUnavailable
	}
	return nil
}
func (c *ManagerClient) OverseerrStatus(ctx context.Context) (OverseerrStatus, error) {
	var out OverseerrStatus
	err := c.get(ctx, "overseerr", "/api/v1/status", nil, func(r io.Reader) error { return decodeManagerObject(r, &out) })
	if err != nil {
		return OverseerrStatus{}, err
	}
	if out.Version == "" {
		return OverseerrStatus{}, ErrEvidence
	}
	return out, nil
}

// OverseerrRequests reads one page. Callers must verify all page metadata
// before treating a collection as complete. Page numbers start at zero.
func (c *ManagerClient) OverseerrRequests(ctx context.Context, page, take int) (OverseerrRequestPage, error) {
	var out OverseerrRequestPage
	if page < 0 || page > 100000 || take < 1 || take > 100 {
		return out, ErrScope
	}
	q := url.Values{"skip": {strconv.Itoa(page * take)}, "take": {strconv.Itoa(take)}, "filter": {"all"}, "sort": {"added"}}
	err := c.get(ctx, "overseerr", "/api/v1/request", q, func(r io.Reader) error { return decodeManagerObject(r, &out) })
	if err != nil {
		return OverseerrRequestPage{}, err
	}
	if out.Results == nil || len(out.Results) > take || out.PageInfo.Page != page+1 || out.PageInfo.PageSize != take || out.PageInfo.Pages < 0 || out.PageInfo.Results < 0 {
		return OverseerrRequestPage{}, ErrEvidence
	}
	for _, r := range out.Results {
		if r.ID <= 0 || r.Media == nil || r.Media.TMDBID <= 0 {
			return OverseerrRequestPage{}, ErrEvidence
		}
	}
	return out, nil
}
