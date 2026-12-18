import { checkServerHello } from "./tls.mjs";
import { strict as assert } from "node:assert";
import { createHash, randomBytes } from "node:crypto";
import { resolve } from "node:path";
process.env.PLAYWRIGHT_BROWSERS_PATH ??= resolve(".build/browsers");
const { chromium, firefox } = await import("playwright");
const address = "http://127.0.0.1:" + (process.env.PORT || 8787) + "/lab/";
const browsers = [];
try {
  const first = process.env.FIRST || "chrome";
  browsers.push(
    first === "firefox"
      ? await firefox.launch({ headless: true })
      : await chromium.launch({ headless: true, channel: first }),
  );
  browsers.push(await firefox.launch({ headless: true }));
  console.log(first, browsers[0].version(), "and Firefox", browsers[1].version());
  await run("success", 0);
  await run("success", 1);
  await run("wrong secret", 0);
  await run("wrong pin", 1);
  await run("tamper", 0);
  await twoTabs();
} finally {
  await Promise.all(browsers.map((b) => b.close()));
}

async function run(mode, index) {
  const [host, guest] = await Promise.all([index, 1 - index].map((i) => browsers[i].newPage()));
  const pages = [host, guest],
    posts = [],
    errors = [];
  if (process.env.DEBUG_TEST) console.log("Starting", mode, index);
  const capture = async (page) => {
    page.setDefaultTimeout(14000);
    if (process.env.DEBUG_TEST)
      page.on("response", (res) => console.log("response", res.status(), res.url()));
    page.on("pageerror", (e) => {
      errors.push(e.message);
      console.error(e.message);
    });
    page.on("request", (req) => {
      if (req.method() === "POST") posts.push(req.postData());
    });
    page.on("console", (msg) => {
      if (msg.type() === "error" || process.env.DEBUG_TEST) console.error(msg.text());
    });
    // Observe the exact bytes passed to the real browser network API.
    // Never replace the peer connection, transport or crypto.
    await page.addInitScript(() => {
      window.framesSent = [];
      const original = RTCDataChannel.prototype.send;
      RTCDataChannel.prototype.send = function (data) {
        const bytes = new Uint8Array(data);
        if (window.corruptNext) {
          bytes[bytes.length - 1] ^= 1;
          window.corruptNext = false;
        }
        window.framesSent.push([...bytes]);
        return original.call(this, bytes);
      };
    });
    await page.goto(address);
    if (process.env.DEBUG_TEST)
      await page.evaluate(() => {
        const state = document.querySelector("#state");
        new MutationObserver(() => console.log("status", state.textContent)).observe(state, {
          childList: true,
        });
      });
    await until(async () => (await text(page, "state")) === "Ready");
  };
  const text = (page, id) =>
    page.evaluate((id) => document.querySelector("#" + id)?.textContent, id);
  async function until(predicate) {
    const limit = Date.now() + 29000;
    while (!(await predicate())) {
      if (Date.now() > limit) throw new Error("Browser state timed out");
      await new Promise((resolve) => setTimeout(resolve, 75));
    }
  }
  const wire = async (page) => Buffer.from(await page.evaluate(() => window.framesSent.flat()));
  const stopped = (page) => until(async () => (await text(page, "state")) === "Stopped");
  try {
    await Promise.all(pages.map(capture));
    if (process.env.SCREENSHOT && index && mode === "success")
      await host.screenshot({ path: ".build/start.png" });
    await host.click("#create");
    await until(async () => ["Waiting", "Stopped"].includes(await text(host, "state")));
    const code = await host.evaluate(() => document.querySelector("#invite").value);
    const parts = code.split(".");
    assert.equal(parts.length, 3);
    const secret = parts[1];
    const change = (i) => {
      parts[i] = (parts[i][0] === "A" ? "B" : "A") + parts[i].slice(1);
    };
    if (mode === "wrong secret") change(1);
    if (mode === "wrong pin") change(2);
    await guest.fill("#code", parts.join("."));
    await guest.click("#joinButton");
    const wait = (p) => until(async () => ["Verified", "Stopped"].includes(await text(p, "state")));
    await Promise.all(pages.map(wait));
    assert.equal(posts.length, 4);
    assert(!posts.some((p) => p.includes(secret)));
    if (mode.startsWith("wrong")) {
      for (const page of pages) assert.equal(await text(page, "state"), "Stopped");
      const reasons = await Promise.all(pages.map((p) => text(p, "reason")));
      assert.match(reasons.join(" "), mode === "wrong pin" ? /pin mismatch/ : /code mismatch/);
      console.log("PASS", mode, "rejected by peer");
      return;
    }
    const id = await text(host, "fingerprint");
    for (const p of pages) {
      assert.equal(await text(p, "state"), "Verified");
      assert.equal(await text(p, "group"), "X25519MLKEM768 (4588)");
      assert.equal(await text(p, "version"), "TLS 1.3");
      assert.equal(await text(p, "rtc"), "Open · ordered");
      assert.equal(await text(p, "fingerprint"), id);
      assert.match(id, /^[0-9a-f]{24}$/);
    }
    checkServerHello(await wire(host));
    if (mode === "tamper") {
      await guest.evaluate(() => {
        window.corruptNext = true;
      });
      await guest.click("#send");
      await stopped(host);
      assert.match(await text(host, "reason"), /authentication/);
      assert.equal(await text(host, "incoming"), "");
      console.log("PASS modified TLS record rejected");
      return;
    }
    for (const [sender, receiver] of [
      [host, guest],
      [guest, host],
    ]) {
      const marker = "hello 🔐 " + randomBytes(20).toString("hex");
      const digest = createHash("sha256").update(marker).digest("hex");
      await sender.fill("#message", marker);
      await sender.click("#send");
      await until(
        async () =>
          (await text(sender, "receipt")).startsWith("Delivery verified") &&
          (await text(sender, "receipt .hash")) === digest,
      );
      assert((await text(receiver, "incoming")).includes(marker));
      assert.equal(await text(receiver, "incoming .hash"), digest);
      assert(!(await wire(sender)).includes(marker));
      await sender.click("#binary");
      await until(
        async () =>
          (await text(sender, "receipt")).startsWith("Delivery verified") &&
          (await text(sender, "receipt .hash")) !== digest,
      );
      assert.match(await text(receiver, "incoming"), /65,536 B/);
      assert.equal(await text(sender, "receipt .hash"), await text(receiver, "incoming .hash"));
      assert.match(await text(sender, "receipt .hash"), /^[a-f0-9]{64}$/);
    }
    assert.equal(posts.length, 4, "unexpected HTTP requests after pairing");
    assert.deepEqual(errors, []);
    console.log(
      "PASS",
      index ? "Firefox" : browsers[0].browserType().name(),
      "creator,",
      await text(host, "version"),
      await text(host, "group"),
      await text(host, "cipher"),
      "matching IDs, text + 64 KiB both ways",
    );
    if (process.env.SCREENSHOT && index)
      await host.screenshot({ path: ".build/proof.png", fullPage: true });
  } catch (e) {
    console.error(e.message);
    for (const p of pages)
      console.error(await text(p, "state"), await text(p, "reason"), await text(p, "rtc"));
    throw e;
  } finally {
    await Promise.all(pages.map((p) => p.close()));
  }
}

// No instrumentation for the normal two-tab workflow.
async function twoTabs() {
  const context = await browsers[0].newContext();
  try {
    const host = await context.newPage();
    await host.goto(address);
    await host.click("#create");
    const [guest] = await Promise.all([context.waitForEvent("page"), host.click("#waiting a")]);
    const code = await host.inputValue("#invite");
    await guest.fill("#code", code);
    await guest.click("#joinButton");
    for (const p of [guest, host])
      await p.locator("#state").filter({ hasText: "Verified" }).waitFor();
    assert.equal(await host.textContent("#fingerprint"), await guest.textContent("#fingerprint"));
    const extra = await context.newPage();
    await extra.goto(address);
    await extra.fill("#code", code);
    await extra.click("#joinButton");
    await extra.locator("#reason").filter({ hasText: "already used" }).waitFor();
    await guest.click("#binary");
    await guest.locator("#receipt").filter({ hasText: "Delivery verified" }).waitFor();
    assert.equal(
      await guest.textContent("#receipt .hash"),
      await host.textContent("#incoming .hash"),
    );
    await guest.click("#reset");
    await host.locator("#state").filter({ hasText: "Stopped" }).waitFor();
    console.log("PASS two tabs, used code rejected, 64 KiB delivered, peer disconnect");
  } finally {
    await context.close();
  }
}
