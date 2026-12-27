# Chopra Apps

This repository contains three self hosted apps. [ChopraChat and ChopraShare](#choprachat-and-choprashare) connect two browsers for a private session. [Chopra Plex Purge](#chopra-plex-purge) helps members of a shared Plex library decide what to keep or remove.

## Chopra Plex Purge

Approved members can browse their authorized libraries, mark titles to keep and submit removal requests. **Insights** shows storage usage, viewing activity and titles imported more than six months ago with no recorded plays. When available, members can see who requested or watched a title.

**Live deletion is off by default.** When enabled, the owner or an authorized reviewer can approve a request. A 60 second cancellation window follows. The service then rechecks permissions and file matches before asking Radarr or Sonarr to delete the approved media.

### Try the local demo

The demo uses synthetic data and simulated sign in. Keep it on localhost. After installing the [development prerequisites](apps/plex-cleanup/README.md#local-development), run these commands from the repository root.

```sh
cd apps/plex-cleanup
npm ci --ignore-scripts
npm run build
PURGE_MODE=demo go run .
```

Open [the local demo](http://127.0.0.1:8788). See the [Purge guide](apps/plex-cleanup/README.md) and [private deployment instructions](apps/plex-cleanup/DEPLOYMENT.md) for setup and testing.

## ChopraChat and ChopraShare

Two people, two browsers, one live session. **ChopraChat** handles messages, photos, videos and attachments. **ChopraShare** transfers files up to 1 GB each. Both use the same end-to-end encryption. The server has no message database or file upload endpoint.

**Experimental and unaudited.** The post-quantum protection applies to key agreement. Certificate signatures use classical ECDSA. This project uses its own pairing protocol and has no Signal ratchet or long-term identity keys.

### How a session works

1. **Unlock.** The server checks the [site password](cmd/local/access.go). It controls access only. The browsers generate the encryption keys independently of that password.
2. **Invite.** The creator generates a 128-bit room ID, a 256-bit secret and a fresh P-256 certificate. The [invitation](web/invites.js) includes the ID, secret and SHA-256 certificate fingerprint. Of those three, only the ID goes to [signaling](cmd/local/main.go). Links carry the code in the [URL fragment](https://developer.mozilla.org/en-US/docs/Web/URI/Reference/Fragment). Share it privately. Anyone with access and the unused invite could join first within three minutes.
3. **Connect.** [Go WebAssembly](cmd/wasm/main.go) runs TLS 1.3 inside an ordered WebRTC data channel. Both browsers require `X25519MLKEM768` (group 4588), combining X25519 with [ML-KEM-768](https://csrc.nist.gov/pubs/fips/203/final). They reject classical-only negotiation and resumed sessions.
4. **Authenticate.** The joiner checks the certificate against the invitation. Both browsers [prove possession](internal/session/session.go) of the secret using HMAC-SHA256 over the app protocol, origin, role, room, certificate fingerprint and a [TLS channel binding](https://www.rfc-editor.org/rfc/rfc9266.html#section-2).
5. **Exchange.** The negotiated TLS cipher protects [messages](web/chat.js), file names, data and receipts. The [file receiver](web/share.js) checks the size and SHA-256 digest before confirming delivery. A checksum does not tell you whether opening the file is safe.

### Verify the recipient

Tap the session title to see the negotiated cipher and key exchange. Choose **Verify recipient**. Scan the other screen’s safety QR in person or compare all 60 digits over a trusted call. A mismatched safety QR ends the session automatically. **If the digits differ during a manual comparison, end the session.**

The [safety number](web/security.js) comes from SHA-256 of the channel binding. Each person marks the match locally. Verification expires with the session.

### What remains visible

Signaling holds WebRTC setup data in memory for up to three minutes. Locking the app cancels pending invites for that login. A connected peer session stays independent of the login until either user ends it. Network endpoints and relays can observe metadata such as IP addresses, timing and traffic volume. If STUN is enabled, the STUN operator sees your public address and port during discovery. An HTTPS proxy can see the shared login password and signaling data. Neither service needs the invite secret. Recipients can keep copies. A compromised host could serve altered JavaScript or WebAssembly. Reviewing this repository alone cannot establish which code a browser received.

### Run and audit

With Go 1.26.12 or newer installed, run `./scripts/password.sh` once, then `./run.sh`. Open [Chat](http://127.0.0.1:8787/chat/) or [Share](http://127.0.0.1:8787/share/) in two browsers.

Follow the [test setup](GUIDE.md#reproduce-the-verification), then run `go test -race ./...`, `npm test` and `npm run verify:e2e`. The [relay test](tests/e2e.mjs) inspects the inner TLS records after WebRTC decryption. See the [latest local results and limits](E2E-RESULTS.md).

[Deployment guide](DEPLOYMENT.md) · [MIT license](LICENSE) · [QR library notice](web/qr/LICENSE-MIT)
