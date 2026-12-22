package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"
)

// Use synthetic in-process logins so tests never need persistent cookies or
// real network addresses. The production handlers still validate each cookie.
func TestPendingInvitesFollowLogin(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		const origin = "https://chat.example.test"
		s := newSite("chat", origin, "https://share.example.test", nil, nil)
		issue := func(d time.Duration) *http.Cookie {
			key := token()
			s.access.sessions[key] = &login{expires: time.Now().Add(d), timer: time.AfterFunc(d, func() { s.access.revoke(key) })}
			return s.access.cookie(key, 0)
		}
		host, guest, other := issue(time.Hour), issue(time.Hour), issue(time.Hour)
		const id = "abcdefghijklmnopqrstuv"
		request := func(c *http.Cookie, path, key string) *httptest.ResponseRecorder {
			data, _ := json.Marshal(map[string]string{"room": id, "token": key, "sdp": "v=0 synthetic"})
			r := httptest.NewRequest("POST", origin+"/chat/"+path, bytes.NewReader(data))
			r.AddCookie(c)
			r.Header.Set("Origin", origin)
			r.Header.Set("Content-Type", "application/json")
			w := httptest.NewRecorder()
			s.endpoint(w, r, path)
			return w
		}
		call := func(c *http.Cookie, path, key string, want int) string {
			t.Helper()
			w := request(c, path, key)
			if w.Code != want {
				t.Fatalf("%s got %d, want %d", path, w.Code, want)
			}
			var reply struct{ Token string }
			if want == 200 {
				if err := json.Unmarshal(w.Body.Bytes(), &reply); err != nil {
					t.Fatal(err)
				}
			}
			return reply.Token
		}
		first := call(host, "publish", "", 200)
		call(other, "wait", first, 409)
		wait := make(chan int, 1)
		go func() { wait <- request(host, "wait", first).Code }()
		synctest.Wait()
		if len(wait) != 0 {
			t.Fatal("expected pending wait")
		}
		call(host, "logout", "", 204)
		if <-wait != 410 {
			t.Fatal("pending wait not canceled")
		}
		call(host, "publish", "", 401)
		call(guest, "take", "", 409)

		host = issue(time.Hour)
		next := call(host, "publish", "", 200)
		key := call(guest, "take", "", 200)
		call(other, "answer", key, 409)
		call(guest, "answer", key, 200)
		call(guest, "logout", "", 204)
		call(host, "wait", next, 409)

		short := issue(time.Second)
		call(short, "publish", "", 200)
		time.Sleep(2 * time.Second)
		synctest.Wait()
		call(other, "take", "", 409)
		if len(s.rooms.rooms) != 0 {
			t.Fatal("expired room retained")
		}
	})
}
