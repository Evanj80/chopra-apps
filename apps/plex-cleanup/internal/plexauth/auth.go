package plexauth

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

var ErrAuth = errors.New("authentication unavailable")

type Config struct {
	Origin, ServerURL, ServerID, ClientID, ApprovalFile, StateDir string
	Libraries                                                     []string
}
type Identity struct {
	Email           string   `json:"-"`
	ID              string   `json:"id"`
	Name            string   `json:"name"`
	Owner           bool     `json:"owner"`
	DeletionAdmin   bool     `json:"deletionAdmin"`
	Approved        bool     `json:"approved"`
	Eligible        bool     `json:"eligible"`
	AccessRequested bool     `json:"accessRequested"`
	Sections        []string `json:"-"`
	ServerToken     string   `json:"-"`
}
type approvals struct {
	Owner    string   `json:"ownerId"`
	Approved []string `json:"approvedIds"`
}
type pending struct {
	Pin     int64
	Expires time.Time
}
type session struct {
	Token    string
	Expires  time.Time
	Identity Identity
	Checked  time.Time
}
type rate struct {
	At    time.Time
	Count int
}
type flight struct {
	done chan struct{}
	err  error
}
type Auth struct {
	cfg          Config
	client       *http.Client
	api          string
	mu           sync.Mutex
	pending      map[string]pending
	sessions     map[string]session
	rates        map[string]rate
	verifySlots  chan struct{}
	requestSlots chan struct{}
	flights      map[string]*flight
	store        *memberStore
}

func random() string {
	var b [32]byte
	if _, e := rand.Read(b[:]); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b[:])
}
func New(c Config, client *http.Client) (*Auth, error) {
	o, e := url.Parse(c.Origin)
	if e != nil || o.Scheme != "https" || o.Host == "" || o.User != nil || o.Path != "" || o.RawQuery != "" || o.Fragment != "" {
		return nil, ErrAuth
	}
	s, e := url.Parse(c.ServerURL)
	if e != nil || (s.Scheme != "https" && s.Scheme != "http") || s.Host == "" || s.User != nil || s.RawQuery != "" || s.Fragment != "" || (s.Path != "" && s.Path != "/") {
		return nil, ErrAuth
	}
	if c.ServerID == "" || c.ClientID == "" || c.ApprovalFile == "" || len(c.Libraries) == 0 {
		return nil, ErrAuth
	}
	for _, id := range c.Libraries {
		if !validID(id) {
			return nil, ErrAuth
		}
	}
	if _, e = readApprovals(c.ApprovalFile); e != nil {
		return nil, ErrAuth
	}
	if client == nil {
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.Proxy = nil
		client = &http.Client{Timeout: 8 * time.Second, Transport: tr}
	}
	cp := *client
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
	cp.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	if cp.Timeout == 0 {
		cp.Timeout = 8 * time.Second
	}
	var store *memberStore
	if c.StateDir != "" {
		store, e = openMemberStore(c.StateDir)
		if e != nil {
			return nil, ErrAuth
		}
	}
	return &Auth{store: store, cfg: c, client: &cp, api: "https://plex.tv", pending: map[string]pending{}, sessions: map[string]session{}, rates: map[string]rate{}, verifySlots: make(chan struct{}, 4), requestSlots: make(chan struct{}, 8), flights: map[string]*flight{}}, nil
}
func validID(s string) bool {
	if len(s) == 0 || len(s) > 19 || s[0] == '0' {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	_, err := strconv.ParseInt(s, 10, 64)
	return err == nil
}
func readApprovals(file string) (approvals, error) {
	var a approvals
	f, e := os.Open(file)
	if e != nil {
		return a, ErrAuth
	}
	defer f.Close()
	st, e := f.Stat()
	if e != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0077 != 0 || st.Size() > 65536 {
		return a, ErrAuth
	}
	d := json.NewDecoder(io.LimitReader(f, 65537))
	d.DisallowUnknownFields()
	if d.Decode(&a) != nil || !validID(a.Owner) || len(a.Approved) > 1000 {
		return a, ErrAuth
	}
	seen := map[string]bool{}
	for _, id := range a.Approved {
		if !validID(id) || seen[id] {
			return a, ErrAuth
		}
		seen[id] = true
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return a, ErrAuth
	}
	return a, nil
}
func (a *Auth) request(ctx context.Context, method, endpoint, token string, out any) error {
	select {
	case a.requestSlots <- struct{}{}:
		defer func() { <-a.requestSlots }()
	default:
		return ErrAuth
	}
	req, e := http.NewRequestWithContext(ctx, method, endpoint, nil)
	if e != nil {
		return ErrAuth
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Plex-Client-Identifier", a.cfg.ClientID)
	req.Header.Set("X-Plex-Product", "Chopra Plex Purge")
	if token != "" {
		req.Header.Set("X-Plex-Token", token)
	}
	resp, e := a.client.Do(req)
	if e != nil {
		return ErrAuth
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ErrAuth
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, (8<<20)+1))
	if err != nil || len(b) > 8<<20 {
		return ErrAuth
	}
	if ident, ok := out.(*machineIdentity); ok {
		b = bytes.TrimSpace(b)
		if len(b) == 0 {
			return ErrAuth
		}
		if b[0] == '<' {
			var x struct {
				XMLName xml.Name `xml:"MediaContainer"`
				ID      string   `xml:"machineIdentifier,attr"`
			}
			if xml.Unmarshal(b, &x) != nil || x.ID == "" {
				return ErrAuth
			}
			ident.ID = x.ID
		} else {
			var x struct {
				Container struct {
					ID string `json:"machineIdentifier"`
				} `json:"MediaContainer"`
			}
			if json.Unmarshal(b, &x) != nil || x.Container.ID == "" {
				return ErrAuth
			}
			ident.ID = x.Container.ID
		}
		return nil
	}
	if json.Unmarshal(b, out) != nil {
		return ErrAuth
	}
	return nil
}

type machineIdentity struct{ ID string }

func cookie(w http.ResponseWriter, name, value string, max int, same http.SameSite) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", Secure: true, HttpOnly: true, SameSite: same, MaxAge: max})
}
func (a *Auth) Start(w http.ResponseWriter, r *http.Request) {
	host, _, e := net.SplitHostPort(r.RemoteAddr)
	if e != nil {
		host = r.RemoteAddr
	}
	a.mu.Lock()
	a.prune()
	now := time.Now()
	v := a.rates[host]
	if now.Sub(v.At) > time.Minute {
		v = rate{At: now}
	}
	if v.Count >= 5 || (len(a.rates) >= 1024 && v.Count == 0) || len(a.pending) >= 256 {
		a.mu.Unlock()
		http.Error(w, "Too many sign-in attempts", 429)
		return
	}
	v.Count++
	a.rates[host] = v
	a.mu.Unlock()
	var pin struct {
		ID   int64  `json:"id"`
		Code string `json:"code"`
	}
	// Strong PINs are requested with a query flag. The code is only used in the hosted sign-in flow.
	if a.request(r.Context(), "POST", a.api+"/api/v2/pins?strong=true", "", &pin) != nil || pin.ID == 0 || pin.Code == "" {
		http.Error(w, "Sign-in unavailable", 503)
		return
	}
	state := random()
	a.mu.Lock()
	a.prune()
	if len(a.pending) >= 256 {
		a.mu.Unlock()
		http.Error(w, "Sign-in capacity reached", 503)
		return
	}
	a.pending[state] = pending{pin.ID, time.Now().Add(5 * time.Minute)}
	a.mu.Unlock()
	cookie(w, "purge_oauth", state, 300, http.SameSiteLaxMode)
	q := url.Values{"clientID": {a.cfg.ClientID}, "code": {pin.Code}, "context[device][product]": {"Chopra Plex Purge"}, "forwardUrl": {a.cfg.Origin + "/auth/callback?state=" + state}}
	http.Redirect(w, r, "https://app.plex.tv/auth#?"+q.Encode(), http.StatusSeeOther)
}
func (a *Auth) Callback(w http.ResponseWriter, r *http.Request) {
	c, e := r.Cookie("purge_oauth")
	state := r.URL.Query().Get("state")
	if e != nil || len(state) != 64 || subtle.ConstantTimeCompare([]byte(c.Value), []byte(state)) != 1 {
		http.Error(w, "Invalid sign-in", 400)
		return
	}
	a.mu.Lock()
	p, ok := a.pending[state]
	delete(a.pending, state)
	a.mu.Unlock()
	cookie(w, "purge_oauth", "", -1, http.SameSiteLaxMode)
	if !ok || time.Now().After(p.Expires) {
		http.Error(w, "Sign-in expired", 400)
		return
	}
	var result struct {
		AuthToken string `json:"authToken"`
	}
	if a.request(r.Context(), "GET", fmt.Sprintf("%s/api/v2/pins/%d", a.api, p.Pin), "", &result) != nil || result.AuthToken == "" {
		http.Error(w, "Sign-in not completed", 401)
		return
	}
	identity, e := a.verify(r.Context(), result.AuthToken)
	if e != nil {
		http.Error(w, "Membership could not be verified", 403)
		return
	}
	if old, e := r.Cookie("purge_session"); e == nil {
		a.mu.Lock()
		delete(a.sessions, old.Value)
		a.mu.Unlock()
	}
	key := random()
	a.mu.Lock()
	a.prune()
	if len(a.sessions) >= 256 {
		a.mu.Unlock()
		http.Error(w, "Sign-in capacity reached", 503)
		return
	}
	a.sessions[key] = session{Token: result.AuthToken, Expires: time.Now().Add(8 * time.Hour), Identity: identity, Checked: time.Now()}
	a.mu.Unlock()
	cookie(w, "purge_session", key, 8*3600, http.SameSiteLaxMode)
	http.Redirect(w, r, a.cfg.Origin+"/", http.StatusSeeOther)
}
func (a *Auth) prune() {
	now := time.Now()
	for k, v := range a.rates {
		if now.Sub(v.At) > time.Minute {
			delete(a.rates, k)
		}
	}
	for k, p := range a.pending {
		if now.After(p.Expires) {
			delete(a.pending, k)
		}
	}
	for k, s := range a.sessions {
		if now.After(s.Expires) {
			delete(a.sessions, k)
		}
	}
}
func (a *Auth) verify(ctx context.Context, token string) (Identity, error) {
	var none Identity
	select {
	case a.verifySlots <- struct{}{}:
		defer func() { <-a.verifySlots }()
	default:
		return none, ErrAuth
	}
	approval, e := readApprovals(a.cfg.ApprovalFile)
	if e != nil {
		return none, ErrAuth
	}
	var u struct {
		ID       int64  `json:"id"`
		Title    string `json:"title"`
		Username string `json:"username"`
		Email    string `json:"email"`
	}
	if a.request(ctx, "GET", a.api+"/api/v2/user", token, &u) != nil || u.ID <= 0 {
		return none, ErrAuth
	}
	var resources []struct {
		ClientIdentifier string `json:"clientIdentifier"`
		Provides         string `json:"provides"`
		AccessToken      string `json:"accessToken"`
	}
	if a.request(ctx, "GET", a.api+"/api/v2/resources?includeHttps=1", token, &resources) != nil {
		return none, ErrAuth
	}
	found := false
	serverToken := ""
	for _, res := range resources {
		if res.ClientIdentifier == a.cfg.ServerID && strings.Contains(","+res.Provides+",", ",server,") {
			found = true
			serverToken = res.AccessToken
		}
	}
	if !found || serverToken == "" || strings.ContainsAny(serverToken, "\r\n") {
		return none, ErrAuth
	}
	base := strings.TrimRight(a.cfg.ServerURL, "/")
	// Plex /identity is normally unauthenticated and commonly returns XML.
	// Verify the configured server before sending any server credential to it.
	var ident machineIdentity
	if a.request(ctx, "GET", base+"/identity", "", &ident) != nil || ident.ID != a.cfg.ServerID {
		return none, ErrAuth
	}
	var sections struct {
		MediaContainer struct {
			Directory []struct {
				Key string `json:"key"`
			} `json:"Directory"`
		} `json:"MediaContainer"`
	}
	if a.request(ctx, "GET", base+"/library/sections", serverToken, &sections) != nil {
		return none, ErrAuth
	}
	allowed := map[string]bool{}
	for _, s := range a.cfg.Libraries {
		allowed[s] = true
	}
	ids := []string{}
	seen := map[string]bool{}
	for _, d := range sections.MediaContainer.Directory {
		if allowed[d.Key] && !seen[d.Key] {
			ids = append(ids, d.Key)
			seen[d.Key] = true
		}
	}
	if len(ids) == 0 {
		return none, ErrAuth
	}
	id := fmt.Sprint(u.ID)

	name := u.Title
	if name == "" || name == id || strings.Contains(name, "@") {
		name = u.Username
	}
	if name == "" || name == id || strings.Contains(name, "@") {
		name = "Name unavailable"
	}
	return a.applyApproval(Identity{ID: id, Email: u.Email, Name: name, Eligible: true, Sections: ids, ServerToken: serverToken}, approval), nil
}

// Check verifies membership for each request. Concurrent checks for the same
// session share a verification, while different sessions never share results.
func (a *Auth) Check(r *http.Request) (Identity, error) {
	var none Identity
	c, e := r.Cookie("purge_session")
	if e != nil {
		return none, ErrAuth
	}
	a.mu.Lock()
	s, ok := a.sessions[c.Value]
	if !ok || time.Now().After(s.Expires) {
		a.mu.Unlock()
		return none, ErrAuth
	}
	if f := a.flights[c.Value]; f != nil {
		a.mu.Unlock()
		select {
		case <-f.done:
			if f.err != nil {
				return none, ErrAuth
			}
			return a.checkedApproval(c.Value)
		case <-r.Context().Done():
			return none, ErrAuth
		}
	}
	f := &flight{done: make(chan struct{})}
	a.flights[c.Value] = f
	a.mu.Unlock()

	id, err := a.verify(r.Context(), s.Token)
	a.mu.Lock()
	current, still := a.sessions[c.Value]
	if err != nil || !still || time.Now().After(current.Expires) || (current.Identity.Approved && !id.Approved) {
		delete(a.sessions, c.Value)
		f.err = ErrAuth
	} else {
		current.Identity = id
		current.Checked = time.Now()
		a.sessions[c.Value] = current
	}
	delete(a.flights, c.Value)
	close(f.done)
	a.mu.Unlock()
	if f.err != nil {
		return none, ErrAuth
	}
	return a.checkedApproval(c.Value)
}

// checkedApproval re-reads the approval file even for a shared verification or
// cached artwork check, and confirms the session has not been logged out.
func (a *Auth) checkedApproval(key string) (Identity, error) {
	var none Identity
	approval, err := readApprovals(a.cfg.ApprovalFile)
	a.mu.Lock()
	defer a.mu.Unlock()
	s, ok := a.sessions[key]
	if err != nil || !ok || time.Now().After(s.Expires) {
		delete(a.sessions, key)
		return none, ErrAuth
	}
	id := s.Identity
	id = a.applyApproval(id, approval)
	if s.Identity.Approved && !id.Approved {
		delete(a.sessions, key)
		return none, ErrAuth
	}
	s.Identity = id
	a.sessions[key] = s
	return id, nil
}

func (a *Auth) Logout(w http.ResponseWriter, r *http.Request) {
	if c, e := r.Cookie("purge_session"); e == nil {
		a.mu.Lock()
		delete(a.sessions, c.Value)
		a.mu.Unlock()
	}
	cookie(w, "purge_session", "", -1, http.SameSiteLaxMode)
}

// CheckArtwork caches verified membership for at most 15 seconds for image
// fan-out. The approval file and session are checked on every image request.
func (a *Auth) CheckArtwork(r *http.Request) (Identity, error) {
	var none Identity
	c, e := r.Cookie("purge_session")
	if e != nil {
		return none, ErrAuth
	}
	a.mu.Lock()
	s, ok := a.sessions[c.Value]
	a.mu.Unlock()
	if !ok || time.Now().After(s.Expires) {
		return none, ErrAuth
	}
	if time.Since(s.Checked) > 15*time.Second {
		return a.Check(r)
	}
	return a.checkedApproval(c.Value)
}
