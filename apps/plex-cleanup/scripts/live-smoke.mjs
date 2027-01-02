#!/usr/bin/env node
// Browser-only checks. Every service response is synthetic and local.
import { chromium } from "playwright";
import { createServer } from "vite";
import assert from "node:assert/strict";

const server = await createServer({
  server: { host: "127.0.0.1", port: 4178, strictPort: true, hmr: false },
});
await server.listen();
const origin = "http://127.0.0.1:4178";
let browser;
try {
  browser = await chromium.launch({
    headless: true,
    ...(process.env.CHROME_EXECUTABLE
      ? { executablePath: process.env.CHROME_EXECUTABLE }
      : {}),
  });
  for (const viewport of [
    { width: 1440, height: 900 },
    { width: 390, height: 844 },
  ]) {
    const context = await browser.newContext({
      viewport,
      reducedMotion: "reduce",
    });
    context.setDefaultTimeout(60000);
    let state = "signed-out";
    let holdCatalog = false;
    let completeCatalog;
    const catalogGate = new Promise(resolve => {completeCatalog = resolve});
    let emails = false;
    let removalOn = false;
    let executeOn = false;
    const removalJobs = [];
    let previewIds = [];
    let releasePreview;
    const previewGate = new Promise(resolve => {releasePreview = resolve});
    const currentId = () => state === "owner" ? "synthetic-owner" : state === "reviewer" ? "synthetic-reviewer" : "synthetic-user";
    const makePreview = (id = "preview-1") => ({
      id, items: previewIds.map((key) => items.find((i) => i.id === key)).filter(Boolean),
      files: previewIds.length, bytes: previewIds.length * 1000, warnings: ["Logical size may differ from reclaimed storage."],
      required: previewIds.length > 1 ? "DELETE" : "none", large: false,
      expiresAt: new Date(Date.now() + 300000).toISOString(),
      dryRun: !executeOn, mode: "files",
    });
    const calls = [];
    const access = [
      { id: "synthetic-request", name: "Requested member", status: "pending" },
      { id: "synthetic-approved", name: "Approved member", status: "approved" },
    ];
    const items = Array.from({ length: 5000 }, (_, i) => ({
      id: String(i + 1),
      title:
        i === 4999
          ? "Distant Horizon"
          : "Synthetic Title " + String(i).padStart(4, "0"),
      ...(i===4999 ? {plays:0,importedAt:"2021-01-01T00:00:00Z",requestCount:2,requester:"Casey",myRequests:["2021-01-01T00:00:00Z"]}:{}),
      year: 2020,
      type: "movie",
      summary: i === 4999 ? "<img src=x onerror=alert(1)>" : "Synthetic synopsis.",
      genres: ["Drama"],
      poster: i === 4999 ? "javascript:alert(1)" : "/api/art/" + (i + 1) + "/poster",
      backdrop: "/api/art/" + (i + 1) + "/backdrop",
    }));
    const related = {
      id: "synthetic-season", title: "Related season", type: "season",
      parentId: "5000", year: 2020, summary: "", genres: [],
      keepBy: [{ id: "other-member", name: "Other member" }],
    };
    await context.route("**/*", async (route) => {
      const url = new URL(route.request().url());
      if (url.origin !== origin) return route.abort();
      if (!url.pathname.startsWith("/api/")) return route.continue();
      calls.push(url.pathname);
      if (url.pathname === "/api/session") {
        const user =
          state === "signed-out"
            ? null
            : {
                id: currentId(),
                name: state === "owner" ? "Test owner" : "Test member",
                owner: state === "owner",
                deletionAdmin: state === "reviewer",
                eligible: true,
                approved: !["restricted", "requestable", "pending"].includes(state),
                accessRequested: state === "pending",
              };
        if (state === "unknown")
          return route.fulfill({ json: { user, fixture: false } });
        return route.fulfill({
          json: {
            user, fixture: false, mode: "plex", readOnly: !executeOn,
            memberManagement: state !== "restricted",
            keepEnabled: state === "keeps", notificationsEnabled: state === "keeps",
            removalEnabled: removalOn,
            executionEnabled: executeOn,
            dryRun: !executeOn,
          },
        });
      }
      if (url.pathname.startsWith("/api/removals")) {
        assert(removalOn, "removal API requested while disabled");
        const path = url.pathname;
        if (path === "/api/removals") {
          assert.equal(route.request().method(), "GET");
          const canReview = state === "owner" || state === "reviewer";
          return route.fulfill({ json: {
            jobs: removalJobs.filter((j) => j.actorId === currentId()).map((j) => ({ ...j, own: true })),
            queue: canReview ? removalJobs.filter((j) => j.status === "awaiting_review" && (state === "owner" || j.actorId !== currentId())).map((j) => ({ ...j, own: j.actorId === currentId() })) : [],
            canReview, executionEnabled: executeOn, dryRun: !executeOn,
          } });
        }
        assert.equal(route.request().method(), "POST");
        const body = route.request().postDataJSON();
        if (path === "/api/removals/preview") {
          previewIds = body.ids;
          await previewGate;
          assert(["files", "stop"].includes(body.mode));
          return route.fulfill({ json: makePreview() });
        }
        if (path === "/api/removals/confirm") {
          const job = { id: "job-" + (removalJobs.length + 1), actor: currentId(), actorId: currentId(),
            items: makePreview().items, files: previewIds.length, bytes: previewIds.length * 1000,
            status: "awaiting_review", deadline: "", dryRun: !executeOn };
          removalJobs.push(job);
          return route.fulfill({ json: job });
        }
        if (path === "/api/removals/cancel") {
          const job = removalJobs.find((j) => j.id === body.id && j.actorId === currentId());
          assert(job);
          job.status = job.status === "awaiting_review" ? "withdrawn" : "cancelled";
          return route.fulfill({ json: job });
        }
        if (path === "/api/removals/review") {
          assert(["owner", "reviewer"].includes(state));
          const job = removalJobs.find((j) => j.id === body.id);
          assert(job && (state === "owner" || job.actorId !== currentId()));
          previewIds = job.items.map((i) => i.id);
          return route.fulfill({ json: makePreview("review-1") });
        }
        if (path === "/api/removals/approve") {
          assert(executeOn && ["owner", "reviewer"].includes(state));
          const job = removalJobs.find((j) => j.id === body.id);
          assert(job && (state === "owner" || job.actorId !== currentId()));
          assert.equal(body.reviewId, "review-1");
          job.status = "pending";
          job.deadline = new Date(Date.now() + 60000).toISOString();
          job.dryRun = false;
          return route.fulfill({ json: job });
        }
        if (path === "/api/removals/reject") {
          const job = removalJobs.find((j) => j.id === body.id);
          assert(job && ["owner", "reviewer"].includes(state));
          job.status = "rejected";
          return route.fulfill({ json: job });
        }
        throw new Error("Unexpected removal API call " + path);
      }
      if (url.pathname === "/api/access-request") {
        assert.equal(route.request().method(), "POST");
        assert.equal(state, "requestable");
        state = "pending";
        return route.fulfill({ json: { ok: true } });
      }
      if (url.pathname === "/api/notifications") {
        if (route.request().method() === "POST") emails = route.request().postDataJSON().enabled;
        return route.fulfill({json:{available:true,enabled:emails,entries:[{
          token:"a".repeat(32), items:["5000"], saved:false, until:new Date(Date.now()+86400000).toISOString()
        }]}});
      }
      if (url.pathname === "/api/keep") {
        assert.equal(state, "keeps");
        assert.equal(route.request().method(), "POST");
        const { id, starred } = route.request().postDataJSON();
        const item = items.find((i) => i.id === id);
        assert(item);
        item.keepBy = starred ? [{ id: "synthetic-user", name: "Test member" }] : [];
        return route.fulfill({ json: { keepBy: item.keepBy } });
      }
      if (url.pathname === "/api/members") {
        assert.equal(state, "owner");
        return route.fulfill({
          json: { members: access, requests: access.filter((m) => m.status === "pending") },
        });
      }
      if (url.pathname === "/api/members/import") {
        assert.equal(state, "owner");
        assert.equal(route.request().method(), "POST");
        access.push({ id: "synthetic-available", name: "Imported member", status: "available", deletionAdmin: false });
        return route.fulfill({ json: { imported: 1 } });
      }
      if (url.pathname === "/api/members/role") {
        assert.equal(state, "owner");
        assert.equal(route.request().method(), "POST");
        const { id, deletionAdmin } = route.request().postDataJSON();
        const member = access.find((m) => m.id === id);
        assert.equal(member?.status, "approved");
        member.deletionAdmin = deletionAdmin;
        return route.fulfill({ json: { ok: true } });
      }
      if (["/api/members/approve", "/api/members/revoke"].includes(url.pathname)) {
        assert.equal(state, "owner");
        assert.equal(route.request().method(), "POST");
        const member = access.find((m) => m.id === route.request().postDataJSON().id);
        assert(member);
        member.status = url.pathname.endsWith("/approve") ? "approved" : "revoked";
        return route.fulfill({ json: { ok: true } });
      }
      if (url.pathname === "/api/catalog") {
        if (holdCatalog) {
          if (url.searchParams.get("view")==="movies") return route.fulfill({json:{partial:true,items:[items[0]]}});
          await catalogGate;
        }
        if (state === "failure")
          return route.fulfill({
            status: 403,
            json: { error: "Access denied" },
          });
        assert(["approved", "owner", "keeps"].includes(state), "catalog requested without approval");
        return route.fulfill({ json: { disk:{total:1000,used:750,saved:100,requested:25,overlap:5,marksKnown:true},items: state === "owner" ? [] : state === "keeps" ? [...items, related] : items } });
      }
      if (url.pathname === "/api/logout" && route.request().method() === "POST") {
        state = "signed-out";
        return route.fulfill({ json: { ok: true } });
      }
      if (/^\/api\/art\/\d+\/(poster|backdrop)$/.test(url.pathname)) {
        // Force one failure to exercise the in-place artwork fallback.
        if (url.pathname === "/api/art/2/poster")
          return route.fulfill({ status: 404 });
        return route.fulfill({
          contentType: "image/svg+xml",
          body: '<svg xmlns="http://www.w3.org/2000/svg" width="200" height="300"><rect width="200" height="300" fill="#345"/></svg>',
        });
      }
      throw new Error("Unexpected API call " + url.pathname);
    });
    const page = await context.newPage();
    const errors = [];
    page.on("pageerror", (e) => errors.push(e.message));
    await page.goto(origin);
    await page.getByRole("link", { name: "Sign in with Plex" }).waitFor();
    assert(!calls.includes("/api/catalog"));
    assert.equal(await page.getByText("Fixture accounts").count(), 0);
    state = "restricted";
    await page.reload();
    await page.getByRole("heading", { name: "Access required" }).waitFor();
    assert(!calls.includes("/api/catalog"));
    assert.equal(await page.getByRole("button", { name: "Request access" }).count(), 0);
    state = "requestable";
    await page.reload();
    await page.getByRole("button", { name: "Request access" }).click();
    await page.getByText("Request pending", { exact: true }).waitFor();
    assert(!calls.includes("/api/catalog"));
    await page.reload();
    await page.getByText("Request pending", { exact: true }).waitFor();
    state = "owner";
    await page.reload();
    await page.getByRole("link", { name: "Profile for Test owner" }).click();
    await page.locator(".profile-links").getByRole("link", { name: "Manage access" }).click();
    await page.getByRole("heading", { name: "Manage access" }).waitFor();
    await page.getByRole("button", { name: "Import Plex users" }).click();
    const importedRow = page.locator(".access-row").filter({ hasText: "Imported member" });
    await importedRow.getByText(/^Available$/).waitFor();
    await importedRow.getByRole("button", { name: "Approve" }).click();
    await importedRow.getByRole("button", { name: "Grant deletion admin" }).click();
    await importedRow.getByRole("button", { name: "Remove deletion admin" }).click();
    await importedRow.getByRole("button", { name: "Grant deletion admin" }).waitFor();
    const requestRow = page.locator(".access-row").filter({ hasText: "Requested member" });
    await requestRow.getByRole("button", { name: "Approve" }).click();
    await page.getByText("No pending access requests.").waitFor();
    await requestRow.getByRole("button", { name: "Revoke" }).click();
    await page.getByRole("button", { name: "Cancel" }).click();
    await requestRow.getByRole("button", { name: "Revoke" }).click();
    await page.getByRole("button", { name: "Confirm revoke" }).click();
    await requestRow.getByText(/^Revoked$/).waitFor();
    await requestRow.getByRole("button", { name: "Approve" }).click();
    await requestRow.getByText(/^Approved$/).waitFor();
    calls.length = 0;
    state = "keeps";
    await page.goto(origin + "/#review=" + "a".repeat(32));
    await page.getByRole("button",{name:"Notifications",exact:true}).waitFor();
    await page.waitForURL(origin + "/item/5000");
    await page.getByRole("button",{name:"Notifications",exact:true}).click();
    await page.getByRole("checkbox",{name:/Email me/}).click();
    await page.getByRole("checkbox",{name:/Email me/,checked:true}).waitFor();
    await page.getByRole("dialog").getByRole("link",{name:/Distant Horizon/}).click();
    assert(emails);
    await page.getByText("Related titles have keep marks.").waitFor();
    await page.getByRole("button", { name: "Mark to keep" }).click();
    await page.getByText("Marked to keep by Test member. Removal is blocked while saved.").waitFor();
    await page.getByRole("link", { name: "Starred", exact: true }).first().click();
    await page.getByRole("link", { name: "Distant Horizon" }).click();
    await page.getByRole("button", { name: "Remove my keep" }).click();
    await page.getByRole("button", { name: "Mark to keep" }).waitFor();
    calls.length = 0;
    state = "unknown";
    await page.reload();
    await page.getByText("Workspace configuration unavailable.").waitFor();
    assert(!calls.includes("/api/catalog"));
    state = "approved";
    await page.goto(origin);
    await page.getByRole("heading", { name: "Library overview" }).waitFor();
    await page
      .getByRole("link", { name: "Movies", exact: true })
      .first()
      .click();
    await page.getByText("5000 titles").waitFor();
    assert(
      (await page.locator(".poster-wrap").count()) <= 120,
      "unbounded initial grid",
    );
    assert.equal(
      await page.locator('img[loading="lazy"]').count(),
      await page.locator(".plex-art").count(),
    );
    await page.getByLabel("Artwork unavailable").first().waitFor();
    assert.equal(
      await page.getByRole("button", { name: /delete|select|star/i }).count(),
      0,
    );
    await page
      .getByRole("textbox", { name: "Search library" })
      .fill("Distant Horizon");
    await page.getByRole("textbox", { name: "Search library" }).press("Enter");
    await page.getByRole("link", { name: "Distant Horizon" }).click();
    await page.getByRole("heading", { name: "Distant Horizon" }).waitFor();
    await page.getByText("<img src=x onerror=alert(1)>", { exact: true }).waitFor();
    assert.equal(await page.locator('img[src^="javascript:"]').count(), 0);
    assert.equal(
      await page.getByRole("button", { name: /delete|star/i }).count(),
      0,
    );
    await page.goto(origin);
    await page.getByRole("button", { name: "Refresh library" }).waitFor();
    state = "failure";
    await page.getByRole("button", { name: "Refresh library" }).click();
    await page
      .getByRole("heading", { name: "Library unavailable" })
      .waitFor({ timeout: 60000 });
    assert.equal(
      await page.getByText("Synthetic Title 0000").count(),
      0,
      "stale catalog visible after denial",
    );
    state = "approved";
    await page.reload();
    await page.getByRole("heading", { name: "Library overview" }).waitFor();
    holdCatalog = true;
    await page.goto(origin + "/movies");
    await page.getByText(/Movies are ready/).waitFor();
    await page.getByText("Synthetic Title 0000", {exact:true}).waitFor();
    holdCatalog = false;
    completeCatalog();
    await page.getByText("5000 titles").waitFor();
    removalOn = true;
    await page.goto(origin + "/insights");
    await page.getByRole("meter",{name:"Media storage used"}).waitFor();
    await page.getByText(/5 B in red also has a keep mark/).waitFor();
    await page.locator(".insight-row").getByText("Distant Horizon").waitFor();
    await page.getByRole("button",{name:/Unwatched over 6 months/}).waitFor();
    assert.equal(await page.locator(".insight-choices button").count(),3);
    await page.getByRole("button",{name:/My requests/}).click();
    await page.locator(".insight-row").click();
    await page.getByRole("button",{name:"Preview removal"}).click();
    await page.getByRole("dialog",{name:"Preparing removal preview"}).waitFor();
    releasePreview();
    await page.getByRole("dialog",{name:"Prepare removal request"}).waitFor();
    await page.getByRole("button",{name:"Cancel",exact:true}).click();
    await page.goto(origin);
    executeOn = true;
    await page.reload();
    await page.getByRole("heading", { name: "Library overview" }).waitFor();
    await page.getByRole("link", { name: "Profile for Test member" }).click();
    await page.getByRole("button", { name: "Sign out" }).click();
    await page.getByRole("link", { name: "Sign in with Plex" }).waitFor();
    assert.equal(await page.getByText("Synthetic Title 0000").count(), 0);
    assert.deepEqual(errors, []);
    await context.close();
    console.log("Live-mode synthetic smoke passed at " + viewport.width + "px");
  }
} finally {
  await browser?.close();
  await server.close();
}
