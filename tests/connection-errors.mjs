// Exercise the real UI with synthetic failures. Don't contact a STUN or TURN provider.
import assert from "node:assert/strict";
import { chromium } from "playwright";
import { browserOptions, unlock } from "./access.mjs";

const browser = await chromium.launch({ channel: "chrome" });
try {
  for (const app of ["chat", "share"]) {
    const page = await browser.newPage({
      ...browserOptions,
      viewport: { width: 320, height: 568 },
    });
    page.setDefaultTimeout(6000);
    await unlock(page, app);
    const check = async (title, hint) => {
      await page.locator("#done").waitFor();
      assert.equal(await page.textContent("#title"), title);
      assert.match(await page.textContent("#intro"), hint);
      assert.doesNotMatch(await page.innerText("body"), /PRIVATE_RESPONSE|192\.0\.2\.1/);
      assert.equal(await page.inputValue("#invite"), "");
      assert.equal(await page.inputValue("#code"), "");
      assert(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth));
    };
    const reset = async () => {
      await page.click("#restart");
      await page.locator("#create:enabled").waitFor();
    };
    const respond = (path, status) =>
      page.route(
        "**/" + path,
        (route) => route.fulfill({ status, body: "PRIVATE_RESPONSE 192.0.2.1" }),
        { times: 1 },
      );

    await respond("settings", 503);
    await page.reload();
    await check("Pairing server unavailable", /server/);
    await reset();

    for (const [path, status, title, hint] of [
      ["publish", 409, "Couldn’t create invite", /busy/],
      ["publish", 429, "Too many attempts", /Wait/],
      ["publish", 401, "Sign-in expired", /Unlock/],
      ["wait", 410, "Invite expired", /three minutes/],
    ]) {
      if (status === 401) await page.click("#theme");
      await respond(path, status);
      await page.click("#create");
      await check(title, hint);
      await reset();
    }

    // A well-formed but unknown invite should fail at the server, before ICE checks.
    const invite = await page.evaluate((app) => app + "1." + window.proofAPI("create"), app);
    await page.reload();
    await page.locator("#create:enabled").waitFor();
    await page.fill("#code", invite);
    await page.click("#joinButton");
    await check("Invite unavailable", /already been used/);
    await reset();

    await page.evaluate(() => {
      Object.defineProperty(RTCPeerConnection.prototype, "localDescription", {
        get: () => ({ sdp: "v=0\r\n" }),
      });
    });
    await page.click("#create");
    await check("No network address found", /local network access/);
    await reset();

    for (const stage of ["peer", "interrupted", "encryption"]) {
      await page.evaluate((stage) => {
        const proto = RTCPeerConnection.prototype;
        const create = proto.createDataChannel;
        proto.createDataChannel = function (...args) {
          const channel = create.apply(this, args);
          window.simulateFailure = () => {
            if (stage !== "peer") {
              window.proofAPI = () => true;
              channel.dispatchEvent(new Event("open"));
              if (stage === "encryption")
                return window.proofEvent("failed", ["Hybrid TLS handshake failed."]);
            }
            Object.defineProperty(this, "connectionState", { value: "failed" });
            this.dispatchEvent(new Event("connectionstatechange"));
          };
          return channel;
        };
      }, stage);
      await page.click("#create");
      await page.locator("#invite").waitFor();
      await page.evaluate(() => window.simulateFailure());
      if (stage === "interrupted") await check("Secure setup interrupted", /before encryption/);
      else if (stage === "encryption") await check("Encryption check failed", /trusted source/);
      else await check("Direct connection failed", /No relay is configured/);
      await reset();
    }
    await page.close();
    console.log("PASS", app, "connection errors, private details hidden and retry");
  }
} finally {
  await browser.close();
}
