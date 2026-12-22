// End-to-end checks with two isolated browsers. No physical camera, clipboard,
// invitation or fingerprint is written to disk.
import { chromium } from "playwright";
import assert from "node:assert/strict";
import { browserOptions, unlock } from "./access.mjs";

const chrome = await chromium.launch({ channel: "chrome" });
// Synthetic examples where the default QR mask confused the scanner.
async function checkLayouts(page) {
  await page.evaluate(async () => {
    const { drawQR } = await import("/qr.js");
    const { default: decode } = await import("/qr/decode.js");
    const canvas = document.createElement("canvas");
    for (const text of [
      "chopra-verify:1:chat:host:453312387988538431089141059141907303952646329437804826382383",
      "chopra-verify:1:share:guest:461759716064950899834022608935266541689819330137048955286461",
    ]) {
      drawQR(canvas, text);
      const pixels = canvas.getContext("2d").getImageData(0, 0, canvas.width, canvas.height);
      if (decode(pixels) !== text) throw Error("Unexpected safety QR payload");
    }
  });
}
const show = async (p) => {
  await p.click("#security");
  await p.click("#verifyRecipient");
  await p.locator("#safetyCanvas").waitFor();
};
const snapshot = async (p) =>
  p.locator("#safetyCanvas").evaluate(async (canvas) => {
    const { default: decode } = await import("/qr/decode.js");
    return {
      data: canvas.toDataURL(),
      value: decode(canvas.getContext("2d").getImageData(0, 0, canvas.width, canvas.height)),
    };
  });
async function fakeCamera(p, image) {
  await p.evaluate(async (data) => {
    const canvas = document.createElement("canvas");
    canvas.width = canvas.height = 640;
    const context = canvas.getContext("2d");
    const img = new Image();
    img.src = data;
    await img.decode();
    navigator.mediaDevices.getUserMedia = async () => {
      const stream = canvas.captureStream(10);
      window.testTrack = stream.getVideoTracks()[0];
      const paint = () => {
        if (window.testTrack.readyState === "ended") return;
        context.drawImage(img, 0, 0, 640, 640);
        setTimeout(paint, 100);
      };
      paint();
      return stream;
    };
  }, image);
}
async function scan(p, image, message) {
  await fakeCamera(p, image);
  await p.click("#scanSafety");
  await p.locator("#comparisonResult").filter({ hasText: message }).waitFor();
  assert(await p.evaluate(() => window.testTrack.readyState === "ended"));
}
async function join(a, b) {
  await a.evaluate(() => {
    const Peer = window.RTCPeerConnection;
    window.RTCPeerConnection = class extends Peer {
      constructor(options) {
        super(options);
        window.testPeer = this;
      }
    };
  });
  await a.click("#create");
  await a.locator("#invite").waitFor();
  await a.click("#showQR");
  const invite = await a.locator("#qrCanvas").evaluate((c) => c.toDataURL());
  await a.click("#qrClose");
  await b.fill("#code", await a.inputValue("#invite"));
  await b.click("#joinButton");
  await Promise.all([a, b].map((p) => p.locator("#room").waitFor()));
  await a.waitForFunction(() => document.querySelector("#networkPath").textContent === "Direct");
  await a.evaluate(() => {
    const peer = window.testPeer;
    Object.defineProperty(peer, "connectionState", { value: "disconnected", configurable: true });
    peer.dispatchEvent(new Event("connectionstatechange"));
    if (!document.querySelector("#networkPath").textContent.includes("Reconnecting")) throw Error("no recovery");
    delete peer.connectionState;
    peer.dispatchEvent(new Event("connectionstatechange"));
  });
  await a.waitForFunction(() => document.querySelector("#networkPath").textContent === "Direct");
  return invite;
}
async function tryFileEvents(p) {
  await p.evaluate(() => {
    const data = new DataTransfer();
    data.items.add(new File(["private"], "blocked.txt"));
    window.dispatchEvent(new ClipboardEvent("paste", { clipboardData: data, cancelable: true }));
    for (const type of ["dragover", "drop"])
      window.dispatchEvent(new DragEvent(type, { dataTransfer: data, cancelable: true }));
    const picker = document.querySelector("#picker");
    picker.files = data.files;
    picker.dispatchEvent(new Event("change"));
  });
  assert.equal(await p.locator(".transfer").count(), 0);
}
try {
  for (const app of ["chat", "share"]) {
    const a = await chrome.newPage(browserOptions);
    const b = await chrome.newPage({ ...browserOptions, viewport: { width: 320, height: 610 } });
    const pair = [a, b];
    for (const p of pair) {
      p.setDefaultTimeout(12000);
      await unlock(p, app);
    }
    if (app === "chat") await checkLayouts(a);
    const invite = await join(a, b);
    let requests = 0;
    const count = () => requests++;
    for (const p of pair) p.on("request", count);
    await Promise.all(pair.map(show));
    const host = await snapshot(a),
      guest = await snapshot(b);
    const digits = (await a.textContent("#fingerprint")).replaceAll(" ", "");
    assert(/^\d{60}$/.test(digits));
    assert(host.value === "chopra-verify:1:" + app + ":host:" + digits);
    assert(guest.value === "chopra-verify:1:" + app + ":guest:" + digits);
    assert(
      await b.locator("#securityPanel").evaluate((panel) => panel.scrollWidth <= panel.clientWidth),
    );
    await scan(b, invite, "Scan a safety number");
    await scan(b, guest.data, "your own code");
    assert(await b.locator("#verifiedMark").isHidden());
    await scan(b, host.data, "Safety numbers match");
    assert(await b.locator("#verifiedMark").isHidden());
    await b.click("#markVerified");
    assert(await b.locator("#verifiedMark").isVisible());
    assert(await a.locator("#verifiedMark").isHidden());
    await scan(a, guest.data, "Safety numbers match");
    await a.click("#markVerified");
    await show(b);
    await b.evaluate(
      () =>
        (navigator.mediaDevices.getUserMedia = async () => {
          throw new Error("unavailable");
        }),
    );
    await b.click("#scanSafety");
    await b.getByText(/Camera unavailable/).waitFor();
    await b.click("#securityBack");
    await b.click("#securityClose");
    for (const id of ["securityPanel", "leave", "info", "qrDialog"]) {
      await b.locator("#" + id).evaluate((dialog) => dialog.showModal());
      await tryFileEvents(b);
      await b.keyboard.press("Escape");
      await b.locator("#" + id).waitFor({ state: "hidden" });
    }
    assert.equal(await a.locator(".transfer").count(), 0);
    assert.equal(requests, 0, "comparison must work without contacting any server");
    for (const p of pair) p.off("request", count);
    await a.click("#end");
    await a.click("#confirm");
    for (const p of pair) {
      await p.locator("#done").waitFor();
      assert.equal(await p.textContent("#fingerprint"), "");
      assert.equal(await p.textContent("#cipher"), "");
      assert.equal(await p.locator("#safetyCanvas").evaluate((c) => c.width), 0);
      await p.reload();
      await p.locator("#create:enabled").waitFor();
    }
    await join(a, b);
    assert(await b.locator("#verifiedMark").isHidden());
    await show(b);
    assert((await snapshot(b)).value !== guest.value, "fresh session must have a fresh number");
    await b.click("#markVerified");
    // Hold the first read until after teardown, with a second file queued.
    await b.evaluate(() => {
      const read = Blob.prototype.arrayBuffer;
      Blob.prototype.arrayBuffer = function () {
        Blob.prototype.arrayBuffer = read;
        return new Promise((resolve) => {
          window.finishRead = () => resolve(read.call(this));
        });
      };
      const data = new DataTransfer();
      for (const name of ["active.txt", "queued.txt"])
        data.items.add(new File(["test"], name));
      window.dispatchEvent(new ClipboardEvent("paste", { clipboardData: data }));
    });
    await a.getByRole("button", { name: "Accept", exact: true }).click();
    await b.waitForFunction(() => !!window.finishRead);
    assert.equal(await b.locator(".transfer").count(), 2);
    await show(b);
    await fakeCamera(b, host.data);
    await b.click("#scanSafety");
    await b.locator("#intro").filter({ hasText: "Safety numbers differ" }).waitFor();
    await b.keyboard.press("Escape");
    await b.evaluate(() => {
      window.finishRead();
      document.querySelector("#message").value = "blocked";
      document.querySelector("#composer").dispatchEvent(new Event("submit", { cancelable: true }));
    });
    await tryFileEvents(b);
    await Promise.all(pair.map((p) => p.locator("#done").waitFor()));
    assert(await b.evaluate(() => window.testTrack.readyState === "ended"));
    for (const p of pair) {
      assert.equal(await p.locator(".transfer,.bubble,dialog[open]").count(), 0);
      assert.equal(await p.textContent("#fingerprint"), "");
      assert(await p.locator("#verifiedMark").isHidden());
    }
    for (const p of pair) {
      await p.reload();
      await p.locator("#create:enabled").waitFor();
    }
    await join(a, b);
    await a.evaluate(() => {
      const peer = window.testPeer;
      Object.defineProperty(peer, "connectionState", { value: "disconnected" });
      peer.dispatchEvent(new Event("connectionstatechange"));
    });
    await a.locator("#notice").filter({ hasText: "Reconnecting" }).waitFor();
    await a.locator("#done").waitFor({ timeout: 20000 });
    assert.equal(await a.textContent("#title"), "Connection lost");
    assert.equal(await a.textContent("#fingerprint"), "");
    await b.locator("#done").waitFor();
    console.log("PASS", app, "temporary recovery and sustained disconnect cleanup");
    for (const p of pair) await p.close();
    console.log(
      "PASS",
      app,
      "safety QR, automatic mismatch teardown, active and queued cancellation, modal file blocking",
    );
  }
} finally {
  await chrome.close();
}
