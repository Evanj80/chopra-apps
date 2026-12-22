// The same encrypted offer / accept / chunk / receipt protocol runs on both sites.
// One active transfer per direction. All metadata travels inside the Go TLS stream.
const LIMIT = 1_000_000_000,
  CHUNK = 32768,
  WINDOW = 8,
  DIRECT = 64 * 1024 * 1024;
const size = (n) =>
  n < 1000
    ? n + " B"
    : n < 1e6
      ? (n / 1e3).toFixed(1) + " KB"
      : n < 1e9
        ? (n / 1e6).toFixed(1) + " MB"
        : "1 GB";
// Keep the extension visible even for long names. Remove path separators,
// control characters and directional overrides before display or saving.
function safe(name) {
  const clean = name
    .normalize("NFC")
    .replace(
      /[\p{Cc}\p{Cs}\u061c\u200b\u200e\u200f\u202a-\u202e\u2066-\u206f\ufeff/\\:*?"<>|]/gu,
      "_",
    )
    .trim()
    .replace(/^\.+|[ .]+$/g, "_");
  if (!clean) return "file";
  const bytes = new TextEncoder();
  if (bytes.encode(clean).length <= 240) return clean;
  const chars = Array.from(clean);
  let length = 3,
    i = chars.length;
  while (i > 0 && (length += bytes.encode(chars[i - 1]).length) <= 240) i--;
  return "…" + chars.slice(i).join("");
}
const types = {
  png: "image/png",
  jpg: "image/jpeg",
  jpeg: "image/jpeg",
  gif: "image/gif",
  webp: "image/webp",
  mp4: "video/mp4",
  webm: "video/webm",
  mov: "video/quicktime",
};
// An extension alone must not send arbitrary bytes to an image/video decoder.
// This is a preview filter only. A recognizable header does not prove safety.
function matchesMediaHeader(mime, b) {
  const at = (i, text) => String.fromCharCode(...b.subarray(i, i + text.length)) === text;
  switch (mime) {
    case "image/png":
      return at(0, "\x89PNG\r\n\x1a\n");
    case "image/jpeg":
      return at(0, "\xff\xd8\xff");
    case "image/gif":
      return at(0, "GIF87a") || at(0, "GIF89a");
    case "image/webp":
      return at(0, "RIFF") && at(8, "WEBP");
    case "video/webm":
      return at(0, "\x1a\x45\xdf\xa3");
    case "video/quicktime":
    case "video/mp4":
      return at(4, "ftyp");
    default:
      return false;
  }
}
export function setupSharing({ el, add, send, stop, notice, chat, nearEnd, jump }) {
  const picker = el("picker"),
    board = el("room");
  const queue = [],
    rows = new Set();
  let tx = null,
    rx = null,
    sequence = 0,
    seen = 0,
    retained = 0,
    closed = false;
  const control = (op, f, extra = {}) => send("file", JSON.stringify({ op, id: f.id, ...extra }));
  const hash = (side, action, data) => send("hash", side, action, data);
  const invalid = () => stop("Invalid transfer data. The session has been cleared.");
  function button(f, text, action, primary = false) {
    const b = document.createElement("button");
    if (primary) b.className = "primary";
    if (text === "Remove") {
      b.classList.add("remove");
      b.setAttribute("aria-label", "Remove");
      b.title = "Remove from this view";
      const svg = f.node.querySelector(".fileIcon svg").cloneNode(true);
      svg.querySelector("use").setAttribute("href", "#x");
      b.append(svg);
    } else b.textContent = text;
    b.onclick = action;
    f.actions.append(b);
  }
  function row(name, total, mine) {
    const node = el("transfer").content.firstElementChild.cloneNode(true);
    if (mine) node.classList.add("mine");
    node.querySelector("strong").textContent = name;
    const type = mediaType(name);
    if (type)
      node
        .querySelector(".fileIcon use")
        .setAttribute("href", type.startsWith("image/") ? "#picture" : "#movie");
    node.querySelector("progress").setAttribute("aria-label", "Transfer progress");
    const f = {
      node,
      total,
      name,
      mine,
      position: 0,
      actions: node.querySelector(".actions"),
      progress: node.querySelector("progress"),
      meta: node.querySelector("small"),
    };
    rows.add(f);
    add(node);
    return f;
  }
  function status(f, description) {
    f.meta.textContent =
      (f.mine ? "Sending" : "Incoming") + " · " + size(f.total) + " · " + description;
  }
  function move(f, n) {
    const percent = Math.floor((n * 100) / (f.total || 1));
    if (f.percent === percent) return;
    f.percent = percent;
    f.progress.hidden = false;
    f.progress.max = f.total || 1;
    f.progress.value = n;
    status(f, percent + "%");
  }
  function dispose(f) {
    clearTimeout(f.timer);
    const media = f.node.querySelector(".preview img, .preview video");
    if (media) {
      media.onload = media.onloadedmetadata = media.onerror = null;
      media.removeAttribute("src");
      if (media.tagName === "VIDEO") media.load();
    }
    if (f.url) URL.revokeObjectURL(f.url);
    if (f.reserved) retained -= f.total;
    if (f.writer) f.writer.abort().catch(() => {});
    f.writer = f.header = f.file = f.pieces = f.batch = null;
    f.actions.replaceChildren();
    f.node.remove();
    rows.delete(f);
    if (!closed && !el("feed").querySelector("article")) el("empty").hidden = false;
  }
  function finished(f, text) {
    clearTimeout(f.timer);
    f.progress.hidden = true;
    f.header = f.file = f.pieces = f.batch = null;
    f.actions.replaceChildren();
    f.meta.textContent =
      size(f.total) + " · " + text.replace("SHA-256 verified", "Checksum matched");
    f.meta.title = text;
    f.finished = true;
    if (!closed) button(f, "Remove", () => dispose(f));
    if (rows.size > 50)
      for (const item of rows) {
        if (item.finished && !item.url && item !== f) {
          dispose(item);
          break;
        }
      }
  }
  function watch(f) {
    clearTimeout(f.timer);
    f.timer = setTimeout(() => cancel(f, "Timed out"), 60000);
  }
  function cancel(f, reason = "Canceled", tell = true) {
    if (closed || f.finished) return;
    if (f === rx) {
      rx = null;
      if (tell) control("decline", f);
      if (f.writer) {
        f.writer.abort().catch(() => {});
        f.writer = null;
      }
      if (f.reserved) {
        retained -= f.total;
        f.reserved = false;
      }
    } else if (f === tx) {
      tx = null;
      if (tell) control("withdraw", f);
    } else {
      const i = queue.indexOf(f);
      if (i < 0) return;
      queue.splice(i, 1);
    }
    finished(f, reason);
    offerNext();
  }
  function offerNext() {
    if (tx || closed || !queue.length) return;
    tx = queue.shift();
    tx.id = ++sequence;
    status(tx, "Awaiting acceptance");
    control("offer", tx, { name: tx.name, size: tx.total });
  }
  // Window paste/drop events can reach us even when a modal owns focus.
  // Check again when the system file picker returns.
  const canChoose = () => !closed && !document.querySelector("dialog[open]");
  function choose(files) {
    if (!canChoose()) return;
    for (const file of files) {
      if (file.size > LIMIT) {
        notice("The file limit is 1 GB (1,000,000,000 bytes).");
        continue;
      }
      if (queue.length >= 12) {
        notice("The sending queue is full. Add more after these transfers.");
        break;
      }
      const f = row(safe(file.name), file.size, true);
      f.file = file;
      f.acked = 0;
      status(f, "Queued");
      button(f, "Cancel", () => cancel(f));
      queue.push(f);
    }
    offerNext();
  }
  // Read at most a small window ahead. Acknowledgements arrive only after
  // the receiver has incorporated the bytes, including asynchronous disk writes.
  async function pump(f) {
    if (f.busy || f.sentEnd) return;
    f.busy = true;
    try {
      while (tx === f && f.position < f.total && f.position - f.acked < WINDOW * CHUNK) {
        const offset = f.position;
        const part = new Uint8Array(await f.file.slice(offset, offset + CHUNK).arrayBuffer());
        if (tx !== f || closed) return;
        if (part.length !== Math.min(CHUNK, f.total - offset)) throw Error();
        const frame = new Uint8Array(8 + part.length);
        const header = new DataView(frame.buffer);
        header.setUint32(0, f.id);
        header.setUint32(4, offset);
        frame.set(part, 8);
        if (!offset) f.header = part.slice(0, 12);
        if (!hash(0, "update", part)) return;
        f.position += part.length;
        if (!send("file", frame)) return;
      }
      if (tx === f && f.acked === f.total && !f.sentEnd) {
        f.sentEnd = true;
        f.digest = hash(0, "finish");
        f.actions.replaceChildren();
        status(f, "Verifying…");
        control("finish", f, { digest: f.digest });
      }
    } catch {
      cancel(f, "Read failed");
    } finally {
      f.busy = false;
    }
  }
  async function accept(f) {
    if (f !== rx || f.started || f.busy) return;
    f.busy = true;
    if (f.direct) {
      let writer;
      try {
        const handle = await window.showSaveFilePicker({ suggestedName: f.name });
        if (closed || rx !== f) return;
        writer = await handle.createWritable();
      } catch (e) {
        if (closed || rx !== f) return;
        f.busy = false;
        if (e.name !== "AbortError")
          notice("Could not open that destination. Choose another file location.");
        return;
      }
      if (f !== rx || closed) {
        await writer.abort().catch(() => {});
        return;
      }
      f.writer = writer;
    } else {
      if (f.total + retained > LIMIT) {
        f.busy = false;
        notice("Download and remove earlier files to free up space.");
        return;
      }
      f.reserved = true;
      retained += f.total;
      f.pieces = [];
      f.batch = [];
    }
    f.started = true;
    f.actions.replaceChildren();
    button(f, "Cancel", () => cancel(f));
    hash(1, "reset");
    move(f, 0);
    watch(f);
    control("accept", f);
  }
  function offer(m) {
    if (
      rx ||
      m.id !== seen + 1 ||
      typeof m.name !== "string" ||
      m.name !== safe(m.name) ||
      !Number.isSafeInteger(m.size) ||
      m.size < 0 ||
      m.size > LIMIT
    )
      return invalid();
    seen = m.id;
    const f = (rx = row(m.name, m.size, false));
    f.id = m.id;
    f.direct = m.size > DIRECT && typeof window.showSaveFilePicker === "function";
    status(
      f,
      f.direct
        ? "Choose where to save"
        : m.size > DIRECT
          ? "May use browser temporary storage"
          : "File offered",
    );
    button(f, f.direct ? "Accept & save…" : "Accept", () => accept(f), true);
    button(f, "Decline", () => cancel(f, "Declined"));
  }
  function mediaType(name) {
    if (!name.includes(".")) return null;
    const ext = name.split(".").pop().toLowerCase();
    return Object.hasOwn(types, ext) ? types[ext] : null;
  }
  function ready(f) {
    const mime = previewType(f);
    const blob = new Blob(f.pieces, { type: mime || "application/octet-stream" });
    f.url = URL.createObjectURL(blob);
    finished(f, "Received · SHA-256 verified");
    const a = document.createElement("a");
    a.href = f.url;
    a.download = f.name;
    const icon = f.node.querySelector(".fileIcon svg").cloneNode(true);
    icon.querySelector("use").setAttribute("href", "#download");
    a.append(icon, "Download");
    a.className = "primary";
    f.actions.prepend(a);
    preview(f, mime);
  }
  function previewType(f) {
    const mime = mediaType(f.name);
    return mime && f.header && matchesMediaHeader(mime, f.header) ? mime : null;
  }
  function preview(f, mime) {
    if (chat && mime && f.total <= DIRECT) {
      if (f.mine) f.url = URL.createObjectURL(f.file.slice(0, f.total, mime));
      const media = document.createElement(mime.startsWith("image/") ? "img" : "video");
      if (media.tagName === "IMG") media.alt = f.name;
      else {
        media.controls = true;
        media.playsInline = true;
        media.preload = "metadata";
      }
      media.onerror = () => media.remove();
      const follow = nearEnd();
      media.onload = media.onloadedmetadata = () => {
        if (follow && f.node === el("feed").lastElementChild) jump();
      };
      media.src = f.url;
      f.node.querySelector(".preview").append(media);
    }
  }
  async function receive(kind, m) {
    if (closed) return;
    if (kind === "chunk") {
      const header = new DataView(m.buffer, m.byteOffset, m.byteLength);
      const id = header.getUint32(0),
        offset = header.getUint32(4);
      if (!rx || id !== rx.id) {
        if (id > seen) return invalid();
        return;
      }
      const f = rx,
        part = m.subarray(8);
      if (!f.started || offset !== f.position || part.length !== Math.min(CHUNK, f.total - offset))
        return invalid();
      if (!offset) f.header = part.slice(0, 12);
      if (!hash(1, "update", part)) return;
      if (f.writer) {
        try {
          await f.writer.write(part);
        } catch {
          return cancel(f, "Write failed");
        }
        if (closed || rx !== f) return;
      } else {
        // Let the browser manage completed 4 MiB groups instead of retaining
        // every individual Uint8Array in the JS heap until the final chunk.
        f.batch.push(part);
        if (f.batch.length === 128 || f.position + part.length === f.total) {
          f.pieces.push(new Blob(f.batch));
          f.batch = [];
        }
      }
      f.position += part.length;
      move(f, f.position);
      watch(f);
      control("ack", f, { at: f.position });
      return;
    }
    m = JSON.parse(m);
    if (!Number.isSafeInteger(m.id) || m.id < 1) return invalid();
    if (m.op === "offer") return offer(m);
    if (m.op === "withdraw" || m.op === "finish") {
      const f = rx;
      if (!f || f.id !== m.id) {
        if (m.id > seen) return invalid();
        return;
      }
      if (m.op === "withdraw") return cancel(f, "Sender canceled", false);
      if (!f.started || f.total !== f.position || hash(1, "finish") !== m.digest) return invalid();
      clearTimeout(f.timer);
      f.actions.replaceChildren();
      if (f.writer) {
        try {
          await f.writer.close();
        } catch {
          return cancel(f, "Save failed");
        }
        if (closed || rx !== f) return;
        f.writer = null;
        finished(f, "Saved · SHA-256 verified");
      } else ready(f);
      rx = null;
      control("verified", f, { digest: m.digest });
      return;
    }
    const f = tx;
    if (!f || f.id !== m.id) {
      if (m.id > sequence) return invalid();
      return;
    }
    switch (m.op) {
      case "accept":
        if (f.started) return invalid();
        f.started = true;
        hash(0, "reset");
        move(f, 0);
        watch(f);
        pump(f);
        break;
      case "ack":
        if (
          !f.started ||
          f.sentEnd ||
          f.acked >= f.total ||
          !Number.isSafeInteger(m.at) ||
          m.at !== Math.min(f.total, f.acked + CHUNK) ||
          m.at > f.position
        )
          return invalid();
        f.acked = m.at;
        move(f, m.at);
        watch(f);
        pump(f);
        break;
      case "verified":
        if (!f.sentEnd || m.digest !== f.digest) return invalid();
        preview(f, previewType(f));
        finished(f, "Delivered · SHA-256 verified");
        tx = null;
        offerNext();
        break;
      case "decline":
        cancel(f, f.started ? "Receiver canceled" : "Declined", false);
        break;
      default:
        invalid();
    }
  }
  // Serialize file sinks without ever blocking the WebRTC or TLS event loops.
  let backlog = 0,
    tail = Promise.resolve();
  picker.onchange = () => {
    choose(picker.files);
    picker.value = "";
  };
  el("attach").onclick = el("browse").onclick = () => {
    if (canChoose()) picker.click();
  };
  const events = new AbortController();
  const on = (name, handler) => window.addEventListener(name, handler, { signal: events.signal });
  on("dragover", (e) => {
    e.preventDefault();
    if (canChoose() && e.dataTransfer.types.includes("Files")) board.classList.add("dragging");
  });
  on("dragleave", (e) => {
    if (!e.relatedTarget) board.classList.remove("dragging");
  });
  on("drop", (e) => {
    e.preventDefault();
    board.classList.remove("dragging");
    if (canChoose()) choose(e.dataTransfer.files);
  });
  on("paste", (e) => {
    if (e.clipboardData.files.length) {
      e.preventDefault();
      if (canChoose()) choose(e.clipboardData.files);
    }
  });
  return {
    receive(kind, body) {
      if (++backlog > 64) return invalid();
      tail = tail
        .then(() => receive(kind, body))
        .catch(invalid)
        .finally(() => backlog--);
    },
    clear() {
      closed = true;
      events.abort();
      tx = rx = null;
      queue.length = 0;
      for (const f of rows) dispose(f);
      picker.onchange = el("attach").onclick = el("browse").onclick = null;
    },
  };
}
