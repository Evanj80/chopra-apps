// Hold the fragment in memory through a password attempt. No web storage or HTTP query.
let pending = "";
function capture() {
  if (!location.hash.startsWith("#join=")) return;
  pending = /^#join=(chat|share)1\.[\w-]{22}\.[\w-]{43}\.[\w-]{43}$/.test(location.hash)
    ? location.hash
    : "";
  history.replaceState(null, "", location.pathname);
}
capture();
window.addEventListener("hashchange", capture);
const chat = location.pathname === "/chat/";
const app = chat ? "ChopraChat" : "ChopraShare";
const icon = chat ? "/chat.svg" : "/share.svg";
document.title = document.querySelector("h1").textContent = app;
document.querySelector("img").src = document.querySelector('link[rel="icon"]').href = icon;
const form = document.querySelector("form");
const field = form.querySelector("input");
const button = form.querySelector("button");
const message = form.querySelector("p");
form.onsubmit = async (event) => {
  event.preventDefault();
  if (button.disabled) return;
  message.textContent = "";
  button.disabled = true;
  try {
    const request = fetch("./login", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ password: field.value }),
      redirect: "error",
    });
    field.value = "";
    const response = await request;
    if (response.status === 204) {
      if (pending) history.replaceState(null, "", location.pathname + pending);
      location.reload();
      return;
    }
    message.textContent =
      response.status === 429
        ? "Too many attempts. Try again in a moment."
        : response.status === 401
          ? "Incorrect password. Try again."
          : "Couldn’t unlock the app.";
  } catch {
    message.textContent = "Check your connection and try again.";
  }
  button.disabled = false;
  field.focus();
};
window.addEventListener("pagehide", () => form.reset());
window.addEventListener("pageshow", (event) => {
  if (event.persisted) location.reload();
});
