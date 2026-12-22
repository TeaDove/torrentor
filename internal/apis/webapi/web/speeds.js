const margin = 1.3;
const windowMs = 5000;

export function mediaRates(playback, direct, video, sound, audioID, mediaDuration) {
  const duration = playback?.duration || mediaDuration;
  if (!playback || !Number.isFinite(duration) || duration <= 0) return {};

  const source = playback.sourceBytes / duration;
  const embedded = playback.sourceAudioBytesPerSecond;
  if (direct && !video && !sound) return { total: source, audio: embedded };

  const tracks = playback.media?.audio ?? [];
  const selected = tracks.find((track) => track.id === audioID) ?? tracks.find((track) => track.default) ?? tracks[0];
  const sizes = playback.trackBytes ?? {};
  const audioSize = selected && sizes[(sound ? "mono/" : "") + "audio-" + selected.id];
  const audio = !selected ? 0 : audioSize ? audioSize / duration : sound ? 8000 : 20000;
  const videoSize = sizes[(video ? video + "/" : "") + "video"];
  const original = sizes.video ? sizes.video / duration : source - (embedded || 0);
  const picture = videoSize ? videoSize / duration : original * (video ? Number(video) / 100 : 1);
  return { total: picture + audio, audio, estimated: !videoSize || Boolean(selected && !audioSize) };
}

export function formatRate(bytes) {
  if (!Number.isFinite(bytes) || bytes < 0) return "—";
  if (bytes >= 1000000) return (bytes / 1000000).toFixed(2) + " MB/s";
  if (bytes > 0 && bytes < 1000) return "<1 KB/s";
  return Math.round(bytes / 1000) + " KB/s";
}

export function requiredRate(bytes) {
  return bytes > 0 ? formatRate(bytes * margin) : "";
}

export function transferMeter(now = performance.now()) {
  const buckets = new Map();

  function prune(time) {
    for (const at of buckets.keys()) {
      if (time - at >= windowMs) buckets.delete(at);
    }
  }

  return {
    add(bytes, time = performance.now()) {
      if (!Number.isFinite(bytes) || bytes <= 0) return;
      const at = Math.floor(time / 100) * 100;
      prune(time);
      buckets.set(at, (buckets.get(at) ?? 0) + bytes);
    },
    rate(time = performance.now()) {
      prune(time);
      let total = 0;
      for (const bytes of buckets.values()) total += bytes;
      return total * 1000 / Math.max(1000, Math.min(time - now, windowMs));
    },
  };
}

export function trackNativeBuffer(video, meter) {
  let previous = 0;
  const update = () => {
    const ranges = video.buffered;
    let buffered = 0;
    for (let i = 0; i < ranges.length; i++) buffered += ranges.end(i) - ranges.start(i);
    if (!video.seeking && buffered > previous) meter.add(buffered - previous);
    previous = buffered;
  };
  video.addEventListener("progress", update);
  video.addEventListener("seeked", update);
  return () => {
    video.removeEventListener("progress", update);
    video.removeEventListener("seeked", update);
  };
}
