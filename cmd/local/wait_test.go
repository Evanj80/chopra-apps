package main

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"
)

func TestWaitWindows(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := &server{rooms: make(map[string]*room)}
		const id = "abcdefghijklmnopqrstuv"
		type result struct{ Token, SDP string }
		call := func(path, key, sdp string, want int) result {
			t.Helper()
			b, _ := json.Marshal(map[string]string{"room": id, "token": key, "sdp": sdp})
			w := httptest.NewRecorder()
			s.signal(w, httptest.NewRequest("POST", "/"+path, bytes.NewReader(b)))
			if w.Code != want {
				t.Fatalf("%s returned %d, wanted %d", path, w.Code, want)
			}
			var got result
			if want == 200 {
				if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
					t.Fatal(err)
				}
			}
			return got
		}
		start := time.Now()
		first := call("publish", "", "v=0 offer", 200)
		next := call("wait", first.Token, "", 200)
		if next.Token == "" || next.Token == first.Token || next.SDP != "" || time.Since(start) != 60*time.Second {
			t.Fatal("first wait did not rotate after one minute")
		}
		call("wait", first.Token, "", 409)
		last := call("wait", next.Token, "", 200)
		if last.Token == "" || last.Token == next.Token || time.Since(start) != 120*time.Second {
			t.Fatal("second window failed")
		}
		guest := call("take", "", "", 200)
		call("take", "", "", 409)
		call("answer", guest.Token, "v=0 answer", 200)
		call("answer", guest.Token, "v=0 replay", 409)
		// Deliver a guest answer queued between two requests.
		if call("wait", last.Token, "", 200).SDP != "v=0 answer" {
			t.Fatal("queued answer lost")
		}
		call("wait", last.Token, "", 409)
		// Reusing this synthetic room ID also exercises the old expiry timer.
		host := call("publish", "", "v=0 test", 200)
		next = call("wait", host.Token, "", 200)
		if next.Token == "" {
			t.Fatal("no continuation")
		}
		time.Sleep(121 * time.Second)
		call("take", "", "", 409)
		call("wait", next.Token, "", 409)
	})
}
