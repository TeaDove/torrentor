import { appURL, goToLogin } from "./paths.js";
import { trackWatchProgress } from "./watchhistory.js";

const video = document.querySelector("video");
const feedback = document.getElementById("watch-status");
const retry = document.getElementById("watch-retry");
const controls = document.getElementById("playback-tracks");
const audioSelect = document.getElementById("watch-audio");
const subtitleSelect = document.getElementById("watch-subtitles");
const source = video.dataset.playback ? appURL(video.dataset.playback) : "";
const watchHistory = trackWatchProgress(video, appURL(video.dataset.watchSource), request);
const languageNames = typeof Intl.DisplayNames === "function"
  ? new Intl.DisplayNames([navigator.language], { type: "language" })
  : null;

let setAudio = () => {};
let destroyPlayer = () => {};
let pendingSave = Promise.resolve();
let hlsLibrary;

function status(message, error = false) {
  feedback.textContent = message;
  feedback.hidden = !message;
  feedback.classList.toggle("error", error);
}

async function request(path, options) {
  const response = await fetch(path, options);

  if (response.status === 401) {
    goToLogin();
    throw new Error("Sign in to continue.");
  }

  if (!response.ok) throw new Error("The playback request failed.");
  return response;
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

function setSubtitle(id) {
  for (const track of video.querySelectorAll("track")) {
    track.track.mode = track.dataset.id === id ? "showing" : "disabled";
  }
}

function showPlayer(tracks, preferences) {
  const { audio, subtitles } = tracks;
  const audioID = selectTrack(audio, preferences.choice?.audio, preferences.audioLanguage, false);
  const subtitleID = selectTrack(subtitles, preferences.choice?.subtitle, preferences.subtitleLanguage, true);

  fillTracks(audioSelect, audio, audioID, false);
  fillTracks(subtitleSelect, subtitles, subtitleID, true);
  document.getElementById("audio-control").hidden = !audio.length;
  audioSelect.disabled = audio.length < 2;
  subtitleSelect.disabled = !subtitles.some((track) => track.available);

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
    track.addEventListener("error", () => {
      if (subtitleSelect.value === subtitle.id) status("Could not load the selected subtitles.", true);
    });
    video.append(track);
  }

  setSubtitle(subtitleID);
  controls.hidden = !audio.length && !subtitles.length;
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

function startHLS(Hls, manifest) {
  const hls = new Hls();
  destroyPlayer = () => hls.destroy();
  setAudio = (id) => {
    const index = hls.audioTracks.findIndex((track) => track.url?.endsWith("/audio-" + id + ".m3u8"));
    if (index >= 0 && hls.audioTrack !== index) hls.audioTrack = index;
  };

  hls.on(Hls.Events.AUDIO_TRACKS_UPDATED, () => setAudio(audioSelect.value));
  hls.on(Hls.Events.ERROR, (_event, error) => {
    if (error.fatal) playbackError("Could not play the prepared video.");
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
  destroyPlayer = () => nativeAudio?.removeEventListener("addtrack", selectCurrentAudio);
  if (!nativeAudio) audioSelect.disabled = true;
  video.src = manifest;
}

function playbackError(message) {
  status(message, true);
  retry.hidden = !source;
}

async function prepare(forceRetry = false) {
  destroyPlayer();
  retry.hidden = true;
  controls.hidden = true;
  status("Preparing video and tracks…");

  try {
    let response = await request(source + (forceRetry ? "?retry=true" : ""), { method: "PUT" });
    let playback = await response.json();

    while (playback.state === "preparing") {
      await new Promise((resolve) => setTimeout(resolve, 1800));
      response = await request(source);
      playback = await response.json();
    }

    if (playback.state !== "ready") throw new Error("Could not prepare this video.");

    const [Hls] = await Promise.all([loadHLS(), watchHistory]);
    const manifest = new URL(source + "/media/master.m3u8", document.baseURI).href;
    showPlayer(playback.media, playback.preferences);

    if (Hls?.isSupported()) {
      startHLS(Hls, manifest);
    } else if (video.canPlayType("application/vnd.apple.mpegurl")) {
      startNativeHLS(manifest, playback.media.audio);
    } else {
      throw new Error("This browser cannot play this video stream.");
    }

    status("");
  } catch (error) {
    playbackError(error.message);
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
    .catch(() => status("Could not save your track selection.", true));
}

audioSelect.addEventListener("change", () => {
  setAudio(audioSelect.value);
  saveChoice();
});
subtitleSelect.addEventListener("change", () => {
  setSubtitle(subtitleSelect.value);
  saveChoice();
});
retry.addEventListener("click", () => void prepare(true));
video.addEventListener("error", () => playbackError("Could not load the video."));

if (source) void prepare();
else void watchHistory.then(() => { video.src = appURL(video.dataset.media); });
