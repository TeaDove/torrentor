import { request, report } from "./request.js";
import { appURL } from "./paths.js";

const status = document.getElementById("room-join-status");
let joining = false;

async function joinRoom() {
  if (joining) return;
  const invitation = new URLSearchParams(location.hash.slice(1)).get("invite");
  if (!status.dataset.join) {
    status.textContent = "This room has ended or expired.";
    report(status.textContent);
    return;
  }

  joining = true;
  status.textContent = "Joining room…";
  try {
    const response = await request(appURL(status.dataset.join), {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(invitation ? { invitation } : {}),
    });
    const delay = Number(response.headers.get("X-Playback-Delay-Ms"));
    if (Number.isFinite(delay) && delay > 0) {
      status.textContent = "Joining room in " + Math.ceil(delay / 1000) + " s…";
      await new Promise((resolve) => setTimeout(resolve, Math.min(delay, 7200)));
    }
    location.replace(location.pathname);
  } catch (error) {
    joining = false;
    status.textContent = "Could not join this room.";
    report(error.status === 403 || error.status === 404 ? "This room is unavailable or the invitation has expired." :
      status.textContent, error);
    if (invitation !== new URLSearchParams(location.hash.slice(1)).get("invite")) void joinRoom();
  }
}

window.addEventListener("hashchange", joinRoom);
void joinRoom();
