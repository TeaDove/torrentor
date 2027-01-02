import { appURL } from "./paths.js";
import { request as apiRequest, report } from "./request.js";

const tools = document.getElementById("account-tools");
const template = document.getElementById("account-template");
tools.replaceChildren(template.content.cloneNode(true));

const preferences = document.getElementById("preferences");
const form = document.getElementById("preferences-form");
const theme = document.getElementById("theme");
const showStats = document.getElementById("show-service-stats");
const save = document.getElementById("save-preferences");
const signOut = document.getElementById("sign-out");

let profile;

function request(path, options) {
  return apiRequest(appURL(path), options);
}

function applyPreferences(nextProfile) {
  profile = nextProfile;

  if (profile.theme === "system") {
    delete document.documentElement.dataset.theme;
  } else {
    document.documentElement.dataset.theme = profile.theme;
  }

  document.getElementById("service-stats")?.toggleAttribute("hidden", !profile.showServiceStats);
  document.getElementById("account-avatar").textContent = Array.from(profile.nickname)[0].toLocaleUpperCase();
  document.getElementById("account-nickname").textContent = profile.nickname;
  tools.hidden = false;
}

document.getElementById("open-preferences").addEventListener("click", () => {
  theme.value = profile.theme;
  showStats.checked = profile.showServiceStats;
  preferences.showModal();
});

document.getElementById("close-preferences").addEventListener("click", () => preferences.close());

form.addEventListener("submit", async (event) => {
  event.preventDefault();
  save.disabled = true;

  try {
    const response = await request("api/settings", {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ theme: theme.value, showServiceStats: showStats.checked }),
    });

    applyPreferences(await response.json());
    preferences.close();
  } catch (error) {
    report("Could not save your settings.", error);
  } finally {
    save.disabled = false;
  }
});

signOut.addEventListener("click", async () => {
  signOut.disabled = true;

  try {
    await request("api/logout", { method: "POST" });
    location.replace(appURL("login"));
  } catch (error) {
    report("Could not sign out.", error);
    signOut.disabled = false;
  }
});

try {
  const response = await request("api/session");
  applyPreferences(await response.json());
} catch (error) {
  tools.hidden = false;
  document.getElementById("open-preferences").hidden = true;
  signOut.hidden = true;
  report("Could not load your account.", error);
}

const picker = document.getElementById("room-picker");
const roomList = document.getElementById("room-list");
let roomRequest = 0;

function renderRooms(rooms) {
  picker.hidden = rooms.length === 0;
  if (picker.hidden) picker.open = false;

  const links = new Map(Array.from(roomList.children, (link) => [link.dataset.id, link]));
  rooms.forEach(({ id, creator, title, viewers }, index) => {
    const link = links.get(id) ?? createRoomLink(id, creator);
    const video = link.querySelector("small");
    if (video.textContent !== title) {
      video.textContent = title;
      video.title = title;
    }
    const count = link.querySelector(".viewer-count");
    count.textContent = viewers;
    count.setAttribute("aria-label", viewers === 1 ? "1 viewer" : viewers + " viewers");
    if (link.pathname === location.pathname) link.setAttribute("aria-current", "page");
    else link.removeAttribute("aria-current");
    if (roomList.children[index] !== link) roomList.insertBefore(link, roomList.children[index] ?? null);
    links.delete(id);
  });
  for (const link of links.values()) link.remove();
}

function createRoomLink(id, creator) {
  const link = document.createElement("a");
  link.href = appURL("rooms/" + id);
  link.dataset.id = id;
  const details = document.createElement("div");
  const name = document.createElement("bdi");
  name.textContent = creator;
  const code = document.createElement("code");
  code.textContent = "#" + id.slice(0, 6);
  details.append(name, " ", code, document.createElement("small"));
  const count = document.createElement("span");
  count.className = "viewer-count";
  link.append(details, count);
  return link;
}

async function refreshRooms() {
  if (document.hidden || !profile) return;
  const current = ++roomRequest;
  try {
    const response = await request("api/rooms");
    const rooms = await response.json();
    if (current === roomRequest) renderRooms(rooms);
  } catch (error) {
    report("Could not refresh rooms.", error);
  }
}

function dismissRooms(event) {
  if (!picker.contains(event.target)) picker.open = false;
}

picker.addEventListener("toggle", () => {
  if (picker.open) void refreshRooms();
});
picker.addEventListener("keydown", (event) => {
  if (event.key === "Escape" && picker.open) {
    picker.open = false;
    picker.querySelector("summary").focus();
  }
});
roomList.addEventListener("click", (event) => {
  if (event.target.closest("[aria-current]")) {
    event.preventDefault();
    picker.open = false;
  }
});
document.addEventListener("click", dismissRooms);
document.addEventListener("focusin", dismissRooms);
document.addEventListener("room-presence", refreshRooms);
document.addEventListener("visibilitychange", refreshRooms);
window.setInterval(refreshRooms, 10000);
void refreshRooms();
