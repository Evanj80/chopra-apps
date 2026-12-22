package main

import (
	"crypto/hmac"
	"crypto/sha1" // coturn's TURN REST credential format
	"encoding/base64"
	"errors"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type iceServer struct {
	URLs       []string `json:"urls"`
	Username   string   `json:"username,omitempty"`
	Credential string   `json:"credential,omitempty"`
}

type settings struct {
	Other   string      `json:"other"`
	Servers []iceServer `json:"iceServers"`
}

type iceConfig struct {
	stun     []string
	turnURLs []string
	key      []byte
}

var turnURL = regexp.MustCompile(`^turns?:[a-zA-Z0-9.-]+:[0-9]{1,5}(\?transport=(tcp|udp))?$`)

func readICEConfig(urls, path string) (*iceConfig, error) {
	r := &iceConfig{}
	if raw := os.Getenv("STUN_URLS"); raw != "" {
		r.stun = strings.Split(raw, ",")
		valid := regexp.MustCompile(`^stun:[a-zA-Z0-9.-]+:([0-9]{1,5})$`)
		for _, u := range r.stun {
			m := valid.FindStringSubmatch(u)
			if m == nil {
				return nil, errors.New("invalid STUN_URLS")
			}
			port, _ := strconv.Atoi(m[1])
			if port < 1 || port > 65535 {
				return nil, errors.New("invalid STUN port")
			}
		}
		if urls == "" {
			return r, nil
		}
	}
	if urls == "" {
		return nil, nil
	}
	r.turnURLs = strings.Split(urls, ",")
	for _, u := range r.turnURLs {
		if !turnURL.MatchString(u) {
			return nil, errors.New("invalid TURN_URLS")
		}
	}
	data, err := os.ReadFile(path)
	r.key = []byte(strings.TrimSpace(string(data)))
	if err != nil || len(r.key) < 32 {
		return nil, errors.New("missing or short TURN key")
	}
	return r, nil
}

func (r *iceConfig) settings(other string) settings {
	s := settings{Other: other, Servers: []iceServer{}}
	if r != nil && len(r.stun) > 0 {
		s.Servers = append(s.Servers, iceServer{URLs: r.stun})
	}
	if r != nil && len(r.turnURLs) > 0 {
		user := strconv.FormatInt(time.Now().Add(2*time.Hour).Unix(), 10) + ":" + token()
		mac := hmac.New(sha1.New, r.key)
		mac.Write([]byte(user))
		s.Servers = append(s.Servers, iceServer{r.turnURLs, user, base64.StdEncoding.EncodeToString(mac.Sum(nil))})
	}
	return s
}

func publicHost(origin string) string {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || origin != "https://"+u.Host {
		return ""
	}
	return u.Host
}
