(function () {
  "use strict";

  var video = document.getElementById("tv-video");
  var feedback = document.getElementById("tv-feedback");
  var endpoint = video.getAttribute("data-endpoint");
  var quality = document.getElementById("tv-quality");
  var audio = document.getElementById("tv-audio");
  var sound = document.getElementById("tv-sound");
  var subtitles = document.getElementById("tv-subtitles");
  var resume = Number(video.getAttribute("data-resume"));
  var clock = Number(video.getAttribute("data-clock")) - Date.now();
  var lastSaved = 0;
  var started = false;
  var switching = false;
  var playing = false;

  function save(path, data) {
    var request = new XMLHttpRequest();
    request.open("PUT", endpoint + path);
    request.setRequestHeader("Content-Type", "application/json");
    var operation = window.Torrentor.operation("PUT", endpoint + path);
    var startedAt = Date.now();
    request.onload = request.onerror = function () {
      window.Torrentor.log("tv.save", { operation: operation, status: request.status, ms: Date.now() - startedAt });
      if (request.status >= 200 && request.status < 300) return;
      var message = request.status === 401 ? "Sign in again to save your settings and progress." :
        "Could not save your settings or progress.";
      window.Torrentor.report(message, { status: request.status, operation: operation, detail: request.responseText });
    };
    request.send(JSON.stringify(data));
  }

  function progress(force) {
    var now = Date.now();
    if (switching || !started || video.seeking || !isFinite(video.duration) || video.duration <= 0 ||
        (!force && (video.paused || now - lastSaved < 5000))) return;
    lastSaved = now;
    save("/watch-progress", {
      position: video.ended ? video.duration : Math.min(video.currentTime, video.duration),
      duration: video.duration,
      completed: video.ended,
      observedAt: now + clock
    });
  }

  function saveChoice() {
    save("/playback/choice", {
      audio: audio ? audio.value : "",
      subtitle: subtitles ? subtitles.value : ""
    });
  }

  function showSubtitles() {
    if (!subtitles || !video.textTracks) return;
    for (var i = 0; i < video.textTracks.length; i++) {
      video.textTracks[i].mode = i + 1 === subtitles.selectedIndex ? "showing" : "disabled";
    }
  }

  function ready() {
    if (video.readyState < 1) return;
    if (resume > 0) {
      if (!isFinite(video.duration) || video.duration <= 0) return;
      if (resume < video.duration) video.currentTime = resume;
      resume = 0;
    }
    showSubtitles();
    if (switching) {
      switching = false;
      if (playing) video.play();
    }
  }

  function changeStream() {
    if (!switching) {
      resume = video.currentTime || resume;
      playing = !video.paused;
    }
    window.Torrentor.log("tv.stream", { quality: quality.value, mono: sound && sound.value === "mono" });
    switching = true;
    feedback.textContent = "";
    video.autoplay = false;
    video.pause();
    video.src = endpoint + "/playback/tv/" + quality.value + "/" +
      (sound ? sound.value : "original") + "/" + (audio ? audio.value : "none") + "/index.m3u8";
    video.load();
  }

  video.addEventListener("loadedmetadata", ready);
  video.addEventListener("canplay", ready);
  video.addEventListener("playing", function () { started = true; });
  video.addEventListener("timeupdate", function () { progress(false); });
  video.addEventListener("pause", function () { progress(true); });
  video.addEventListener("ended", function () { progress(true); });
  window.addEventListener("pagehide", function () { progress(true); });
  video.addEventListener("error", function () {
    window.Torrentor.report("This TV could not load the stream. Try Open original.");
  });

  var tracks = video.querySelectorAll("track");
  for (var index = 0; index < tracks.length; index++) {
    tracks[index].addEventListener("error", function () {
      if (this.track && this.track.mode === "showing") window.Torrentor.report("Could not load the selected subtitles.");
    });
  }

  if (quality) quality.onchange = changeStream;
  if (sound) sound.onchange = changeStream;
  if (audio) audio.onchange = function () {
    saveChoice();
    changeStream();
  };
  if (subtitles) subtitles.onchange = function () {
    showSubtitles();
    saveChoice();
  };
  started = !video.paused;
  ready();
}());
