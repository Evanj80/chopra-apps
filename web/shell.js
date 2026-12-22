import { setupSecurity } from "/security.js";
import { setupInvites, clearInvite } from "/invites.js";
import { setupChat } from "/chat.js";
import { setupSharing } from "/share.js";

const el = (id) => document.getElementById(id);
const chat = location.pathname === "/chat/";
const app = chat ? "chat" : "share";
const appName = chat ? "ChopraChat" : "ChopraShare";
const appIcon = "/" + app + ".svg";
const prefix = app + "1.";
const label = chat ? "Private Chat" : "File Sharing";
const abort = new AbortController();
const security = setupSecurity(el, app, stop);
let settings, creator;
let ended = false,
  live = false,
  pc,
  channel,
  timer,
  countdown,
  chatUI,
  files,
  recoveryTimer,
  noticeTimer;
document.title = appName;
document.querySelector('link[rel="icon"]').href = appIcon;
for (const name of document.querySelectorAll("[data-app-name]")) name.textContent = appName;
document.body.className = app;
// Follow the system until changed. Only an explicit appearance choice travels
// with the navigation links. Never put session information in the URL.
const system = matchMedia("(prefers-color-scheme: dark)");
let appearance = ["#dark", "#light"].includes(location.hash) ? location.hash.slice(1) : "";
function applyTheme() {
  const dark = appearance ? appearance === "dark" : system.matches;
  document.documentElement.style.colorScheme = dark ? "dark" : "light";
  el("theme")
    .querySelector("use")
    .setAttribute("href", dark ? "#sun" : "#moon");
  const hint = dark ? "Use light mode" : "Use dark mode";
  el("theme").title = hint;
  el("theme").setAttribute("aria-label", hint);
  for (const link of document.querySelectorAll("nav a, #newTab, #restart")) link.hash = appearance;
}
el("theme").onclick = () => {
  appearance = document.documentElement.style.colorScheme === "dark" ? "light" : "dark";
  applyTheme();
};
system.addEventListener("change", applyTheme);
document
  .querySelector('nav a[href="' + location.pathname + '"]')
  .setAttribute("aria-current", "page");
for (const icon of document.querySelectorAll("#hero, #empty img, .roomBrand img"))
  icon.src = appIcon;
el("roomName").textContent = label;
el("create").querySelector("span").textContent = chat ? "Start a chat" : "Start sharing";
el("newTab").href = el("restart").href = location.pathname;
// A theme fragment alone would navigate within the already closed session.
el("restart").onclick = (event) => {
  event.preventDefault();
  history.replaceState(null, "", el("restart").href);
  location.reload();
};
applyTheme();
if (!chat)
  el("leave-note").textContent =
    "Transfers will stop and the list will clear for both of you. Download any files you want to keep first.";
el("drop").hidden = chat;
el("composer").hidden = !chat;
el("empty").querySelector("h3").textContent = chat ? "Say hello" : "Ready to share";
el("empty").querySelector("p").textContent = chat
  ? "Send a message or use the plus button to share a photo, video or file."
  : "You can both send files. Each transfer starts when the other person accepts.";
function view(section, title, detail) {
  for (const id of ["start", "waiting", "working", "done"]) el(id).hidden = section !== id;
  el("landing").dataset.view = section;
  el("title").textContent = title;
  el("intro").textContent = detail;
  el("warning").textContent = "";
  el("landing").hidden = false;
  if (section === "done") el("title").focus();
  if (section === "waiting") el("copyLink").focus({ preventScroll: true });
}
view(
  "start",
  label,
  chat
    ? "Messages disappear when either of you leaves."
    : "Send files directly to another browser, up to 1 GB each.",
);
function notice(message) {
  clearTimeout(noticeTimer);
  el("notice").textContent = message;
  noticeTimer = setTimeout(() => (el("notice").textContent = ""), 7000);
}
function fail(title, detail) {
  stop(detail, false, title);
}
function stop(reason, completed = false, title = "Session ended") {
  if (ended) return;
  ended = true;
  live = false;
  clearInterval(countdown);
  clearTimeout(timer);
  clearTimeout(noticeTimer);
  clearTimeout(recoveryTimer);
  abort.abort();
  if (pc) {
    pc.onconnectionstatechange = pc.ondatachannel = null;
    pc.close();
  }
  queueMicrotask(() => window.proofAPI?.("close"));
  files?.clear();
  chatUI?.clear();
  for (const id of ["message", "picker", "invite", "code"]) el(id).value = "";
  for (const id of ["feed", "notice"]) el(id).replaceChildren();
  clearInvite();
  el("info").close();
  el("leave").close();
  security.clear();
  el("room").hidden = true;
  document.body.classList.remove("active", "dragging");
  el("finishMark")
    .querySelector("use")
    .setAttribute("href", completed ? "#check" : "#x");
  view("done", title, reason);
  el("latest").hidden = true;
}
window.addEventListener("pagehide", () => stop("This session is no longer active."));
for (const b of document.querySelectorAll(".help")) b.onclick = () => el("info").showModal();
el("info").addEventListener("click", (e) => {
  if (e.target !== el("info")) return;
  const r = e.target.getBoundingClientRect();
  if (e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom)
    e.target.close();
});
el("info").querySelector("button").onclick = () => el("info").close();
for (const b of document.querySelectorAll(".cancel"))
  b.onclick = () => stop("The code is no longer available.");
el("end").onclick = () => el("leave").showModal();
el("stay").onclick = () => el("leave").close();
el("confirm").onclick = () =>
  stop(chat ? "This conversation has been cleared." : "Your transfer list has been cleared.", true);
function send(kind, ...args) {
  if (!live) return false;
  const result = window.proofAPI(kind, ...args);
  if (!result) stop("The connection could not keep up. Please start a fresh session.");
  return result;
}
const feed = el("feed");
function nearEnd() {
  return feed.scrollHeight - feed.clientHeight - feed.scrollTop < 72;
}
function jump() {
  feed.scrollTop = feed.scrollHeight;
  el("latest").hidden = true;
}
el("latest").onclick = jump;
feed.addEventListener(
  "scroll",
  () => {
    if (nearEnd()) el("latest").hidden = true;
  },
  { passive: true },
);
function add(element) {
  const follow = nearEnd() || element.classList.contains("mine");
  el("empty").hidden = true;
  feed.append(element);
  if (follow) requestAnimationFrame(jump);
  else el("latest").hidden = false;
}
window.proofWire = (bytes) => {
  if (ended || channel?.readyState !== "open" || channel.bufferedAmount > 1024 * 1024) return false;
  try {
    channel.send(bytes);
    return true;
  } catch {
    return false;
  }
};
window.proofEvent = (kind, args) => {
  if (ended) return;
  try {
    if (kind === "failed") {
      if (args[0] === "Pairing code mismatch." || args[0] === "Certificate pin mismatch.")
        return fail(
          "Identity check failed",
          "Don’t reuse this invite. Verify who sent it through another channel before trying again.",
        );
      if (!live) return encryptionFailed();
      return stop(args[0]);
    }
    if (kind === "verified") {
      clearTimeout(timer);
      security.setProof(args, creator);
      el("landing").hidden = true;
      el("room").hidden = false;
      document.body.classList.add("active");
      live = true;
      const ui = { el, add, send, stop, notice, chat, nearEnd, jump };
      files = setupSharing(ui);
      if (chat) chatUI = setupChat(ui);
      return;
    }
    if (kind === "control" || kind === "chunk") files.receive(kind, args[0]);
    else if (kind === "received") chatUI.incoming(args[3]);
    else if (kind === "confirmed") chatUI.delivered();
  } catch {
    stop("Invalid data received. The session has been cleared.");
  }
};
// Only show locally written messages. Network errors and server bodies may contain private data.
async function signal(path, data) {
  const request = data
    ? {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(data),
      }
    : {};
  try {
    const response = await fetch("./" + path, {
      ...request,
      signal: abort.signal,
      redirect: "error",
    });
    if (response.ok) {
      const result = await response.json();
      if (ended) throw new Error("Canceled");
      return result;
    }
    if (response.status === 401) {
      el("restart").textContent = "Unlock again";
      fail("Sign-in expired", "Unlock the app again and use a new invite.");
    } else if (response.status === 429) {
      fail("Too many attempts", "Wait a minute before starting a new session.");
    } else if (response.status === 410) {
      inviteExpired();
    } else if (response.status === 409 && ["take", "wait", "answer"].includes(path)) {
      fail(
        "Invite unavailable",
        "It may have expired or already been used. Start again with a new invite.",
      );
    } else if (response.status === 409 && path === "publish") {
      fail("Couldn’t create invite", "The server may be busy. Wait a minute and try again.");
    } else if (response.status === 403) {
      fail("Request blocked", "Open the app in a new browser tab and try again.");
    } else {
      fail(
        "Pairing server unavailable",
        "The server couldn’t complete your request. Try again in a moment.",
      );
    }
  } catch {
    if (ended) throw new Error("Canceled");
    if (navigator.onLine === false)
      fail("You’re offline", "Reconnect to the internet and start again.");
    else
      fail(
        "Pairing interrupted",
        "Couldn’t reach the pairing service reliably. Check your connection and try again.",
      );
  }
  throw new Error("Pairing stopped");
}
function inviteExpired() {
  fail("Invite expired", "Invites last three minutes. Start again and share a new invite.");
}
function encryptionFailed() {
  fail(
    "Encryption check failed",
    "The browsers couldn’t establish a secure session. Use a new invite from a trusted source.",
  );
}
function attach(dc) {
  if (
    channel ||
    dc.label !== prefix ||
    !dc.ordered ||
    dc.maxRetransmits != null ||
    dc.maxPacketLifeTime != null
  )
    return stop("Unexpected data channel.");
  channel = dc;
  dc.binaryType = "arraybuffer";
  dc.onclose = dc.onerror = () => {
    if (live)
      fail(
        "Connection closed",
        "The other person may have left or lost connection. Start again with a new invite.",
      );
    else connectionLost();
  };
  dc.onopen = () => {
    if (ended) return;
    progress("verify");
    if (!window.proofAPI("open")) encryptionFailed();
  };
  dc.onmessage = (e) => {
    if (
      !ended &&
      (!(e.data instanceof ArrayBuffer) || !window.proofAPI("wire", new Uint8Array(e.data)))
    )
      stop("Invalid data channel input.");
  };
}
const steps = {
  setup: "Checking browser support…",
  invite: "Checking the invite…",
  network: "Finding network addresses…",
  publish: "Creating your invite…",
  answer: "Sending a reply…",
  peer: "Connecting the two devices…",
  verify: "Verifying encryption…",
};
let phase;
function progress(next) {
  phase = next;
  el("step").textContent = steps[next];
}
function hasRelay() {
  return settings.iceServers.some((server) =>
    [server.urls].flat().some((url) => /^turns?:/.test(url)),
  );
}
function connectionLost() {
  if (ended) return;
  if (live)
    return fail(
      "Connection lost",
      "Make sure both devices are online. Start a new session and resend any unfinished transfers.",
    );
  if (phase === "verify")
    return fail(
      "Secure setup interrupted",
      "The connection ended before encryption was verified. Keep both tabs open and try a new invite.",
    );
  if (!hasRelay()) {
    let hint =
      "No relay is configured. Try the same home Wi-Fi and allow local network access on both devices.";
    if (settings.iceServers.length) {
      if (!pc.localDescription?.sdp.includes(" typ srflx"))
        hint =
          "This browser found no public address through STUN. Try another network or allow local network access on both devices.";
      else if (pc.remoteDescription && !pc.remoteDescription.sdp.includes(" typ srflx"))
        hint =
          "The other browser shared no STUN address. Try another network on that device or use the same home Wi-Fi.";
      else
        hint =
          "The devices couldn’t reach each other directly. Check local network permissions or switch networks. No relay was used.";
    }
    return fail("Direct connection failed", hint);
  }
  if (!pc?.localDescription?.sdp.includes(" typ relay"))
    return fail(
      "No relay address",
      "The devices couldn’t connect and this browser found no relay address. Try another network or check the relay settings.",
    );
  fail(
    "Devices couldn’t connect",
    "No working path was established. Try another network and a new invite.",
  );
}
function timedOut() {
  if (phase === "peer" || phase === "verify") return connectionLost();
  if (phase === "network")
    return fail(
      "Network check timed out",
      "Check local network access in your browser and try again.",
    );
  fail("Pairing timed out", "Check your internet connection and start again with a new invite.");
}
async function updatePath() {
  let path = "Unknown";
  try {
    const stats = await pc.getStats();
    const rows = [...stats.values()];
    const pair =
      stats.get(rows.find((r) => r.type === "transport")?.selectedCandidatePairId) ??
      rows.find((r) => r.type === "candidate-pair" && r.nominated && r.state === "succeeded");
    const types = [stats.get(pair?.localCandidateId), stats.get(pair?.remoteCandidateId)].map(
      (r) => r?.candidateType,
    );
    if (types.includes("relay")) path = "Relayed";
    else if (types.every((t) => ["host", "srflx", "prflx"].includes(t))) path = "Direct";
  } catch {
    /* Some browsers limit network statistics. */
  }
  if (!ended && pc.connectionState === "connected") el("networkPath").textContent = path;
}
el("security").addEventListener("click", () => {
  if (live) updatePath();
});
async function description(desc) {
  progress("network");
  await pc.setLocalDescription(desc);
  if (pc.iceGatheringState !== "complete")
    await new Promise((resolve) => {
      const t = setTimeout(resolve, settings.iceServers.length ? 7500 : 4000);
      pc.onicegatheringstatechange = () => {
        if (pc.iceGatheringState === "complete") {
          clearTimeout(t);
          resolve();
        }
      };
    });
  const sdp = pc.localDescription.sdp;
  if (!sdp.includes("a=candidate:")) {
    fail(
      "No network address found",
      "Allow local network access for your browser or try another network.",
    );
    throw new Error("No candidates");
  }
  return sdp;
}
function connecting() {
  view("working", "Connecting", "Keep both tabs open while we pair your browsers.");
  clearTimeout(timer);
  timer = setTimeout(timedOut, settings.iceServers.length ? 35000 : 25000);
}
async function pair(host) {
  if (ended || el("start").hidden) return;
  const field = el("code");
  const warning = (msg) => {
    field.setAttribute("aria-invalid", "true");
    el("warning").textContent = msg;
    field.focus();
  };
  if (!host && !field.value.trim().startsWith(prefix))
    return warning("Paste a code created in " + (chat ? "Chat" : "Share") + ".");
  creator = host;
  let code = host ? window.proofAPI("create") : "";
  const room = host
    ? code.split(".")[0]
    : window.proofAPI("join", field.value.trim().slice(prefix.length));
  field.value = "";
  if (!room) return warning("This code looks incomplete. Copy the full code and try again.");
  progress("setup");
  connecting();
  try {
    if (!window.RTCPeerConnection)
      return fail("Browser unsupported", "Open the app in a current browser with WebRTC enabled.");
    // Only TURN credentials expire. STUN discovery needs no extra server request.
    if (hasRelay()) settings = await signal("settings");
    if (ended) return;
    pc = new RTCPeerConnection({ iceServers: settings.iceServers, iceTransportPolicy: "all" });
    pc.ondatachannel = (e) => attach(e.channel);
    pc.onconnectionstatechange = () => {
      if (ended) return;
      if (pc.connectionState === "connected") {
        if (recoveryTimer) notice("Connection restored.");
        clearTimeout(recoveryTimer);
        recoveryTimer = undefined;
        updatePath();
      } else if (pc.connectionState === "disconnected" && !recoveryTimer) {
        el("networkPath").textContent = "Reconnecting…";
        if (live) {
          clearTimeout(noticeTimer);
          el("notice").textContent = "Reconnecting… Keep both tabs open for up to 15 seconds.";
        }
        recoveryTimer = setTimeout(connectionLost, 15000);
      } else if (pc.connectionState === "failed") connectionLost();
    };
    if (host) {
      attach(pc.createDataChannel(prefix, { ordered: true }));
      const sdp = await description(await pc.createOffer());
      progress("publish");
      const { token } = await signal("publish", { room, sdp });
      if (ended) return;
      clearTimeout(timer);
      el("invite").value = prefix + code;
      code = "";
      view(
        "waiting",
        "Invite someone",
        "Share the link or QR code privately. Your guest will need the app password.",
      );
      const expires = Date.now() + 180000;
      const tick = () => {
        const left = Math.max(0, Math.ceil((expires - Date.now()) / 1000));
        el("expiry").textContent =
          Math.floor(left / 60) + ":" + String(left % 60).padStart(2, "0") + " left";
        if (!left) inviteExpired();
      };
      tick();
      countdown = setInterval(tick, 500);
      let answer = await signal("wait", { room, token });
      while (answer.token && !ended) {
        answer = await signal("wait", { room, token: answer.token });
      }
      if (ended) return;
      clearInvite();
      el("invite").value = "";
      clearInterval(countdown);
      progress("peer");
      connecting();
      await pc.setRemoteDescription({ type: "answer", sdp: answer.sdp });
    } else {
      progress("invite");
      const offer = await signal("take", { room });
      await pc.setRemoteDescription({ type: "offer", sdp: offer.sdp });
      const sdp = await description(await pc.createAnswer());
      progress("answer");
      await signal("answer", { room, token: offer.token, sdp });
      if (!ended && phase === "answer") progress("peer");
    }
  } catch {
    if (ended) return;
    if (phase === "setup")
      fail(
        "Browser setup failed",
        "Check that WebRTC is enabled and try again in a current browser.",
      );
    else
      fail(
        "Pairing failed",
        "The browsers couldn’t exchange connection details. Update both browsers and try a new invite.",
      );
  }
}
el("code").oninput = () => {
  el("warning").textContent = "";
  el("code").removeAttribute("aria-invalid");
};
el("invite").onclick = (e) => e.target.select();
let resetCopy;
el("copy").onclick = async () => {
  try {
    await navigator.clipboard.writeText(el("invite").value);
    const button = el("copy");
    button.querySelector("span").textContent = "Copied";
    button.classList.add("copied");
    button.querySelector("use").setAttribute("href", "#check");
    clearTimeout(resetCopy);
    resetCopy = setTimeout(() => {
      button.querySelector("span").textContent = "Copy code";
      button.querySelector("use").setAttribute("href", "#copy-icon");
      button.classList.remove("copied");
    }, 1800);
  } catch {
    el("invite").select();
    el("warning").textContent = "Copy the selected code manually.";
  }
};
el("create").onclick = () => pair(true);
el("join").onsubmit = (e) => {
  e.preventDefault();
  if (!el("joinButton").disabled) pair(false);
};
setupInvites();
el("lockApp").onclick = async () => {
  try {
    const response = await fetch("./logout", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: "{}",
      redirect: "error",
    });
    if (response.status !== 204) throw new Error();
    location.reload();
  } catch {
    el("warning").textContent = "Couldn’t lock the app. Check your connection.";
  }
};
window.addEventListener("pageshow", (event) => {
  if (event.persisted) location.reload();
});
async function init() {
  settings = await signal("settings");
  if (settings.other && new URL(settings.other).protocol === "https:") {
    const other = document.querySelector("nav a:not([aria-current])");
    other.href = settings.other + other.pathname + other.hash;
  }
  const go = new Go();
  const { instance } = await WebAssembly.instantiateStreaming(
    fetch("/proof.wasm", { redirect: "error", signal: abort.signal }),
    go.importObject,
  );
  go.run(instance).then(
    () => stop("Encryption is unavailable."),
    () => stop("Encryption is unavailable."),
  );
  if (!window.proofAPI) throw new Error();
  el("joinButton").disabled = el("create").disabled = false;
}
init().catch(() => {
  if (!ended)
    fail(
      "Encryption unavailable",
      "Reload the app. If it still won’t load, try a current browser with WebAssembly enabled.",
    );
});
