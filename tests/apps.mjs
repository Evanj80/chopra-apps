import { strict as assert } from "node:assert";
import { resolve } from "node:path";
import { readFile } from "node:fs/promises";
import { randomBytes } from "node:crypto";
import { checkServerHello } from "./tls.mjs";
process.env.PLAYWRIGHT_BROWSERS_PATH ??= resolve(".build/browsers");
const { chromium, firefox } = await import("playwright");
import { browserOptions, checkSourceLink, origin, unlock } from "./access.mjs";
const chrome = await chromium.launch({ channel: "chrome" });
const fox = await firefox.launch();
const snap = async (p, name) => {
  if (process.env.SCREENSHOT)
    await p.screenshot({ path: ".build/" + name + ".png", fullPage: true });
};
const visible = async (p, selector, text) =>
  p.locator(selector).filter({ hasText: text }).last().waitFor();
const download = async (p, name, data) => {
  const [d] = await Promise.all([
    p.waitForEvent("download"),
    p.getByRole("link", { name: "Download" }).last().click(),
  ]);
  assert.equal(d.suggestedFilename(), name);
  assert((await readFile(await d.path())).equals(data), "Downloaded payload must match");
};
try {
  for (const app of ["chat", "share"]) await test(app);
} finally {
  await Promise.all([chrome.close(), fox.close()]);
}
async function test(app) {
  const base = origin(app) + "/";
  const a = await chrome.newPage({ ...browserOptions, viewport: { width: 1320, height: 850 } }),
    b = await fox.newPage({
      ...browserOptions,
      viewport: { width: 390, height: 844 },
      acceptDownloads: true,
    });
  const requests = [],
    errors = [];
  try {
    for (const p of [a, b]) {
      p.setDefaultTimeout(20000);
      p.on("pageerror", (e) => {
        console.error(e.message);
        errors.push(e.message);
      });

      await p.addInitScript(() => {
        // Capture a bounded sample of synthetic data-channel bytes in the test only.
        const send = RTCDataChannel.prototype.send;
        window.sample = [];
        RTCDataChannel.prototype.send = function (data) {
          if (window.sample.length < 2e6) window.sample.push(...new Uint8Array(data));
          return send.call(this, data);
        };
      });
      await unlock(p, app);
      p.on("request", (r) => requests.push(r));
      await p.locator("#create:enabled").waitFor();
      assert(await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
      await snap(p, app + (p === a ? "" : "-small"));
    }
    await a.click("#create");
    await a.locator("#invite").waitFor();
    const invitation = await a.inputValue("#invite");
    assert(invitation.startsWith(app + "1."));
    await b.fill("#code", invitation.replace(/^\w+\./, app === "chat" ? "share1." : "chat1."));
    await b.click("#joinButton");
    await visible(b, "#warning", "Paste");
    await b.fill("#code", invitation);
    await b.click("#joinButton");
    await Promise.all([a, b].map((p) => p.locator("#room").waitFor()));
    const fingerprint = await a.textContent("#fingerprint");
    assert.equal(fingerprint, await b.textContent("#fingerprint"));
    assert.match(fingerprint, /^(?:\d{5} ){11}\d{5}$/);
    for (const p of [a, b]) {
      await p.click("#security");
      await checkSourceLink(p);
      assert.equal(await p.textContent("#tlsVersion"), "TLS 1.3");
      assert.equal(await p.textContent("#keyExchange"), "X25519MLKEM768");
      assert.equal(await p.textContent("#groupID"), "4588");
      assert.match(await p.textContent("#cipher"), /^TLS_(?:AES|CHACHA20)_/);
      assert.equal(await p.textContent("#peerStatus"), "Not verified");
      await p.click("#verifyRecipient");
      await p.locator("#safetyCanvas").waitFor();
    }
    await b.click("#markVerified");
    assert(await b.locator("#verifiedMark").isVisible());
    assert(await a.locator("#verifiedMark").isHidden());
    await a.click("#securityClose");
    await b.click("#security");
    assert.equal(await b.textContent("#peerStatus"), "Verified on this device");
    await b.click("#verifyRecipient");
    await b.click("#markVerified");
    assert(await b.locator("#verifiedMark").isHidden());
    console.log(
      "PASS",
      app,
      "live TLS details, matching safety numbers, local verification and clearing",
    );
    const sample = async (p) => Buffer.from(await p.evaluate(() => window.sample));
    checkServerHello(await sample(a));
    const marker = "test-" + randomBytes(15).toString("hex");
    const payload = Buffer.concat([Buffer.from(marker), randomBytes(349981)]);
    if (app === "chat") {
      for (const msg of [
        "Hello! 👋",
        "Want to compare notes?",
        "<b>" + marker + "</b>\nNext line",
      ]) {
        await a.fill("#message", msg);
        await a.press("#message", "Enter");
      }
      await b.fill("#message", "Yes, send them over.");
      await b.click("#send");
      await visible(b, ".bubble:not(.mine) p", marker);
      assert.equal(await b.locator(".bubble p b").count(), 0);
      await a.locator(".mine.bubble span").filter({ hasText: "Delivered" }).nth(2).waitFor();
      await visible(b, ".mine.bubble span", "Delivered");
      console.log("PASS multiline, Unicode, plain text and two-way chat receipts");
    }
    const name = marker + ".bin";
    const select = async (p, file, buffer) =>
      p.setInputFiles("#picker", { name: file, mimeType: "application/octet-stream", buffer });
    const accept = (p) => p.getByRole("button", { name: "Accept", exact: true }).click();
    await select(a, name, payload);
    await visible(b, ".transfer", "File offered");
    assert.equal(await b.locator(".transfer a").count(), 0);
    await accept(b);
    await visible(a, ".transfer", "Delivered");
    await download(b, name, payload);
    await select(b, "empty.txt", Buffer.alloc(0));
    await accept(a);
    await download(a, "empty.txt", Buffer.alloc(0));
    for (const p of [a, b]) {
      const raw = await sample(p);
      assert(
        !raw.includes(marker) && !raw.includes(payload.subarray(40, 80)),
        "Plaintext in channel",
      );
      assert(!raw.includes(Buffer.from(invitation.split(".")[2], "base64url")));
      assert(await p.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    }
    console.log(
      "PASS",
      app,
      "hybrid TLS, accept, exact binary and empty downloads, no sampled plaintext",
    );
    // Keep the suffix visible after truncation, neutralize directional controls
    // and decline to preview data that does not match its advertised media type.
    await a.evaluate(() => {
      const dt = new DataTransfer();
      dt.items.add(new File(["plain bytes"], "長".repeat(100) + "\u202e-not-photo.png"));
      const picker = document.querySelector("#picker");
      picker.files = dt.files;
      picker.dispatchEvent(new Event("change"));
    });
    const row = b.locator(".transfer").filter({ hasText: "not-photo.png" });
    await row.waitFor();
    const safeName = await row.locator("strong").textContent();
    assert(safeName.endsWith("_-not-photo.png") && Buffer.byteLength(safeName) <= 240);
    await accept(b);
    await row.getByRole("link").waitFor();
    assert.equal(await row.locator(".preview img, .preview video").count(), 0);
    assert.equal(await row.getByRole("link").getAttribute("download"), safeName);
    console.log("PASS safe file names and no media preview for mislabeled bytes");
    await select(a, "declined.txt", payload);
    await b.getByRole("button", { name: "Decline" }).click();
    await visible(a, ".transfer", "Declined");
    await select(b, "canceled.bin", payload);
    await visible(a, ".transfer", "canceled.bin");
    await b.getByRole("button", { name: "Cancel" }).click();
    await visible(a, ".transfer", "Sender canceled");
    if (app === "chat") {
      // Generate real image and video attachments without camera access.
      for (const format of ["image/png", "video/webm"]) {
        await a.evaluate(async (type) => {
          const canvas = document.createElement("canvas");
          canvas.width = 300;
          canvas.height = 170;
          const ctx = canvas.getContext("2d");
          ctx.fillStyle = "#beb0ff";
          ctx.fillRect(0, 0, 300, 170);
          ctx.fillStyle = "#6841de";
          ctx.beginPath();
          ctx.arc(150, 85, 52, 0, 2 * Math.PI);
          ctx.fill();
          let data;
          if (type === "image/png") data = await new Promise((r) => canvas.toBlob(r));
          else {
            const s = canvas.captureStream(15),
              rec = new MediaRecorder(s, { mimeType: type });
            const result = new Promise((r) => (rec.ondataavailable = (e) => r(e.data)));
            rec.start();
            ctx.fillRect(70, 50, 20, 20);
            await new Promise((r) => setTimeout(r, 300));
            rec.stop();
            data = await result;
            s.getTracks().forEach((t) => t.stop());
          }
          const dt = new DataTransfer();
          dt.items.add(new File([data], "attachment." + type.split("/")[1], { type }));
          const picker = document.querySelector("#picker");
          picker.files = dt.files;
          picker.dispatchEvent(new Event("change"));
        }, format);
        const selector = format === "image/png" ? ".preview img" : ".preview video";
        await visible(b, ".transfer", "File offered");
        assert(!(await b.locator(selector).count()));
        await accept(b);
        await b.locator(selector).waitFor();
        await b.waitForFunction((s) => {
          const el = document.querySelector(s);
          return el?.naturalWidth === 300 || el?.videoWidth === 300;
        }, selector);
      }
      console.log("PASS verified photo and video previews");
    }
    await snap(a, app + "-active");
    await snap(b, app + "-active-small");
    if (app === "chat") {
      // Keep the encrypted chat usable during simultaneous transfers. Cancel
      // in the middle of one file, then deliver the next item in the queue.
      await a.evaluate(() => {
        const picker = document.querySelector("#picker"),
          dt = new DataTransfer();
        dt.items.add(new File([new Uint8Array(24000000)], "interrupt.bin"));
        dt.items.add(new File(["queued"], "queued.txt"));
        picker.files = dt.files;
        picker.dispatchEvent(new Event("change"));
      });
      await select(b, "reverse.bin", randomBytes(5100000));
      await Promise.all([accept(a), accept(b)]);
      await visible(b, ".transfer", "%");
      await a.fill("#message", "Still here");
      await a.click("#send");
      await visible(b, ".bubble", "Still here");
      await b
        .locator(".transfer")
        .filter({ hasText: "interrupt.bin" })
        .getByRole("button", { name: "Cancel" })
        .click();
      await visible(a, ".transfer", "Receiver canceled");
      await visible(b, ".transfer", "queued.txt");
      await accept(b);
      await visible(b, ".transfer:not(.mine)", "queued.txt");
      await b.locator(".transfer").filter({ hasText: "queued.txt" }).getByRole("link").waitFor();
      await download(b, "queued.txt", Buffer.from("queued"));
      await a.locator(".transfer").filter({ hasText: "reverse.bin" }).getByRole("link").waitFor();
      assert.equal(
        await b.locator(".transfer").filter({ hasText: "interrupt.bin" }).getByRole("link").count(),
        0,
      );
      console.log(
        "PASS simultaneous transfers, live chat, in-flight cancellation and next queued file",
      );
    }
    assert.equal(requests.filter((r) => r.method() === "POST").length, 4);
    for (const r of requests) {
      if (r.url().startsWith("blob:")) continue;
      assert(r.url().startsWith(base));
      assert(![r.url(), r.postData() || ""].join("").includes(marker));
      assert(!(r.postData() || "").includes(invitation.split(".")[2]));
    }
    await a.click("#end");
    await a.click("#confirm");
    for (const p of [a, b]) {
      await p.locator("#done").waitFor();
      assert.equal(await p.locator(".bubble,.transfer").count(), 0);
      assert(
        await p.evaluate(
          async () =>
            !localStorage.length &&
            !sessionStorage.length &&
            !document.cookie &&
            !(await caches.keys()).length &&
            !(await indexedDB.databases()).length,
        ),
      );
    }
    assert.deepEqual(errors, []);
    console.log(
      "PASS",
      app,
      "decline, cancel, 4 setup POSTs, both views cleared, no saved web storage",
    );
  } catch (e) {
    for (const p of [a, b])
      if (await p.locator("#intro").count())
        console.log(
          await p.textContent("#intro"),
          await p.textContent("#warning"),
          await p.textContent("#notice"),
        );
    throw e;
  } finally {
    await Promise.all([a.close(), b.close()]);
  }
}
