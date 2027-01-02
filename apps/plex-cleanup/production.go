package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"chopra/plex-cleanup/internal/plex"
	"chopra/plex-cleanup/internal/plexauth"
)

type authService interface {
	Start(http.ResponseWriter, *http.Request)
	Callback(http.ResponseWriter, *http.Request)
	Logout(http.ResponseWriter, *http.Request)
	Check(*http.Request) (plexauth.Identity, error)
	CheckArtwork(*http.Request) (plexauth.Identity, error)
}
type catalogCache struct {
	previewItems []plex.Item
	previewUntil time.Time
	client       *plex.Client
	token        string
	sections     []string
	expires      time.Time
	items        int
	itemSections map[string]string
}

const maxCatalogSessions = 16
const maxCachedItems = 65000

// Hold slots through response encoding and streaming to bound aggregate memory.
var productionCatalogSlots = make(chan struct{}, 1)
var productionArtworkSlots = make(chan struct{}, 2)

func (p *production) pruneCacheLocked(now time.Time) {
	for key, cached := range p.cache {
		if !now.Before(cached.expires) {
			delete(p.cache, key)
		}
	}
}

type production struct {
	mailer    *resendMailer
	insights  libraryInsights
	auth      authService
	config    plexauth.Config
	client    *http.Client
	mu        sync.Mutex
	cache     map[string]catalogCache
	keep      *keepStore
	executor  removalExecutor
	managers  *managerPreview
	removals  *removalStore
	removalMu sync.Mutex
	previews  map[string]*removalPreview
}

func productionConfig() (plexauth.Config, error) {
	c := plexauth.Config{Origin: os.Getenv("PURGE_ORIGIN"), ServerURL: os.Getenv("PURGE_PLEX_URL"), ServerID: os.Getenv("PURGE_PLEX_SERVER_ID"), ClientID: os.Getenv("PURGE_PLEX_CLIENT_ID"), ApprovalFile: os.Getenv("PURGE_APPROVAL_FILE"), StateDir: os.Getenv("PURGE_STATE_DIR")}
	for _, id := range strings.Split(os.Getenv("PURGE_PLEX_LIBRARIES"), ",") {
		id = strings.TrimSpace(id)
		if id != "" {
			for _, r := range id {
				if r < '0' || r > '9' {
					return c, fmt.Errorf("invalid library IDs")
				}
			}
			c.Libraries = append(c.Libraries, id)
		}
	}
	return c, nil
}
func newProduction() (*production, error) {
	c, e := productionConfig()
	if e != nil {
		return nil, e
	}
	a, e := plexauth.New(c, nil)
	if e != nil {
		return nil, e
	}
	// Validate catalog configuration without using a shared credential.
	if _, e = plex.New(c.ServerURL, "configuration-check", c.Libraries, nil); e != nil {
		return nil, e
	}
	var keep *keepStore
	if c.StateDir != "" {
		if !keepServerID(c.ServerID) {
			return nil, errKeepState
		}
		keep, e = openKeepStore(c.StateDir)
		if e != nil {
			return nil, e
		}
	}
	managers, e := loadManagerPreview(os.Getenv("PURGE_MANAGER_CONFIG_FILE"))
	if e != nil {
		return nil, e
	}
	var removals *removalStore
	if c.StateDir != "" {
		if !keepServerID(c.ServerID) {
			return nil, errRemovalState
		}
		removals, e = openRemovalStore(c.StateDir, c.ServerID)
		if e != nil {
			return nil, e
		}
	}
	executor, e := newRemovalExecutor(c, managers)
	if e != nil {
		return nil, e
	}
	if executor != nil && removals == nil {
		return nil, errRemovalState
	}
	var history *plex.Client
	if live, ok := executor.(*liveRemoval); ok {
		history = live.plex
	} else if os.Getenv("PURGE_PLEX_TOKEN_FILE") != "" {
		history, e = servicePlex(c)
		if e != nil {
			return nil, e
		}
	}
	return &production{mailer: loadMailer(c), insights: libraryInsights{client: history}, executor: executor, auth: a, config: c, cache: map[string]catalogCache{}, keep: keep, managers: managers, removals: removals, previews: map[string]*removalPreview{}}, nil
}
func (p *production) evict(r *http.Request) {
	if c, e := r.Cookie("purge_session"); e == nil {
		p.mu.Lock()
		delete(p.cache, c.Value)
		p.mu.Unlock()
	}
}
func (p *production) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	r = r.WithContext(ctx)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Strict-Transport-Security", "max-age=31536000")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data: blob:; style-src 'self' 'unsafe-inline'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'self'")
	origin, _ := url.Parse(p.config.Origin)
	if r.Host != origin.Host {
		problem(w, 403, "Invalid host")
		return
	}
	mediaType, _, mediaErr := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if r.Method == "POST" && (r.Header.Get("Origin") != p.config.Origin || (r.Header.Get("Sec-Fetch-Site") != "" && r.Header.Get("Sec-Fetch-Site") != "same-origin") || mediaErr != nil || mediaType != "application/json") {
		problem(w, 403, "Invalid origin")
		return
	}
	if r.Method == "GET" && r.URL.Path == "/auth/start" {
		p.auth.Start(w, r)
		return
	}
	if r.Method == "GET" && r.URL.Path == "/auth/callback" {
		p.auth.Callback(w, r)
		return
	}
	if r.Method == "POST" && r.URL.Path == "/api/logout" {
		p.evict(r)
		p.auth.Logout(w, r)
		respond(w, 200, map[string]bool{"ok": true})
		return
	}
	if r.Method == "GET" && r.URL.Path == "/api/session" {
		var user any
		if u, e := p.auth.Check(r); e == nil {
			user = u
			if !u.Approved || !u.Eligible {
				p.evict(r)
			}
		} else {
			p.evict(r)
		}
		respond(w, 200, map[string]any{"user": user, "mode": "plex", "fixture": false, "readOnly": p.executor == nil, "loginUrl": "/auth/start", "memberManagement": p.config.StateDir != "", "keepEnabled": p.keep != nil, "emailConfigured": p.mailer != nil, "notificationsEnabled": p.removals != nil && p.keep != nil, "removalEnabled": p.removals != nil, "dryRun": p.executor == nil, "executionEnabled": p.executor != nil})
		return
	}
	if r.URL.Path == "/api/removals" || strings.HasPrefix(r.URL.Path, "/api/removals/") {
		p.removalHTTP(w, r)
		return
	}
	if r.URL.Path == "/api/notifications" {
		p.notificationsHTTP(w, r)
		return
	}
	if r.URL.Path == "/api/keep" {
		p.keepHTTP(w, r)
		return
	}
	if r.URL.Path == "/api/members" || r.URL.Path == "/api/access-request" || r.URL.Path == "/api/members/approve" || r.URL.Path == "/api/members/revoke" || r.URL.Path == "/api/members/import" || r.URL.Path == "/api/members/role" {
		p.memberHTTP(w, r)
		return
	}
	if !strings.HasPrefix(r.URL.Path, "/api/") && !strings.HasPrefix(r.URL.Path, "/auth/") && (r.Method == "GET" || r.Method == "HEAD") {
		(&Service{}).static(w, r)
		return
	}
	if r.Method != "GET" || (r.URL.Path != "/api/catalog" && !strings.HasPrefix(r.URL.Path, "/api/art/")) {
		problem(w, 404, "Read-only service")
		return
	}
	var u plexauth.Identity
	var e error
	art := strings.HasPrefix(r.URL.Path, "/api/art/")
	if art {
		select {
		case productionArtworkSlots <- struct{}{}:
			defer func() { <-productionArtworkSlots }()
		case <-r.Context().Done():
			problem(w, 503, "Artwork busy")
			return
		}
		u, e = p.auth.CheckArtwork(r)
	} else {
		u, e = p.auth.Check(r)
	}
	if e != nil {
		p.evict(r)
		problem(w, 401, "Sign in required")
		return
	}
	if !u.Approved || !u.Eligible {
		p.evict(r)
		problem(w, 403, "Approval required")
		return
	}
	key := ""
	if c, err := r.Cookie("purge_session"); err == nil {
		key = c.Value
	}
	if !art {
		select {
		case productionCatalogSlots <- struct{}{}:
			defer func() { <-productionCatalogSlots }()
		default:
			problem(w, 503, "Catalog busy")
			return
		}
		client, err := plex.New(p.config.ServerURL, u.ServerToken, p.config.Libraries, p.client)
		if err != nil {
			problem(w, 503, "Catalog unavailable")
			return
		}
		moviesOnly := r.URL.Query().Get("view") == "movies"
		var items []plex.Item
		if moviesOnly {
			items, err = client.Movies(r.Context(), u.Sections)
		} else {
			items, err = client.Catalog(r.Context(), u.Sections)
		}
		if err != nil {
			problem(w, 503, "Catalog unavailable")
			return
		}
		itemSections := make(map[string]string, len(items))
		for _, item := range items {
			itemSections[item.Key] = item.Library
		}
		if key != "" {
			p.mu.Lock()
			if p.cache == nil {
				p.cache = map[string]catalogCache{}
			}
			now := time.Now()
			p.pruneCacheLocked(now)
			count := 0
			for k, cached := range p.cache {
				if k != key {
					count += cached.items
				}
			}
			_, exists := p.cache[key]
			if (!exists && len(p.cache) >= maxCatalogSessions) || count+len(items) > maxCachedItems {
				p.mu.Unlock()
				problem(w, 503, "Catalog cache at capacity")
				return
			}
			previous := p.cache[key]
			// Another tab may already have all series, artwork and preview data.
			if !moviesOnly || !exists || previous.token != u.ServerToken || !slices.Equal(previous.sections, u.Sections) {
				p.cache[key] = catalogCache{previewItems: previewSnapshot(items), previewUntil: now.Add(5 * time.Minute), client: client, token: u.ServerToken, sections: append([]string{}, u.Sections...), expires: now.Add(30 * time.Minute), items: len(items), itemSections: itemSections}
			}
			p.mu.Unlock()
		}
		keeps := p.keep.snapshot(p.config.ServerID)
		out := []Item{}
		for _, v := range items {
			typ := v.Type
			if typ == "show" {
				typ = "series"
			}
			item := Item{ID: v.Key, Title: v.Title, Year: v.Year, Type: typ, ParentID: v.ParentKey, Summary: v.Summary, Genres: v.Genres, Stars: []Person{}, Managed: false, Blocked: "Read-only catalog"}
			item.KeepBy = keeps[v.Key]
			if item.KeepBy == nil {
				item.KeepBy = []Person{}
			}
			item.Bytes = v.Bytes
			item.Files = v.Files
			item.Resolution = v.Resolution
			item.Codec = v.Codec
			item.Bitrate = v.Bitrate
			item.Audio = v.Audio
			item.Languages = v.Languages
			item.AddedAt = v.AddedAt
			for _, version := range v.MediaVersions {
				item.MediaVersions = append(item.MediaVersions, MediaVersion(version))
			}
			if v.Duration > 0 {
				item.Runtime = int(v.Duration / 60000)
			}
			if v.HasPoster {
				item.Poster = "/api/art/" + v.Key + "/poster"
			}
			if v.HasBackdrop {
				item.Backdrop = "/api/art/" + v.Key + "/backdrop"
			}
			out = append(out, item)
		}
		if moviesOnly {
			respond(w, 200, map[string]any{"items": out, "partial": true})
			return
		}
		unique := p.insights.apply(r.Context(), p.managers, items, out, u.ID)
		respond(w, 200, map[string]any{"items": out, "uniqueViewers": unique, "disk": p.capacity(u, items, keeps)})
		return
	}
	p.mu.Lock()
	p.pruneCacheLocked(time.Now())
	cached := p.cache[key]
	p.mu.Unlock()
	if key == "" || cached.client == nil || time.Now().After(cached.expires) || cached.token != u.ServerToken || !slices.Equal(cached.sections, u.Sections) {
		problem(w, 404, "Artwork unavailable")
		return
	}
	client := cached.client
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/api/art/"), "/")
	if len(parts) != 2 {
		problem(w, 404, "Artwork unavailable")
		return
	}
	body, ct, e := client.Artwork(r.Context(), u.Sections, parts[0], parts[1])
	if e != nil {
		problem(w, 404, "Artwork unavailable")
		return
	}
	defer body.Close()
	w.Header().Set("Content-Type", ct)
	_, _ = io.Copy(w, body)
}

type memberService interface {
	Members(*http.Request) ([]plexauth.Member, error)
	RequestAccess(*http.Request) error
	SetMember(*http.Request, string, string) error
}

func (p *production) memberHTTP(w http.ResponseWriter, r *http.Request) {
	svc, ok := p.auth.(memberService)
	if !ok || p.config.StateDir == "" {
		problem(w, 404, "Member management unavailable")
		return
	}
	var err error
	if r.URL.Path == "/api/members" && r.Method == "GET" {
		var members []plexauth.Member
		members, err = svc.Members(r)
		if err == nil {
			requests := []plexauth.Member{}
			for _, m := range members {
				if m.Status == "pending" {
					requests = append(requests, m)
				}
			}
			respond(w, 200, map[string]any{"members": members, "requests": requests})
			return
		}
	} else if r.Method == "POST" && r.URL.Path == "/api/members/import" {
		importer, ok := p.auth.(interface {
			ImportMembers(*http.Request) (int, error)
		})
		var input struct{}
		if !removalDecode(w, r, &input) {
			problem(w, 400, "Invalid member action")
			return
		}
		if !ok {
			problem(w, 404, "Member import unavailable")
			return
		}
		var count int
		count, err = importer.ImportMembers(r)
		if err == nil {
			respond(w, 200, map[string]int{"imported": count})
			return
		}
	} else if r.Method == "POST" && r.URL.Path == "/api/members/role" {
		role, ok := p.auth.(interface {
			SetDeletionAdmin(*http.Request, string, bool) error
		})
		var input struct {
			ID            string `json:"id"`
			DeletionAdmin *bool  `json:"deletionAdmin"`
		}
		if !removalDecode(w, r, &input) || input.DeletionAdmin == nil {
			problem(w, 400, "Invalid member action")
			return
		}
		if !ok {
			problem(w, 404, "Role management unavailable")
			return
		}
		err = role.SetDeletionAdmin(r, input.ID, *input.DeletionAdmin)
		if err == nil {
			respond(w, 200, map[string]bool{"ok": true})
			return
		}
	} else if r.Method == "POST" && r.URL.Path != "/api/members" {
		var input struct {
			ID string `json:"id"`
		}
		d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		d.DisallowUnknownFields()
		var extra any
		if d.Decode(&input) != nil || d.Decode(&extra) != io.EOF || (r.URL.Path == "/api/access-request" && input.ID != "") {
			problem(w, 400, "Invalid member action")
			return
		}
		switch r.URL.Path {
		case "/api/access-request":
			err = svc.RequestAccess(r)
		case "/api/members/approve":
			err = svc.SetMember(r, input.ID, "approved")
		case "/api/members/revoke":
			err = svc.SetMember(r, input.ID, "revoked")
			if err == nil {
				p.mu.Lock()
				clear(p.cache)
				p.mu.Unlock()
			}
		}
		if err == nil {
			respond(w, 200, map[string]bool{"ok": true})
			return
		}
	} else {
		problem(w, 405, "Method not allowed")
		return
	}
	switch {
	case errors.Is(err, plexauth.ErrAuth):
		problem(w, 401, "Sign in required")
	case errors.Is(err, plexauth.ErrForbidden):
		problem(w, 403, "Owner access required")
	case errors.Is(err, plexauth.ErrMemberInput):
		problem(w, 400, "Invalid member action")
	default:
		problem(w, 503, "Member state unavailable")
	}
}
