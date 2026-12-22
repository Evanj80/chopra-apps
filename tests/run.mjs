// Every run uses a disposable test password. Never load the real password into a test.
import { randomBytes } from "node:crypto";
import { spawn, spawnSync } from "node:child_process";
import { once } from "node:events";
import { createInterface } from "node:readline";
import { mkdtemp, rm } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import assert from "node:assert/strict";
process.env.PLAYWRIGHT_BROWSERS_PATH ??= join(process.cwd(), ".build/browsers");
const suite = process.argv[2] || "full";
const stack = suite.startsWith("containers");
// Normal tests never contact external STUN providers.
if (suite !== "direct") delete process.env.STUN_URLS;
if (suite === "direct" && !process.env.STUN_URLS)
  throw Error("Set STUN_URLS for the direct network test");
const temp = await mkdtemp(join(tmpdir(), "chopra-"));
const password = randomBytes(32).toString("base64url");
function run(cmd, args = [], input) {
  const res = spawnSync(cmd, args, {
    stdio: [input ? "pipe" : "ignore", "inherit", "inherit"],
    input,
  });
  if (res.error) throw res.error;
  assert.equal(res.status, 0, cmd + " failed");
}
let server;
let started = false;
try {
  if (stack) {
    started = true;
    run("scripts/stack.sh", [], password + "\n");
    process.env.STACK_TEST = "1";
  } else {
    process.env.PASSWORD_FILE = join(temp, "password.hash");
    run("scripts/password.sh", [process.env.PASSWORD_FILE], password + "\n");
    process.env.ENABLE_TEST_LAB = "1";
    if (suite !== "e2e") {
      server = spawn("./run.sh", [], {
        env: { ...process.env, PORT: "0" },
        stdio: ["ignore", "pipe", "inherit"],
      });
      const lines = createInterface({ input: server.stdout });
      const [first] = await Promise.race([
        once(lines, "line"),
        once(server, "exit").then(() => {
          throw Error("Test server failed");
        }),
      ]);
      process.env.PORT = first.match(/127\.0\.0\.1:(\d+)/)[1];
    }
  }
  process.env.TEST_PASSWORD = password;
  if (suite === "direct") await import("./direct.mjs");
  if (stack) await import("./gate.mjs");
  if (suite === "containers") await import("./invites.mjs");
  if (["full", "apps", "containers"].includes(suite)) await import("./apps.mjs");
  if (["full", "security", "containers"].includes(suite)) await import("./security.mjs");
  if (["full", "connections", "containers"].includes(suite))
    await import("./connection-errors.mjs");
  if (suite === "full") await import("./browsers.mjs");
  if (suite === "design") await import("./design.mjs");
  if (suite.endsWith("large")) await import("./large.mjs");
  if (stack) await import("./containers.mjs");
  if (suite === "e2e") await import("./e2e.mjs");
} finally {
  delete process.env.TEST_PASSWORD;
  if (server?.exitCode === null) server.kill();
  await rm(temp, { recursive: true, force: true });
  if (started) run("scripts/stack.sh", ["down"]);
}
