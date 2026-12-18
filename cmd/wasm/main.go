//go:build js && wasm

package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"hash"
	"io"
	"net"
	"sync"
	"syscall/js"
	"unicode/utf8"

	"localproof/internal/session"
)

const maxBlock = 64 * 1024
const maxChunk = 12 * 1024
const (
	message byte = 1
	block   byte = 2
	receipt byte = 3
	control byte = 4
	chunk   byte = 5
)

// Each page is single-use. net.Pipe provides deadlines and stream semantics.
// Go never waits for WebRTC inside a JavaScript callback.
type link struct {
	peer        *session.Peer
	service     string
	hashes      [2]hash.Hash
	raw, bridge net.Conn
	input       chan []byte
	done        chan struct{}
	once        sync.Once
	send        chan packet
}
type packet struct {
	kind byte
	data []byte
}

func emit(kind string, values ...any) { js.Global().Call("proofEvent", kind, js.ValueOf(values)) }

func (l *link) stop(reason string) {
	l.once.Do(func() {
		close(l.done)
		l.raw.Close()
		l.bridge.Close()
		emit("failed", reason)
	})
}
func (l *link) pumpIn() {
	for {
		select {
		case <-l.done:
			return
		case b := <-l.input:
			if _, err := l.bridge.Write(b); err != nil {
				return
			}
		}
	}
}
func (l *link) pumpOut() {
	buf := make([]byte, maxChunk)
	for {
		n, err := l.bridge.Read(buf)
		if err != nil {
			return
		}
		jsbuf := js.Global().Get("Uint8Array").New(n)
		js.CopyBytesToJS(jsbuf, buf[:n])
		if !js.Global().Call("proofWire", jsbuf).Bool() {
			l.stop("Data channel unavailable or full.")
			return
		}
	}
}
func (l *link) run() {
	go l.pumpIn()
	go l.pumpOut()
	c, p, err := l.peer.Connect(l.raw)
	l.peer = nil
	if err != nil {
		switch {
		case errors.Is(err, session.ErrPair):
			l.stop("Pairing code mismatch.")
		case errors.Is(err, session.ErrPin):
			l.stop("Certificate pin mismatch.")
		default:
			l.stop("Hybrid TLS handshake failed.")
		}
		return
	}
	emit("verified", p.Version, p.Group, int(p.GroupID), p.Cipher, p.Fingerprint)
	go l.receive(c)
	// One outstanding user payload per direction. Only a matching full hash
	// from the authenticated peer counts as successful delivery.
	var pending []byte
	for {
		select {
		case <-l.done:
			return
		case pkt := <-l.send:
			switch pkt.kind {
			case control, chunk:
				if err := writePacket(c, pkt.kind, pkt.data); err != nil {
					l.stop("File stream interrupted.")
					return
				}
			case receipt:
				if pending == nil || !bytes.Equal(pending, pkt.data) {
					l.stop("Receipt mismatch.")
					return
				}
				emit("confirmed", hex.EncodeToString(pending))
				pending = nil
			case message, block:
				if pending != nil {
					l.stop("Previous transfer still pending.")
					return
				}
				if pkt.kind == block {
					rand.Read(pkt.data)
				}
				sum := sha256.Sum256(pkt.data)
				pending = sum[:]
				emit("sent", int(pkt.kind), len(pkt.data), hex.EncodeToString(pending))
				if err := writePacket(c, pkt.kind, pkt.data); err != nil {
					l.stop("Send failed.")
					return
				}
			}
		}
	}
}

// A single TLS Write per frame keeps concurrent acknowledgements and user
// writes serialized by tls.Conn. Length and type are encrypted too.
func writePacket(w io.Writer, kind byte, b []byte) error {
	f := make([]byte, 5+len(b))
	f[0] = kind
	binary.BigEndian.PutUint32(f[1:5], uint32(len(b)))
	copy(f[5:], b)
	_, err := w.Write(f)
	return err
}
func (l *link) receive(c net.Conn) {
	defer l.stop("Encrypted stream closed or failed authentication.")
	var head [5]byte
	for {
		if _, err := io.ReadFull(c, head[:]); err != nil {
			return
		}
		n := binary.BigEndian.Uint32(head[1:])
		k := head[0]
		if !validFrame(l.service, k, n) {
			return
		}
		data := make([]byte, n)
		if _, err := io.ReadFull(c, data); err != nil {
			return
		}
		if k == control {
			if !utf8.Valid(data) {
				return
			}
			emit("control", string(data))
			continue
		}
		if k == chunk {
			out := js.Global().Get("Uint8Array").New(len(data))
			js.CopyBytesToJS(out, data)
			emit("chunk", out)
			continue
		}
		if k == receipt {
			select {
			case <-l.done:
				return
			case l.send <- packet{k, data}:
			}
			continue
		}
		text := ""
		if k == message {
			if !utf8.Valid(data) {
				return
			}
			text = string(data)
		}
		sum := sha256.Sum256(data)
		emit("received", int(k), len(data), hex.EncodeToString(sum[:]), text)
		if writePacket(c, receipt, sum[:]) != nil {
			return
		}
	}
}
func validFrame(service string, k byte, n uint32) bool {
	if service != "lab" && (k == control || k == chunk) {
		return (k == control && n > 0 && n <= 4096) || (k == chunk && n > 8 && n <= 32768+8)
	}
	return service != "share" && ((k == receipt && n == 32) || (k == message && n > 0 && n <= 4096) || (service == "lab" && k == block && n == maxBlock))
}

func main() {
	service := "lab"
	if path := js.Global().Get("location").Get("pathname").String(); path == "/chat/" || path == "/share/" {
		service = path[1 : len(path)-1]
	}

	var p *session.Peer
	var l *link
	js.Global().Set("proofAPI", js.FuncOf(func(_ js.Value, args []js.Value) any {
		switch args[0].String() {
		case "close":
			p = nil
			if l != nil {
				go l.stop("Disconnected.")
				l = nil
			}
			return true
		case "create":
			if l != nil || p != nil {
				return ""
			}
			peer, code, err := session.Create()
			if err != nil {
				return ""
			}
			p = peer
			return code
		case "join":
			if l != nil || p != nil {
				return ""
			}
			peer, err := session.Join(args[1].String())
			if err != nil {
				return ""
			}
			p = peer
			return peer.Room
		case "open":
			if l != nil || p == nil {
				return false
			}
			raw, bridge := net.Pipe()
			p.Service = service
			p.Origin = js.Global().Get("location").Get("origin").String()
			l = &link{service: service, peer: p, raw: raw, bridge: bridge, input: make(chan []byte, 64), done: make(chan struct{}), send: make(chan packet, 32)}
			p = nil
			go l.run()
			return true
		case "wire":
			n := args[1].Get("byteLength").Int()
			if l == nil || n < 1 || n > maxChunk {
				return false
			}
			b := make([]byte, n)
			js.CopyBytesToGo(b, args[1])
			select {
			case l.input <- b:
				return true
			default:
				return false
			}
		case "hash":
			// Two streaming SHA-256 states for simultaneous send and receive.
			if l == nil || service == "lab" {
				return false
			}
			side := args[1].Int()
			if side < 0 || side > 1 {
				return false
			}
			switch args[2].String() {
			case "reset":
				l.hashes[side] = sha256.New()
			case "update":
				n := args[3].Get("byteLength").Int()
				if n < 1 || n > 32768 || l.hashes[side] == nil {
					return false
				}
				buf := make([]byte, n)
				js.CopyBytesToGo(buf, args[3])
				l.hashes[side].Write(buf)
			case "finish":
				if l.hashes[side] == nil {
					return false
				}
				sum := l.hashes[side].Sum(nil)
				l.hashes[side] = nil
				return hex.EncodeToString(sum)
			default:
				return false
			}
			return true
		case "file":
			if l == nil || service == "lab" {
				return false
			}
			var pkt packet
			if args[1].Type() == js.TypeString {
				pkt = packet{control, []byte(args[1].String())}
			} else {
				n := args[1].Get("byteLength").Int()
				if !validFrame(service, chunk, uint32(n)) {
					return false
				}
				pkt = packet{chunk, make([]byte, n)}
				js.CopyBytesToGo(pkt.data, args[1])
			}
			if !validFrame(service, pkt.kind, uint32(len(pkt.data))) {
				return false
			}
			select {
			case l.send <- pkt:
				return true
			default:
				return false
			}
		case "send":
			if l == nil {
				return false
			}
			var pkt packet
			if args[1].String() != "" {
				pkt = packet{message, []byte(args[1].String())}
				if !validFrame(service, message, uint32(len(pkt.data))) {
					return false
				}
			} else {
				if service != "lab" {
					return false
				}
				pkt = packet{block, make([]byte, maxBlock)}
			}
			select {
			case l.send <- pkt:
				return true
			default:
				return false
			}
		}
		return false
	}))
	select {}
}
