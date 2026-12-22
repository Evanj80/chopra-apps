import { drawQR, readQR } from "/qr.js";
// Treat scans as data. Never visit a scanned URL or put invitation data in the DOM as HTML.
const el = (id) => document.getElementById(id);
const base = location.origin + location.pathname;
const prefix = location.pathname.slice(1, -1) + "1.";
const validate = (value) =>
  value.startsWith(prefix) && /^(chat|share)1\.[\w-]{22}\.[\w-]{43}\.[\w-]{43}$/.test(value);
const fromLink = (text) => {
  if (!text.startsWith(base + "#join=")) return "";
  const code = text.slice(base.length + 6);
  return validate(code) ? code : "";
};

function acceptLink() {
  if (!location.hash.startsWith("#join=")) return;
  const code = fromLink(location.href);
  history.replaceState(null, "", location.pathname);
  if (el("start").hidden || document.body.classList.contains("active")) return;
  if (code) {
    el("code").value = code;
    el("code").dispatchEvent(new Event("input"));
    el("intro").textContent = "Invitation ready. Choose Join to connect.";
  } else el("warning").textContent = "This invite link is invalid.";
}

let camera;
export function clearInvite() {
  camera?.abort();
  camera = null;
  el("qrCanvas").width = 0;
  el("qrDialog").close();
}

function dialog(scan) {
  el("qrTitle").textContent = scan ? "Scan an invite" : "Scan to join";
  el("qrNote").textContent = scan
    ? "Point your camera at the invitation."
    : "Only show this to the person you’re inviting. They’ll also need the app password.";
  el("qrCanvas").hidden = scan;
  el("camera").hidden = !scan;
  el("qrDialog").showModal();
}

function show() {
  if (!el("invite").value) return;
  try {
    drawQR(el("qrCanvas"), base + "#join=" + el("invite").value);
    dialog(false);
  } catch {
    el("warning").textContent = "Couldn’t make a QR code. Copy the link instead.";
  }
}

async function scan() {
  dialog(true);
  camera = new AbortController();
  const { signal } = camera;
  try {
    await readQR(el("camera"), signal, (text) => {
      const code = fromLink(text);
      if (!code) {
        el("qrNote").textContent = "Scan an invitation for this app and site.";
        return;
      }
      clearInvite();
      el("code").value = code;
      el("code").dispatchEvent(new Event("input"));
      el("intro").textContent = "Invitation ready. Choose Join to connect.";
      el("joinButton").focus();
    });
  } catch {
    if (signal.aborted) return;
    clearInvite();
    el("warning").textContent = "Camera unavailable. Paste an invite link or code instead.";
  }
}

export function setupInvites() {
  el("qrClose").onclick = clearInvite;
  el("qrDialog").oncancel = clearInvite;
  document.addEventListener("visibilitychange", () => {
    if (document.hidden && camera) clearInvite();
  });
  el("showQR").onclick = show;
  el("scanQR").onclick = scan;
  const url = () => base + "#join=" + el("invite").value;
  el("copyLink").onclick = async () => {
    try {
      await navigator.clipboard.writeText(url());
      el("linkText").textContent = "Copied";
      setTimeout(() => (el("linkText").textContent = "Copy link"), 2000);
    } catch {
      el("warning").textContent = "Clipboard unavailable. Select the code to copy it.";
    }
  };
  if (navigator.share) {
    el("shareLink").hidden = false;
    el("shareLink").onclick = async () => {
      try {
        await navigator.share({ title: document.title, url: url() });
      } catch (e) {
        if (e.name !== "AbortError") el("warning").textContent = "Use Copy link instead.";
      }
    };
  }
  el("code").addEventListener("input", () => {
    const code = fromLink(el("code").value.trim());
    if (code) el("code").value = code;
  });
  acceptLink();
  window.addEventListener("hashchange", acceptLink);
}
