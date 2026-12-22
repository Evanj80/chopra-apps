# ChopraChat and ChopraShare

Design proposal · Updated December 17, 2026 · No deployment or server changes

## Local application build · December 17, 2026

[ChopraChat and ChopraShare](README.md) are available at separate local paths. Both use the same encrypted attachment protocol and support files up to 1 GB. Chat now includes photos, videos and file attachments. Pairing uses a pasteable one-time code. App and origin binding are implemented. STUN discovery is optional. The direct-only deployment leaves TURN disabled. The [deployment guide](DEPLOYMENT.md) supersedes the original release proposal.

## Local validation · December 17, 2026

The [local proof and reproduction steps](GUIDE.md#reproduce-the-verification) demonstrate Go WebAssembly TLS 1.3 with X25519MLKEM768 over WebRTC between Chrome and Firefox on the same Mac. Both creator roles and two Chrome tabs passed. Two isolated Firefox processes failed ICE connectivity before TLS. The proof uses a single local test protocol. Independent review and external networking remain open.

## Product

Two people open the same site. One clicks **Start a chat** or **Start sharing**, then sends a one-time code through a trusted private channel. The other pastes the code and clicks **Join**. Both can compare the 60-digit safety number or scan the other device’s verification QR. A checkmark records a manual confirmation on this device until the session ends. A new peer requires a new code. No account, contact list, nearby stranger discovery or inbox.

- **share.evanchopra.com** offers drag-and-drop and a mobile file picker. The receiver sees an encrypted offer with filename, size and type only after pairing. Accept or decline, show progress and cancellation, then verify completion before marking a file received. Support both directions. Never auto-open content.
- **chat.evanchopra.com** provides live one-to-one plain-text chat with delivery acknowledgements and an End button. No link previews, push notifications, search index or offline queue. Clear the view on exit. A refresh or lost session requires pairing again.
- Keep the two sites independent. A share code cannot join a chat. Use one reviewed client security module and one stateless signaling implementation, deployed separately per site. No shared cookies or cross-site session handoff.
- An unused invitation expires in three minutes. A join attempt consumes the offer. Both tabs must stay active. Test mobile background suspension and explain interruption in the UI. Local transfers still require initial access to the site and signaling service.

## Open-source decision

| Project | What to reuse or evaluate | Limit |
|---|---|---|
| [PairDrop](https://github.com/schlagmichdoch/PairDrop) | File offers, progress, browser compatibility and TURN deployment | GPL-3.0. Its nearby discovery, persistent pairing and public rooms diverge from this design. |
| [WebWormhole](https://github.com/saljam/webwormhole) | Closest example of one-time codes authenticating WebRTC signaling | BSD-3-Clause. The authors explicitly warn of experimental, unreviewed cryptography. |
| [transfer.zip](https://github.com/robinkarlberg/transfer.zip-web) | Browser transfer UX and streaming reference | AGPL-3.0. Restrict scope to live transfers. |
| [Go standard TLS library](https://pkg.go.dev/crypto/tls) | First candidate for end-to-end sessions. Compile Go for [browser WebAssembly](https://go.dev/wiki/WebAssembly) and transport TLS records over an ordered reliable data channel. | The TLS implementation is established. The browser transport adapter and code authentication need prototyping and review. |

No Signal wrapper or custom key exchange. Both people are online together, so the first design uses a fresh authenticated connection for each session. This gives up Signal’s continuous recovery from key compromise. End and re-pair with a fresh secret if a session is suspected compromised, once the devices are trustworthy again.

Build small purpose-specific interfaces. Reuse a reviewed cryptographic implementation, avoid maintaining a fork of an entire sharing app, and review licenses and corresponding source obligations before distribution. Build from pinned source with locked dependencies, record checksums and keep the release source available without operational secrets.

## Security requirements for both sites

**Target** — Anyone recording traffic now, including the proxy, signaling server or relay, should be unable to recover content later using a quantum computer. An active signaling server must be unable to silently substitute a peer when both devices run genuine client code and the pairing secret remains private.

1. Generate a random public room identifier and an independent 256-bit secret on the creating device using the browser CSPRNG. Encode both in one pasteable code. Send only the public identifier to signaling. Keep the secret out of HTTP requests, query strings, server logs and persistent app storage. Optional link and QR invites put it in a transient URL fragment. Always require an explicit Join action. Anyone holding the full code can attempt to join. A short PIN would require a separately reviewed password-authenticated design.
2. Establish a second, end-to-end TLS 1.3 connection inside the transport, with the two browsers as endpoints. The creator plays the TLS server role entirely on their device. SWAG terminates HTTPS for the website and signaling requests. Require [Go's X25519MLKEM768](https://go.dev/doc/go1.24#cryptotls) on both peers. This combines X25519 with [NIST ML-KEM-768](https://csrc.nist.gov/pubs/fips/203/final). Disable resumption and early data. Abort if the required group is unavailable. Test performance, WASM size, memory and compatibility before committing to this design.
3. Authenticate both peers with the invitation secret. A hybrid key exchange alone cannot identify the peer. Evaluate mutual proofs bound to the [TLS exporter](https://www.rfc-editor.org/rfc/rfc9266.html), distinct roles, site, protocol version and room. Never send the secret itself. Use a fresh ephemeral certificate per session and verify its pin using authenticated pairing information. Review the entire pairing design independently before release. Until both proofs pass, permit only bounded handshake frames and keep the application closed. Never accept a short user-chosen password for this design.
4. Send all chat, file offers, metadata and chunks inside that authenticated TLS stream, including over a relay. Use bounded frames, unique transfer IDs, explicit accept and cancel, backpressure, expected byte count and an authenticated end marker. Reject incomplete or inconsistent streams and clean up partial writes. Set conservative limits on browsers without streaming saves. Do not treat a disconnect as success.
5. Favor direct WebRTC data channels over LAN or internet. Use self-hosted STUN and [coturn](https://github.com/coturn/coturn) with temporary credentials and quotas for difficult NATs. A direct peer can learn network addresses. A relay sees traffic timing, endpoints and sizes. Confirm actual path in testing. Consider a relay-only privacy option. If a public TURN endpoint is infeasible, evaluate a bounded, in-memory encrypted WebSocket relay on 443 with no disk buffering. Do not claim universal connectivity.

### What a compromise exposes

- A compromised signaling or relay process alone can observe metadata, interfere or drop traffic. With genuine clients and correct pairing verification it cannot read the content. Serve static assets from separate read-only release directories in SWAG. Restrict backend routing to the four signaling paths and return only JSON or empty errors. Never render peer data as markup.
- Control of SWAG, the static app files, a build dependency or a TLS-terminating proxy can let an attacker supply code that copies plaintext on either device. A [script injection bug](https://developer.mozilla.org/en-US/docs/Web/Security/Attacks/XSS) can have the same effect without a server takeover. [Cloudflare proxying](https://developers.cloudflare.com/ssl/concepts/) would add a code-delivery trust dependency if enabled for these names. DNS-only service avoids that dependency but exposes the origin address.
- A later server compromise alone should not decrypt previously captured sessions if keys were discarded and the cryptography holds. A compromised device or recipient can retain content. Self-host all scripts and WASM, enforce a restrictive CSP and use immutable builds. For protection against malicious code delivery offer an independently verified signed client with a separate update trust path.

## Data retention

- Servers hold only transient routing and abuse-control state in RAM. No database, uploaded files, message history, code secrets, analytics, tracking pixels or session recording. Expire waiting rooms, bound pending connections and message sizes, rate-limit attempts in memory, and restrict signaling to its own Origin and schema.
- Use only the temporary access cookie for login. No localStorage, IndexedDB, service worker or app-generated history. Use no-store and no-referrer. Release keys and handles on end, page hide and permanent disconnect. A temporary network interruption may recover within 15 seconds while the channel stays open. Browser memory, clipboard history, screenshots, temporary files and deliberate downloads are outside the app's control.
- Disable access logging for these virtual hosts only. Review inherited error logging, SWAG security tooling, Docker logging drivers, TURN, syslog, crash reporting, swap, CDN and router retention. Prevent secrets from entering logs even on malformed input. Preserve other services' security controls. Test with synthetic markers and inspect metadata separately. Describe only verified retention behavior publicly.

## Release plan

Use the [deployment guide](DEPLOYMENT.md) for the implemented image, templates, authentication, TURN option and preflight. The day of deployment still requires live server inspection, backup, staging, testing and approval. No current DNS, certificate, router or server status is assumed.

## Release gates

- **Crypto proof first.** Two browser clients and a native Go reference peer. Verify the negotiated hybrid group, mutual channel binding, fresh keys on reconnect, wrong codes, identity substitution, replay, cross-site reuse, forced downgrade, third participant, and tampered files. No plaintext or usable keys at signaling or relay. Require independent review of the protocol integration before trusting sensitive content.
- **Product tests.** Chrome, Firefox, Safari and mobile. Same LAN, separate ISPs, cellular and forced relay. Empty and large files, Unicode filenames, cancellation, low memory, connection loss and simultaneous chat. Verify byte-for-byte equality and bounded memory.
- **Retention tests.** Send unique test markers in names, messages and files. Check browser storage, network traffic, container writes, logs, temporary directories and backups after completion, failure, restart and forced crash. Confirm no room survives restart and only intended deployment configuration persists.
- **Operational tests.** Verify both public names, HTTPS, invitation timeouts, renewal, abuse limits, relay restrictions, existing service health and a rehearsed rollback. Record results without real user data.
