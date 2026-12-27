package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
)

// Mutations are limited to specific manager resources. All IDs and scope
// evidence must be revalidated by the caller immediately before use.
func (c *ManagerClient) mutate(ctx context.Context, service, method, endpoint string, body any) error {
	if c == nil || c.service != service {
		return ErrScope
	}
	var data []byte
	var err error
	if body != nil {
		data, err = json.Marshal(body)
		if err != nil {
			return ErrScope
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+endpoint, bytes.NewReader(data))
	if err != nil {
		return ErrManagerUnavailable
	}
	req.Header.Set("X-Api-Key", c.key)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return ErrManagerUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ErrManagerUnavailable
	}
	return nil
}
func resourceID(id int64) (string, error) {
	if id <= 0 {
		return "", ErrScope
	}
	return strconv.FormatInt(id, 10), nil
}
func (c *ManagerClient) File(ctx context.Context, service string, id int64) (ManagerFile, error) {
	var f ManagerFile
	s, err := resourceID(id)
	if err != nil {
		return f, err
	}
	endpoint := ""
	switch service {
	case "radarr":
		endpoint = "/api/v3/moviefile/"
	case "sonarr":
		endpoint = "/api/v3/episodefile/"
	default:
		return f, ErrScope
	}
	err = c.get(ctx, service, endpoint+s, nil, func(r io.Reader) error { return decodeManagerObject(r, &f) })
	if err != nil || f.ID != id || f.Size <= 0 || f.Path == "" {
		return ManagerFile{}, ErrEvidence
	}
	return f, nil
}
func (c *ManagerClient) DeleteFile(ctx context.Context, service string, id int64) error {
	s, err := resourceID(id)
	if err != nil {
		return err
	}
	switch service {
	case "radarr":
		return c.mutate(ctx, service, http.MethodDelete, "/api/v3/moviefile/"+s, nil)
	case "sonarr":
		return c.mutate(ctx, service, http.MethodDelete, "/api/v3/episodefile/"+s, nil)
	}
	return ErrScope
}
func (c *ManagerClient) DeleteRecord(ctx context.Context, service string, id int64) error {
	s, err := resourceID(id)
	if err != nil {
		return err
	}
	// Never ask the manager to delete a directory or create an exclusion.
	switch service {
	case "radarr":
		return c.mutate(ctx, service, http.MethodDelete, "/api/v3/movie/"+s+"?deleteFiles=false&addImportExclusion=false", nil)
	case "sonarr":
		return c.mutate(ctx, service, http.MethodDelete, "/api/v3/series/"+s+"?deleteFiles=false&addImportListExclusion=false", nil)
	}
	return ErrScope
}
func (c *ManagerClient) UnmonitorEpisodes(ctx context.Context, ids []int64) error {
	if len(ids) == 0 || len(ids) > 10000 {
		return ErrScope
	}
	seen := map[int64]bool{}
	for _, id := range ids {
		if id <= 0 || seen[id] {
			return ErrScope
		}
		seen[id] = true
	}
	return c.mutate(ctx, "sonarr", http.MethodPut, "/api/v3/episode/monitor", struct {
		IDs       []int64 `json:"episodeIds"`
		Monitored bool    `json:"monitored"`
	}{IDs: ids})
}
func (c *ManagerClient) UnmonitorSeason(ctx context.Context, series int64, season int) error {
	if series <= 0 || season < 0 {
		return ErrScope
	}
	return c.mutate(ctx, "sonarr", http.MethodPut, "/api/v3/season/monitor", map[string]any{"seriesId": series, "seasonNumber": season, "monitored": false})
}
