"use strict";
const el = (id) => document.getElementById(id);
const show = (id) => {
  for (const panel of ["start", "working", "waiting", "ready", "error"])
    el(panel).hidden = panel !== id;
  el("reset").hidden = id === "start";
  el("notice").textContent = "";
};
const state = (s) => {
  el("state").textContent = s;
};
const setSending = (pending) => {
  el("send").disabled = el("binary").disabled = pending;
};
let pc, channel, timeout, receiptTimer;
let ended = false,
  verified = false,
  sent = 0,
  received = 0;
const abort = new AbortController();
function stop(reason) {
  if (ended) return;
  ended = true;
  verified = false;
  clearTimeout(timeout);
  clearTimeout(receiptTimer);
  abort.abort();
  pc?.close();
  queueMicrotask(() => window.proofAPI?.("close"));
  el("report").className = "panel failed";
  el("rtc").textContent = "Closed";
  el("reason").textContent = reason;
  el("reset").textContent = "Start over";
  for (const id of ["invite", "code", "message"]) el(id).value = "";
  el("receipt").replaceChildren();
  el("incoming").replaceChildren();
  state("Stopped");
  show("error");
}
window.addEventListener("pagehide", () => stop("This session ended."));
const displaySize = (n) => n.toLocaleString("en-US") + " B";
function updateCounts() {
  el("counts").textContent = displaySize(sent) + " sent · " + displaySize(received) + " received";
}
// Only TLS stream bytes cross the RTCDataChannel.
window.proofWire = (bytes) => {
  if (ended || channel?.readyState !== "open" || channel.bufferedAmount > 512 * 1024) return false;
  try {
    channel.send(bytes);
  } catch {
    return false;
  }
  sent += bytes.byteLength;
  updateCounts();
  return true;
};
function result(id, label, hash) {
  const digest = document.createElement("span");
  digest.className = "hash";
  digest.textContent = hash;
  el(id).replaceChildren(label, digest);
}
window.proofEvent = (kind, args) => {
  if (ended) return;
  switch (kind) {
    case "failed":
      return stop(args[0]);
    case "verified": {
      const [tls, group, number, cipher, fingerprint] = args;
      verified = true;
      clearTimeout(timeout);
      el("version").textContent = tls;
      el("group").textContent = group + " (" + number + ")";
      el("cipher").textContent = cipher;
      el("fingerprint").textContent = fingerprint;
      el("shackle").setAttribute("d", "M8 10V7a4 4 0 0 1 8 0v3M12 14v3");
      el("report").className = "panel verified";
      show("ready");
      state("Verified");
      break;
    }
    case "sent":
      result("receipt", "Awaiting receipt · " + displaySize(args[1]), args[2]);
      break;
    case "received":
      result(
        "incoming",
        "Received · " + displaySize(args[1]) + (args[0] === 1 ? " · " + args[3] : ""),
        args[2],
      );
      break;
    case "confirmed":
      clearTimeout(receiptTimer);
      result("receipt", "Delivery verified · SHA-256", args[0]);
      setSending(false);
      break;
  }
};

async function signal(path, data) {
  const res = await fetch("/" + path, {
    method: "POST",
    body: JSON.stringify(data),
    headers: { "Content-Type": "application/json" },
    credentials: "omit",
    signal: abort.signal,
  });
  if (!res.ok) throw new Error("Room expired, unavailable or already used.");
  return res.json();
}
function attach(dc) {
  if (
    channel ||
    dc.label !== "proof-v1" ||
    !dc.ordered ||
    dc.maxRetransmits != null ||
    dc.maxPacketLifeTime != null
  )
    return stop("Unexpected data channel.");
  channel = dc;
  dc.binaryType = "arraybuffer";
  dc.onclose = () => stop("The other browser disconnected.");
  dc.onerror = () => stop("WebRTC data channel error.");
  dc.onmessage = (e) => {
    if (ended) return;
    received += e.data.byteLength;
    updateCounts();
    if (!window.proofAPI("wire", new Uint8Array(e.data))) stop("Invalid data or queue full.");
  };
  dc.onopen = () => {
    el("rtc").textContent = "Open · ordered";
    state("Verifying");
    if (!window.proofAPI("open")) stop("Could not start TLS.");
  };
}
async function description(desc) {
  await pc.setLocalDescription(desc);
  // Gather first so a single SDP exchange suffices. No external STUN or TURN.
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
  if (!pc.localDescription.sdp.includes("a=candidate:"))
    throw new Error("No local WebRTC candidates. Check browser network permissions.");
  return pc.localDescription.sdp;
}
async function pair(host) {
  let invite = host ? window.proofAPI("create") : "";
  const room = host ? invite.split(".")[0] : window.proofAPI("join", el("code").value.trim());
  if (!room) {
    el("notice").textContent = "Paste the complete one-time code.";
    return;
  }
  el("code").value = "";
  show("working");
  state("Connecting");
  try {
    pc = new RTCPeerConnection({ iceServers: [] });
    pc.onconnectionstatechange = () => {
      if (["failed", "disconnected"].includes(pc.connectionState)) stop("WebRTC disconnected.");
    };
    pc.ondatachannel = (e) => attach(e.channel);
    if (host) {
      attach(pc.createDataChannel("proof-v1", { ordered: true }));
      const sdp = await description(await pc.createOffer());
      const { token } = await signal("publish", { room, sdp });
      el("invite").value = invite;
      invite = "";
      show("waiting");
      state("Waiting");
      let answer = await signal("wait", { room, token });
      while (answer.token && !ended) {
        answer = await signal("wait", { room, token: answer.token });
      }
      el("invite").value = "";
      show("working");
      state("Connecting");
      await pc.setRemoteDescription({ type: "answer", sdp: answer.sdp });
    } else {
      const offer = await signal("take", { room });
      await pc.setRemoteDescription({ type: "offer", sdp: offer.sdp });
      const sdp = await description(await pc.createAnswer());
      await signal("answer", { room, token: offer.token, sdp });
    }
    if (!verified && !ended)
      timeout = setTimeout(
        () => stop("Connection timed out. Check local network permissions."),
        24000,
      );
  } catch (err) {
    stop(err.message);
  }
}
el("copy").onclick = async () => {
  try {
    await navigator.clipboard.writeText(el("invite").value);
    el("copy").textContent = "Copied";
    setTimeout(() => {
      el("copy").textContent = "Copy code";
    }, 1800);
  } catch {
    el("invite").select();
    el("notice").textContent = "Copy the selected text manually.";
  }
};
el("create").onclick = () => pair(true);
el("join").onsubmit = (e) => {
  e.preventDefault();
  pair(false);
};
function send(text) {
  if (!verified || ended || el("send").disabled) return;
  setSending(true);
  receiptTimer = setTimeout(() => stop("No receipt from the peer."), 15000);
  if (!window.proofAPI("send", text)) stop("Unable to queue the test data.");
}
el("compose").onsubmit = (e) => {
  e.preventDefault();
  send(el("message").value);
};
el("binary").onclick = () => send("");
async function init() {
  const go = new Go();
  const { instance } = await WebAssembly.instantiateStreaming(
    fetch("/proof.wasm"),
    go.importObject,
  );
  go.run(instance).then(
    () => stop("Go runtime exited."),
    () => stop("Go runtime failed."),
  );
  if (!window.proofAPI) throw new Error();
  el("create").disabled = el("joinButton").disabled = false;
  state("Ready");
}
init().catch(() => stop("Could not load Go WebAssembly."));
