package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/mail"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"chopra/plex-cleanup/internal/plexauth"
)

type resendMailer struct {
	Key, From string
	origin    string
	client    *http.Client
}

func validAddress(s string) bool {
	a, e := mail.ParseAddress(s)
	return e == nil && a.Address == s && len(s) <= 254 && !strings.ContainsAny(s, "\r\n")
}
func loadMailer(c plexauth.Config) *resendMailer {
	if !filepath.IsAbs(c.ApprovalFile) || !strings.HasPrefix(c.Origin, "https://") {
		return nil
	}
	f, e := removalPrivateFile(filepath.Join(filepath.Dir(c.ApprovalFile), "resend.json"), syscall.O_RDONLY)
	if e != nil {
		return nil
	}
	defer f.Close()
	m := &resendMailer{origin: c.Origin, client: &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	if json.NewDecoder(io.LimitReader(f, 4096)).Decode(m) != nil || !validAddress(m.From) || m.Key == "" {
		return nil
	}
	return m
}
func (m *resendMailer) send(ctx context.Context, n notice, to string) bool {
	subject, plain, markup := m.renderEmail(n)
	payload, _ := json.Marshal(map[string]any{"from": m.From, "to": []string{to}, "subject": subject, "text": plain, "html": markup})
	r, err := http.NewRequestWithContext(ctx, "POST", "https://api.resend.com/emails", bytes.NewReader(payload))
	if err != nil {
		return false
	}
	r.Header.Set("Authorization", "Bearer "+m.Key)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Idempotency-Key", "review-"+n.Token)
	res, err := m.client.Do(r)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	return res.StatusCode >= 200 && res.StatusCode < 300
}
func (p *production) mailLoop(ctx context.Context) {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			p.mailTick(ctx, now)
		}
	}
}

// Reserve one delivery under the queue lock. Network I/O runs outside it.
// A crash after acceptance reuses the same provider idempotency key.
func (p *production) mailTick(ctx context.Context, now time.Time) {
	var n notice
	var to, job string
	err := p.removals.update(now, func(d *removalDisk) error {
		for _, j := range d.Jobs {
			for i := range j.Alerts {
				a := &j.Alerts[i]
				if a.Next.IsZero() || now.Before(a.Next) || !a.active(j, now) || !now.Before(a.Created.Add(reviewHold)) {
					continue
				}
				to = d.Emails[a.Recipient]
				if !validAddress(to) {
					a.Next = time.Time{}
					continue
				}
				a.Attempts++
				a.Next = now.Add(time.Minute << min(a.Attempts-1, 6))
				n = *a
				job = j.ID
				return nil
			}
		}
		return nil
	})
	if err != nil || job == "" {
		return
	}
	auth, ok := p.auth.(removalAccessService)
	if !ok {
		return
	}
	approved, _, owner, e := auth.RemovalAccess(n.Recipient)
	if e != nil {
		return
	}
	if approved && (!n.Owner || owner) && !p.mailer.send(ctx, n, to) {
		return
	}
	_ = p.removals.update(now, func(d *removalDisk) error {
		if j := d.Jobs[job]; j != nil {
			for i, a := range j.Alerts {
				if a.Token == n.Token {
					j.Alerts[i].Next = time.Time{}
				}
			}
		}
		return nil
	})
}
