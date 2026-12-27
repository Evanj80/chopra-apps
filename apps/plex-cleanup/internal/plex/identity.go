package plex

import (
	"context"
	"encoding/xml"
	"io"
	"net/http"
	"net/url"
)

// VerifyServer checks the configured server without sending a credential.
func (c *Client) VerifyServer(ctx context.Context, expected string) error {
	if expected == "" {
		return ErrScope
	}
	u := *c.base
	u.Path = "/identity"
	u.RawPath = ""
	u.RawQuery = ""
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return ErrUnavailable
	}
	req.URL = &url.URL{Scheme: u.Scheme, Host: u.Host, Path: u.Path}
	resp, err := c.http.Do(req)
	if err != nil {
		return ErrUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ErrUnavailable
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxXML+1))
	if err != nil || len(b) > maxXML {
		return ErrResponse
	}
	var ident struct {
		XMLName xml.Name `xml:"MediaContainer"`
		ID      string   `xml:"machineIdentifier,attr"`
	}
	if xml.Unmarshal(b, &ident) != nil || ident.ID != expected {
		return ErrScope
	}
	return nil
}
