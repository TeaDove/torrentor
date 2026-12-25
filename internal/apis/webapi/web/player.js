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
  else if (video.requestFullscreen) await video.requestFullscreen();
  else if (video.webkitEnterFullscreen) video.webkitEnterFullscreen();
  else throw new Error("Fullscreen is unavailable.");
}

function shortcut(event) {
  if (event.altKey || event.metaKey || event.ctrlKey || event.isComposing || event.defaultPrevented) return;
  const target = event.target;
  if (target.isContentEditable || target.closest?.("input, textarea, select, dialog, [role=textbox]")) return;
  if (event.code === "Space" && target.closest?.("button, summary, [role=button]")) return;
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
    if (!video.controls || !video.readyState || video.dataset.switchingMedia) return;
    if (key === "KeyJ" || key === "KeyL") {
      video.currentTime = Math.max(0, Math.min(video.duration, video.currentTime + (key === "KeyJ" ? -5 : 5)));
    } else if (!event.repeat) {
      if (video.paused) void video.play().catch((error) => {
        if (error.name !== "AbortError") reportError("Could not play the video.");
      });
      else video.pause();
    }
  }, true);
}
