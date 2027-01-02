import { formatRate, mediaRates, requiredRate, trackNativeBuffer, transferMeter } from "./speeds.js";
import { createHLS } from "./segments.js";
import { prepareEstimate } from "./prepare.js";
import { request, log, report } from "./request.js";
import { appURL } from "./paths.js";
import { setupPlayer, updateSubtitleSize } from "./player.js";
import { setupWatchTogether } from "./watchroom.js";
import { trackWatchProgress } from "./watchhistory.js";

const video = document.querySelector("video");
const feedback = document.getElementById("watch-status");
const retry = document.getElementById("watch-retry");
const controls = document.getElementById("playback-tracks");
const settingsButton = document.getElementById("playback-settings-button");
const qualitySelect = document.getElementById("watch-quality");
const soundSelect = document.getElementById("watch-sound");
const diagnostics = document.getElementById("watch-debug");
const debugButton = document.getElementById("watch-debug-button");
const prepareTimes = document.getElementById("prepare-times");
const audioSelect = document.getElementById("watch-audio");
const subtitleSelect = document.getElementById("watch-subtitles");
const subtitleSizeInput = document.getElementById("watch-subtitle-size");
const subtitleSizes = [
  { value: "small", label: "Small" },
  { value: "normal", label: "Normal" },
  { value: "large", label: "Large" },
  { value: "largest", label: "Extra large" },
];
const subtitleDelayInput = document.getElementById("watch-subtitle-delay");
const delayFormatter = new Intl.NumberFormat(undefined, { minimumFractionDigits: 1, maximumFractionDigits: 1 });
const originalCueTimes = new WeakMap();
const source = appURL(video.dataset.playback);
const directMedia = video.dataset.media ? appURL(video.dataset.media) : "";
const watchHistory = trackWatchProgress(video, appURL(video.dataset.watchSource), request, !video.dataset.room);
setupWatchTogether(video);
setupPlayer(video, report);
new ResizeObserver(() => updateSubtitleSize(video)).observe(video);
video.addEventListener("loadedmetadata", () => updateSubtitleSize(video));
const languageNames = typeof Intl.DisplayNames === "function"
  ? new Intl.DisplayNames([navigator.language], { type: "language" })
  : null;

let setAudio = () => {};
let destroyPlayer = () => {};
let pendingSave = Promise.resolve();
let pendingStyleSave = Promise.resolve();
let pendingDelaySave = Promise.resolve();
let delayPreviewFrame = 0;
let subtitleTimings = {};
let transfer = transferMeter();
let nativeTransfer = false;
let speedTimer;
let hlsLibrary;
let playback;
let activeQuality = { video: "", audio: "" };
let qualityRevision = 0;
let tracksLoaded = false;

function status(message) {
  feedback.textContent = message;
  feedback.hidden = !message;
}

function trackLabel(track, index) {
  const language = track.language ? languageNames?.of(track.language) || track.language : "";
  const parts = [language, track.title].filter(Boolean);

  if (!parts.length) parts.push("Track " + (index + 1));
  if (track.forced) parts.push("Forced");
  if (track.external) parts.push("Separate file");
  if (!track.available) parts.push("Unavailable");
  return parts.join(" · ");
}

function selectTrack(tracks, savedID, preferredLanguage, optional) {
  if (savedID === "" && optional) return "";
  const available = tracks.filter((track) => track.available);
  const preferred = preferredLanguage?.split("-")[0];

  return (available.find((track) => track.id === savedID)
    ?? available.find((track) => preferred && track.language?.split("-")[0] === preferred)
    ?? available.find((track) => track.default)
    ?? (optional ? undefined : available[0]))?.id ?? "";
}

function fillTracks(select, tracks, selected, optional) {
  select.replaceChildren();

  if (optional) select.add(new Option("Off", ""));
  tracks.forEach((track, index) => {
    const option = new Option(trackLabel(track, index), track.id);
    option.disabled = !track.available;
    select.add(option);
  });

  select.value = selected;
}

function showSettingValue(setting, value) {
  const summaryValue = controls.querySelector('[data-setting-value="' + setting + '"]');
  summaryValue.textContent = value;
  summaryValue.title = value;
}

function positionPlaybackSettings(panel = controls, button = settingsButton) {
  const anchor = button.getBoundingClientRect();
  const gap = 8;
  const above = anchor.top - 2 * gap;
  const below = window.innerHeight - anchor.bottom - 2 * gap;
  const openAbove = above >= 250 || above >= below;
  const width = document.documentElement.clientWidth;
  const panelWidth = Math.min(parseFloat(getComputedStyle(document.documentElement).fontSize) * 21, width - gap * 2);
  const right = Math.min(width - anchor.right, width - panelWidth - gap);
  panel.style.right = Math.max(gap, right) + "px";
  panel.style.bottom = openAbove ? window.innerHeight - anchor.top + gap + "px" : "auto";
  panel.style.top = openAbove ? "auto" : anchor.bottom + gap + "px";
  panel.style.maxHeight = Math.max(0, openAbove ? above : below) + "px";
}

function cueCorrection(time, points = []) {
  if (!points.length) return 0;
  if (time <= points[0].at) return points[0].offset;

  for (let index = 1; index < points.length; index += 1) {
    const next = points[index];
    if (time <= next.at) {
      const previous = points[index - 1];
      const ratio = (time - previous.at) / (next.at - previous.at);
      return previous.offset + (next.offset - previous.offset) * ratio;
    }
  }

  return points.at(-1).offset;
}

function applySubtitleTiming(element) {
  const { delayMs = 0, calibration = [] } = subtitleTimings[element.dataset.id] ?? {};
  const cues = Array.from(element.track.cues ?? []);
  const delay = delayMs / 1000;

  for (const cue of cues) {
    if (!originalCueTimes.has(cue)) originalCueTimes.set(cue, [cue.startTime, cue.endTime]);
    const [start, end] = originalCueTimes.get(cue);
    const adjustedStart = Math.max(0, start + delay + cueCorrection(start, calibration));
    const adjustedEnd = Math.max(adjustedStart, end + delay + cueCorrection(end, calibration));

    if (cue.startTime !== adjustedStart) cue.startTime = adjustedStart;
    if (cue.endTime !== adjustedEnd) cue.endTime = adjustedEnd;
  }
}

function showSubtitleDelay(seconds) {
  const value = delayFormatter.format(seconds) + " s";
  showSettingValue("delay", subtitleDelayInput.disabled ? "Off" : value);
  subtitleDelayInput.setAttribute("aria-valuetext", value);
}

function setSubtitle(id) {
  showSettingValue("subtitles", subtitleSelect.selectedOptions[0]?.text ?? "Off");
  const delay = (subtitleTimings[id]?.delayMs ?? 0) / 1000;
  subtitleDelayInput.value = String(delay);
  subtitleDelayInput.disabled = !id;
  showSubtitleDelay(delay);

  for (const element of video.querySelectorAll("track")) {
    const selected = element.dataset.id === id;
    element.track.mode = selected ? "showing" : "disabled";
    if (selected) applySubtitleTiming(element);
  }
}

function previewSubtitleDelay() {
  const id = subtitleSelect.value;
  const seconds = subtitleDelayInput.valueAsNumber;
  if (!id || !Number.isFinite(seconds)) return;

  const delayMs = Math.round(seconds * 1000);
  subtitleTimings[id] = { ...subtitleTimings[id], delayMs };
  showSubtitleDelay(seconds);

  if (!delayPreviewFrame) {
    delayPreviewFrame = requestAnimationFrame(() => {
      delayPreviewFrame = 0;
      const showing = [...video.querySelectorAll("track")].find((element) => element.track.mode === "showing");
      if (showing) applySubtitleTiming(showing);
    });
  }

  return { subtitle: id, delayMs };
}

function saveSubtitleDelay() {
  const choice = previewSubtitleDelay();
  if (!choice) return;

  pendingDelaySave = pendingDelaySave
    .then(() => request(source + "/subtitle-delay", {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(choice),
    }))
    .catch((error) => report("Could not save your subtitle delay.", error));
}

function showPlayer(tracks, preferences) {
  const { audio, subtitles } = tracks;
  const audioID = selectTrack(audio, preferences.choice?.audio, preferences.audioLanguage, false);
  const subtitleID = selectTrack(subtitles, preferences.choice?.subtitle, preferences.subtitleLanguage, true);

  fillTracks(audioSelect, audio, audioID, false);
  fillTracks(subtitleSelect, subtitles, subtitleID, true);
  showSettingValue("audio", audioSelect.selectedOptions[0]?.text ?? "Unavailable");
  document.getElementById("audio-control").hidden = !audio.length;
  audioSelect.disabled = audio.length < 2;
  const hasSubtitles = subtitles.some((track) => track.available);
  subtitleSelect.disabled = !hasSubtitles;
  document.getElementById("subtitles-control").hidden = !subtitles.length;
  document.getElementById("subtitle-size-control").hidden = !hasSubtitles;
  const subtitleSizeIndex = subtitleSizes.findIndex((size) => size.value === preferences.subtitleSize);
  subtitleSizeInput.valueAsNumber = subtitleSizeIndex < 0 ? 1 : subtitleSizeIndex;
  previewSubtitleSize();
  document.getElementById("subtitle-delay-control").hidden = !hasSubtitles;
  subtitleTimings = preferences.subtitleTiming ?? {};

  for (const track of video.querySelectorAll("track")) track.remove();
  for (const subtitle of subtitles.filter((track) => track.available)) {
    const track = document.createElement("track");
    track.kind = "subtitles";
    track.label = trackLabel(subtitle, subtitles.indexOf(subtitle));
    track.srclang = subtitle.language || "und";
    track.dataset.id = subtitle.id;
    track.src = subtitle.external
      ? source + "/subtitles/" + subtitle.id.slice("file-".length)
      : source + "/media/subtitle-" + subtitle.id + ".vtt";
    track.addEventListener("load", () => applySubtitleTiming(track));
    track.addEventListener("error", () => {
      if (subtitleSelect.value === subtitle.id) report("Could not load the selected subtitles.");
    });
    video.append(track);
  }

  setSubtitle(subtitleID);
  settingsButton.hidden = false;
  soundSelect.disabled = !audio.length;
  tracksLoaded = true;
  renderProfileOptions();
}

function previewSubtitleSize() {
  const { value, label } = subtitleSizes[subtitleSizeInput.valueAsNumber];
  video.dataset.subtitleSize = value;
  updateSubtitleSize(video);
  subtitleSizeInput.setAttribute("aria-valuetext", label);
  showSettingValue("size", label);
  return value;
}

function saveSubtitleSize() {
  const size = previewSubtitleSize();
  pendingStyleSave = pendingStyleSave
    .then(() => request(appURL("api/settings/subtitles"), {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ size }),
    }))
    .catch((error) => report("Could not save your subtitle size.", error));
}

function loadHLS() {
  hlsLibrary ??= new Promise((resolve) => {
    const script = document.createElement("script");
    script.src = appURL("assets/hls.min.js");
    script.onload = () => resolve(window.Hls);
    script.onerror = () => resolve(undefined);
    document.head.append(script);
  });

  return hlsLibrary;
}

function startHLS(Hls, manifest, onError) {
  const hls = createHLS(Hls, manifest, transfer.add, log);
  destroyPlayer = () => hls.destroy();
  setAudio = (id) => {
    const index = hls.audioTracks.findIndex((track) => track.url?.endsWith("/audio-" + id + ".m3u8"));
    if (index >= 0 && hls.audioTrack !== index) hls.audioTrack = index;
  };

  hls.on(Hls.Events.AUDIO_TRACKS_UPDATED, () => setAudio(audioSelect.value));
  hls.on(Hls.Events.ERROR, (_event, error) => {
    const status = error.response?.code;
    const url = error.response?.url || error.networkDetails?.responseURL || error.url || error.context?.url || error.frag?.url;
    const operation = error.response ? globalThis.Torrentor.operation("GET", url) : "";
    log("hls.error", { fatal: error.fatal, type: error.type, reason: error.details,
      segment: error.frag?.sn, status, operation }, "warn");
    if (error.fatal) {
      const problem = Object.assign(new Error("Could not play the prepared video."), {
        status, operation, detail: error.response?.data,
      });
      return onError(problem);
    }
    if (video.seeking && (error.details === Hls.ErrorDetails.BUFFER_NUDGE_ON_STALL ||
        error.details === Hls.ErrorDetails.BUFFER_SEEK_OVER_HOLE)) {
      video.dispatchEvent(new Event("watch-recovery-seek"));
    }
  });
  hls.loadSource(manifest);
  hls.attachMedia(video);
}

function startNativeHLS(manifest, tracks) {
  const nativeAudio = video.audioTracks;

  setAudio = (id) => {
    const index = tracks.findIndex((track) => track.id === id);
    if (!nativeAudio || index < 0 || index >= nativeAudio.length) return;

    for (let position = 0; position < nativeAudio.length; position += 1) {
      nativeAudio[position].enabled = position === index;
    }
  };

  const selectCurrentAudio = () => setAudio(audioSelect.value);
  nativeAudio?.addEventListener("addtrack", selectCurrentAudio);
  const stopTracking = trackNativeBuffer(video, transfer);
  destroyPlayer = () => {
    stopTracking();
    nativeAudio?.removeEventListener("addtrack", selectCurrentAudio);
  };
  audioSelect.disabled = !nativeAudio || tracks.length < 2;
  video.src = manifest;
}

function playbackMessage(error) {
  return error.name === "Error" && !error.status ? error.message : "Could not load the video.";
}

function playbackError(error) {
  status("");
  report(typeof error === "string" ? error : playbackMessage(error), error);
  retry.hidden = !source;
}

function formatPrepareTime(ms) {
  const seconds = Math.max(1, Math.round(ms / 1000));
  const minutes = Math.floor(seconds / 60);
  return minutes ? minutes + " min " + seconds % 60 + " s" : seconds + " s";
}

function showPreparation() {
  const states = [["Original", playback], ["80% bitrate", playback?.profiles?.["80"]],
    ["50% bitrate", playback?.profiles?.["50"]], ["Mono audio", playback?.profiles?.mono]];
  const rows = states.flatMap(([label, progress]) => {
    if (!progress || progress.state === "idle") return [];
    const key = document.createElement("dt");
    key.textContent = label;
    const value = document.createElement("dd");
    value.textContent = progress.state === "ready"
      ? progress.elapsedMillis ? formatPrepareTime(progress.elapsedMillis) : "—"
      : prepareEstimate(progress.percent, progress.etaSeconds, progress.subtitle, progress.subtitles) || progress.state;
    return [key, value];
  });
  prepareTimes.replaceChildren(...rows);
  const message = document.getElementById("no-prepare-times");
  message.textContent = "No preparation times available.";
  message.hidden = rows.length > 0;
}

function rates(videoProfile, audioProfile) {
  return mediaRates(playback, directMedia, videoProfile, audioProfile, audioSelect.value, video.duration);
}

function showTransferSpeed() {
  const { total } = rates(activeQuality.video, activeQuality.audio);
  const speed = nativeTransfer ? transfer.rate() * total : transfer.rate();
  const approximate = nativeTransfer && speed > 0 ? "≈ " : "";
  document.getElementById("watch-speed").textContent = approximate + formatRate(speed);
  document.getElementById("watch-speed-note").textContent = nativeTransfer
    ? "Last 5 s · estimated from the playback buffer" : "Last 5 s · video and audio combined";
}

function renderProfileOptions() {
  const labels = { idle: "Off", queued: "Queued", preparing: "Preparing", failed: "Failed", blocked: "Blocked" };
  let inactive = false;
  for (const select of [qualitySelect, soundSelect]) {
    const sound = select === soundSelect;
    for (const option of select.options) {
      const key = option.value;
      const state = key ? playback?.profiles?.[key]?.state ?? "idle" : "ready";
      if (state === "idle") inactive = true;
      const choice = sound ? rates(qualitySelect.value, key) : rates(key, soundSelect.value);
      const name = !key ? "Original" : sound ? "Mono" : key + "%";
      const speed = requiredRate(sound ? choice.audio : choice.total);
      const value = speed || (sound && !key && directMedia && !qualitySelect.value ? "Included" : "");
      option.textContent = [name, value, labels[state]].filter(Boolean).join(" · ");
      option.disabled = state === "idle" || state === "failed" || state === "blocked";
    }
  }
  document.getElementById("quality-hint").hidden = !inactive;
}

async function loadPreparation() {
  const response = await request(source);
  const next = await response.json();
  if (next.state !== playback?.state || next.subtitle !== playback?.subtitle || next.percent !== playback?.percent) {
    log("prepare.progress", { state: next.state, percent: next.percent, subtitle: next.subtitle, subtitles: next.subtitles });
  }
  playback = next;
  showPreparation();
  renderProfileOptions();
  return playback;
}

async function waitForPreparation(profile, isCurrent) {
  await loadPreparation();

  while (isCurrent()) {
    const progress = profile ? playback.profiles?.[profile] : playback;
    if (progress?.state === "ready") return true;
    if (progress?.state === "idle") {
      throw new Error("Enable this profile in the torrent’s Prepare settings.");
    }
    if (playback.state === "failed" || (progress?.state !== "queued" && progress?.state !== "preparing")) {
      throw new Error("Preparation failed. Check the torrent’s Prepare settings.");
    }
    const label = profile === "mono" ? "mono audio" : profile ? profile + "% bitrate" : "video and tracks";
    const estimate = prepareEstimate(progress.percent, progress.etaSeconds, progress.subtitle, progress.subtitles);
    const details = estimate || (progress.elapsedMillis ? formatPrepareTime(progress.elapsedMillis) : "");
    status((progress.state === "queued" ? "Waiting to prepare " : "Preparing ") + label + "…" +
      (details ? " · " + details : ""));
    await new Promise((resolve) => setTimeout(resolve, 1800));
    if (isCurrent()) await loadPreparation();
  }

  return false;
}

async function attachQuality(quality, onError = playbackError) {
  const direct = directMedia && !quality.video && !quality.audio;
  let Hls;

  if (!direct) {
    Hls = await loadHLS();
    if (!Hls?.isSupported() && !video.canPlayType("application/vnd.apple.mpegurl")) {
      throw new Error("This browser cannot play this video stream.");
    }
  }

  destroyPlayer();
  transfer = transferMeter();
  nativeTransfer = direct || !Hls?.isSupported();
  log("playback.source", { mode: direct ? "direct" : nativeTransfer ? "native" : "hls.js",
    video: quality.video || "original", audio: quality.audio || "original", room: !!video.dataset.room });
  destroyPlayer = () => {};
  setAudio = () => {};

  if (direct) {
    document.getElementById("audio-control").hidden = true;
    destroyPlayer = trackNativeBuffer(video, transfer);
    video.src = directMedia;
    return;
  }

  document.getElementById("audio-control").hidden = !playback.media.audio.length;
  const manifest = new URL(source + "/media/master.m3u8", document.baseURI);
  if (quality.video) manifest.searchParams.set("video", quality.video);
  if (quality.audio) manifest.searchParams.set("audio", quality.audio);

  if (Hls?.isSupported()) {
    audioSelect.disabled = playback.media.audio.length < 2;
    startHLS(Hls, manifest.href, onError);
  } else {
    startNativeHLS(manifest.href, playback.media.audio);
  }
}

async function prepare() {
  retry.hidden = true;
  controls.hidePopover?.();
  settingsButton.hidden = true;

  try {
    await waitForPreparation("", () => true);
    await watchHistory;
    showPlayer(playback.media, playback.preferences);
    await attachQuality(activeQuality);
    status("");
  } catch (error) {
    playbackError(error);
  }
}

function awaitQualityMetadata(quality) {
  return new Promise((resolve, reject) => {
    function cleanup() {
      clearTimeout(timeout);
      video.removeEventListener("loadedmetadata", loaded);
      video.removeEventListener("error", failed);
    }

    function loaded() {
      cleanup();
      resolve();
    }

    function failed(message) {
      cleanup();
      reject(message instanceof Error ? message : new Error("Could not load this playback quality."));
    }

    const timeout = setTimeout(failed, 30000);
    video.addEventListener("loadedmetadata", loaded, { once: true });
    video.addEventListener("error", failed, { once: true });
    void attachQuality(quality, failed).catch(failed);
  });
}

async function switchQuality(quality) {
  const position = video.currentTime;
  const rate = video.playbackRate;
  const playing = !video.paused && !video.ended;
  const autoplay = video.autoplay;
  video.autoplay = false;
  video.dataset.switchingMedia = "true";
  qualitySelect.disabled = true;
  soundSelect.disabled = true;

  try {
    try {
      await awaitQualityMetadata(quality);
      activeQuality = quality;
    } catch (error) {
      await awaitQualityMetadata(activeQuality);
      throw error;
    } finally {
      if (!video.dataset.room && Number.isFinite(video.duration)) {
        video.currentTime = Math.min(position, video.duration);
        video.playbackRate = rate;
        if (playing) void video.play().catch((error) => report("Press play to resume.", error));
      }
    }
  } finally {
    video.autoplay = autoplay;
    delete video.dataset.switchingMedia;
    video.dispatchEvent(new Event("watch-source-changed"));
    qualitySelect.disabled = false;
    soundSelect.disabled = Boolean(playback?.media && !playback.media.audio.length);
    updateQualitySummary();
  }
}

function updateQualitySummary() {
  renderProfileOptions();
  const videoLabel = activeQuality.video ? activeQuality.video + "% bitrate" : "Original";
  showSettingValue("quality", videoLabel + (activeQuality.audio ? " · Mono" : ""));
}

async function selectQuality() {
  const quality = { video: qualitySelect.value, audio: soundSelect.value };
  renderProfileOptions();
  const revision = ++qualityRevision;
  const isCurrent = () => qualityRevision === revision;

  try {
    if (quality.video === activeQuality.video && quality.audio === activeQuality.audio) {
      status("");
      return;
    }

    if (quality.video || quality.audio) {
      if (playback?.state !== "ready" && !await waitForPreparation("", isCurrent)) return;
      if (quality.audio && !playback.media.audio.length) throw new Error("This video has no audio track.");
      for (const profile of [quality.video, quality.audio].filter(Boolean)) {
        if (playback.profiles?.[profile]?.state !== "ready" &&
            !await waitForPreparation(profile, isCurrent)) return;
      }
    }

    if (!isCurrent()) return;
    if (!tracksLoaded && playback?.media) showPlayer(playback.media, playback.preferences);
    status("Switching playback quality…");
    await switchQuality(quality);
    status("");
  } catch (error) {
    if (!isCurrent()) return;
    qualitySelect.value = activeQuality.video;
    soundSelect.value = activeQuality.audio;
    renderProfileOptions();
    status("");
    report(playbackMessage(error), error);
  }
}

function saveChoice() {
  const choice = { audio: audioSelect.value, subtitle: subtitleSelect.value };

  pendingSave = pendingSave
    .then(() => request(source + "/choice", {
      method: "PUT",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(choice),
    }))
    .catch((error) => report("Could not save your track selection.", error));
}

function repositionPlaybackSettings() {
  if (controls.matches(":popover-open")) positionPlaybackSettings();
  if (diagnostics.matches(":popover-open")) positionPlaybackSettings(diagnostics, debugButton);
}

diagnostics.addEventListener("beforetoggle", (event) => {
  clearInterval(speedTimer);
  if (event.newState !== "open") return;
  positionPlaybackSettings(diagnostics, debugButton);
  showTransferSpeed();
  speedTimer = setInterval(showTransferSpeed, 500);
  void loadPreparation().then(showTransferSpeed).catch((error) => {
    report("Could not load preparation times.", error);
  });
});

controls.addEventListener("beforetoggle", (event) => {
  if (event.newState === "open") {
    positionPlaybackSettings();
    if (!video.dataset.switchingMedia) {
      void loadPreparation().catch((error) => report("Could not refresh playback settings.", error));
    }
  } else {
    controls.querySelectorAll("details[open]").forEach((section) => { section.open = false; });
  }
});
document.addEventListener("fullscreenchange", repositionPlaybackSettings);
window.addEventListener("resize", repositionPlaybackSettings);
window.addEventListener("scroll", repositionPlaybackSettings, { passive: true });

qualitySelect.addEventListener("change", () => void selectQuality());
soundSelect.addEventListener("change", () => void selectQuality());
audioSelect.addEventListener("change", () => {
  showSettingValue("audio", audioSelect.selectedOptions[0].text);
  setAudio(audioSelect.value);
  renderProfileOptions();
  saveChoice();
});
subtitleSelect.addEventListener("change", () => {
  setSubtitle(subtitleSelect.value);
  saveChoice();
});
subtitleSizeInput.addEventListener("input", previewSubtitleSize);
subtitleSizeInput.addEventListener("change", saveSubtitleSize);
subtitleDelayInput.addEventListener("input", previewSubtitleDelay);
subtitleDelayInput.addEventListener("change", saveSubtitleDelay);
retry.addEventListener("click", () => {
  if (directMedia && !activeQuality.video && !activeQuality.audio) {
    video.load();
    retry.hidden = true;
    status("");
  } else {
    void prepare();
  }
});
video.addEventListener("error", () => {
  if (!video.dataset.switchingMedia) playbackError("Could not load the video.");
});

video.addEventListener("loadedmetadata", renderProfileOptions);
renderProfileOptions();

if (directMedia) {
  settingsButton.hidden = false;
  void watchHistory.then(() => attachQuality(activeQuality)).catch(playbackError);
} else {
  void prepare();
}
