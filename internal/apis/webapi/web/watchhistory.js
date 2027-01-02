const checkpointInterval = 5000;

export async function trackWatchProgress(video, endpoint, request, restore) {
  let resumeAt = 0;
  let observedAt = 0;

  try {
    const response = await request(endpoint);
    const saved = await response.json();
    resumeAt = saved?.position ?? 0;
    observedAt = saved?.observedAt ?? 0;
  } catch (error) {
    globalThis.Torrentor?.report("Could not load watch progress.", error);
  }

  const clock = Number(video.dataset.watchClock);
  let started = false;
  let savedAt = -checkpointInterval;
  let lastCheckpoint = "";

  video.addEventListener("loadedmetadata", () => {
    if (restore && Number.isFinite(video.duration) && resumeAt > 0 && resumeAt + 1 < video.duration) {
      video.currentTime = resumeAt;
    }
  }, { once: true });

  video.addEventListener("playing", () => { started = true; });

  function save(force) {
    const duration = video.duration;
    const now = performance.now();

    if (video.dataset.switchingMedia || !started || video.seeking || !Number.isFinite(duration) || duration <= 0 ||
        (!force && (video.paused || now - savedAt < checkpointInterval))) return;

    const position = video.ended ? duration : Math.min(Math.max(0, video.currentTime), duration);
    const checkpoint = JSON.stringify({ position, duration, completed: video.ended });
    if (lastCheckpoint === checkpoint) return;

    resumeAt = position;
    savedAt = now;
    lastCheckpoint = checkpoint;
    observedAt = Math.max(observedAt + 1, Math.floor(clock + now));

    void request(endpoint, {
      method: "PUT",
      keepalive: true,
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ position, duration, completed: video.ended, observedAt }),
    }).catch((error) => {
      if (lastCheckpoint === checkpoint) lastCheckpoint = "";
      globalThis.Torrentor?.report("Could not save watch progress.", error);
    });
  }

  video.addEventListener("timeupdate", () => save(false));
  for (const event of ["pause", "ended", "seeked"]) {
    video.addEventListener(event, () => save(true));
  }
  window.addEventListener("pagehide", () => save(true));
  document.addEventListener("visibilitychange", () => {
    if (document.hidden) save(true);
  });
}
