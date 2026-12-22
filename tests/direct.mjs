// Explicit opt-in only. Use disposable pairing data. Report candidate types, never addresses.
import assert from "node:assert/strict";
import { randomBytes } from "node:crypto";
import { readFile } from "node:fs/promises";
import { chromium, firefox } from "playwright";
import { unlock } from "./access.mjs";

const chrome = await chromium.launch({ channel: "chrome" });
const fox = await firefox.launch();
try {
  let failed = false;
  for (const app of ["chat", "share"]) {
    const discovered = new Set();
    const pages = await Promise.all([chrome.newPage(), fox.newPage()]);
    try {
      for (const p of pages) {
        p.setDefaultTimeout(42000);
        await unlock(p, app);
        const { iceServers } = await (await p.request.get(p.url() + "settings")).json();
        assert(
          iceServers.length && iceServers.every((s) => s.urls.every((u) => u.startsWith("stun:"))),
        );
        await p.route(/\/(publish|answer)$/, async (route) => {
          const body = route.request().postDataJSON();
          const types = [...body.sdp.matchAll(/^a=candidate:.*? typ (\w+)/gm)].map((m) => m[1]);
          console.log(app, p === pages[0] ? "Chrome" : "Firefox", "candidates", [
            ...new Set(types),
          ]);
          assert(!types.includes("relay"));
          if (types.includes("srflx")) discovered.add(p);
          // Simulate networks where one or both peers cannot resolve LAN candidates.
          if (
            process.env.PUBLIC_ONLY === "1" ||
            (process.env.PUBLIC_ONLY === "one" && p === pages[app === "chat" ? 0 : 1])
          ) {
            body.sdp = body.sdp.replace(/^a=candidate:.*? typ host.*\r?\n/gm, "");
            if (!body.sdp.includes(" typ srflx")) return route.abort();
            return route.continue({ postData: JSON.stringify(body) });
          }
          await route.continue();
        });
      }
      const [a, b] = pages;
      await a.click("#create");
      await a.locator("#invite:visible,#done:visible").waitFor();
      assert(await a.locator("#invite").isVisible(), await a.textContent("#title"));
      await b.fill("#code", await a.inputValue("#invite"));
      await b.click("#joinButton");
      const result = await Promise.all(
        pages.map(async (p) => {
          await p.locator("#room:visible,#done:visible").waitFor();
          return (await p.locator("#room").isVisible())
            ? "connected"
            : await p.textContent("#title");
        }),
      );
      if (result.some((r) => r !== "connected")) {
        console.log("FAIL", app, result);
        failed = true;
        continue;
      }
      const count = [];
      for (const p of pages)
        p.on("request", (req) => {
          if (/^https?:/.test(req.url())) count.push(req.method());
        });
      const marker = randomBytes(16).toString("hex");
      if (app === "chat") {
        await a.fill("#message", marker);
        await a.press("#message", "Enter");
        await b.locator(".bubble p").filter({ hasText: marker }).waitFor();
        await a.locator(".mine.bubble span").filter({ hasText: "Delivered" }).waitFor();
      } else {
        const buffer = randomBytes(65536);
        await a.setInputFiles("#picker", {
          name: "test.bin",
          mimeType: "application/octet-stream",
          buffer,
        });
        await b.getByRole("button", { name: "Accept", exact: true }).click();
        const [download] = await Promise.all([
          b.waitForEvent("download"),
          b.getByRole("link", { name: "Download" }).click(),
        ]);
        assert((await readFile(await download.path())).equals(buffer));
      }
      assert.equal(discovered.size, 2, "Both browsers must discover a STUN address");
      assert.equal(count.length, 0);
      assert.equal(await a.textContent("#networkPath"), "Direct");
      console.log("PASS", app, "direct delivery, no HTTP requests during transfer");
    } finally {
      await Promise.all(pages.map((p) => p.close()));
    }
  }
  assert(!failed, "Direct connection test failed");
} finally {
  await Promise.all([chrome.close(), fox.close()]);
}
