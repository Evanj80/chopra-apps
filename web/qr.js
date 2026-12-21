// Load with the app so both safety checks work after the pairing server goes away.
import encode from "/qr/index.js";
import decode from "/qr/decode.js";

export function drawQR(canvas, text) {
  const bits = encode(text, "raw", { ecc: "medium", border: 4 });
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
}

// An aborted request can still resolve if the permission prompt was already open.
export async function readQR(video, signal, onRead) {
  const stream = await navigator.mediaDevices.getUserMedia({
    audio: false,
    video: { facingMode: { ideal: "environment" } },
  });
  let timer;
  function release() {
    clearTimeout(timer);
    stream.getTracks().forEach((track) => track.stop());
    if (video.srcObject === stream) video.srcObject = null;
  }
  if (signal.aborted) return release();
  signal.addEventListener("abort", release, { once: true });
  video.srcObject = stream;
  await video.play();
  if (signal.aborted) return;
  const bitmap = document.createElement("canvas");
  bitmap.width = bitmap.height = 640;
  const ctx = bitmap.getContext("2d", { willReadFrequently: true });
  function frame() {
    if (signal.aborted) return;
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
      if (text) onRead(text);
    }
    if (!signal.aborted) timer = setTimeout(frame, 160);
  }
  frame();
}
