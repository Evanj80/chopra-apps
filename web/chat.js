export function setupChat({ el, add, send, stop, notice }) {
  const input = el("message"),
    button = el("send"),
    form = el("composer");
  const queue = [];
  let timer;
  const messages = [];
  let lastTime = 0;
  function bubble(text, mine) {
    const item = document.createElement("article");
    item.className = "bubble" + (mine ? " mine" : "");
    const body = document.createElement("p");
    body.dir = "auto";
    body.textContent = text;
    const meta = document.createElement("small");
    const now = new Date();
    const time = document.createElement("time");
    time.dateTime = now.toISOString();
    time.textContent = now.toLocaleTimeString([], { hour: "numeric", minute: "2-digit" });
    meta.append(time);
    const status = document.createElement("span");
    if (mine) status.textContent = "Sending…";
    meta.append(status);
    item.append(body, meta);
    const previous = messages.at(-1);
    if (!previous || now - lastTime >= 300000) {
      const marker = time.cloneNode(true);
      marker.className = "chat-date";
      marker.textContent =
        now.toLocaleDateString([], { weekday: "short", month: "short", day: "numeric" }) +
        " · " +
        time.textContent;
      add(marker);
    }
    if (
      previous === el("feed").lastElementChild &&
      previous?.classList.contains("mine") === mine &&
      now - lastTime < 60000
    ) {
      previous.classList.add("continued");
    }
    lastTime = now;
    item.title = time.textContent;
    body.setAttribute("role", "button");
    body.setAttribute("aria-expanded", "false");
    body.tabIndex = 0;
    body.onkeydown = (event) => {
      if (event.key === "Enter" || event.key === " ") {
        event.preventDefault();
        body.click();
      }
    };
    body.onclick = () => {
      if (!window.getSelection()?.isCollapsed) return;
      body.setAttribute("aria-expanded", String(item.classList.toggle("reveal")));
    };
    messages.push(item);
    if (messages.length > 500) {
      const oldest = messages.shift();
      const marker = oldest.previousElementSibling;
      if (
        marker?.classList.contains("chat-date") &&
        oldest.nextElementSibling?.classList.contains("chat-date")
      )
        marker.remove();
      oldest.remove();
    }
    add(item);
    return status;
  }
  function next() {
    if (!queue.length) return;
    timer = setTimeout(() => stop("The other browser did not acknowledge your message."), 30000);
    send("send", queue[0].text);
  }
  function resize() {
    button.disabled = !input.value.trim();
    input.style.height = "auto";
    const height = Math.min(135, input.scrollHeight);
    input.style.height = height + "px";
    el("room").style.setProperty("--extra-lines", Math.max(0, height - 32) + "px");
  }
  input.oninput = resize;
  input.onkeydown = (e) => {
    if (
      e.key === "Enter" &&
      !e.shiftKey &&
      !e.isComposing &&
      matchMedia("(pointer: fine)").matches
    ) {
      e.preventDefault();
      form.requestSubmit();
    }
  };
  form.onsubmit = (e) => {
    e.preventDefault();
    if (document.querySelector("dialog[open]")) return;
    const text = input.value.trim();
    if (!text) return;
    if (queue.length >= 20) return notice("Wait for earlier messages to arrive.");
    if (new TextEncoder().encode(text).length > 4096)
      return notice("Please split this long message into two.");
    const status = bubble(text, true);
    input.value = "";
    resize();
    input.focus();
    queue.push({ text, status });
    if (queue.length === 1) next();
  };
  if (matchMedia("(pointer: fine)").matches) input.focus();
  return {
    incoming(text) {
      bubble(text, false);
    },
    delivered() {
      clearTimeout(timer);
      const { status } = queue.shift();
      status.textContent = "Delivered";
      status.title = "Received by the other browser";
      next();
    },
    clear() {
      clearTimeout(timer);
      queue.length = messages.length = 0;
      input.onkeydown = input.oninput = form.onsubmit = null;
    },
  };
}
