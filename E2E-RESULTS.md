# Local end-to-end encryption check

Passed on 2026-12-21T05:55:26.830Z. Run `npm run verify:e2e` to repeat this test with fresh synthetic data.

WASM SHA-256 `f296f6a5fc89a38acf5b8fd5216191a4ba94015bf7499383618e16644e558c05`

## Observations

- Chrome 159.0.8154.110 and Firefox 162.0 with an isolated Chrome relay.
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
| Message | `f6a551954215be0bc4dd3cb50e6f97b4b297c44409e2dcbb4db63327ad41fce9` |
| First encrypted send | `24f84178a8811502e64523750e302ee75caef446728ee2ea4fd8085ed3fdf466` |
| Second encrypted send | `5b969a454514e1ae7044feacad6990338ca2c4215fadd5f370d2a51d7dfe6fd8` |
| 64 KiB block | `1a3b332bc140def06b32eced31313b0e93b0a2b77959cfc921234a30532247bb` |

### Firefox → Chrome

The two messages had the same plaintext digest and distinct TLS record digests. The binary digest matched at both peers.

| SHA-256 input | Digest |
|---|---|
| Message | `29e7006585cd1db5b1f9f7f62a5c46888f9d5b45bd803d8973ca781b8d47bb1c` |
| First encrypted send | `197aa6045bbb592ea32f8ae845f0c6e1dfefcdda41776e55b1b4f25c4733c49f` |
| Second encrypted send | `0e6cec9505eaaec9ef2a0829c6525082cb7a20d3f49018c32e160737fe6d49fd` |
| 64 KiB block | `6990f2a922457a185f53f3f8cd7a9164fe7289f160bcb8976945f0dd70a454fc` |

## Limits

This is behavioral evidence for this build with trusted endpoints. The relay sees lengths, timing and handshake metadata. These checks cannot rule out every possible leak or malicious client, establish future quantum security or verify secure deletion. No invitations, raw traffic, messages or session keys are saved in this report.

See the [TLS 1.3 record format](https://www.rfc-editor.org/rfc/rfc8446.html#section-5.2) and [IANA group registry](https://www.iana.org/assignments/tls-parameters/tls-parameters.xhtml#tls-parameters-8).
