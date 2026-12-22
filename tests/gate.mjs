import assert from "node:assert/strict";
import { chromium } from "playwright";
import { browserOptions, origin, unlock } from "./access.mjs";
const chrome = await chromium.launch({ channel: "chrome" });
try {
  for (const app of ["chat", "share"]) {
    const page = await chrome.newPage({ ...browserOptions, viewport: { width: 390, height: 844 } });
    page.setDefaultTimeout(13000);
    const base = origin(app),
      other = app === "chat" ? "share" : "chat";
    const http = page.request;
    for (const path of ["/" + app + "/", "/proof.wasm"]) {
      const response = await http.get(base + path);
      assert.equal(response.status(), path === "/proof.wasm" ? 401 : 200);
      const headers = response.headers();
      assert.equal(headers["strict-transport-security"], "max-age=86400");
      assert.equal(headers["permissions-policy"], "camera=(self), microphone=(), geolocation=()");
      assert.equal(headers["cache-control"], "no-store");
      assert.equal(headers["cross-origin-resource-policy"], "same-origin");
      assert.equal(headers["cross-origin-opener-policy"], "same-origin");
    }
    const post = (path, data = {}, from = base) =>
      http.post(base + "/" + app + "/" + path, { data, headers: { Origin: from } });
    for (const file of [
      "shell.js",
      "qr.js",
      "security.js",
      "proof.wasm",
      "wasm_exec.js",
      "shell.css",
      app + "/settings",
    ]) {
      assert.equal((await http.get(base + "/" + file)).status(), 401, file);
    }
    for (const path of ["publish", "wait", "answer", "take"])
      assert.equal((await post(path)).status(), 401);
    for (const path of ["/lab/", "/_check", "/shell.html", "/" + other + "/"])
      assert.equal((await http.get(base + path)).status(), 404, path);
    assert.equal((await post("login", { password: "bad" }, origin(other))).status(), 403);
    assert.equal((await post("login", { password: "bad" })).status(), 401);
    await page.goto(base);
    await page.locator("input[type=password]").waitFor();
    if (process.env.SCREENSHOT) await page.screenshot({ path: ".build/" + app + "-locked.png" });
    await unlock(page, app);
    const cookies = await page.context().cookies();
    assert.equal(cookies.length, 1);
    const [cookie] = cookies;
    assert(
      cookie.httpOnly && cookie.secure && cookie.sameSite === "Strict" && cookie.expires === -1,
    );
    assert.equal(
      (await http.get(base + "/proof.wasm")).headers()["content-type"],
      "application/wasm",
    );
    assert.equal(
      await page
        .locator("nav a:not([aria-current])")
        .getAttribute("href")
        .then((s) => new URL(s).origin),
      origin(other),
    );
    assert.equal((await post("take", {}, origin(other))).status(), 403);
    for (const headers of [{ Origin: origin(other) }, { "Sec-Fetch-Site": "same-site" }]) {
      assert.equal((await http.get(base + "/" + app + "/settings", { headers })).status(), 403);
    }
    await page.click("#lockApp");
    await page.locator("input[type=password]").waitFor();
    const replay = await http.get(base + "/shell.js", {
      headers: { Cookie: cookie.name + "=" + cookie.value },
    });
    assert.equal(replay.status(), 401);
    assert.equal((await http.get(base + "/" + app + "/settings")).status(), 401);
    await page.close();
    console.log("PASS", app, "password gate, protected assets, origin, cookie and logout");
  }
} finally {
  await chrome.close();
}
