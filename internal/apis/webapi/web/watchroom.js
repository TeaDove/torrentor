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
  setupNavigation(video, status);

  if (!video.dataset.room) {
    if (!video.dataset.torrent) return;

    video.addEventListener("loadedmetadata", () => { create.hidden = Boolean(video.dataset.room); });
    create.addEventListener("click", async () => {
      create.disabled = true;

      try {
        const response = await roomRequest(appURL("api/rooms"), jsonRequest("POST", {
          torrent: video.dataset.torrent,
          file: video.dataset.file,
          position: video.currentTime,
        }));

        if (!response.ok) throw new Error("Could not create a room. Try again when the video is ready.");
        const { path, invitation } = await response.json();
        if (!invitation) return location.assign(appURL(path));
        history.replaceState(null, "", appURL(path));
        video.pause();
        video.autoplay = false;
        video.dataset.room = path;
        video.dataset.invitation = invitation;
        create.hidden = true;
        showRoom(video, panel, status);
      } catch (error) {
        const feedback = document.getElementById("watch-status");
        feedback.hidden = false;
        feedback.textContent = error.message;
        create.disabled = false;
      }
    });
    return;
  }

  showRoom(video, panel, status);
}

function setupNavigation(video, status) {
  const buttons = document.querySelectorAll(".watch-navigation button[data-file]");
  for (const button of buttons) {
    button.addEventListener("click", async () => {
      const file = button.dataset.file;
      if (!video.dataset.room) {
        location.assign(appURL("torrents/" + video.dataset.torrent + "/watch/" + file));
        return;
      }

      if (!video.dataset.roomRevision) return;
      for (const item of buttons) item.disabled = true;
      try {
        const response = await roomRequest(appURL(video.dataset.room + "/video"),
          jsonRequest("PUT", { file, revision: Number(video.dataset.roomRevision) }));
        if (response.status === 409) throw new Error("The room changed or this video is not ready yet. Try again.");
        if (!response.ok) throw new Error("Could not change the video.");
      } catch (error) {
        status.textContent = error.message;
        for (const item of buttons) item.disabled = false;
      }
    });
  }
}

function showRoom(video, panel, status) {
  panel.hidden = false;
  const room = appURL(video.dataset.room);
  const copy = document.getElementById("watch-copy-invite");
  const end = document.getElementById("watch-end-room");
  const invite = new URL(room, location.origin);
  invite.hash = new URLSearchParams({ invite: video.dataset.invitation });
  if (location.hash) history.replaceState(null, "", location.pathname);

  let resetCopy;
  copy.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(invite.href);
      copy.textContent = "Copied";
    } catch {
      copy.textContent = "Copy failed";
    }
    clearTimeout(resetCopy);
    resetCopy = setTimeout(() => { copy.textContent = "Copy invite"; }, 2000);
  });

  setupExit(video, room, status, end);
  synchronizeRoom({ video, status, room, copy, end });
}

function setupExit(video, room, status, end) {
  const prompt = document.getElementById("confirm-end");
  const confirm = document.getElementById("confirm-end-room");
  const cancel = document.getElementById("cancel-end");
  const leave = document.getElementById("watch-leave-room");
  const solo = appURL("torrents/" + video.dataset.torrent + "/watch/" + video.dataset.file);
  leave.addEventListener("click", () => location.replace(solo));
  end.addEventListener("click", () => {
    end.hidden = true;
    prompt.hidden = false;
    cancel.focus();
  });
  cancel.addEventListener("click", () => {
    prompt.hidden = true;
    end.hidden = false;
    end.focus();
  });
  prompt.addEventListener("keydown", (event) => {
    if (event.key === "Escape") cancel.click();
  });
  confirm.addEventListener("click", async () => {
    confirm.disabled = cancel.disabled = leave.disabled = true;
    try {
      const response = await roomRequest(room, { method: "DELETE" });
      if (!response.ok) throw new Error("Could not end the room. Try again.");
      location.replace(solo);
    } catch (error) {
      status.textContent = error.message;
      confirm.disabled = cancel.disabled = leave.disabled = false;
    }
  });
}

function updateParticipants(names) {
  const list = document.getElementById("room-participants");
  if (list.children.length === names.length &&
      names.every((name, index) => list.children[index].textContent === name)) return;
  document.getElementById("room-count").textContent = names.length;
  list.replaceChildren(...names.map((name) => {
    const item = document.createElement("li");
    item.textContent = name;
    return item;
  }));
}

function canCorrect(video, target) {
  if (video.readyState < 3) return false;
  const through = Math.min(video.duration, target + 0.35);
  for (let index = 0; index < video.buffered.length; index++) {
    const start = video.buffered.start(index);
    const end = video.buffered.end(index);
    if (start <= target && end >= through) return true;
    if (start <= video.currentTime && end - video.currentTime >= 12 && target > end) return true;
  }
  return false;
}

export function roomPlayback(video, status, join, publish, busy) {
  let snapshot;
  let receivedAt = 0;
  let attempt = 0;
  let remoteSeek = false;

  function resetPrompt() {
    attempt++;
    join.hidden = true;
    status.textContent = "";
  }

  function position(now) {
    if (!snapshot.playing) return snapshot.position;
    return snapshot.position + (now - receivedAt) * snapshot.rate / 1000;
  }

  function apply(periodic = false) {
    if (!snapshot || busy() || video.dataset.switchingMedia || !video.readyState || !join.hidden) return;
    const target = snapshot.ended ? video.duration : Math.min(position(performance.now()), video.duration);
    const tolerance = snapshot.ended ? 0 : snapshot.playing ? 0.75 : 0.15;
    if ((!video.seeking || !periodic) && Number.isFinite(target) && Math.abs(video.currentTime - target) > tolerance &&
        (!periodic || canCorrect(video, target))) {
      remoteSeek = true;
      video.currentTime = target;
    }
    if (video.playbackRate !== snapshot.rate) video.playbackRate = snapshot.rate;
    if (!snapshot.playing) {
      if (!video.paused) video.pause();
    } else if (video.paused && target < video.duration) {
      const current = ++attempt;
      void video.play().catch((error) => {
        if (error.name !== "NotAllowedError" || current !== attempt || !snapshot?.playing ||
            !video.paused || video.dataset.switchingMedia) return;
        join.hidden = false;
        status.textContent = "Press play to join.";
      });
    }
  }

  function changed(event) {
    if (event.type === "seeked" && remoteSeek) {
      remoteSeek = false;
      return;
    }
    if (!snapshot || video.dataset.switchingMedia) return;
    if (event.type === "play" && !video.paused) {
      const joining = !join.hidden;
      resetPrompt();
      if (joining && snapshot.playing) return apply();
    }
    if (!busy()) {
      if (event.type === "ratechange" && video.playbackRate === snapshot.rate) return;
      if ((event.type === "play" || event.type === "pause") && video.paused === !snapshot.playing) return;
    }
    publish();
  }

  join.addEventListener("click", () => {
    resetPrompt();
    apply();
  });
  video.addEventListener("watch-recovery-seek", () => { remoteSeek = true; });
  video.addEventListener("loadedmetadata", () => apply());
  video.addEventListener("watch-source-changed", () => {
    resetPrompt();
    remoteSeek = false;
    apply();
  });
  for (const event of ["play", "pause", "seeked", "ratechange"]) video.addEventListener(event, changed);

  return (state) => {
    const now = performance.now();
    const periodic = state?.playing && snapshot?.playing && state.revision === snapshot.revision;
    if (periodic) state.position = Math.max(state.position, position(now));
    if (!state?.playing) resetPrompt();
    if (!state) remoteSeek = false;
    snapshot = state;
    receivedAt = now;
    apply(periodic);
  };
}

function synchronizeRoom({ video, status, room, copy, end }) {
  let socket;
  let changingVideo = false;
  let revision = 0;
  let pending = 0;
  let sending = Promise.resolve();
  const join = document.getElementById("watch-join-play");
  const receive = roomPlayback(video, status, join, publish, () => pending > 0);

  function publish() {
    if (socket?.readyState !== WebSocket.OPEN) return;

    const playback = {
      file: video.dataset.file,
      position: video.currentTime, playing: !video.paused && !video.ended, ended: video.ended, rate: video.playbackRate,
    };
    const connection = socket;
    pending++;
    sending = sending.then(async () => {
      if (changingVideo || connection !== socket || connection.readyState !== WebSocket.OPEN) return;
      const nextRevision = revision + 1;
      const response = await roomRequest(room + "/state",
        jsonRequest("PUT", { ...playback, revision: nextRevision }));
      if (!response.ok) throw new Error("Could not update the room.");
      revision = Math.max(revision, nextRevision);
    }).catch(() => connection.close()).finally(() => { pending--; });
  }

  connectRoom({ room, status, copy, end }, (connection, state) => {
    if (changingVideo || state.revision < revision) return;
    if (state.file && state.file !== video.dataset.file) {
      changingVideo = true;
      receive();
      delete video.dataset.roomRevision;
      video.pause();
      status.textContent = "Changing video…";
      setTimeout(() => location.reload(), state.delayMs ?? 0);
      return;
    }
    video.dataset.roomRevision = String(state.revision);
    if (!socket) document.dispatchEvent(new Event("room-presence"));
    socket = connection;
    revision = state.revision;
    updateParticipants(state.viewers);
    if (join.hidden) status.textContent = "";
    receive(state);
  }, () => {
    socket = undefined;
    receive();
    delete video.dataset.roomRevision;
    document.dispatchEvent(new Event("room-presence"));
    video.pause();
  });
}

function connectRoom({ room, status, copy, end }, receive, disconnect) {
  const url = new URL(room + "/sync", location.origin);
  url.protocol = location.protocol === "https:" ? "wss:" : "ws:";
  let socket;
  let ended = false;
  let reconnectDelay = 500;
  let reconnectTimer;

  function connect() {
    if (ended) return;
    status.textContent = "Connecting…";
    socket = new WebSocket(url);
    socket.addEventListener("message", (event) => {
      reconnectDelay = 500;
      receive(socket, JSON.parse(event.data));
    });

    socket.addEventListener("close", async (event) => {
      disconnect();
      if (ended) return;
      if (event.code === 1000 || await roomUnavailable(room)) {
        ended = true;
        status.textContent = "This room has ended or expired.";
        updateParticipants([]);
        copy.disabled = true;
        end.disabled = true;
        document.getElementById("confirm-end").hidden = true;
        return;
      }

      status.textContent = event.code === 1013 ? "Room full. Retrying…" : "Reconnecting…";
      reconnectTimer = setTimeout(connect, reconnectDelay);
      reconnectDelay = Math.min(reconnectDelay * 2, 5000);
    });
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
    const response = await roomRequest(room + "/access");
    return response.status === 403 || response.status === 404;
  } catch {
    return false;
  }
}
