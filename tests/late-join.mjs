// Run from the repository root with the local image built and ports 8843/8844 free.
import { chromium } from "playwright";
import { randomBytes } from "node:crypto";
import { execFileSync } from "node:child_process";
import assert from "node:assert/strict";
import { setTimeout as pause } from "node:timers/promises";
process.env.STACK_TEST = "1";
const { unlock, origin, browserOptions } = await import("./access.mjs");
const password = randomBytes(25).toString("hex");
const browser = await chromium.launch({ channel: "chrome" });
let started = false;
try {
  execFileSync("scripts/stack.sh", [], {
    input: password + "\n",
    stdio: ["pipe", "ignore", "inherit"],
  });
  started = true;
  process.env.TEST_PASSWORD = password;
  const cases = await Promise.all(
    ["chat", "share"].map(async (app) => {
      const [host, guest] = await Promise.all([0, 1].map(() => browser.newPage(browserOptions)));
      await Promise.all([unlock(host, app), unlock(guest, app)]);
      const requests = [];
      host.on("request", (req) => {
        if (req.url().endsWith("/wait")) requests.push(Date.now());
      });
      await host.click("#create");
      await host.locator("#invite").waitFor();
      return { app, host, guest, requests };
    }),
  );
  const unused = await browser.newPage(browserOptions);
  await unlock(unused, "share");
  await unused.click("#create");
  await unused.locator("#invite").waitFor();
  const room = (await unused.inputValue("#invite")).split(".")[1];
  const start = Date.now();
  console.log("Waiting for two 60-second windows in both apps");
  await pause(154000);
  for (const { app, host, guest, requests } of cases) {
    assert.equal(requests.length, 3);
    assert(requests[1] - requests[0] < 75000 && requests[2] - requests[1] < 75000);
    await guest.fill("#code", await host.inputValue("#invite"));
    await guest.click("#joinButton");
    await Promise.all([host, guest].map((p) => p.locator("#room").waitFor({ timeout: 15000 })));
    const number = await host.textContent("#fingerprint");
    assert.match(number, /^(?:\d{5} ){11}\d{5}$/);
    assert.equal(number, await guest.textContent("#fingerprint"));
    console.log(
      "PASS",
      app,
      "joined after",
      Math.round((Date.now() - start) / 1000),
      "seconds, three waits, matching safety numbers",
    );
  }
  await unused.locator("#done").waitFor({ timeout: 35000 });
  assert.equal(await unused.inputValue("#invite"), "");
  assert(Date.now() - start >= 176000);
  const res = await unused.request.post(origin("share") + "/share/take", {
    headers: { Origin: origin("share") },
    data: { room },
  });
  assert.equal(res.status(), 409);
  console.log(
    "PASS unused invitation expired at",
    Math.round((Date.now() - start) / 1000),
    "seconds",
  );
} finally {
  await browser.close();
  delete process.env.TEST_PASSWORD;
  if (started) execFileSync("scripts/stack.sh", ["down"], { stdio: "inherit" });
}
