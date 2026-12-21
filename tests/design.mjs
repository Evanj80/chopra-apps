// UI checks and review images of real loopback sessions. Only synthetic
// payloads are used. Never take screenshots while an invitation is visible.
import { chromium } from "playwright";
import { mkdir } from "node:fs/promises";
import assert from "node:assert/strict";
import { unlock } from "./access.mjs";
const dir = process.env.DESIGN_DIR || "screenshots";
await mkdir(dir, { recursive: true });
const browser = await chromium.launch({ channel: "chrome" });
const desktop = { width: 1190, height: 780 },
  phone = { width: 390, height: 844 };
async function capture(p, name) {
  await p.mouse.move(0, 0);
  await p.waitForTimeout(360);
  assert(!(await p.locator("#invite").isVisible()));
  assert(
    await p.evaluate(
      () =>
        document.body.scrollWidth <= innerWidth &&
        document.documentElement.scrollHeight <= innerHeight + 1,
    ),
    name + " overflows",
  );
  await p.screenshot({ path: dir + "/" + name + ".png" });
}
async function run(app) {
  const name = app === "chat" ? "ChopraChat" : "ChopraShare";
  const desktopPage = await browser.newPage({ viewport: desktop, colorScheme: "light" });
  const mobile = await browser.newPage({
    viewport: phone,
    colorScheme: "dark",
    isMobile: true,
    hasTouch: true,
  });
  const pair = [desktopPage, mobile];
  for (const p of pair) {
    p.setDefaultTimeout(12000);
    await unlock(p, app);
    await p.locator("#create:enabled").waitFor();
    assert.equal(await p.title(), name);
    assert.equal((await p.textContent(".word")).trim(), name);
    assert.equal(await p.locator('link[rel="icon"]').getAttribute("href"), "/" + app + ".svg");
    const initial = await p.evaluate(() => document.documentElement.style.colorScheme);
    assert.equal(initial, p === mobile ? "dark" : "light");
    await p.click("#theme");
    assert.notEqual(initial, await p.evaluate(() => document.documentElement.style.colorScheme));
    await p.click("#theme");
    await capture(p, app + (p === mobile ? "-mobile" : "-desktop"));
  }
  await desktopPage.click("#create");
  await desktopPage.locator("#invite").waitFor();
  assert(
    await desktopPage.locator("#invite").evaluate((el) => el.scrollHeight <= el.clientHeight + 1),
  );
  await mobile.fill("#code", await desktopPage.inputValue("#invite"));
  await mobile.tap("#joinButton");
  await Promise.all(pair.map((p) => p.locator("#room").waitFor()));
  for (const p of pair) assert.equal((await p.textContent(".roomBrand")).trim(), name);
  for (const p of pair) {
    const device = p === mobile ? "mobile" : "desktop";
    await p.click("#security");
    await p.locator("#tlsVersion").waitFor();
    await capture(p, app + "-security-" + device);
    await p.click("#verifyRecipient");
    await p.locator("#fingerprint").waitFor();
    await capture(p, app + "-verify-" + device);
    await p.click("#markVerified");
    await p.locator("#verifiedMark").waitFor();
  }
  const sender = async (p, text) => {
    await p.fill("#message", text);
    await p.click("#send");
    await p
      .locator(".bubble.mine")
      .last()
      .locator("span")
      .filter({ hasText: "Delivered" })
      .waitFor();
  };
  const offer = async (p, name, n) =>
    p.setInputFiles("#picker", {
      name,
      mimeType: "application/octet-stream",
      buffer: Buffer.alloc(n),
    });
  if (app === "chat") {
    await sender(mobile, "Are you still up for the sunrise hike?");
    await sender(desktopPage, "Absolutely. Which trail did you pick?");
    await sender(mobile, "The loop by the lake.");
    await sender(mobile, "It’s about four miles if we take the south fork.");
    await sender(desktopPage, "Perfect. I’ll bring coffee ☕️");
    await sender(mobile, "Meet at the trailhead at 6?");
    await sender(desktopPage, "See you there!");
    const first = mobile.locator(".bubble p").first();
    await first.tap();
    await mobile.locator(".bubble.reveal time").waitFor();
    await first.tap();
    for (const p of pair) {
      await p.locator("#feed").evaluate((el) => {
        el.scrollTop = el.scrollHeight;
      });
      await capture(p, "conversation-" + (p === mobile ? "mobile" : "desktop"));
    }
    for (let i = 0; i < 11; i++) await sender(desktopPage, "Test message " + i);
    await mobile.locator("#feed").evaluate((el) => {
      el.scrollTop = 0;
    });
    await sender(desktopPage, "Unread");
    await mobile.tap("#latest");
    assert(await mobile.locator("#latest").isHidden());
  } else {
    await capture(desktopPage, "drop-zone");
    await offer(mobile, "Trail map.pdf", 850000);
    await desktopPage.getByText("Accept", { exact: true }).click();
    await desktopPage.locator(".transfer a").waitFor();
    await offer(desktopPage, "Sunrise.jpg", 2850000);
    await mobile.getByText("Accept", { exact: true }).click();
    await mobile.locator(".transfer a").waitFor();
    await offer(mobile, "Lake loop.mov", 5780000);
    await desktopPage.getByText("Accept", { exact: true }).waitFor();
    for (const p of pair) await capture(p, "transfers-" + (p === mobile ? "mobile" : "desktop"));
  }
  await mobile.tap("#end");
  await mobile.tap("#stay");
  await desktopPage.click("#end");
  await desktopPage.click("#confirm");
  await Promise.all(pair.map((p) => p.locator("#done").waitFor()));
  for (const p of pair) await p.close();
  console.log(
    "PASS " + app + " desktop, mobile, themes, security panel, safety number and end dialog",
  );
}
try {
  for (const app of ["chat", "share"]) await run(app);
} finally {
  await browser.close();
}
