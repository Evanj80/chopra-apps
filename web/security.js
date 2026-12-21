import { drawQR, readQR } from "/qr.js";

// Only the local user can mark a comparison as verified. A peer never receives
// the checkmark, safety number or scan result over the app's network channel.
export function setupSecurity(el, app, end) {
  const dialog = el("securityPanel");
  let number = "",
    expected = "",
    camera,
    verified = false,
    mismatch = false;
  let copiedTimer;
  function setVerified(value) {
    verified = value;
    el("verifiedMark").hidden = !value;
    el("connectionLabel").textContent = value
      ? "Recipient verified"
      : mismatch
        ? "Check recipient"
        : "End-to-end encrypted";
    el("security").setAttribute(
      "aria-label",
      "Session security, " + el("connectionLabel").textContent,
    );
    el("security").classList.toggle("mismatch", mismatch);
    el("peerStatus").textContent = value
      ? "Verified on this device"
      : mismatch
        ? "Safety numbers differ"
        : "Not verified";
    el("verifyRecipient").textContent = value ? "View safety number" : "Verify recipient";
    el("markVerified").textContent = value ? "Clear verification" : "Mark as verified";
    el("markVerified").classList.toggle("secondary", value);
    el("markVerified").hidden = mismatch;
    el("endUnsafe").hidden = !mismatch;
  }
  function feedback(message = "", kind = "") {
    el("comparisonResult").textContent = message;
    el("comparisonResult").dataset.kind = kind;
  }
  function resetCopy() {
    clearTimeout(copiedTimer);
    el("copyNumber").querySelector("use").setAttribute("href", "#copy-icon");
    el("copyNumber").setAttribute("aria-label", "Copy safety number");
  }
  function stopCamera() {
    camera?.abort();
    camera = null;
    el("verifyVideo").hidden = true;
    el("showSafety").hidden = false;
    el("scanLabel").textContent = "Scan QR code";
    el("markVerified").disabled = false;
  }
  function page(comparing) {
    stopCamera();
    resetCopy();
    feedback(
      mismatch
        ? "Safety numbers differ. End this session and contact the other person separately."
        : "",
      mismatch ? "error" : "",
    );
    el("securitySummary").hidden = comparing;
    el("comparison").hidden = !comparing;
    el("securityTitle").textContent = comparing ? "Safety number" : "Session security";
    el("securityBack").hidden = !comparing;
    el("copyNumber").hidden = !comparing;
    dialog.scrollTop = 0;
    if (dialog.open) el("securityTitle").focus({ preventScroll: true });
  }
  function showDetails() {
    if (!number) return;
    page(false);
    dialog.showModal();
  }
  function setProof([version, group, groupID, cipher, code], creator) {
    if (
      !/^\d{60}$/.test(code) ||
      version !== "TLS 1.3" ||
      group !== "X25519MLKEM768" ||
      groupID !== 4588 ||
      !cipher
    ) {
      throw Error("Unexpected session proof");
    }
    number = code;
    // Include the authenticated app and the opposite pairing role so a photo
    // of this screen cannot verify this device against itself.
    const payload = (role) => "chopra-verify:1:" + app + ":" + role + ":" + number;
    expected = payload(creator ? "guest" : "host");
    el("tlsVersion").textContent = version;
    el("keyExchange").textContent = group;
    el("groupID").textContent = String(groupID);
    // Keep the negotiated name intact when copied and wrap it at word boundaries.
    el("cipher").replaceChildren();
    for (const part of cipher.split(/(?<=_)/))
      el("cipher").append(part, document.createElement("wbr"));
    el("fingerprint").textContent = number.match(/.{5}/g).join(" ");
    mismatch = false;
    setVerified(false);
    el("verifyRecipient").onclick = () => {
      page(true);
      try {
        drawQR(el("safetyCanvas"), payload(creator ? "host" : "guest"));
        el("showSafety").hidden = false;
      } catch {
        el("showSafety").hidden = true;
        feedback("QR unavailable. Compare all 60 digits instead.");
      }
    };
  }
  async function scan() {
    if (camera) {
      stopCamera();
      feedback(
        mismatch ? "Safety numbers differ. Check with your recipient separately." : "",
        mismatch ? "error" : "",
      );
      return;
    }
    if (!number) return;
    const request = new AbortController();
    camera = request;
    el("showSafety").hidden = true;
    el("verifyVideo").hidden = false;
    el("scanLabel").textContent = "Cancel scan";
    el("markVerified").disabled = true;
    feedback("Scan the safety number on the other device.");
    try {
      await readQR(el("verifyVideo"), request.signal, (text) => {
        stopCamera();
        if (text === expected) {
          mismatch = false;
          setVerified(verified);
          feedback("Safety numbers match.", "success");
          return;
        }
        const parts = /^chopra-verify:1:(chat|share):(host|guest):(\d{60})$/.exec(text);
        if (!parts) {
          feedback("Scan a safety number QR code from the other device.", "error");
        } else if (parts[1] === app && parts[3] === number) {
          feedback("That’s your own code. Scan the other device.", "error");
        } else {
          mismatch = true;
          setVerified(false);
          feedback(
            "Safety numbers differ. End this session and contact the other person separately.",
            "error",
          );
        }
      });
    } catch {
      if (request.signal.aborted) return;
      stopCamera();
      feedback("Camera unavailable. Compare all 60 digits over a trusted call.", "error");
    }
  }
  el("security").onclick = showDetails;
  el("securityBack").onclick = () => page(false);
  el("securityClose").onclick = () => dialog.close();
  dialog.onclose = () => {
    stopCamera();
    resetCopy();
    el("safetyCanvas").width = 0;
  };
  dialog.oncancel = (event) => {
    if (camera) {
      event.preventDefault();
      stopCamera();
      feedback();
    }
  };
  document.addEventListener("visibilitychange", () => {
    if (document.hidden && camera) {
      stopCamera();
      feedback();
    }
  });
  el("scanSafety").onclick = el("showSafety").onclick = scan;
  el("copyNumber").onclick = async () => {
    try {
      await navigator.clipboard.writeText(el("fingerprint").textContent);
      if (!dialog.open || !number) return;
      resetCopy();
      el("copyNumber").querySelector("use").setAttribute("href", "#check");
      el("copyNumber").setAttribute("aria-label", "Safety number copied");
      copiedTimer = setTimeout(resetCopy, 2000);
    } catch {
      feedback("Select the digits to copy them manually.");
    }
  };
  el("markVerified").onclick = () => {
    if (!number || mismatch || camera) return;
    setVerified(!verified);
    dialog.close();
  };
  el("endUnsafe").onclick = () => end("You ended the session after a safety number mismatch.");
  return {
    setProof,
    clear() {
      number = expected = "";
      mismatch = false;
      setVerified(false);
      stopCamera();
      dialog.close();
      resetCopy();
      feedback();
      el("verifyRecipient").onclick = null;
      el("safetyCanvas").width = 0;
      for (const id of ["tlsVersion", "keyExchange", "groupID", "cipher", "fingerprint"])
        el(id).replaceChildren();
    },
  };
}
