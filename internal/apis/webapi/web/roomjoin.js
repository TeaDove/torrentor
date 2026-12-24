import { appURL } from "./paths.js";

const status = document.getElementById("room-join-status");
let joining = false;

async function joinRoom() {
  if (joining) return;
  const invitation = new URLSearchParams(location.hash.slice(1)).get("invite");
  if (!status.dataset.join) {
    status.textContent = "This room has ended or expired.";
    return;
  }

  joining = true;
  status.textContent = "Joining room…";
  try {
    const response = await fetch(appURL(status.dataset.join), {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(invitation ? { invitation } : {}),
    });
    if (response.status === 401) {
      location.reload();
      return;
    }
    if (!response.ok) {
      throw new Error(invitation ? "This invitation is invalid or has expired." : "This room is no longer active.");
    }
    const delay = Number(response.headers.get("X-Playback-Delay-Ms"));
    if (Number.isFinite(delay) && delay > 0) {
      status.textContent = "Joining room in " + Math.ceil(delay / 1000) + " s…";
      await new Promise((resolve) => setTimeout(resolve, Math.min(delay, 7200)));
    }
    location.replace(location.pathname);
  } catch (error) {
    joining = false;
    status.textContent = error.message;
    if (invitation !== new URLSearchParams(location.hash.slice(1)).get("invite")) void joinRoom();
  }
}

window.addEventListener("hashchange", joinRoom);
void joinRoom();
