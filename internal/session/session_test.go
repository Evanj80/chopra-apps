package session

import (
	"crypto/tls"
	"errors"
	"io"
	"net"
	"testing"
	"time"
)

func TestHandshake(t *testing.T) {
	host, code, err := Create()
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, test := range []string{"success", "fresh handshake", "wrong secret", "wrong pin", "classical only"} {
		t.Run(test, func(t *testing.T) {
			guest, err := Join(code)
			if err != nil {
				t.Fatal(err)
			}
			left, right := net.Pipe()
			defer left.Close()
			defer right.Close()
			type result struct {
				proof Proof
				err   error
			}
			done := make(chan result, 1)
			go func() {
				defer left.Close()
				c, p, err := host.Connect(left)
				if err == nil {
					_, err = c.Write([]byte("ping"))
				}
				done <- result{p, err}
			}()
			switch test {
			case "wrong secret":
				guest.secret[0] ^= 1
			case "wrong pin":
				guest.pin[0] ^= 1
			case "classical only":
				right.SetDeadline(time.Now().Add(2 * time.Second))
				c := tls.Client(right, &tls.Config{MinVersion: tls.VersionTLS13, CurvePreferences: []tls.CurveID{tls.X25519}, NextProtos: []string{protocol}, InsecureSkipVerify: true})
				if err := c.Handshake(); err == nil {
					t.Fatal("classical downgrade accepted")
				}
				right.Close()
				r := <-done
				if r.err == nil || r.proof.Group != "" {
					t.Fatal("host accepted classical peer")
				}
				return
			}
			c, p, err := guest.Connect(right)
			if err != nil {
				right.Close()
				r := <-done
				if test == "wrong pin" && errors.Is(err, ErrPin) && r.err != nil {
					return
				}
				if test == "wrong secret" && errors.Is(r.err, ErrPair) {
					return
				}
				t.Fatalf("guest %v, host %v", err, r.err)
			}
			if test != "success" && test != "fresh handshake" {
				t.Fatal("invalid peer accepted")
			}
			var buf [4]byte
			if _, err := io.ReadFull(c, buf[:]); err != nil || string(buf[:]) != "ping" {
				t.Fatal("payload failed", err)
			}
			r := <-done
			if r.err != nil || p != r.proof || p.GroupID != 4588 || p.Group != "X25519MLKEM768" || seen[p.Fingerprint] {
				t.Fatal("invalid negotiated proof", p, r)
			}
			seen[p.Fingerprint] = true
		})
	}
}

func TestAppBinding(t *testing.T) {
	for _, tc := range []struct {
		name, creator, joiner, origin string
		ok                            bool
	}{
		{"chat", "chat", "chat", "http://localhost", true},
		{"share", "share", "share", "http://localhost", true},
		{"cross app", "chat", "share", "http://localhost", false},
		{"different origin", "chat", "chat", "http://localhost:80", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			host, code, err := Create()
			if err != nil {
				t.Fatal(err)
			}
			peer, err := Join(code)
			if err != nil {
				t.Fatal(err)
			}
			host.Service, host.Origin = tc.creator, "http://localhost"
			peer.Service, peer.Origin = tc.joiner, tc.origin
			a, b := net.Pipe()
			done := make(chan error, 1)
			// Keep a successful connection open until both peers clear their
			// handshake deadlines. Close immediately on error to unblock reads.
			go func() {
				_, _, err := host.Connect(a)
				if err != nil {
					a.Close()
				}
				done <- err
			}()
			_, _, guestErr := peer.Connect(b)
			if guestErr != nil {
				b.Close()
			}
			hostErr := <-done
			a.Close()
			b.Close()
			if (guestErr == nil) != tc.ok || (hostErr == nil) != tc.ok {
				t.Fatalf("host %v guest %v", hostErr, guestErr)
			}
		})
	}
}
