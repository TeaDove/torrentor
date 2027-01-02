function eta(seconds) {
  if (seconds < 60) return "~" + Math.max(1, Math.ceil(seconds)) + " s left";
  const minutes = Math.round(seconds / 60);
  if (minutes < 60) return "~" + minutes + " min left";
  const remainder = minutes % 60;
  return "~" + Math.floor(minutes / 60) + " h" + (remainder ? " " + remainder + " min" : "") + " left";
}

export function prepareEstimate(percent, seconds, subtitle, subtitles) {
  const values = [];
  if (subtitle > 0 && subtitles >= subtitle) values.push("Subtitles " + subtitle + "/" + subtitles);
  if (Number.isFinite(percent)) values.push(percent + "%");
  if (Number.isFinite(seconds)) values.push(eta(seconds));
  return values.join(" · ");
}
