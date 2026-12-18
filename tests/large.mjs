import { strict as assert } from "node:assert";
import { createHash, randomBytes } from "node:crypto";
import { mkdtemp, open, rm } from "node:fs/promises";
import { createReadStream } from "node:fs";
import { join } from "node:path";
import { tmpdir } from "node:os";
import { chromium } from "playwright";

import { unlock, browserOptions } from "./access.mjs";
const folder = await mkdtemp(join(tmpdir(), "choprashare-"));
const browser = await chromium.launch({ channel: "chrome" });
const limit = 1000000000;
try {
  const a = await browser.newPage(browserOptions),
    b = await browser.newPage(browserOptions);
  const errors = [];
  for (const p of [a, b]) {
    p.on("pageerror", (e) => errors.push(e.message));
    p.on("console", (m) => {
      if (m.type() === "error") console.error(m.text());
    });
    await unlock(p, "share");
  }
  // Use a real writable file stream in a disposable browser profile. Only
  // the native picker is substituted, since automation cannot accept it.
  await b.evaluate(() => {
    window.showSaveFilePicker = async () =>
      (await navigator.storage.getDirectory()).getFileHandle("large.bin", { create: true });
  });
  await a.click("#create");
  await a.locator("#invite").waitFor();
  await b.fill("#code", await a.inputValue("#invite"));
  await b.click("#joinButton");
  await Promise.all([a, b].map((p) => p.locator("#room").waitFor()));
  const path = join(folder, "test.bin");
  const file = await open(path, "w");
  try {
    await file.truncate(limit + 1);
    await a.setInputFiles("#picker", path);
    await a.locator("#notice").filter({ hasText: "1 GB" }).waitFor();
    assert.equal(await b.locator(".transfer").count(), 0);
    console.log("PASS 1,000,000,001 bytes rejected before offer");
    await file.truncate(limit);
    for (let pos = 0; pos < limit; pos += 1024 * 1024)
      await file.write(randomBytes(64), 0, 64, pos);
    await file.write(randomBytes(128), 0, 128, limit - 128);
  } finally {
    await file.close();
  }
  const sha = async (path) => {
    const hash = createHash("sha256");
    for await (const b of createReadStream(path)) hash.update(b);
    return hash.digest("hex");
  };
  const expected = await sha(path);
  await a.setInputFiles("#picker", path);
  const start = Date.now();
  await b.getByRole("button", { name: /Accept/ }).click();
  let last = 0;
  while (true) {
    await new Promise((r) => setTimeout(r, 1000));
    const status = await b.locator(".filedesc small").textContent({ timeout: 3000 });
    if (status.includes("Saved")) break;
    if (!status.includes("%") || errors.length || Date.now() - start > 900000)
      throw Error("Transfer stopped " + status + " " + errors.join());
    if (Date.now() - last > 15000) {
      console.log(status);
      last = Date.now();
    }
  }
  await a.locator(".filedesc small").filter({ hasText: "Delivered" }).waitFor();
  console.log("Saved in", Math.round((Date.now() - start) / 1000), "s");
  const download = b.waitForEvent("download");
  await b.evaluate(async () => {
    const f = await (
      await (await navigator.storage.getDirectory()).getFileHandle("large.bin")
    ).getFile();
    const a = document.createElement("a");
    a.href = URL.createObjectURL(f);
    a.download = "verified.bin";
    a.click();
  });
  const actual = await sha(await (await download).path());
  assert.equal(actual, expected);
  assert.deepEqual(errors, []);
  console.log("PASS 1,000,000,000 bytes, independent SHA-256 match", actual);
} finally {
  await browser.close();
  await rm(folder, { force: true, recursive: true });
}
