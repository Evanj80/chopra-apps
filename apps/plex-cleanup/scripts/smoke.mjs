#!/usr/bin/env node
// Run against a local synthetic fixture server only.
import { createRequire } from 'node:module';
import { resolve } from 'node:path';
import { mkdir } from 'node:fs/promises';
import assert from 'node:assert/strict';

const require = createRequire(import.meta.url);
const playwright = require(process.env.PLAYWRIGHT_MODULE || 'playwright');
const browserName = process.env.PURGE_BROWSER || 'chromium';
if (!['chromium', 'firefox'].includes(browserName)) throw new Error('Unsupported browser.');
const base = new URL(process.env.PURGE_SMOKE_URL || 'http://127.0.0.1:8788');
if (base.protocol !== 'http:' || !['127.0.0.1', 'localhost'].includes(base.hostname)) {
  throw new Error('Smoke tests require a loopback HTTP fixture server.');
}
const browser = await playwright[browserName].launch({
  ...(browserName === 'chromium' && process.env.CHROME_EXECUTABLE ? { executablePath: process.env.CHROME_EXECUTABLE } : {}),
  headless: true,
});
try {
  for (const [name, viewport] of [
    ['desktop', { width: 1440, height: 900 }],
    ['mobile', { width: 390, height: 844 }],
  ]) {
    const context = await browser.newContext({ viewport, reducedMotion: 'reduce' });
    context.setDefaultTimeout(60000);
    await context.route('**/*', route => {
      const url = new URL(route.request().url());
      return url.origin === base.origin || ['data:', 'blob:'].includes(url.protocol)
        ? route.continue() : route.abort();
    });
    const page = await context.newPage();
    const errors = [];
    page.on('pageerror', error => errors.push(error.message));
    await page.goto(base.href, { waitUntil: 'domcontentloaded' });
    const sessionResponse = await context.request.get(new URL('/api/session', base).href);
    assert(sessionResponse.ok(), 'Fixture session unavailable');
    assert.equal((await sessionResponse.json()).fixture, true, 'Refusing non-fixture server');
    await page.getByRole('link', { name: 'Movies', exact: true }).first().waitFor();
    const screenshotDir = process.env.PURGE_SCREENSHOT_DIR || '/tmp';
    await mkdir(screenshotDir, { recursive: true });
    await page.screenshot({ path: resolve(screenshotDir, 'purge-' + name + '.png'), fullPage: true });
    await page.getByRole('link', { name: 'Movies', exact: true }).first().click();
    await page.getByRole('textbox', { name: 'Search library' }).fill('Interstellar');
    await page.getByRole('textbox', { name: 'Search library' }).press('Enter');
    await page.getByRole('link', { name: /Interstellar/i }).first().waitFor();
    await page.getByRole('link', { name: /Interstellar/i }).first().click();
    await page.getByRole('button', { name: /^Star$/ }).waitFor();
    await page.getByRole('button', { name: /^Delete$/ }).click();
    const review = page.getByRole('dialog', { name: /Review removal/i });
    await review.waitFor();
    await review.getByRole('button', { name: /Start 60-second window/i }).click();
    await page.waitForURL('**/activity');
    await page.getByText(/Removal pending/).waitFor();
    await page.getByRole('button', { name: /^Cancel$/ }).first().click();
    await page.getByText('Removal cancelled', { exact: true }).waitFor();
    assert.deepEqual(errors, [], name + ' page errors');
    await context.close();
    console.log(name + ' smoke passed');
  }
} finally {
  await browser.close();
}
