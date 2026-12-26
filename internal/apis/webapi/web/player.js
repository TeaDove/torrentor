const subtitleSizes = {
  small: [0.04, 12],
  normal: [0.055, 15],
  large: [0.075, 18],
  largest: [0.10, 22],
};

export function updateSubtitleSize(video) {
  const size = subtitleSizes[video.dataset.subtitleSize];
  if (!size || !video.videoWidth || !video.videoHeight) return;
  const [ratio, minimum] = size;
  const height = Math.min(video.clientHeight, video.clientWidth * video.videoHeight / video.videoWidth);
  video.style.setProperty("--subtitle-size", Math.max(minimum, Math.round(height * ratio)) + "px");
}

async function toggleFullscreen(video) {
  if (document.fullscreenElement) await document.exitFullscreen();
  else if (video.parentElement.requestFullscreen && document.fullscreenEnabled) {
    await video.parentElement.requestFullscreen();
  } else if (video.webkitEnterFullscreen) video.webkitEnterFullscreen();
  else throw new Error("Fullscreen is unavailable.");
}

function shortcut(event) {
  if (event.altKey || event.metaKey || event.ctrlKey || event.isComposing || event.defaultPrevented) return;
  const target = event.target;
  if (target.isContentEditable || target.closest?.("input, textarea, select, dialog, [role=textbox]")) return;
  if (event.code === "Space" && target.closest?.("button, summary, [role=button]") &&
      (!target.closest(".watch-actions") || target.matches(":focus-visible"))) return;
  if (["Space", "KeyJ", "KeyK", "KeyL", "KeyF"].includes(event.code)) return event.code;
}

export function setupShortcuts(video, reportError) {
  window.addEventListener("keydown", (event) => {
    const key = shortcut(event);
    if (!key) return;
    event.preventDefault();
    event.stopPropagation();
    if (key === "KeyF") {
      if (!event.repeat) void toggleFullscreen(video).catch(() => reportError("Could not toggle fullscreen."));
      return;
    }
    if (!ready(video)) return;
    if (key === "KeyJ" || key === "KeyL") {
      video.currentTime = Math.max(0, Math.min(video.duration, video.currentTime + (key === "KeyJ" ? -5 : 5)));
    } else if (!event.repeat) {
      togglePlay(video, reportError);
    }
  }, true);
}

function ready(video) {
  return video.readyState && !video.dataset.switchingMedia && (!video.dataset.room || video.dataset.roomRevision);
}

function togglePlay(video, reportError) {
  if (!ready(video)) return;
  if (!video.paused) {
    video.pause();
    return;
  }
  void video.play().catch((error) => {
    if (error.name !== "AbortError") reportError("Could not play the video.");
  });
}

function setButton(button, active, label) {
  button.classList.toggle("active", active);
  button.title = label;
  button.setAttribute("aria-label", label);
}

export function playbackTime(seconds) {
  if (!Number.isFinite(seconds)) return "0:00";
  const total = Math.max(0, Math.floor(seconds));
  const pad = (value) => String(value).padStart(2, "0");
  const hours = Math.floor(total / 3600);
  const minutes = Math.floor(total / 60) % 60;
  return (hours ? hours + ":" + pad(minutes) : minutes) + ":" + pad(total % 60);
}

function setupTimeline(video) {
  const seek = document.getElementById("watch-seek");
  const time = document.getElementById("watch-time");
  let dragging = false;

  function paint() {
    const position = seek.valueAsNumber;
    const label = playbackTime(position) + " / " + playbackTime(video.duration);
    seek.setAttribute("aria-valuetext", label);
    time.textContent = label;
    seek.style.setProperty("--played", position / Number(seek.max) * 100 + "%");
  }

  function update() {
    seek.disabled = !ready(video) || !Number.isFinite(video.duration) || video.duration <= 0;
    seek.max = seek.disabled ? 1 : video.duration;
    if (dragging) return;
    seek.valueAsNumber = seek.disabled ? 0 : video.currentTime;
    let buffered = video.currentTime;
    for (let i = 0; i < video.buffered.length; i++) {
      if (video.buffered.start(i) <= video.currentTime) buffered = Math.max(buffered, video.buffered.end(i));
    }
    seek.style.setProperty("--buffered", Math.min(100, buffered / Number(seek.max) * 100) + "%");
    paint();
  }

  seek.addEventListener("input", () => { dragging = true; paint(); });
  seek.addEventListener("change", () => {
    dragging = false;
    if (ready(video)) video.currentTime = seek.valueAsNumber;
    update();
  });
  seek.addEventListener("pointercancel", () => { dragging = false; update(); });
  seek.addEventListener("keydown", (event) => {
    if (!["ArrowLeft", "ArrowRight"].includes(event.key)) return;
    event.preventDefault();
    video.currentTime = Math.max(0, Math.min(video.duration, video.currentTime + (event.key === "ArrowLeft" ? -5 : 5)));
  });
  for (const event of ["loadedmetadata", "durationchange", "timeupdate", "progress", "watch-source-changed"]) {
    video.addEventListener(event, update);
  }
  new MutationObserver(update).observe(video, {
    attributes: true,
    attributeFilter: ["data-room-revision", "data-switching-media"],
  });
  update();
}

function setupSound(video) {
  const mute = document.getElementById("watch-mute");
  const volume = document.getElementById("watch-volume");
  function update() {
    const silent = video.muted || video.volume === 0;
    volume.valueAsNumber = silent ? 0 : video.volume;
    setButton(mute, silent, silent ? "Unmute" : "Mute");
  }
  volume.addEventListener("input", () => {
    video.muted = false;
    video.volume = volume.valueAsNumber;
  });
  mute.addEventListener("click", () => {
    video.muted = !video.muted && video.volume > 0;
    if (!video.volume) video.volume = 1;
  });
  video.addEventListener("volumechange", update);
  update();
}

function setupDisplay(video, reportError) {
  const stage = video.parentElement;
  const fullscreen = document.getElementById("watch-fullscreen");
  const pip = document.getElementById("watch-pip");
  const rate = document.getElementById("watch-rate");
  stage.append(document.getElementById("playback-tracks"));
  fullscreen.addEventListener("click", () => {
    void toggleFullscreen(video).catch(() => reportError("Could not toggle fullscreen."));
  });
  document.addEventListener("fullscreenchange", () => {
    const active = document.fullscreenElement === stage;
    setButton(fullscreen, active, active ? "Exit fullscreen" : "Enter fullscreen");
  });
  pip.hidden = !document.pictureInPictureEnabled || !video.requestPictureInPicture;
  pip.addEventListener("click", async () => {
    try {
      if (document.pictureInPictureElement) await document.exitPictureInPicture();
      else await video.requestPictureInPicture();
    } catch {
      reportError("Picture in picture is unavailable.");
    }
  });
  rate.addEventListener("change", () => {
    if (ready(video)) video.playbackRate = Number(rate.value);
    else rate.value = video.playbackRate;
  });
  video.addEventListener("ratechange", () => {
    rate.value = video.playbackRate;
    document.getElementById("watch-rate-value").textContent = video.playbackRate + "×";
  });
}

function reserveCaptionSpace(video, overlay) {
  const shifted = new WeakSet();
  function position() {
    const visible = !video.parentElement.classList.contains("idle");
    const font = parseFloat(video.style.getPropertyValue("--subtitle-size"));
    const height = overlay.offsetHeight - parseFloat(getComputedStyle(overlay).paddingTop);
    if (!font || !height) return;
    const line = visible ? -1 - Math.ceil(height / (font * 1.1)) : "auto";
    for (const track of video.textTracks) {
      if (track.mode !== "showing") continue;
      for (const cue of track.activeCues ?? []) {
        if (!cue.snapToLines || (cue.line !== "auto" && !shifted.has(cue))) continue;
        if (cue.line !== line) {
          shifted.add(cue);
          cue.line = line;
        }
      }
    }
  }
  video.textTracks.addEventListener("addtrack", ({ track }) => track.addEventListener("cuechange", position));
  video.textTracks.addEventListener("change", position);
  new ResizeObserver(position).observe(overlay);
  new MutationObserver(position).observe(video, { attributes: true, attributeFilter: ["style"] });
  return position;
}

function setupOverlay(video, reportError) {
  const stage = video.parentElement;
  const overlay = stage.querySelector(".watch-overlay");
  const play = document.getElementById("watch-play");
  const positionCaptions = reserveCaptionSpace(video, overlay);
  let timeout;
  let revealOnly = false;
  function hide() {
    if (video.paused || overlay.matches(":has(:focus-visible, :active)") || stage.querySelector(":popover-open")) return;
    stage.classList.add("idle");
    positionCaptions();
  }
  function show() {
    clearTimeout(timeout);
    if (stage.classList.contains("idle")) {
      stage.classList.remove("idle");
      positionCaptions();
    }
    if (!video.paused) timeout = setTimeout(hide, 2600);
  }
  function update() {
    setButton(play, !video.paused, video.paused ? "Play" : "Pause");
    show();
  }
  overlay.addEventListener("click", (event) => {
    if (event.detail && event.target.closest("button:not([popovertarget])")) video.focus({ preventScroll: true });
  });
  play.addEventListener("click", () => togglePlay(video, reportError));
  video.addEventListener("pointerdown", (event) => {
    revealOnly = stage.classList.contains("idle") && event.pointerType === "touch";
  });
  video.addEventListener("click", () => {
    if (revealOnly) show();
    else togglePlay(video, reportError);
    revealOnly = false;
  });
  stage.addEventListener("pointermove", (event) => {
    if (event.pointerType !== "touch") show();
  });
  for (const event of ["pointerup", "focusin", "focusout", "toggle"]) stage.addEventListener(event, show, true);
  document.addEventListener("keydown", show, true);
  document.addEventListener("fullscreenchange", show);
  for (const event of ["play", "pause", "ended"]) video.addEventListener(event, update);
  update();
  video.controls = false;
  overlay.hidden = false;
}

export function setupPlayer(video, reportError) {
  const page = video.closest(".watch-page");
  const layout = page.querySelector(".watch-layout");
  const title = page.querySelector("h1");
  title.title = title.textContent;
  function fit() {
    if (document.fullscreenElement) return;
    const top = layout.getBoundingClientRect().top + window.scrollY;
    page.style.setProperty("--player-top", Math.ceil(top) + "px");
  }
  const observer = new ResizeObserver(fit);
  observer.observe(document.querySelector(".site-header"));
  observer.observe(title);
  window.addEventListener("resize", fit);
  document.addEventListener("fullscreenchange", fit);
  fit();
  setupShortcuts(video, reportError);
  setupTimeline(video);
  setupSound(video);
  setupDisplay(video, reportError);
  setupOverlay(video, reportError);
}
