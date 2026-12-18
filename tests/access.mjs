import assert from "node:assert/strict";
export const containerTest = process.env.STACK_TEST === "1";
export const browserOptions = { ignoreHTTPSErrors: containerTest };
export function origin(app) {
  if (containerTest) return app === "chat" ? "https://localhost:8843" : "https://127.0.0.1:8844";
  return "http://127.0.0.1:" + process.env.PORT;
}
export async function unlock(page, app) {
  const password = process.env.TEST_PASSWORD;
  if (!password) throw Error("Start with npm test or npm run test:containers");
  const base = origin(app);
  await page.goto(base + "/" + app + "/");
  await page.locator('input[type="password"]').waitFor();
  assert.equal(await page.title(), app === "chat" ? "ChopraChat" : "ChopraShare");
  assert.equal(await page.locator("#create").count(), 0);
  await page.fill('input[type="password"]', password);
  await page.getByRole("button", { name: "Unlock" }).click();
  await page.locator("#create:enabled").waitFor();
  assert.equal(await page.evaluate(() => document.cookie), "");
}
