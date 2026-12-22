# Local end-to-end encryption check

Passed on 2026-12-22T18:36:33.256Z. Run `npm run verify:e2e` to repeat this test with fresh synthetic data.

WASM SHA-256 `3b06c2d08e3922704762c3a2e271ccf6c67faed850a541b34a75a6bf52d23fb5`

## Observations

- Chrome 159.0.8154.113 and Firefox 162.0 with an isolated Chrome relay.
- Both clients loaded the same Go WASM build. Both displayed the same TLS exporter fingerprint.
- The relay saw a TLS 1.3 ServerHello with group 4588 (X25519MLKEM768) and a 1,120-byte key share.
- Four local setup POSTs. No literal invitation secret found in page request URLs, headers, bodies or relayed handshake bytes.
- Temporary server exited and its port refused connections before any payload was generated.
- Chrome → Firefox passed. The same message arrived twice with its expected SHA-256. The two encrypted records differed. Neither contained the test text or raw digest.
- Chrome → Firefox passed. All 65,536 random bytes were acknowledged with a matching SHA-256 receipt.
- Firefox → Chrome passed. The same message arrived twice with its expected SHA-256. The two encrypted records differed. Neither contained the test text or raw digest.
- Firefox → Chrome passed. All 65,536 random bytes were acknowledged with a matching SHA-256 receipt.
- The creator rejected a replayed encrypted message and closed the session without displaying it again. No further page requests occurred during the transfers.

## Evidence from the relay

The [test](tests/e2e.mjs) connects each browser to a separate WebRTC channel on a third browser. The third browser terminates both outer WebRTC connections. It forwards the inner TLS bytes without receiving the invitation. Samples below are digests of the forwarded bytes after WebRTC decryption, before the receiving Go module opens the TLS record.

### Chrome → Firefox

The two messages had the same plaintext digest and distinct TLS record digests. The binary digest matched at both peers.

| SHA-256 input | Digest |
|---|---|
| Message | `377322c13d6b264457e1eb4dbe151c51117aeceae4296b057909e3d2545ee002` |
| First encrypted send | `2b4f046558784d89e40bd9561b039e1bac9fdedad8ffdf6cbc93b753b068d88f` |
| Second encrypted send | `62caef17932ad5a9ab33ba42acabd6be16ad78e3d3b61bae0dc21d871939d4ed` |
| 64 KiB block | `1d27332b14fe8706b6bed6de4a54d1780a7533d9580f79909599d3e4ff07d416` |

### Firefox → Chrome

The two messages had the same plaintext digest and distinct TLS record digests. The binary digest matched at both peers.

| SHA-256 input | Digest |
|---|---|
| Message | `c2a8b57ecc5a10c5c5ef96825102fe3882113bd37e0fe221675beafb02181b7d` |
| First encrypted send | `a0f111aaa2d68e5bb5f23201d42fc0b1ed6d288eb6d748f5e8efc5a6743bb5fe` |
| Second encrypted send | `d3f3ae8d0958034b2027fcce84846a481e4fd429ffdb4def62c6af33c94d85a4` |
| 64 KiB block | `5bfa6b8fa817fe2627ffea8bb4e83cedfbe73fea27be2e275717149da9d47fa1` |

## Limits

This is behavioral evidence for this build with trusted endpoints. The relay sees lengths, timing and handshake metadata. These checks cannot rule out every possible leak or malicious client, establish future quantum security or verify secure deletion. No invitations, raw traffic, messages or session keys are saved in this report.

See the [TLS 1.3 record format](https://www.rfc-editor.org/rfc/rfc8446.html#section-5.2) and [IANA group registry](https://www.iana.org/assignments/tls-parameters/tls-parameters.xhtml#tls-parameters-8).
