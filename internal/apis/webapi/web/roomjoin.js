import { appURL } from "./paths.js";

const form = document.getElementById("room-join");
const nickname = document.getElementById("guest-nickname");
const button = form.querySelector("button");
const status = document.getElementById("room-join-status");
const invitation = new URLSearchParams(location.hash.slice(1)).get("invite");

function showError(message) {
  status.textContent = message;
  status.hidden = false;
  status.classList.add("error");
}

if (!invitation) {
  button.disabled = true;
  showError("Open the invite link from the host to join this room.");
}

form.addEventListener("submit", async (event) => {
  event.preventDefault();
  button.disabled = true;

  try {
    const response = await fetch(appURL(form.dataset.join), {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ invitation, nickname: nickname.value }),
    });

    if (response.status === 404) throw new Error("This invitation is invalid or has expired.");
    if (!response.ok) throw new Error("Could not join the room. Check your nickname and try again.");

    location.replace(location.pathname);
  } catch (error) {
    showError(error.message);
    button.disabled = false;
  }
});
