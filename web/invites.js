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

let timer;
let stream;
let generation = 0;
export function clearInvite() {
  generation++;
  clearTimeout(timer);
  stream?.getTracks().forEach((track) => track.stop());
  stream = null;
  const video = el("camera");
  video.srcObject = null;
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

async function show() {
  const run = ++generation;
  try {
    const { default: encode } = await import("/qr/index.js");
    if (run !== generation || !el("invite").value) return;
    const bits = encode(base + "#join=" + el("invite").value, "raw", { ecc: "medium", border: 4 });
    const canvas = el("qrCanvas");
    canvas.width = canvas.height = bits.length * 6;
    const ctx = canvas.getContext("2d");
    ctx.fillStyle = "white";
    ctx.fillRect(0, 0, canvas.width, canvas.height);
    ctx.fillStyle = "black";
    bits.forEach((row, y) =>
      row.forEach((dark, x) => {
        if (dark) ctx.fillRect(x * 6, y * 6, 6, 6);
      }),
    );
    dialog(false);
  } catch {
    el("warning").textContent = "Couldn’t make a QR code. Copy the link instead.";
  }
}

async function scan() {
  const run = ++generation;
  dialog(true);
  const video = el("camera");
  try {
    const { default: decode } = await import("/qr/decode.js");
    if (run !== generation) return;
    const source = await navigator.mediaDevices.getUserMedia({
      audio: false,
      video: { facingMode: { ideal: "environment" } },
    });
    if (run !== generation) {
      source.getTracks().forEach((track) => track.stop());
      return;
    }
    stream = source;
    video.srcObject = source;
    await video.play();
    const bitmap = document.createElement("canvas");
    bitmap.width = bitmap.height = 640;
    const ctx = bitmap.getContext("2d", { willReadFrequently: true });
    function frame() {
      if (run !== generation) return;
      const size = Math.min(video.videoWidth, video.videoHeight);
      if (size > 0) {
        ctx.drawImage(
          video,
          (video.videoWidth - size) / 2,
          (video.videoHeight - size) / 2,
          size,
          size,
          0,
          0,
          640,
          640,
        );
        let text;
        try {
          text = decode(ctx.getImageData(0, 0, 640, 640));
        } catch {
          /* No readable QR in this frame. */
        }
        if (text) {
          const code = fromLink(text);
          if (code) {
            clearInvite();
            el("code").value = code;
            el("code").dispatchEvent(new Event("input"));
            el("intro").textContent = "Invitation ready. Choose Join to connect.";
            el("joinButton").focus();
            return;
          }
          el("qrNote").textContent = "Scan an invitation for this app and site.";
        }
      }
      timer = setTimeout(frame, 160);
    }
    frame();
  } catch {
    if (run !== generation) return;
    clearInvite();
    el("warning").textContent = "Camera unavailable. Paste an invite link or code instead.";
  }
}

export function setupInvites() {
  el("qrClose").onclick = clearInvite;
  el("qrDialog").oncancel = clearInvite;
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
