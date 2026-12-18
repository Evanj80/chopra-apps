# Local end-to-end encryption check

Passed on 2026-12-18T05:25:22.225Z. Run `npm run verify:e2e` to repeat this test with fresh synthetic data.

WASM SHA-256 `9ead683e38203efd3602808b8fcb14f6707f809db1971b743de83d8fff6550f1`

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
| Message | `e800688bda655c3eba80a5f775e5c3434da7710880379d6db8cc71bf263a0efe` |
| First encrypted send | `928af9191af62de72c184363b41cccf5bb1d0bc87badcd4bdc7a47a502b27a71` |
| Second encrypted send | `dae955917f67ee98938d7b973e7c6aa19851163b50fcb3909d2e21c7af3cb365` |
| 64 KiB block | `8cbe0b3275a5a76763f2dcf4f136c893f1bdd85ae0aa76f481c320df16ddc4ad` |

### Firefox → Chrome

The two messages had the same plaintext digest and distinct TLS record digests. The binary digest matched at both peers.

| SHA-256 input | Digest |
|---|---|
| Message | `890199b0d4a9d3b781490640d13a346a863e3fc74aa225cd415371e81471311a` |
| First encrypted send | `731444ee50afc61e970d6dba756da486b8072c7a6947b0a39cc84bf7653d995f` |
| Second encrypted send | `48475b7c870cef4b2850ec7095b1a97fe9b714b2b057f8b0e5fc529c6ec3624a` |
| 64 KiB block | `cdf7718990dc5194bbaf8694c22f9b0b987fbb8bf6babca63d38a0731dd971b2` |

## Limits

This is behavioral evidence for this build with trusted endpoints. The relay sees lengths, timing and handshake metadata. These checks cannot rule out every possible leak or malicious client, establish future quantum security or verify secure deletion. No invitations, raw traffic, messages or session keys are saved in this report.

See the [TLS 1.3 record format](https://www.rfc-editor.org/rfc/rfc8446.html#section-5.2) and [IANA group registry](https://www.iana.org/assignments/tls-parameters/tls-parameters.xhtml#tls-parameters-8).
