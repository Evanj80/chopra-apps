// Package session is the proof's transport-independent TLS and pairing layer.
// The signaling server never imports this package.
package session

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"math/big"
	"net"
	"strings"
	"time"
)

const protocol = "localproof-v1"

var encoding = base64.RawURLEncoding.Strict()

type Peer struct {
	Room    string
	Service string
	Origin  string
	secret  [32]byte
	pin     [32]byte
	cert    *tls.Certificate // Only the creator has a private key.
}

func Create() (*Peer, string, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, "", err
	}
	now := time.Now()
	t := &x509.Certificate{
		SerialNumber: big.NewInt(1), NotBefore: now.Add(-time.Minute),
		NotAfter: now.Add(10 * time.Minute), KeyUsage: x509.KeyUsageDigitalSignature,
		ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, t, t, &key.PublicKey, key)
	if err != nil {
		return nil, "", err
	}
	var id [16]byte
	rand.Read(id[:])
	p := &Peer{Room: encoding.EncodeToString(id[:]), pin: sha256.Sum256(der),
		cert: &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}}
	rand.Read(p.secret[:])
	return p, p.Room + "." + encoding.EncodeToString(p.secret[:]) + "." + encoding.EncodeToString(p.pin[:]), nil
}

func Join(code string) (*Peer, error) {
	parts := strings.Split(code, ".")
	bad := errors.New("invalid invitation")
	if len(parts) != 3 {
		return nil, bad
	}
	p := &Peer{Room: parts[0]}
	var id [16]byte
	for i, dst := range [][]byte{id[:], p.secret[:], p.pin[:]} {
		b, err := encoding.DecodeString(parts[i])
		if err != nil || len(b) != len(dst) || encoding.EncodeToString(b) != parts[i] {
			return nil, bad
		}
		copy(dst, b)
	}
	return p, nil
}

type Proof struct {
	Version, Group, Cipher, Fingerprint string
	GroupID                             uint16
}

var ErrPair = errors.New("pairing code mismatch")
var ErrPin = errors.New("certificate pin mismatch")
var ErrPolicy = errors.New("hybrid TLS 1.3 required")

// Connect accepts a single ordered, reliable, bidirectional stream.
// The caller closes raw on error. No application stream is exposed before authentication.
func (p *Peer) Connect(raw net.Conn) (*tls.Conn, Proof, error) {
	alpn, context := protocol, protocol
	switch p.Service {
	case "chat", "share":
		alpn = "tandem-" + p.Service + "-v1"
		if p.Origin == "" {
			return nil, Proof{}, ErrPolicy
		}
		context = alpn + "\x00" + p.Origin
	case "lab", "":
	default:
		return nil, Proof{}, ErrPolicy
	}
	cfg := &tls.Config{
		MinVersion: tls.VersionTLS13, MaxVersion: tls.VersionTLS13,
		CurvePreferences: []tls.CurveID{tls.X25519MLKEM768},
		NextProtos:       []string{alpn}, SessionTicketsDisabled: true,
	}
	var c *tls.Conn
	host := p.cert != nil
	if host {
		cfg.Certificates = []tls.Certificate{*p.cert}
		c = tls.Server(raw, cfg)
	} else {
		// This private, one-session certificate has no DNS identity or CA.
		// Replace Web PKI checks with an exact DER pin from the invitation.
		cfg.InsecureSkipVerify = true
		cfg.VerifyConnection = func(s tls.ConnectionState) error {
			if len(s.PeerCertificates) != 1 || sha256.Sum256(s.PeerCertificates[0].Raw) != p.pin {
				return ErrPin
			}
			return nil
		}
		c = tls.Client(raw, cfg)
	}
	if err := raw.SetDeadline(time.Now().Add(15 * time.Second)); err != nil {
		return nil, Proof{}, err
	}
	if err := c.Handshake(); err != nil {
		return nil, Proof{}, err
	}
	s := c.ConnectionState()
	if !s.HandshakeComplete || s.DidResume || s.Version != tls.VersionTLS13 ||
		s.CurveID != tls.X25519MLKEM768 || s.NegotiatedProtocol != alpn {
		return nil, Proof{}, ErrPolicy
	}
	// RFC 9266 channel binding, authenticated in both directions with
	// separate roles. This application-level exchange is experimental.
	binding, err := s.ExportKeyingMaterial("EXPORTER-Channel-Binding", nil, 32)
	if err != nil {
		return nil, Proof{}, err
	}
	prove := func(role string) []byte {
		h := hmac.New(sha256.New, p.secret[:])
		io.WriteString(h, context+"\x00"+role+"\x00"+p.Room+"\x00")
		h.Write(p.pin[:])
		h.Write(binding)
		return h.Sum(nil)
	}
	check := func(role string) error {
		var token [32]byte
		if _, err := io.ReadFull(c, token[:]); err != nil {
			return err
		}
		if !hmac.Equal(token[:], prove(role)) {
			return ErrPair
		}
		return nil
	}
	if host {
		if err := check("join"); err != nil {
			return nil, Proof{}, err
		}
		if _, err := c.Write(prove("create")); err != nil {
			return nil, Proof{}, err
		}
	} else {
		if _, err := c.Write(prove("join")); err != nil {
			return nil, Proof{}, err
		}
		if err := check("create"); err != nil {
			return nil, Proof{}, err
		}
	}
	if err := raw.SetDeadline(time.Time{}); err != nil {
		return nil, Proof{}, err
	}
	id := sha256.Sum256(binding)
	fingerprint := hex.EncodeToString(id[:12]) // retain the diagnostic lab format
	if p.Service == "chat" || p.Service == "share" {
		// Take 60 decimal digits from the full hash (about 199 bits). This
		// display value is never used as an invitation or an encryption key.
		digits := strings.Repeat("0", 60) + new(big.Int).SetBytes(id[:]).String()
		fingerprint = digits[len(digits)-60:]
	}
	return c, Proof{tls.VersionName(s.Version), s.CurveID.String(), tls.CipherSuiteName(s.CipherSuite),
		fingerprint, uint16(s.CurveID)}, nil
}
