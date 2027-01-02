package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestEmailRender(t *testing.T) {
	m := resendMailer{origin: "https://example.invalid"}
	for _, owner := range []bool{false, true} {
		n := notice{Owner: owner, Created: time.Date(2027, 1, 2, 20, 0, 0, 0, time.UTC), Token: strings.Repeat("a", 32), Items: []string{"private-item"}}
		_, plain, markup := m.renderEmail(n)
		name, date := "request", "Jan 3, 2027"
		if owner {
			name, date = "owner", "Jan 2, 2027"
		}
		for _, s := range []string{plain, markup} {
			if strings.Contains(s, "private-item") || !strings.Contains(s, date) || !strings.Contains(s, "/#review="+n.Token) || strings.Contains(s, "%!") {
				t.Fatal("invalid email")
			}
		}
		if dir := os.Getenv("PURGE_EMAIL_PREVIEW_DIR"); dir != "" {
			if err := os.WriteFile(filepath.Join(dir, name+".html"), []byte(markup), 0600); err != nil {
				t.Fatal(err)
			}
		}
	}
}
