//go:build uiverify

package main

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"chopra/plex-cleanup/internal/plexauth"
)

// This test is opt-in and never contacts a Plex server. Its transport invokes
// an in-process synthetic handler, with no DNS or outbound connections.
type previewTransport struct{ handler http.Handler }

func (p previewTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != "plex.invalid" || r.Method != "GET" {
		return nil, fmt.Errorf("unexpected synthetic request")
	}
	w := httptest.NewRecorder()
	p.handler.ServeHTTP(w, r)
	return w.Result(), nil
}

type previewAuth struct{}

func (previewAuth) Start(w http.ResponseWriter, r *http.Request)    { http.Redirect(w, r, "/", 303) }
func (previewAuth) Callback(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/", 303) }
func (previewAuth) Logout(http.ResponseWriter, *http.Request)       {}
func (previewAuth) Check(r *http.Request) (plexauth.Identity, error) {
	c, e := r.Cookie("purge_session")
	if e != nil || c.Value != "ui-verify" {
		return plexauth.Identity{}, plexauth.ErrAuth
	}
	return plexauth.Identity{ID: "1", Name: "Preview Member", Approved: true, Eligible: true, Sections: []string{"1"}, ServerToken: "synthetic"}, nil
}
func (a previewAuth) CheckArtwork(r *http.Request) (plexauth.Identity, error) { return a.Check(r) }
func previewPicture(key int) []byte {
	im := image.NewRGBA(image.Rect(0, 0, 240, 360))
	for y := 0; y < 360; y++ {
		for x := 0; x < 240; x++ {
			r, g, b := uint8((key*31+y/3)%190+30), uint8((key*17+x/3)%150+25), uint8((key*47+y/5)%170+35)
			if (x-120)*(x-120)+(y-120)*(y-120) < 4200 {
				r, g, b = uint8(185+key%65), uint8(130+key%100), 90
			}
			if y > 260 && (x+y+key)%22 < 3 {
				r /= 2
				g /= 2
				b /= 2
			}
			im.SetRGBA(x, y, color.RGBA{r, g, b, 255})
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, im)
	return b.Bytes()
}
func previewPlex(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("X-Plex-Token") != "synthetic" {
		http.Error(w, "unauthorized", 403)
		return
	}
	path := r.URL.Path
	if strings.HasPrefix(path, "/library/metadata/") {
		parts := strings.Split(path, "/")
		if len(parts) != 6 || (parts[4] != "thumb" && parts[4] != "art") {
			http.NotFound(w, r)
			return
		}
		n, e := strconv.Atoi(parts[3])
		if e != nil || n < 1 || n > 125 {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write(previewPicture(n))
		return
	}
	if path != "/library/sections/1/all" {
		http.NotFound(w, r)
		return
	}
	typ := r.URL.Query().Get("type")
	start, _ := strconv.Atoi(r.URL.Query().Get("X-Plex-Container-Start"))
	size, _ := strconv.Atoi(r.URL.Query().Get("X-Plex-Container-Size"))
	if start < 0 || size < 1 || size > 100 {
		http.Error(w, "bad page", 400)
		return
	}
	rows := []string{}
	switch typ {
	case "":
		for i := 1; i <= 120; i++ {
			rows = append(rows, fmt.Sprintf(`<Video ratingKey="%d" type="movie" title="Preview Film %03d" year="2024" thumb="/library/metadata/%d/thumb/123" art="/library/metadata/%d/art/124"><Genre tag="Drama"/></Video>`, i, i, i, i))
		}
		rows = append(rows, `<Directory ratingKey="121" type="show" title="Preview Series" year="2025" thumb="/library/metadata/121/thumb/123"/>`)
	case "3":
		rows = append(rows, `<Directory ratingKey="122" type="season" parentRatingKey="121" title="Season 1" thumb="/library/metadata/122/thumb/123"/>`)
	case "4":
		for i := 123; i <= 125; i++ {
			rows = append(rows, fmt.Sprintf(`<Video ratingKey="%d" type="episode" parentRatingKey="122" grandparentRatingKey="121" title="Episode %d" thumb="/library/metadata/%d/thumb/123"/>`, i, i-122, i))
		}
	default:
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/xml")
	fmt.Fprintf(w, `<MediaContainer totalSize="%d" offset="%d">`, len(rows), start)
	if start < len(rows) {
		end := start + size
		if end > len(rows) {
			end = len(rows)
		}
		for _, row := range rows[start:end] {
			fmt.Fprint(w, row)
		}
	}
	fmt.Fprint(w, `</MediaContainer>`)
}
func TestBrowserPreview(t *testing.T) {
	if os.Getenv("PURGE_UIVERIFY") != "1" {
		t.Skip("set PURGE_UIVERIFY=1 to start the loopback browser preview")
	}
	listener, e := net.Listen("tcp4", "127.0.0.1:18793")
	if e != nil {
		t.Fatal(e)
	}
	p := &production{auth: previewAuth{}, config: plexauth.Config{Origin: "http://127.0.0.1:18793", ServerURL: "http://plex.invalid", Libraries: []string{"1"}}, cache: map[string]catalogCache{}, client: &http.Client{Transport: previewTransport{http.HandlerFunc(previewPlex)}, Timeout: 10 * time.Second}}
	srv := &http.Server{ReadHeaderTimeout: 5 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Never read or write browser cookies shared with other loopback apps.
		r = r.Clone(r.Context())
		r.Header = r.Header.Clone()
		r.Header.Del("Cookie")
		r.AddCookie(&http.Cookie{Name: "purge_session", Value: "ui-verify"})
		p.ServeHTTP(w, r)
	})}
	done := make(chan struct{})
	go func() { defer close(done); _ = srv.Serve(listener) }()
	t.Log("Synthetic browser preview listening at http://127.0.0.1:18793 for five minutes")
	timer := time.NewTimer(5 * time.Minute)
	defer timer.Stop()
	select {
	case <-timer.C:
		_ = srv.Close()
	case <-done:
	}
}
