import { execFileSync } from "node:child_process";
import assert from "node:assert/strict";
import { chromium } from "playwright";
import { unlock, origin, browserOptions } from "./access.mjs";
const docker = (...args) => execFileSync("docker", args, { encoding: "utf8" }).trim();
const compose = (...args) => docker("compose", "-f", "deploy/local/compose.yaml", ...args);
const browser = await chromium.launch({ channel: "chrome" });
try {
  for (const app of ["chat", "share"]) {
    const name = "chopra" + app;
    const id = compose("ps", "-q", name);
    const info = JSON.parse(docker("inspect", id))[0];
    assert.equal(info.Config.User, "65532:65532");
    assert.equal(info.HostConfig.Privileged, false);
    assert.equal(info.HostConfig.ReadonlyRootfs, true);
    assert.deepEqual(info.HostConfig.CapDrop, ["ALL"]);
    assert.equal(info.NetworkSettings.Ports["8080/tcp"], null);
    assert(info.Mounts.every((m) => !m.RW && m.Destination === "/run/secrets/password.hash"));
    const p = await browser.newPage(browserOptions);
    await unlock(p, app);
    const path = origin(app) + "/" + app + "/settings";
    assert.equal((await p.request.get(path)).status(), 200);
    compose("restart", name);
    assert.equal((await p.request.get(path)).status(), 401);
    // Docker may materialize empty mount targets even for a read-only bind.
    const mountTargets = new Set(["A /run", "A /run/secrets", "A /run/secrets/password.hash"]);
    for (const line of docker("diff", id).split("\n").filter(Boolean))
      assert(mountTargets.has(line), "unexpected writable layer change");
    await p.close();
  }
  // Never print log contents on a failure.
  const logs = compose("logs", "--no-log-prefix");
  assert(logs.length === 0, "unexpected service log output");
  console.log(
    "PASS non-root read-only containers, no published backend ports, restart invalidation, empty proxy and backend logs",
  );
} finally {
  await browser.close();
}
