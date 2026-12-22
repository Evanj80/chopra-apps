// One-shot WebRTC signaling. Only the loopback preview also serves static files.
package main

import (
	"bufio"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

const lifetime = 3 * time.Minute
const waitWindow = 60 * time.Second

type room struct {
	offer           string
	host, guest     string
	taken           bool
	answer          chan struct{}
	reply           string
	creator, joiner *login
	expires         time.Time
	timer           *time.Timer
}
type server struct {
	sync.Mutex
	rooms map[string]*room
	auth  *access
}

func token() string {
	b := make([]byte, 24)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

var validID = regexp.MustCompile("^[a-zA-Z0-9_-]{22}$")

// All room fields except the notification channel are protected by the server lock.
func (s *server) removeLocked(id string, r *room) {
	delete(s.rooms, id)
	r.timer.Stop()
	r.offer, r.reply, r.host, r.guest = "", "", "", ""
	close(r.answer)
}

func (s *server) revoke(l *login) {
	s.Lock()
	defer s.Unlock()
	for id, r := range s.rooms {
		if r.creator == l || r.joiner == l {
			s.removeLocked(id, r)
		}
	}
}

func (s *server) discard(id string, r *room) {
	s.Lock()
	defer s.Unlock()
	if s.rooms[id] == r {
		s.removeLocked(id, r)
	}
}

// Enforce expiry even if the cleanup timer has not been scheduled yet.
func (s *server) activeLocked(id string) *room {
	r := s.rooms[id]
	if r == nil {
		return nil
	}
	now := time.Now()
	if !now.Before(r.expires) || (r.creator != nil && !now.Before(r.creator.expires)) ||
		(r.joiner != nil && !now.Before(r.joiner.expires)) {
		s.removeLocked(id, r)
		return nil
	}
	return r
}

func (s *server) signal(w http.ResponseWriter, req *http.Request) {
	var data struct{ Room, Token, SDP string }
	if !decode(w, req, &data, 64<<10) || !validID.MatchString(data.Room) {
		w.WriteHeader(400)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	out := json.NewEncoder(w)
	id := data.Room
	s.Lock()
	// Recheck after reading the body, serialized with pending-room revocation.
	var user *login
	if s.auth != nil {
		user = s.auth.current(req)
		if user == nil {
			s.Unlock()
			w.WriteHeader(401)
			return
		}
	}
	r := s.activeLocked(id)
	switch req.URL.Path {
	case "/publish":
		if r == nil && len(s.rooms) < 32 && strings.HasPrefix(data.SDP, "v=0") {
			key := token()
			r = &room{offer: data.SDP, host: key, creator: user, expires: time.Now().Add(lifetime), answer: make(chan struct{}, 1)}
			s.rooms[id] = r
			r.timer = time.AfterFunc(lifetime, func() { s.discard(id, r) })
			s.Unlock()
			if err := out.Encode(map[string]string{"token": key}); err != nil {
				s.discard(id, r)
			}
			return
		}
	case "/wait":
		if r != nil && r.creator == user && r.host != "" && data.Token == r.host {
			r.host = ""
			s.Unlock()
			select {
			case <-time.After(waitWindow):
				// End each idle HTTP request well before an edge proxy timeout.
				// Only the current waiter can continue. Keep the original expiry
				// and any answer that arrived at the poll boundary.
				next := token()
				s.Lock()
				if s.activeLocked(id) != r {
					s.Unlock()
					w.WriteHeader(410)
					return
				}
				r.host = next
				s.Unlock()
				if err := out.Encode(map[string]string{"token": next}); err != nil {
					s.discard(id, r)
				}
				return
			case <-r.answer:
				s.Lock()
				if s.activeLocked(id) != r {
					s.Unlock()
					w.WriteHeader(410)
					return
				}
				answer := r.reply
				s.removeLocked(id, r)
				s.Unlock()
				out.Encode(map[string]string{"sdp": answer})
			case <-req.Context().Done():
				s.discard(id, r)
			}
			return
		}
	case "/take":
		if r != nil && !r.taken {
			key, offer := token(), r.offer
			r.taken = true
			r.joiner = user
			r.guest = key
			r.offer = ""
			s.Unlock()
			if err := out.Encode(map[string]string{"token": key, "sdp": offer}); err != nil {
				s.discard(id, r)
			}
			return
		}
	case "/answer":
		if r != nil && r.joiner == user && r.guest != "" && r.guest == data.Token && strings.HasPrefix(data.SDP, "v=0") {
			r.reply = data.SDP
			r.answer <- struct{}{}
			r.guest = ""
			s.Unlock()
			out.Encode(struct{}{})
			return
		}
	}
	s.Unlock()
	w.WriteHeader(409)
}

func decode(w http.ResponseWriter, r *http.Request, data any, limit int64) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	return dec.Decode(data) == nil && dec.Decode(new(any)) == io.EOF
}

type site struct {
	origin, other, app string
	access             *access
	ice                *iceConfig
	rooms              server
}

func (s *site) endpoint(w http.ResponseWriter, r *http.Request, path string) {
	if path == "check" && r.Method == "GET" {
		if !s.access.valid(r) {
			w.WriteHeader(401)
			return
		}
		w.WriteHeader(204)
		return
	}
	if path == "settings" && r.Method == "GET" {
		// Do not expose settings to sibling sites sharing the parent's cookie site.
		if from := r.Header.Get("Origin"); from != "" && from != s.origin {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if site := r.Header.Get("Sec-Fetch-Site"); site != "" && site != "same-origin" && site != "none" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		if !s.access.valid(r) {
			w.WriteHeader(401)
			return
		}
		if !s.access.api.allow(time.Now(), 80, 100*time.Millisecond) {
			w.WriteHeader(429)
			return
		}
		json.NewEncoder(w).Encode(s.ice.settings(s.other))
		return
	}
	if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" || r.Header.Get("Origin") != s.origin {
		w.WriteHeader(403)
		return
	}
	switch path {
	case "login":
		s.access.unlock(w, r)
		return
	case "logout":
		s.access.logout(w, r)
		return
	case "publish", "take", "answer", "wait":
		if !s.access.valid(r) {
			w.WriteHeader(401)
			return
		}
		if !s.access.api.allow(time.Now(), 80, 100*time.Millisecond) {
			w.WriteHeader(429)
			return
		}
		http.StripPrefix("/"+s.app, http.HandlerFunc(s.rooms.signal)).ServeHTTP(w, r)
	default:
		w.WriteHeader(404)
	}
}

type service struct {
	host  string
	sites map[string]*site
	local bool
	lab   *server
}

func newSite(app, origin, other string, v *verifier, ice *iceConfig) *site {
	s := &site{origin: origin, other: other, app: app, access: newAccess(v, "chopra-"+app, strings.HasPrefix(origin, "https://")), ice: ice, rooms: server{rooms: make(map[string]*room)}}
	s.rooms.auth = s.access
	s.access.onRevoke = s.rooms.revoke
	return s
}

func (h *service) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Cross-Origin-Opener-Policy", "same-origin")
	w.Header().Set("Cross-Origin-Resource-Policy", "same-origin")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self' 'wasm-unsafe-eval'; style-src 'self'; connect-src 'self'; img-src 'self' data: blob:; media-src blob:; base-uri 'none'; frame-ancestors 'none'; form-action 'none'")
	if r.Host != h.host || r.URL.RawQuery != "" || r.URL.RawPath != "" {
		w.WriteHeader(403)
		return
	}
	if h.local && r.Method == "GET" {
		h.localFile(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	app, path, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if s := h.sites[app]; s != nil {
		s.endpoint(w, r, path)
		return
	}
	if h.lab != nil && r.Method == "POST" && r.Header.Get("Origin") == "http://"+h.host && r.Header.Get("Content-Type") == "application/json" {
		h.lab.signal(w, r)
		return
	}
	w.WriteHeader(404)
}

func (h *service) localFile(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path
	switch path {
	case "/":
		http.Redirect(w, r, "/chat/", 302)
		return
	case "/chat", "/share":
		http.Redirect(w, r, path+"/", 302)
		return
	case "/chat/", "/share/":
		s := h.sites[strings.Trim(path, "/")]
		if !s.access.valid(r) {
			http.ServeFile(w, r, "web/signin.html")
			return
		}
		http.ServeFile(w, r, "web/shell.html")
		return
	case "/chat/settings", "/share/settings":
		w.Header().Set("Content-Type", "application/json")
		h.sites[strings.Split(path, "/")[1]].endpoint(w, r, "settings")
		return
	case "/chat.svg", "/share.svg", "/signin.js", "/signin.css", "/logo.svg":
		http.ServeFile(w, r, "web"+path)
		return
	}
	if h.lab != nil {
		switch path {
		case "/lab/":
			http.ServeFile(w, r, "web/index.html")
			return
		case "/app.js", "/style.css":
			http.ServeFile(w, r, "web"+path)
			return
		}
	}
	if !h.sites["chat"].access.valid(r) && !h.sites["share"].access.valid(r) && h.lab == nil {
		w.WriteHeader(401)
		return
	}
	switch path {
	case "/shell.css", "/shell.js", "/chat.js", "/share.js", "/invites.js", "/qr.js", "/security.js", "/qr/index.js", "/qr/decode.js":
		http.ServeFile(w, r, "web"+path)
	case "/proof.wasm", "/wasm_exec.js":
		if path == "/proof.wasm" {
			w.Header().Set("Content-Type", "application/wasm")
		}
		http.ServeFile(w, r, ".build"+path)
	default:
		w.WriteHeader(404)
	}
}

func main() {
	if len(os.Args) != 2 {
		log.Fatal("expected serve, preview or hash")
	}
	mode := os.Args[1]
	if mode == "hash" {
		scanner := bufio.NewScanner(os.Stdin)
		if !scanner.Scan() || len(scanner.Bytes()) < 10 || len(scanner.Bytes()) > 512 {
			log.Fatal("use a password of 10 to 512 bytes")
		}
		fmt.Println(hashPassword(scanner.Text()))
		return
	}
	h := &service{sites: make(map[string]*site)}
	var ln net.Listener
	switch mode {
	case "preview":
		hash := os.Getenv("PASSWORD_FILE")
		if hash == "" {
			hash = "secrets/password.hash"
		}
		v, err := readVerifier(hash)
		if err != nil {
			log.Fatal(err, ". Run scripts/password.sh first.")
		}
		port := os.Getenv("PORT")
		if port == "" {
			port = "8787"
		}
		ln, err = net.Listen("tcp4", "127.0.0.1:"+port)
		if err != nil {
			log.Fatal(err)
		}
		h.host = ln.Addr().String()
		// Preview supports optional STUN discovery only. No relay credentials.
		direct, err := readICEConfig("", "")
		if err != nil {
			log.Fatal(err)
		}
		h.local = true
		for _, app := range []string{"chat", "share"} {
			h.sites[app] = newSite(app, "http://"+h.host, "", v, direct)
		}
		if os.Getenv("ENABLE_TEST_LAB") == "1" {
			h.lab = &server{rooms: make(map[string]*room)}
		}
		fmt.Printf("Local apps running at http://%s/\n", h.host)
	case "serve":
		app, origin, other := os.Getenv("APP_MODE"), os.Getenv("PUBLIC_ORIGIN"), os.Getenv("OTHER_ORIGIN")
		h.host = publicHost(origin)
		if h.host == "" || publicHost(other) == "" || origin == other || (app != "chat" && app != "share") {
			log.Fatal("expected an app mode and two distinct HTTPS origins")
		}
		v, err := readVerifier("/run/secrets/password.hash")
		if err != nil {
			log.Fatal(err)
		}
		ice, err := readICEConfig(os.Getenv("TURN_URLS"), "/run/secrets/turn.key")
		if err != nil {
			log.Fatal(err)
		}
		h.sites[app] = newSite(app, origin, other, v, ice)
		ln, err = net.Listen("tcp4", ":8080")
		if err != nil {
			log.Fatal(err)
		}
	default:
		log.Fatal("invalid mode")
	}
	log.Fatal((&http.Server{Handler: h, ErrorLog: log.New(io.Discard, "", 0), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: waitWindow + 20*time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8192}).Serve(ln))
}
