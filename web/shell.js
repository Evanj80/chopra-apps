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
let settings;
let ended = false,
  live = false,
  pc,
  channel,
  timer,
  countdown,
  chatUI,
  files,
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
function stop(reason, completed = false) {
  if (ended) return;
  ended = true;
  live = false;
  clearInterval(countdown);
  clearTimeout(timer);
  clearTimeout(noticeTimer);
  abort.abort();
  pc?.close();
  queueMicrotask(() => window.proofAPI?.("close"));
  files?.clear();
  chatUI?.clear();
  for (const id of ["message", "picker", "invite", "code"]) el(id).value = "";
  for (const id of ["fingerprint", "cipher", "feed", "notice"]) el(id).replaceChildren();
  clearInvite();
  el("info").close();
  el("leave").close();
  el("identity").hidden = true;
  el("room").hidden = true;
  document.body.classList.remove("active", "dragging");
  el("finishMark")
    .querySelector("use")
    .setAttribute("href", completed ? "#check" : "#x");
  view("done", "Session ended", reason);
  el("latest").hidden = true;
}
window.addEventListener("pagehide", () => stop("This session is no longer active."));
for (const b of document.querySelectorAll(".help"))
  b.onclick = () => {
    el("info-title").textContent = live ? "Session details" : "How it works";
    el("pairGuide").hidden = live;
    el("info").showModal();
  };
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
    if (kind === "failed") return stop(args[0]);
    if (kind === "verified") {
      clearTimeout(timer);
      const [version, group, , cipher, id] = args;
      el("fingerprint").textContent = id.match(/.{4}/g).join(" ");
      el("cipher").textContent = [version, group, cipher].join(" · ");
      el("identity").hidden = false;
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
async function signal(path, data) {
  const response = await fetch("./" + path, {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(data),
    credentials: "same-origin",
    signal: abort.signal,
  });
  if (response.status === 401) location.reload();
  if (!response.ok) throw new Error("unavailable");
  return response.json();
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
  dc.onclose = dc.onerror = () => stop("The other person left or the connection was lost.");
  dc.onopen = () => {
    if (ended) return;
    el("step").textContent = "Verifying encryption…";
    if (!window.proofAPI("open")) stop("Could not verify the connection.");
  };
  dc.onmessage = (e) => {
    if (
      !ended &&
      (!(e.data instanceof ArrayBuffer) || !window.proofAPI("wire", new Uint8Array(e.data)))
    )
      stop("Invalid data channel input.");
  };
}
async function description(desc) {
  await pc.setLocalDescription(desc);
  if (pc.iceGatheringState !== "complete")
    await new Promise((resolve) => {
      const t = setTimeout(resolve, 4000);
      pc.onicegatheringstatechange = () => {
        if (pc.iceGatheringState === "complete") {
          clearTimeout(t);
          resolve();
        }
      };
    });
  const sdp = pc.localDescription.sdp;
  if (!sdp.includes("a=candidate:")) throw new Error("network");
  return sdp;
}
function connecting() {
  view("working", "Connecting", "Keep both tabs open while we pair your browsers.");
  clearTimeout(timer);
  timer = setTimeout(
    () => stop("The connection timed out. Check local network permissions and try again."),
    25000,
  );
}
async function pair(host) {
  const field = el("code");
  const warning = (msg) => {
    field.setAttribute("aria-invalid", "true");
    el("warning").textContent = msg;
    field.focus();
  };
  if (!host && !field.value.trim().startsWith(prefix))
    return warning("Paste a code created in " + (chat ? "Chat" : "Share") + ".");
  let code = host ? window.proofAPI("create") : "";
  const room = host
    ? code.split(".")[0]
    : window.proofAPI("join", field.value.trim().slice(prefix.length));
  field.value = "";
  if (!room) return warning("This code looks incomplete. Copy the full code and try again.");
  connecting();
  try {
    if (settings.iceServers.length) settings = await getSettings();
    pc = new RTCPeerConnection({ iceServers: settings.iceServers });
    pc.ondatachannel = (e) => attach(e.channel);
    pc.onconnectionstatechange = () => {
      if (["disconnected", "failed"].includes(pc.connectionState))
        stop("The connection was lost. Open a new session to reconnect.");
    };
    if (host) {
      attach(pc.createDataChannel(prefix, { ordered: true }));
      const sdp = await description(await pc.createOffer());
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
        if (!left) stop("That invitation expired. Create a new one to continue.");
      };
      tick();
      countdown = setInterval(tick, 500);
      const answer = await signal("wait", { room, token });
      if (ended) return;
      clearInvite();
      el("invite").value = "";
      clearInterval(countdown);
      connecting();
      await pc.setRemoteDescription({ type: "answer", sdp: answer.sdp });
    } else {
      const offer = await signal("take", { room });
      await pc.setRemoteDescription({ type: "offer", sdp: offer.sdp });
      const sdp = await description(await pc.createAnswer());
      await signal("answer", { room, token: offer.token, sdp });
    }
  } catch (e) {
    stop(
      e.message === "unavailable"
        ? "This code has expired or was already used."
        : "Couldn’t connect. Check your network and try again.",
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
async function getSettings() {
  const response = await fetch("./settings");
  if (response.status === 401) location.reload();
  if (!response.ok) throw new Error("unavailable");
  return response.json();
}
el("lockApp").onclick = async () => {
  try {
    const response = await fetch("./logout", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: "{}",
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
  settings = await getSettings();
  if (settings.other && new URL(settings.other).protocol === "https:") {
    const other = document.querySelector("nav a:not([aria-current])");
    other.href = settings.other + other.pathname + other.hash;
  }
  const go = new Go();
  const { instance } = await WebAssembly.instantiateStreaming(
    fetch("/proof.wasm"),
    go.importObject,
  );
  go.run(instance).then(
    () => stop("Encryption is unavailable."),
    () => stop("Encryption is unavailable."),
  );
  if (!window.proofAPI) throw new Error();
  el("joinButton").disabled = el("create").disabled = false;
}
init().catch(() => stop("Go WebAssembly could not load. Please try a current browser."));
