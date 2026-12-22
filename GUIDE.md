# Local setup and testing

See the [cryptography overview](README.md), [deployment and rollback guide](DEPLOYMENT.md) and [design notes](PLAN.md).

## Try the apps

Run these commands from the repository root with Go 1.26.12 or newer. Run the password script only for initial setup or rotation. Restart the server after rotation.

```sh
./scripts/password.sh
./run.sh
```

Use the exact address printed. Control-C stops the server in that terminal. For a different port use `PORT=8788 ./run.sh`. The lab is disabled by default and excluded from the Docker assets.

Open [ChopraChat](http://127.0.0.1:8787/chat/) or [ChopraShare](http://127.0.0.1:8787/share/) in Chrome. The preview serves both apps on your computer’s loopback address. Use synthetic or non-sensitive data while the protocol is under review.

1. Enter the app password. Click **Start a chat** or **Start sharing**. Send the link privately, copy the code, show the QR or use your device’s share sheet when available.
2. Open the same app in Firefox or another tab. Follow a link, scan the QR, or paste the invitation. Click **Join** within three minutes. A join attempt consumes the invitation. A phone cannot reach your computer via its own loopback address. Phone testing needs a reachable HTTPS deployment.
3. Tap the title at the top, choose **Verify recipient** and compare safety numbers before sharing. Keep both tabs open.
4. Chat supports plain text, emoji, local timestamps, multiline input, delivery receipts and attachments. On desktop, press Enter to send or Shift+Enter for a new line. A receipt confirms arrival in the other browser. It says nothing about whether the person read it. Click or tap a message to see its timestamp. The latest 500 text messages stay available during the session.
5. In either app, select, paste or drop files. The recipient reviews the name and size and accepts or declines each offer. You can queue several files, transfer in both directions and cancel an active transfer. Save anything you want to keep before ending the session.
6. **End session** clears both views when the peer disconnects. Refreshing or leaving also closes the connection. A temporary WebRTC interruption gets up to 15 seconds to recover while the data channel stays open. A closed session cannot be resumed. There is no offline mailbox or account.

### Passwords and invitations

- The shared site password controls access to each app. It travels to the authentication process over HTTPS in production. Only a salted PBKDF2-HMAC-SHA256 verifier with 600,000 rounds is kept on disk. The browser gets an opaque, HttpOnly, SameSite=Strict session cookie. Production requires Secure cookies. The server expires sessions after four hours, on lock, on successful replacement of a login cookie or on restart. This cancels invitations still waiting for a guest or an answer. A new login cannot use an old login’s pending tokens. Click the lock icon on the start screen to revoke access for this browser in that app. Ending a conversation clears the conversation and keeps the site unlocked. A connected WebRTC session is independent of later login expiry.
- The one-time invitation is a separate secret. A password holder still needs that invitation to join. Someone with both before pairing can race the intended guest. Check the safety number with each other over a trusted channel before sending anything. Once paired there is no third participant slot. Neither a leaked password nor a used invitation alone provides the ephemeral traffic keys to decrypt a recorded session. Trustworthy browser code and endpoints remain essential.
- QR encoding and decoding use the self-hosted [QR module](web/qr/README.md). Camera frames stay on the device. Only same-origin, same-app invitations are accepted. The link carries the code after [the fragment marker](https://developer.mozilla.org/en-US/docs/Web/URI/Reference/Fragment). The browser omits this fragment from HTTP requests. The app removes it from the address bar, carries it through unlock and waits for an explicit Join. The full link may remain in messaging services, clipboard managers, history sync, camera apps or screenshots. Send it privately. Never include the reusable password in the link.

### Verify a recipient

During a session, tap the title to see the negotiated browser-to-browser TLS version, key exchange, group ID and cipher. The panel opens only after both the handshake and the invitation checks succeed. The website's HTTPS certificate is separate.

1. Both people open **Verify recipient**. Each screen shows the same safety number, in twelve groups of five digits.
2. In person, use **Scan QR code** on one device to scan the safety QR on the other. At a distance, compare every group via a trusted call. Copying a number can leave it in clipboard history. Comparing via the session being checked cannot establish that the other person is the intended recipient.
3. After a match, tap **Mark as verified**. The checkmark is local. The other person does their own comparison. To remove the checkmark, open **View safety number** and tap **Clear verification**.
4. Scanning a safety QR from another session immediately ends the connection and cancels transfers. If you compare digits manually and they differ, end the session yourself. Contact the other person separately before pairing again. A fresh pairing produces a new number. Verification is optional and lasts only for the current session.

See the [session security panel](screenshots/chat-security-mobile.png) and [safety number screen](screenshots/chat-verify-mobile.png) from a synthetic test.

The [Signal safety number flow](https://support.signal.org/hc/en-us/articles/360007060632-What-is-a-safety-number-and-why-do-I-see-that-it-changed) inspired this interface. These apps use a session fingerprint without persistent identity keys. The safety QR contains a version, app, role and public comparison number. The role lets the scanner detect its own code. Scans run locally and never navigate to scanned URLs. A match is meaningful only when both clients are trustworthy and the comparison channel is independent.

### Appearance

Both apps use the device theme by default. The sun or moon button switches light and dark mode before pairing. This choice is passed between app links as a theme-only fragment. No theme setting is saved to browser storage.

Run `npm run test:design` to check phone and desktop layouts and capture synthetic [screenshots](screenshots/). The phone view uses Chrome touch emulation.

## Where data goes

The local preview binds to IPv4 loopback. It serves local assets and temporarily holds WebRTC offers, answers, room IDs and one-time signaling tokens in RAM. The two apps and lab have separate room maps. Unused rooms expire after three minutes. While waiting, the creator renews its request every 60 seconds with a fresh one-use token. Renewals never extend the original expiration. There is no application access log, analytics service, database, upload API or message queue. The local process prints its listening address and may report operational errors.

Both browsers run Go WebAssembly over an ordered WebRTC data channel. Chat and Share have distinct invitation prefixes, TLS application protocols and authentication contexts bound to the app and origin. TLS protects file offers, filenames, contents, chat and receipts. The signaling service cannot see those payloads under the trusted-client assumptions below. By default the connection uses local ICE candidates without an external relay. An optional STUN server sees address discovery requests. It does not carry the session payload. Production can supply short-lived TURN credentials. Peers may learn each other's network addresses.

## File limits and previews

- The maximum is **1 GB per file**, measured as 1,000,000,000 bytes. Files stream in 32 KiB chunks with a maximum of eight unacknowledged chunks per direction. The receiver checks the announced size, ordered offsets and final SHA-256 digest. The sender requires an encrypted matching receipt. The apps remove directional overrides and unsafe path characters from names and keep the final suffix when shortening a name. Media previews require a matching file header. A checksum and a recognized header do not detect malicious content.
- Above 64 MiB, browsers with a supported file picker offer **Accept & save**. The recipient chooses a destination first. The browser stages writes and the app closes the writable file after verification. Declining or canceling stops the transfer. A newly created empty placeholder can remain if the transfer fails.
- Other transfers are held as browser-managed blobs until removal or disconnection. Up to 1 GB of unsaved browser-buffered files can be held at once. Browsers may use temporary disk space. Low-memory devices may fail below this limit. **Download** saves a recipient-controlled copy. **Remove** clears an item from the local view and releases its object URL.
- Chat previews supported PNG, JPEG, GIF, WebP, MP4, WebM and MOV attachments up to 64 MiB after transfer verification. Decoding depends on the browser. Other formats are download-only. Integrity verification does not certify that a file is safe to open.

## Check what an intermediary sees

Run `npm run verify:e2e` in the project directory to exercise the shared encryption module via the isolated test lab. It builds the app, starts a separate loopback server, and pairs Chrome with Firefox through a third browser. That browser terminates both WebRTC connections, so the test can inspect the inner TLS records after WebRTC removes its transport encryption. This is a test fixture only. The ordinary demo still uses direct WebRTC.

The test stops its own server before generating fresh messages, checks delivery in both directions, compares two encryptions of the same message and tries to replay a previously accepted record. Each successful run replaces the [verification report](E2E-RESULTS.md) with synthetic digests and observations. It does not save raw traffic or key material. The report includes the tested WASM hash and UTC timestamp. A failed run exits with an error and leaves the last successful report unchanged.

## Reproduce the verification

The server and encryption module use only the Go standard library and the Go toolchain's own WebAssembly helper. The module requires Go 1.26.12 or newer so the local build uses at least the patch level of the pinned Docker build. The script builds the local server and browser module into the ignored .build directory. Rebuild after Go edits. Refresh both pages after browser source edits.

On a fresh machine the browser tests require Node 20+, Google Chrome and the test dependencies below. Docker tests also require Docker Compose, OpenSSL 3 and curl. Playwright is test-only.

```sh
npm ci --ignore-scripts
PLAYWRIGHT_BROWSERS_PATH="$PWD/.build/browsers" ./node_modules/.bin/playwright install firefox
```

The test runner starts isolated services with random credentials and stops them afterward. After installing the test dependencies, run the following commands from the repository root.

```sh
GOCACHE="$PWD/.build/go-cache" go test -race -v ./...
npm test
npm run test:large
npm run verify:e2e
scripts/build.sh
npm run test:containers
npm run test:late-join
npm run test:containers:large
scripts/test-turn.sh
```

The runner opens temporary profiles. It uses the installed Chrome browser and Playwright's Firefox. Set SCREENSHOT=1 to capture the empty screen and a successful run with synthetic data in .build. The suite never screenshots an invitation.

Use `npm run test:apps` for just the two application tests. The larger test generates a temporary file under the OS temporary directory, uses a real browser file stream in a disposable Chrome profile and removes test data. Allow a few GB of free space. It substitutes the native save picker with a test file handle to avoid interaction with your personal Downloads folder. The app itself never opens private browser storage for transfers.

### Local verification on macOS

| Test | Result |
|---|---|
| Password and QR tests | HTTPS tests rejected unauthenticated access, wrong origins and stale cookies. QR decoding, a synthetic camera, link through password entry, explicit join and reuse rejection passed. |
| Docker tests | Two non-root, read-only app containers behind Nginx. Restart invalidated login, no backend ports published and service log output empty during local tests. |
| Chat and Share browser tests | Passed on Chrome and Firefox. Checked the hybrid handshake, matching safety numbers, plaintext markers, download bytes, session clearing, browser storage and four setup POSTs for immediate pairing. Each additional wait window requires one more POST. |
| Chat with attachments | Passed PNG and WebM previews, Unicode, multiline and plain-text messages, delivery acknowledgements, simultaneous transfers, cancellation and queue recovery. |
| 1 GB boundary in Share | Chrome accepted 1,000,000,000 bytes and the independently hashed saved file matched. It rejected 1,000,000,001 bytes before publishing an offer. |
| Application and origin isolation | Cross-app and changed-origin handshakes rejected in native Go tests. The UI also rejects a code for another app. |
| Chrome 159.0.8154.110 ↔ Firefox 162.0, both creator roles | Passed. Both negotiated TLS 1.3, group 4588 and TLS_CHACHA20_POLY1305_SHA256. |
| Matching exporter IDs, UTF-8 message and random 65,536-byte block in each direction | Passed. The sender verified the recipient's full SHA-256 receipt. |
| Wrong secret, wrong certificate pin and a modified encrypted record | Rejected in browser tests. |
| Two Chrome tabs, no network instrumentation | Passed. A third tab could not reuse the invitation and ending the session disconnected the peer. |
| Fresh handshake and rejection of an X25519-only TLS client | Passed in native Go tests using the same session package. |
| Two isolated Playwright Firefox processes | Failed WebRTC ICE connectivity before TLS. Use Chrome with Firefox or two Chrome tabs here. |
| Playwright's standalone Chromium headless shell | Stalled while creating a peer connection on this Mac. The test runner uses the installed Chrome instead. |

## What the test measures

- [internal/session/session.go](internal/session/session.go) generates a fresh ECDSA certificate, 128-bit room ID and independent 256-bit invitation secret. The code contains the room ID, secret and SHA-256 certificate pin. Only the room ID goes to signaling, alongside ordinary SDP and short-lived request tokens. The joiner verifies the exact certificate against the pin instead of using the public CA system.
- The Go peers restrict TLS to 1.3 and to X25519MLKEM768. They check the negotiated [ConnectionState.CurveID](https://pkg.go.dev/crypto/tls#ConnectionState), protocol and absence of resumption. They authenticate their roles, room, pin and [TLS exporter binding](https://www.rfc-editor.org/rfc/rfc9266.html) with the invitation secret. The apps show 60 decimal digits from the SHA-256 hash of the binding, interpreted as a big-endian integer modulo 10⁶⁰ with leading zeroes preserved. The diagnostic lab still shows the first 96 bits in hexadecimal.
- [cmd/wasm/main.go](cmd/wasm/main.go) bridges an ordered reliable data channel to Go TLS through net.Pipe. It encrypts frame lengths, payloads and receipts. The two apps use [shell.js](web/shell.js) for pairing and signaling, [chat.js](web/chat.js) for chat, and [share.js](web/share.js) for attachments. [app.js](web/app.js) remains the standalone lab UI. [cmd/local/main.go](cmd/local/main.go) exchanges one offer and answer per room in memory and has no application message or upload endpoint.
- [tests/browsers.mjs](tests/browsers.mjs) independently parses the TLS ServerHello bytes passed to RTCDataChannel.send. It verifies the TLS version, group 4588 and 1,120-byte hybrid key share. It checks that a unique plaintext marker is absent from outgoing channel bytes, that the invite secret is absent from signaling POST bodies and that no additional POSTs occur during transfers. The corruption test flips a byte after Go encryption and before WebRTC transport. A separate two-tab test uses the unmodified data channel.
- [internal/session/session_test.go](internal/session/session_test.go) checks the Go handshake in isolation, including a real classical-only TLS client. Native tests and browser tests cover different boundaries.

## Scope

This demonstrates interoperability and negotiated hybrid key exchange. It does not establish a formal security guarantee. The application pairing protocol is experimental and has no independent audit. The certificate signature is classical. The design relies on a secret invitation sent over a trusted channel, trustworthy browser code and uncompromised endpoints. It does not provide Signal's ratchet or recovery after compromise.

There are no application access logs, message database, external scripts or browser storage APIs for messages. Closing the page cannot guarantee erasure of clipboard history, browser memory, crash reports or OS artifacts. No forensic retention audit was performed. Internet traversal, Safari, physical mobile devices and the Unraid deployment remain outside this local test. Narrow layouts were tested with a 390-pixel browser viewport. See [PLAN.md](PLAN.md) for the broader design.
