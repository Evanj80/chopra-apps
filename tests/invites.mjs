// Use only a synthetic video stream. Do not request a physical camera or clipboard.
import { chromium } from "playwright";
import assert from "node:assert/strict";
import { unlock, origin, browserOptions } from "./access.mjs";

const chrome = await chromium.launch({ channel: "chrome" });
try {
  for (const app of ["chat", "share"]) {
    const a = await chrome.newPage(browserOptions),
      b = await chrome.newPage(browserOptions);
    for (const p of [a, b]) p.setDefaultTimeout(12000);
    const base = origin(app) + "/" + app + "/";
    await a.addInitScript(() => {
      Object.defineProperty(navigator, "clipboard", {
        value: {
          writeText: async (value) => {
            window.copied = value;
          },
        },
      });
    });
    await unlock(a, app);
    // Model a delayed permission grant when a tab is backgrounded mid-scan.
    await a.evaluate(() => {
      navigator.mediaDevices.getUserMedia = () =>
        new Promise((resolve) => {
          window.grant = () => {
            const stream = document.createElement("canvas").captureStream();
            window.delayedTrack = stream.getVideoTracks()[0];
            resolve(stream);
          };
        });
    });
    await a.click("#scanQR");
    await a.evaluate(() => {
      Object.defineProperty(document, "hidden", { value: true, configurable: true });
      document.dispatchEvent(new Event("visibilitychange"));
      delete document.hidden;
      window.grant();
    });
    await a.waitForFunction(() => window.delayedTrack.readyState === "ended");
    assert(await a.locator("#qrDialog").isHidden());
    await a.click("#create");
    await a.locator("#invite").waitFor();
    const code = await a.inputValue("#invite");
    const link = base + "#join=" + code;
    await a.click("#copyLink");
    assert(await a.evaluate((want) => window.copied === want, link));
    await a.click("#showQR");
    await a.locator("#qrCanvas").waitFor();
    const data = await a.locator("#qrCanvas").evaluate((canvas) => canvas.toDataURL());
    const read = await a.evaluate(async () => {
      const { default: decode } = await import("/qr/decode.js");
      const c = document.querySelector("#qrCanvas");
      return decode(c.getContext("2d").getImageData(0, 0, c.width, c.height));
    });
    assert(read === link, "QR contains only the app link and single-use code");
    if (app === "chat") {
      await b.goto(link);
      await b.locator("input[type=password]").waitFor();
      assert(b.url() === base, "invitation removed from location before login");
      await b.fill("input[type=password]", process.env.TEST_PASSWORD);
      await b.click("button");
      await b.locator("#joinButton:enabled").waitFor();
      assert(b.url() === base, "invitation scrubbed after unlock");
    } else {
      await unlock(b, app);
      await b.evaluate(async (src) => {
        const img = new Image();
        img.src = src;
        await img.decode();
        const canvas = document.createElement("canvas");
        canvas.width = canvas.height = 640;
        const ctx = canvas.getContext("2d");
        const stream = canvas.captureStream(10);
        window.cameraTrack = stream.getVideoTracks()[0];
        navigator.mediaDevices.getUserMedia = async () => {
          setInterval(() => ctx.drawImage(img, 0, 0, 640, 640), 100);
          return stream;
        };
      }, data);
      await b.click("#scanQR");
      await b.waitForFunction(() => document.querySelector("#code").value.length > 100);
      assert(await b.evaluate(() => window.cameraTrack.readyState === "ended"));
    }
    assert((await b.inputValue("#code")) === code);
    await b.click("#joinButton");
    for (const p of [a, b]) await p.locator("#room").waitFor();
    assert(await a.locator("#qrDialog").isHidden());
    assert.equal(await a.locator("#qrCanvas").evaluate((c) => c.width), 0);
    const reused = await a.request.post(base + "take", {
      headers: { Origin: origin(app) },
      data: { room: code.split(".")[1] },
    });
    assert.equal(reused.status(), 409);
    await a.close();
    await b.close();
    console.log(
      "PASS",
      app,
      "QR round trip, " +
        (app === "chat" ? "link through login" : "synthetic camera scan and release") +
        ", explicit join and reuse rejection",
    );
  }
} finally {
  await chrome.close();
}
