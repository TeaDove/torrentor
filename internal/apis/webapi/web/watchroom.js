import { appURL, goToLogin } from "./paths.js";

function jsonRequest(method, body) {
  return { method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) };
}

async function roomRequest(path, options) {
  const response = await fetch(path, options);
  if (response.status === 401) {
    goToLogin();
    throw new Error("Sign in to continue.");
  }

  return response;
}

export function setupWatchTogether(video) {
  const panel = document.getElementById("watch-room");
  const status = document.getElementById("watch-room-status");
  const create = document.getElementById("watch-together");

  if (!video.dataset.room) {
    if (!video.dataset.torrent) return;

    video.addEventListener("loadedmetadata", () => { create.hidden = false; });
    create.addEventListener("click", async () => {
      create.disabled = true;

      try {
        const response = await roomRequest(appURL("api/rooms"), jsonRequest("POST", {
          torrent: video.dataset.torrent,
          file: video.dataset.file,
          position: video.currentTime,
        }));

        if (!response.ok) throw new Error("Could not create a room. Try again when the video is ready.");
        const { path } = await response.json();
        location.assign(appURL(path));
      } catch (error) {
        panel.hidden = false;
        status.textContent = error.message;
        create.disabled = false;
      }
    });
    return;
  }

  panel.hidden = false;
  const room = appURL(video.dataset.room);
  const host = Boolean(video.dataset.invitation);
  const join = document.getElementById("watch-join-playback");
  const link = document.getElementById("watch-invite-url");
  const copy = document.getElementById("watch-copy-invite");
  const end = document.getElementById("watch-end-room");

  if (host) setupHosting(room, video.dataset.invitation, link, copy, end, status);

  synchronizeRoom({ video, status, join, host, room, link, copy, end });
}

function setupHosting(room, invitation, link, copy, end, status) {
  const invite = new URL(room, location.origin);
  invite.hash = new URLSearchParams({ invite: invitation });
  link.value = invite.href;
  document.getElementById("watch-invite").hidden = false;
  copy.hidden = false;
  end.hidden = false;

  copy.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(link.value);
      copy.textContent = "Copied";
      setTimeout(() => { copy.textContent = "Copy invite"; }, 2000);
    } catch {
      link.select();
    }
  });

  end.addEventListener("click", async () => {
    end.disabled = true;
    try {
      const response = await roomRequest(room, { method: "DELETE" });
      if (!response.ok) throw new Error("Could not end the room. Try again.");
      const video = document.querySelector("video");
      location.replace(appURL("torrents/" + video.dataset.torrent + "/watch/" + video.dataset.file));
    } catch (error) {
      status.textContent = error.message;
      end.disabled = false;
    }
  });
}

function synchronizeRoom({ video, status, join, host, room, link, copy, end }) {
  const url = new URL(room + "/sync", location.origin);
  url.protocol = location.protocol === "https:" ? "wss:" : "ws:";
  let socket;
  let snapshot;
  let receivedAt = 0;
  let revision = 0;
  let joined = host;
  let hostReady = false;
  let ended = false;
  let sending = Promise.resolve();
  let reconnectDelay = 500;
  let reconnectTimer;

  if (host) video.controls = false;

  function applySnapshot() {
    if (video.dataset.switchingMedia || !snapshot || video.readyState === 0 || !joined || (host && hostReady)) return;

    const elapsed = snapshot.playing ? (performance.now() - receivedAt) / 1000 : 0;
    const target = Math.min(snapshot.position + elapsed * snapshot.rate, video.duration);
    const tolerance = snapshot.playing ? 0.6 : 0.15;

    if (Number.isFinite(target) && Math.abs(video.currentTime - target) > tolerance && !video.seeking) {
      video.currentTime = target;
    }

    if (video.playbackRate !== snapshot.rate) video.playbackRate = snapshot.rate;
    if (!snapshot.playing && !video.paused) video.pause();

    if (host) {
      hostReady = true;
      video.controls = true;
    }

    if (snapshot.playing && video.paused && target < video.duration) {
      void video.play().catch((error) => {
        if (error.name === "NotAllowedError" && !host) {
          joined = false;
          join.hidden = false;
        }
      });
    }
  }

  function publish(event) {
    if (video.dataset.switchingMedia || !hostReady || socket?.readyState !== WebSocket.OPEN) return;

    const playing = event !== "waiting" && !video.paused && !video.ended &&
      (event === "playing" || video.readyState >= HTMLMediaElement.HAVE_FUTURE_DATA);
    const playback = { position: video.currentTime, playing, rate: video.playbackRate };

    const connection = socket;
    sending = sending.then(async () => {
      if (!hostReady || connection !== socket || socket.readyState !== WebSocket.OPEN) return;

      const nextRevision = revision + 1;

      const response = await roomRequest(room + "/state",
        jsonRequest("PUT", { ...playback, revision: nextRevision }));
      if (!response.ok) throw new Error("Could not update the room.");
      revision = Math.max(revision, nextRevision);
    }).catch(() => connection.close());
  }

  function connect() {
    if (ended) return;

    status.textContent = "Connecting to room…";
    socket = new WebSocket(url);
    socket.addEventListener("message", (event) => {
      snapshot = JSON.parse(event.data);
      receivedAt = performance.now();
      revision = Math.max(revision, snapshot.revision);
      reconnectDelay = 500;
      const message = host
        ? (snapshot.viewers.length ? "Watching with " + snapshot.viewers.join(", ") : "Waiting for viewers…")
        : "Playback is controlled by the host.";
      if (status.textContent !== message) status.textContent = message;
      if (!joined) join.hidden = false;
      applySnapshot();
    });

    socket.addEventListener("close", async (event) => {
      snapshot = undefined;
      hostReady = false;
      if (host) video.controls = false;
      video.pause();

      if (ended) return;
      if (event.code === 1000 || await roomUnavailable(room)) {
        ended = true;
        status.textContent = "This room has ended or expired.";
        join.hidden = true;
        copy.disabled = true;
        link.disabled = true;
        end.disabled = true;
        return;
      }

      status.textContent = event.code === 1013 ? "Room is full. Retrying…" : "Connection lost. Reconnecting…";
      reconnectTimer = setTimeout(connect, reconnectDelay);
      reconnectDelay = Math.min(reconnectDelay * 2, 5000);
    });
  }

  join.addEventListener("click", () => {
    joined = true;
    join.hidden = true;
    applySnapshot();
  });

  video.addEventListener("loadedmetadata", applySnapshot);
  video.addEventListener("watch-source-changed", () => {
    hostReady = false;
    applySnapshot();
  });

  if (host) {
    for (const event of ["playing", "pause", "ended", "seeked", "ratechange", "waiting"]) {
      video.addEventListener(event, () => publish(event));
    }
  } else {
    for (const event of ["canplay", "play", "pause", "seeked", "ratechange"]) {
      video.addEventListener(event, applySnapshot);
    }
  }

  window.addEventListener("pagehide", (event) => {
    if (event.persisted) return;
    ended = true;
    clearTimeout(reconnectTimer);
    socket?.close();
  });

  connect();
}

async function roomUnavailable(room) {
  try {
    const response = await fetch(room + "/access");
    return response.status === 403 || response.status === 404;
  } catch {
    return false;
  }
}
