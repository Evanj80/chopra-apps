// Two unchanged clients plus a third, isolated browser acting as a blind
// forwarder. Only the test guest's two local SDP exchanges are redirected.
// No key logging, RTC mocks, application hooks or access to real profiles.
import { strict as assert } from "node:assert";
import { spawn } from "node:child_process";
import { createHash, randomBytes } from "node:crypto";
import { once } from "node:events";
import { readFile, writeFile } from "node:fs/promises";
import { resolve } from "node:path";
import { createInterface } from "node:readline";
import { checkServerHello } from "./tls.mjs";

process.env.PLAYWRIGHT_BROWSERS_PATH ??= resolve(".build/browsers");
const { chromium, firefox } = await import("playwright");
const hash = (bytes) => createHash("sha256").update(bytes).digest("hex");
const server = spawn("./run.sh", [], {
  env: { ...process.env, PORT: "0" },
  stdio: ["ignore", "pipe", "inherit"],
});
const finished = once(server, "exit");
const browsers = [];
const pageRequests = [];
const errors = [];
const evidence = [];
const say = (line) => {
  console.log(line);
  evidence.push(line);
};
const checkNoSecret = (data, secret) => {
  assert(
    !data.includes(secret) && !data.includes(Buffer.from(secret, "base64url")),
    "Invitation secret exposed",
  );
};
try {
  const lines = createInterface({ input: server.stdout });
  const [line] = await Promise.race([
    once(lines, "line"),
    finished.then(() => {
      throw Error("Local build or startup failed");
    }),
  ]);
  const url = line.match(/http:\/\/127\.0\.0\.1:\d+\//)?.[0];
  assert(url, "Expected an isolated loopback server");
  const wasm = await readFile(".build/proof.wasm");
  browsers.push(await chromium.launch({ channel: "chrome" }));
  browsers.push(await firefox.launch());
  browsers.push(await chromium.launch({ channel: "chrome" }));
  const [creator, joiner, relay] = await Promise.all(browsers.map((b) => b.newPage()));
  say(
    "Chrome " +
      browsers[0].version() +
      " and Firefox " +
      browsers[1].version() +
      " with an isolated Chrome relay.",
  );
  for (const p of [creator, joiner, relay]) {
    p.setDefaultTimeout(24000);
    p.on("pageerror", (err) => errors.push(err.message));
    p.on("request", (r) => pageRequests.push(r));
    p.on("websocket", () => errors.push("Unexpected WebSocket"));
  }

  // The relay runs only the forwarding code below in a blank page.
  await relay.evaluate(installRelay);
  await joiner.route(url + "take", async (route) => {
    const response = await route.fetch();
    assert(response.ok());
    const offer = await response.json();
    const sdp = await relay.evaluate((s) => window.openLinks(s), offer.sdp);
    await route.fulfill({ json: { ...offer, sdp } });
  });
  await joiner.route(url + "answer", async (route) => {
    const data = route.request().postDataJSON();
    const sdp = await relay.evaluate((s) => window.completeLinks(s), data.sdp);
    await route.continue({ postData: JSON.stringify({ ...data, sdp }) });
  });
  await Promise.all(
    [creator, joiner].map(async (p) => {
      const loaded = p.waitForResponse(url + "proof.wasm");
      await p.goto(url+"lab/");
      assert.equal(hash(await (await loaded).body()), hash(wasm));
      await p.locator("#state").filter({ hasText: "Ready" }).waitFor();
    }),
  );
  await creator.click("#create");
  await creator.locator("#invite").waitFor();
  const invitation = await creator.inputValue("#invite");
  const secret = invitation.split(".")[1];
  assert.equal(secret.length, 43);
  await joiner.fill("#code", invitation);
  await joiner.click("#joinButton");
  for (const p of [creator, joiner]) {
    await p
      .locator("#state")
      .filter({ hasText: /Verified|Stopped/ })
      .waitFor();
    assert.equal(await p.textContent("#state"), "Verified", await p.textContent("#reason"));
    assert.equal(await p.textContent("#group"), "X25519MLKEM768 (4588)");
    assert.equal(await p.textContent("#version"), "TLS 1.3");
  }
  const id = await creator.textContent("#fingerprint");
  assert.match(id, /^[a-f0-9]{24}$/);
  assert.equal(id, await joiner.textContent("#fingerprint"));
  const pull = async (saveForReplay = false) =>
    (await relay.evaluate((save) => window.drain(save), saveForReplay)).map((chunks) =>
      Buffer.from(chunks),
    );
  const hello = await pull();
  checkServerHello(hello[0]);
  assert.equal(hello[1][5], 1); // TLS ClientHello
  for (const b of hello) checkNoSecret(b, secret);
  assert.deepEqual(await relay.evaluate(() => window.channels.map((dc) => dc.readyState)), [
    "open",
    "open",
  ]);
  say(
    "Both clients loaded the same Go WASM build. Both displayed the same TLS exporter fingerprint.",
  );
  say(
    "The relay saw a TLS 1.3 ServerHello with group 4588 (X25519MLKEM768) and a 1,120-byte key share.",
  );
  const posts = pageRequests.filter((r) => r.method() === "POST");
  assert.deepEqual(posts.map((r) => new URL(r.url()).pathname).sort(), [
    "/answer",
    "/publish",
    "/take",
    "/wait",
  ]);
  for (const r of pageRequests) {
    assert(r.url().startsWith(url));
    checkNoSecret(
      Buffer.from([r.url(), JSON.stringify(await r.allHeaders()), r.postData()].join("\n")),
      secret,
    );
  }
  say(
    "Four local setup POSTs. No literal invitation secret found in page request URLs, headers, bodies or relayed handshake bytes.",
  );
  // Terminate ONLY the temporary server created above. Verify refusal before
  // generating the challenges so the server cannot know them in advance.
  assert(server.kill("SIGTERM"));
  const [, signal] = await finished;
  assert.equal(signal, "SIGTERM");
  await assert.rejects(
    fetch(url, { signal: AbortSignal.timeout(2500) }),
    (err) => err.cause?.code === "ECONNREFUSED",
  );
  const requestCount = pageRequests.length;
  say("Temporary server exited and its port refused connections before any payload was generated.");
  const directions = [];
  for (const [i, sender, recipient] of [
    [0, creator, joiner],
    [1, joiner, creator],
  ]) {
    const name = i === 0 ? "Chrome → Firefox" : "Firefox → Chrome";
    const marker = "local-check-" + randomBytes(32).toString("hex");
    const expected = hash(marker);
    const observed = [];
    await sender.fill("#message", marker);
    for (let j = 0; j < 2; j++) {
      // Count actual send events at the receiver, including repeated content.
      await recipient.evaluate(() => {
        const el = document.querySelector("#incoming");
        window.receivedOnce = new Promise((resolve, reject) => {
          const timer = setTimeout(() => reject(new Error("No new message received")), 10000);
          const observer = new MutationObserver(() => {
            clearTimeout(timer);
            observer.disconnect();
            resolve(true);
          });
          observer.observe(el, { childList: true });
        });
      });
      await sender.click("#send");
      await sender.locator("#receipt").filter({ hasText: "Delivery verified" }).waitFor();
      await recipient.evaluate(() => window.receivedOnce);
      assert((await recipient.textContent("#incoming")).endsWith(marker + expected));
      assert.equal(await sender.textContent("#receipt .hash"), expected);
      const traffic = await pull(i === 1 && j === 1);
      for (const bytes of traffic) {
        encryptedRecords(bytes);
        checkNoSecret(bytes, secret);
        assert(!bytes.includes(marker) && !bytes.includes(Buffer.from(marker).toString("base64")));
        assert(!bytes.includes(Buffer.from(expected, "hex")));
      }
      observed.push(traffic[i]);
    }
    assert(!observed[0].equals(observed[1]));
    assert.equal(observed[0].length, observed[1].length);
    say(
      name +
        " passed. The same message arrived twice with its expected SHA-256. The two encrypted records differed. Neither contained the test text or raw digest.",
    );
    await sender.click("#binary");
    await sender
      .locator("#receipt")
      .filter({ hasText: "Delivery verified", hasNotText: expected })
      .waitFor();
    const digest = await recipient.textContent("#incoming .hash");
    assert.match(await recipient.textContent("#incoming"), /65,536 B/);
    assert.match(digest, /^[a-f0-9]{64}$/);
    assert.equal(digest, await sender.textContent("#receipt .hash"));
    const binary = await pull();
    for (const bytes of binary) {
      encryptedRecords(bytes);
      checkNoSecret(bytes, secret);
      assert(!bytes.includes(Buffer.from(digest, "hex")));
    }
    assert(binary[i].length > 65536);
    say(
      name + " passed. All 65,536 random bytes were acknowledged with a matching SHA-256 receipt.",
    );
    directions.push({ name, expected, digest, observed: observed.map(hash) });
  }
  // Duplicate a previously accepted encrypted record at the relay. The
  // underlying WebRTC connection is valid, so rejection must be above it.
  await creator.evaluate(() => {
    window.replayed = false;
    new MutationObserver((mutations) => {
      if (mutations.some((m) => m.addedNodes.length)) window.replayed = true;
    }).observe(document.querySelector("#incoming"), { childList: true });
  });
  await relay.evaluate(() => window.repeat());
  await creator
    .locator("#reason")
    .filter({ hasText: /authentication/ })
    .waitFor();
  assert.equal(await creator.evaluate(() => window.replayed), false);
  assert.equal(pageRequests.length, requestCount);
  assert.deepEqual(errors, []);
  say(
    "The creator rejected a replayed encrypted message and closed the session without displaying it again. No further page requests occurred during the transfers.",
  );
  const rows = directions.map((d) =>
    [
      "### " + d.name,
      "The two messages had the same plaintext digest and distinct TLS record digests. The binary digest matched at both peers.",
      "| SHA-256 input | Digest |\n|---|---|\n" +
        ["Message", "First encrypted send", "Second encrypted send", "64 KiB block"]
          .map((name, i) => "| " + name + " | `" + [d.expected, ...d.observed, d.digest][i] + "` |")
          .join("\n"),
    ].join("\n\n"),
  );
  await writeFile(
    "E2E-RESULTS.md",
    [
      "# Local end-to-end encryption check",
      "Passed on " +
        new Date().toISOString() +
        ". Run `npm run verify:e2e` to repeat this test with fresh synthetic data.",
      "WASM SHA-256 `" + hash(wasm) + "`",
      "## Observations",
      evidence.map((t) => "- " + t).join("\n"),
      "## Evidence from the relay",
      "The [test](tests/e2e.mjs) connects each browser to a separate WebRTC channel on a third browser. The third browser terminates both outer WebRTC connections. It forwards the inner TLS bytes without receiving the invitation. Samples below are digests of the forwarded bytes after WebRTC decryption, before the receiving Go module opens the TLS record.",
      ...rows,
      "## Limits",
      "This is behavioral evidence for this build with trusted endpoints. The relay sees lengths, timing and handshake metadata. These checks cannot rule out every possible leak or malicious client, establish future quantum security or verify secure deletion. No invitations, raw traffic, messages or session keys are saved in this report.",
      "See the [TLS 1.3 record format](https://www.rfc-editor.org/rfc/rfc8446.html#section-5.2) and [IANA group registry](https://www.iana.org/assignments/tls-parameters/tls-parameters.xhtml#tls-parameters-8).",
    ].join("\n\n") + "\n",
  );
} finally {
  if (server.exitCode === null && server.signalCode === null) server.kill();
  await Promise.all(browsers.map((b) => b.close()));
}

function encryptedRecords(b) {
  assert(b.length > 0);
  let cursor = 0;
  while (cursor < b.length) {
    assert.equal(b[cursor], 23);
    assert.equal(b.readUInt16BE(cursor + 1), 0x0303);
    const size = b.readUInt16BE(cursor + 3);
    assert(size >= 17 && size <= 16640);
    cursor += 5 + size;
  }
  assert.equal(cursor, b.length);
}

// This runs in the relay's isolated blank page. Only SDP and RTC bytes
// enter it. Queue the first handshake if the second link is still opening.
function installRelay() {
  const incoming = new RTCPeerConnection({ iceServers: [] });
  const outgoing = new RTCPeerConnection({ iceServers: [] });
  const channels = (window.channels = []);
  const queued = [[], []];
  let bytes = [[], []],
    lastMessage;
  function attach(dc, i) {
    dc.binaryType = "arraybuffer";
    channels[i] = dc;
    const flush = () => {
      while (queued[i].length) dc.send(queued[i].shift());
    };
    dc.onopen = flush;
    if (dc.readyState === "open") flush();
    dc.onmessage = (e) => {
      bytes[i].push(...new Uint8Array(e.data));
      const target = channels[1 - i];
      if (target?.readyState === "open") target.send(e.data);
      else queued[1 - i].push(e.data);
    };
  }
  incoming.ondatachannel = (e) => attach(e.channel, 0);
  attach(outgoing.createDataChannel("proof-v1", { ordered: true }), 1);
  async function local(pc, desc) {
    await pc.setLocalDescription(desc);
    if (pc.iceGatheringState !== "complete")
      await new Promise((resolve) => {
        const timer = setTimeout(resolve, 4000);
        pc.onicegatheringstatechange = () => {
          if (pc.iceGatheringState === "complete") {
            clearTimeout(timer);
            resolve();
          }
        };
      });
    return pc.localDescription.sdp;
  }
  window.openLinks = async (sdp) => {
    await incoming.setRemoteDescription({ type: "offer", sdp });
    const [, offer] = await Promise.all([
      local(incoming, await incoming.createAnswer()),
      local(outgoing, await outgoing.createOffer()),
    ]);
    return offer;
  };
  window.completeLinks = async (sdp) => {
    await outgoing.setRemoteDescription({ type: "answer", sdp });
    return incoming.localDescription.sdp;
  };
  window.drain = (saveForReplay) => {
    const result = bytes;
    if (saveForReplay) lastMessage = Uint8Array.from(bytes[1]);
    bytes = [[], []];
    return result;
  };
  window.repeat = () => {
    if (!lastMessage) throw new Error("No prior message to replay");
    channels[0].send(lastMessage);
  };
}
