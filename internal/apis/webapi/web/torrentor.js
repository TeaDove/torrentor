import { appURL, currentRoute, goToLogin } from "./paths.js";
import { playbackTime } from "./player.js";
import { prepareEstimate } from "./prepare.js";

const byId = (id) => document.getElementById(id);

function node(tag, value, className) {
  const element = document.createElement(tag);
  if (value !== undefined) element.textContent = value;
  if (className) element.className = className;
  return element;
}

function status(element, message, isError = false) {
  element.textContent = message;
  element.hidden = message === "";
  element.classList.toggle("error", isError);
}

function bytes(value) {
  if (!Number.isFinite(value) || value <= 0) return "0 B";

  const units = ["B", "KiB", "MiB", "GiB", "TiB", "PiB"];
  const unit = Math.min(units.length - 1, Math.max(0, Math.floor(Math.log(value) / Math.log(1024))));
  const amount = new Intl.NumberFormat(undefined, { maximumFractionDigits: 2 }).format(value / 1024 ** unit);
  return amount + " " + units[unit];
}

function totalSize(entry) {
  return entry.size + (entry.preparedSize ?? 0);
}

function storageSize(value) {
  if (!Number.isFinite(value) || value <= 0) return "0 B";

  const units = ["B", "KB", "MB", "GB", "TB", "PB"];
  const unit = Math.min(units.length - 1, Math.floor(Math.log10(Math.max(1, value)) / 3));
  const amount = new Intl.NumberFormat(undefined, { maximumFractionDigits: 2 }).format(value / 1000 ** unit);
  return amount + " " + units[unit];
}

function storageTotal(value, pending) {
  return (pending ? "≥ " : "") + storageSize(value);
}

const sizeBreakdown = byId("size-breakdown");
let sizeAnchor;

function hideSizeBreakdown() {
  sizeAnchor?.removeAttribute("aria-describedby");
  sizeAnchor = undefined;
  sizeBreakdown.hidden = true;
}

function showSizeBreakdown(anchor) {
  if (sizeAnchor !== anchor) hideSizeBreakdown();

  sizeAnchor = anchor;
  const { storageOriginal, storagePrepared, storageAvailable, storagePending } = anchor.dataset;
  const original = Number(storageOriginal);
  const prepared = Number(storagePrepared);
  const pending = storagePending === "true";
  const entries = [
    ["Original", storageSize(original)],
    ["Prepared", pending ? "Measuring…" : storageSize(prepared)],
    ["Total", storageTotal(original + prepared, pending)],
  ];
  if (storageAvailable !== undefined) entries.push(["Available space", storageSize(Number(storageAvailable))]);

  sizeBreakdown.replaceChildren(...entries.map(([label, amount]) => {
    const row = node("div");
    row.append(node("span", label), node("strong", amount));
    return row;
  }));

  sizeBreakdown.hidden = false;
  anchor.setAttribute("aria-describedby", sizeBreakdown.id);

  const rect = anchor.getBoundingClientRect();
  const width = sizeBreakdown.offsetWidth;
  const height = sizeBreakdown.offsetHeight;
  const below = rect.bottom + 5;
  sizeBreakdown.style.left = Math.max(6, Math.min(rect.left, document.documentElement.clientWidth - width - 6)) + "px";
  sizeBreakdown.style.top = (below + height <= innerHeight ? below : Math.max(6, rect.top - height - 5)) + "px";
}

function describeSize(anchor, original, prepared, pending, available) {
  anchor.dataset.storageOriginal = original;
  anchor.dataset.storagePrepared = prepared;
  anchor.dataset.storagePending = Boolean(pending);
  if (Number.isFinite(available)) anchor.dataset.storageAvailable = available;
  else delete anchor.dataset.storageAvailable;

  anchor.onpointerenter = () => showSizeBreakdown(anchor);
  anchor.onpointerleave = () => {
    if (sizeAnchor === anchor && document.activeElement !== anchor) hideSizeBreakdown();
  };
  anchor.onfocus = () => showSizeBreakdown(anchor);
  anchor.onblur = () => {
    if (sizeAnchor === anchor && !anchor.matches(":hover")) hideSizeBreakdown();
  };
  anchor.onkeydown = (event) => {
    if (event.key === "Escape" && sizeAnchor === anchor) hideSizeBreakdown();
  };

  if (sizeAnchor === anchor) showSizeBreakdown(anchor);
}

function sizeValue(entry, pending = entry.preparedSizePending) {
  const value = node("span", storageTotal(totalSize(entry), pending), "storage-value");
  value.tabIndex = 0;
  describeSize(value, entry.size, entry.preparedSize ?? 0, pending);
  return value;
}

function renderPrepareStats(target, prepare) {
  const running = prepare?.running ?? 0;
  const remaining = running + (prepare?.queued ?? 0);
  const estimate = prepareEstimate(prepare?.percent, prepare?.etaSeconds);
  const errors = [];
  if (prepare?.failed) errors.push(prepare.failed + " failed");
  if (prepare?.blocked) errors.push(prepare.blocked + " blocked");

  target.replaceChildren();
  if (remaining || prepare?.percent !== 100) {
    target.append(node("span", running + " running · " + remaining + " left"));
  }
  if (estimate || remaining) {
    const pending = remaining && !Number.isFinite(prepare?.etaSeconds) ? "Estimating ETA" : "";
    target.append(node("span", [estimate, pending].filter(Boolean).join(" · ")));
  }
  if (errors.length) target.append(node("span", errors.join(" · ")));
}

window.addEventListener("scroll", hideSizeBreakdown, true);
window.addEventListener("resize", hideSizeBreakdown);

function date(value, includeTime = true) {
  const timestamp = new Date(value);
  if (Number.isNaN(timestamp.getTime())) return "Unknown date";
  return timestamp.toLocaleString(undefined, { dateStyle: "medium", timeStyle: includeTime ? "short" : undefined });
}

function torrentStatus(torrent) {
  if (torrent.completed) return "Completed";
  if (torrent.paused) return "Paused";
  if (torrent.downloadPaused) return "Paused globally";
  return "In progress";
}

function percent(progress) {
  return Math.min(100, Math.max(0, progress?.percent ?? 0));
}

function progressPercent(progress) {
  return new Intl.NumberFormat(undefined, { maximumFractionDigits: 1 }).format(percent(progress)) + "%";
}

function eta(progress) {
  if (progress?.etaSeconds == null) return "—";

  const seconds = Math.ceil(progress.etaSeconds);
  if (seconds < 60) return seconds + " s";

  const minutes = Math.floor(seconds / 60);
  if (minutes < 60) {
    const remainder = seconds % 60;
    return minutes + " min" + (remainder ? " " + remainder + " s" : "");
  }

  const hours = Math.floor(minutes / 60);
  const remaining = minutes % 60;
  return remaining ? hours + " h " + remaining + " min" : hours + " h";
}

function progressText(progress) {
  return [progressPercent(progress), bytes(progress?.bytesPerSecond) + "/s", "ETA " + eta(progress)].join(" · ");
}

function progressMeter(progress, label) {
  const meter = node("progress", undefined, "download-meter");
  meter.max = 100;
  meter.value = percent(progress);
  meter.setAttribute("aria-label", label);
  return meter;
}

function appendProgress(container, progress, label, completed) {
  container.append(progressMeter(progress, label));
  container.append(node("span", completed ? progressPercent(progress) : progressText(progress), "progress-details"));
}

function autoRefresh(load) {
  let loading = false;
  let queued = false;

  async function refresh() {
    queued = true;
    if (loading) return;

    loading = true;
    try {
      while (queued) {
        queued = false;
        await load();
      }
    } finally {
      loading = false;
    }
  }

  window.setInterval(() => {
    if (!document.hidden) void refresh();
  }, 10000);

  return refresh;
}

function torrentURL(infoHash) {
  return "/torrents/" + encodeURIComponent(infoHash);
}

function apiURL(path) {
  return appURL("api" + path);
}

async function request(path, options) {
  const response = await fetch(apiURL(path), options);
  if (response.status === 401) goToLogin();
  if (!response.ok) {
    throw Object.assign(new Error("Request failed (HTTP " + response.status + ")."), { status: response.status });
  }
  return response;
}

function updateBoolean(path, payload) {
  return request(path, {
    method: "PUT",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(payload),
  });
}

const textOrder = new Intl.Collator(undefined, { numeric: true, sensitivity: "base" });

function setupTableSort(table, columns, defaultKey, defaultDirection, render) {
  let key = defaultKey;
  let direction = defaultDirection;
  const buttons = [...table.querySelectorAll("button[data-sort]")];

  function updateHeadings() {
    for (const button of buttons) {
      const header = button.closest("th");
      if (button.dataset.sort === key) header.setAttribute("aria-sort", direction === 1 ? "ascending" : "descending");
      else header.removeAttribute("aria-sort");
    }
  }

  for (const button of buttons) {
    const indicator = node("span", undefined, "sort-icon");
    indicator.setAttribute("aria-hidden", "true");
    button.append(indicator);
    button.addEventListener("click", () => {
      const next = button.dataset.sort;
      direction = key === next ? -direction : 1;
      key = next;
      updateHeadings();
      render();
    });
  }

  updateHeadings();
  return (rows) => [...rows].sort((first, second) => {
    const a = columns[key](first);
    const b = columns[key](second);
    const comparison = typeof a === "number" ? a - b : textOrder.compare(a, b);
    return comparison * direction;
  });
}

function torrentRow(torrent) {
  const link = node("a", torrent.name || torrent.infoHash, "torrent-label");
  link.href = appURL(torrentURL(torrent.infoHash));
  link.id = "torrent-" + torrent.infoHash;

  const name = node("td");
  name.append(link);

  const state = node("td");
  const badge = node("span", torrentStatus(torrent), "badge");
  badge.classList.toggle("completed", torrent.completed);
  state.append(badge);
  if (!torrent.completed) {
    state.append(node("span", progressPercent(torrent.progress), "torrent-percent"));
  }

  const transfer = node("td", undefined, "wide-column");
  appendProgress(transfer, torrent.progress, link.textContent + " download progress", torrent.completed);

  const created = node("time", date(torrent.createdAt, false));
  created.dateTime = torrent.createdAt;
  const dateCell = node("td");
  dateCell.append(created);

  const row = node("tr");
  const size = node("td");
  size.append(sizeValue(torrent));
  row.append(name, state, size, transfer, dateCell);
  return row;
}

function startList() {
  const list = byId("torrents");
  const table = list.closest("table");
  const search = byId("torrent-search");
  const listStatus = byId("list-status");
  let torrents;
  let loadError = "";
  const sort = setupTableSort(table, {
    name: (torrent) => torrent.name || torrent.infoHash,
    status: torrentStatus,
    size: totalSize,
    progress: (torrent) => percent(torrent.progress),
    created: (torrent) => Date.parse(torrent.createdAt) || 0,
  }, "name", 1, render);

  function render() {
    if (sizeAnchor && byId("torrents").contains(sizeAnchor)) hideSizeBreakdown();
    if (!torrents) return;

    const term = search.value.trim().toLowerCase();
    const visible = torrents.filter((torrent) => (torrent.name || torrent.infoHash).toLowerCase().includes(term));
    const focused = list.contains(document.activeElement) ? document.activeElement.id : "";
    const rows = document.createDocumentFragment();

    for (const torrent of sort(visible)) rows.append(torrentRow(torrent));
    list.replaceChildren(rows);
    if (focused) byId(focused)?.focus({ preventScroll: true });

    table.hidden = visible.length === 0;
    const emptyMessage = torrents.length ? "No torrents match your search." : "No torrents yet. Add a magnet link to start.";
    status(listStatus, loadError || (visible.length ? "" : emptyMessage), Boolean(loadError));
  }

  search.addEventListener("input", render);

  return async () => {
    try {
      const response = await request("/torrents");
      torrents = (await response.json()) ?? [];
      loadError = "";
      render();
    } catch (error) {
      loadError = "Could not load torrents. " + error.message;
      status(listStatus, loadError, true);
    }
  };
}

function showStats(serviceStats) {
  const formatter = new Intl.NumberFormat();
  byId("stat-torrents").textContent = formatter.format(serviceStats.torrentsCount);
  byId("stat-files").textContent = formatter.format(serviceStats.filesCount);
  const storage = serviceStats.storage;
  byId("stat-size").textContent = storageTotal(storage.original + storage.prepared, storage.preparedPending);
  describeSize(byId("stat-storage"), storage.original, storage.prepared, storage.preparedPending, storage.available);
  renderPrepareStats(byId("stat-prepare"), serviceStats.preparation);
  byId("stat-downloading").textContent = formatter.format(serviceStats.downloadingCount);
  byId("stat-seeding").textContent = formatter.format(serviceStats.seedingCount);
  byId("stat-download-speed").textContent = bytes(serviceStats.downloadRate) + "/s";
  byId("stat-upload-speed").textContent = bytes(serviceStats.uploadRate) + "/s";
  status(byId("stat-started"), "Started " + date(serviceStats.startedAt));
  byId("stats").hidden = false;
  status(byId("stats-status"), "");
}

function startGlobalControls(onChange) {
  const feedback = byId("pause-all-status");
  const controls = [
    { button: byId("pause-all"), field: "downloadsPaused", path: "/downloads/pause", label: "downloads" },
    { button: byId("pause-all-seeding"), field: "uploadsPaused", path: "/uploads/pause", label: "seeding" },
  ];
  let settings;
  let changing = false;
  let revision = 0;

  function renderButtons() {
    for (const control of controls) {
      const paused = settings?.[control.field];
      control.button.disabled = changing || paused === undefined;
      control.button.textContent = (paused ? "Resume " : "Pause ") + control.label;
    }
  }

  for (const control of controls) {
    control.button.addEventListener("click", async () => {
      if (!settings || changing) return;
      revision += 1;
      changing = true;
      renderButtons();
      status(feedback, "");

      try {
        const paused = !settings[control.field];
        await updateBoolean(control.path, { paused });
        settings[control.field] = paused;
        onChange();
      } catch (error) {
        status(feedback, "Could not change " + control.label + ". " + error.message, true);
      } finally {
        changing = false;
        renderButtons();
      }
    });
  }

  return async () => {
    const currentRevision = revision;
    try {
      const response = await request("/stats");
      const { serviceStats } = await response.json();
      showStats(serviceStats);
      if (!changing && currentRevision === revision) {
        if (!settings) status(feedback, "");
        settings = serviceStats;
        renderButtons();
      }
    } catch (error) {
      status(byId("stats-status"), "Could not load stats. " + error.message, true);
      if (!settings) status(feedback, "Could not load transfer controls.", true);
    }
  };
}

function startMagnetForm(refresh) {
  const form = byId("magnet-form");
  const input = byId("magnet");
  const addButton = byId("add");
  const addStatus = byId("add-status");

  function updateButton(pending) {
    input.disabled = pending;
    addButton.disabled = pending || !input.value.trim();
    addButton.textContent = pending ? "Adding…" : "Add torrent";
  }

  form.addEventListener("submit", async (event) => {
    event.preventDefault();
    const magnet = input.value.trim();
    if (!magnet || input.disabled) return;

    updateButton(true);
    status(addStatus, "");

    try {
      const response = await request("/torrents/download", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ magnet }),
      });
      const torrent = await response.json();
      status(addStatus, "Added " + (torrent.name || "torrent") + ".");
      input.value = "";
      refresh();
    } catch (error) {
      status(addStatus, "Could not add the torrent. " + error.message, true);
    } finally {
      updateButton(false);
    }
  });

  input.addEventListener("input", () => updateButton(false));
  updateButton(false);
}

function startHome() {
  const loadTorrents = startList();
  const loadStats = startGlobalControls(() => void refresh());
  const refresh = autoRefresh(() => Promise.all([loadTorrents(), loadStats()]));

  startMagnetForm(refresh);
  void refresh();
}

function addFact(facts, label, value, className) {
  const item = node("div", undefined, className);
  const description = node("dd");
  description.append(value);
  item.append(node("dt", label), description);
  facts.append(item);
}

function renderFacts(torrent) {
  if (sizeAnchor && byId("detail-content").contains(sizeAnchor)) hideSizeBreakdown();
  const facts = byId("torrent-info");
  const badge = byId("torrent-summary-status");
  badge.textContent = torrentStatus(torrent);
  badge.classList.toggle("completed", torrent.completed);

  const progress = byId("torrent-progress");
  progress.replaceChildren();
  appendProgress(progress, torrent.progress, "Torrent download progress", torrent.completed);

  facts.replaceChildren();
  addFact(facts, "Size", sizeValue(torrent));
  const preparation = node("div", undefined, "prepare-stats");
  renderPrepareStats(preparation, torrent.preparation);
  addFact(facts, "Preparing", preparation);
  addFact(facts, "Seeding", torrent.seedingPaused ? "Paused" : torrent.uploadPaused ? "Paused globally" : "Enabled");
  addFact(facts, "Added", date(torrent.createdAt));
  addFact(facts, "Info hash", torrent.infoHash, "info-hash");
  if (!torrent.meta) return;

  addFact(facts, "Pieces", String(torrent.meta.pieces));
  addFact(facts, "Piece length", bytes(torrent.meta.piecesLength));

  const magnet = torrent.meta.magnet;
  if (typeof magnet === "string" && /^magnet:\?/i.test(magnet)) {
    const magnetLink = node("a", "Open magnet link");
    magnetLink.href = magnet;
    addFact(facts, "Magnet", magnetLink);
  }
}

function fileStatus(file, torrent) {
  if (file.completed) return "Completed";
  if (torrent.downloadPaused) return "Paused";
  return file.queued ? "Waiting for priority files" : "In progress";
}

function fileWatchBadge(history) {
  const started = Boolean(history);
  const completed = Boolean(history?.completed);
  if (!started || completed) {
    const badge = node("span", completed ? "Watched" : "Unwatched", "badge watch-badge");
    badge.dataset.watchState = completed ? "complete" : "unwatched";
    return badge;
  }

  const watched = Math.min(99, Math.round(100 * history.position / history.duration));
  const progress = node("span", undefined, "watch-badge viewing-progress");
  progress.dataset.watchState = "partial";
  progress.title = playbackTime(history.position) + " / " + playbackTime(history.duration);
  const bar = node("span");
  bar.style.width = watched + "%";
  const track = node("span", undefined, "viewing-track");
  track.append(bar);
  progress.append(node("strong", watched + "%"), " · ", playbackTime(history.position), track);
  return progress;
}

function fileRow(file, torrent, setPriority) {
  const row = node("tr");
  const name = node("td");
  name.append(node("span", file.name, "file-name"));
  const folder = file.path?.slice(0, file.path.lastIndexOf("/"));
  if (file.path?.includes("/")) name.append(node("div", folder, "file-info"));
  if (file.mimetype) name.append(node("div", file.mimetype, "file-info"));

  const video = file.mimetype?.startsWith("video/");
  const history = torrent.watchProgress?.[file.pathHash];
  const viewing = node("td", undefined, "wide-column");
  viewing.append(video ? fileWatchBadge(history) : "—");
  if (video) {
    const mobileBadge = fileWatchBadge(history);
    mobileBadge.classList.add("narrow-viewing");
    name.append(mobileBadge);
  }

  const progress = node("td");
  if (!file.completed) {
    progress.append(node("div", fileStatus(file, torrent), "file-info"));
  } else if (file.preparation) {
    const labels = {
      queued: "Queued for preparation",
      preparing: "Preparing",
      failed: "Preparation failed",
    };
    const label = labels[file.preparation];
    if (label) {
      const estimate = prepareEstimate(file.preparePercent, file.prepareETASeconds);
      progress.append(node("div", estimate ? label + " · " + estimate : label, "file-info"));
    }
  }
  if (file.completed) {
    const done = node("span", "✓", "download-complete");
    done.setAttribute("role", "img");
    done.setAttribute("aria-label", "Downloaded");
    done.title = "Downloaded";
    progress.append(done);
  } else {
    appendProgress(progress, file.progress, file.name + " download progress", false);
  }

  const size = node("td");
  size.append(sizeValue(file, torrent.preparedSizePending));
  const actionsCell = node("td");
  row.append(name, size, viewing, progress, actionsCell);

  if (!/^[A-Za-z0-9_-]+={0,2}$/.test(file.pathHash ?? "")) return row;

  const path = torrentURL(torrent.infoHash) + "/files/" + file.pathHash;
  const actions = node("div", undefined, "file-actions");
  if (!file.completed && !torrent.completed) {
    const priority = node("button", file.priority ? "Remove priority" : "Prioritize", "button secondary");
    priority.type = "button";
    priority.dataset.priority = "";
    priority.id = "priority-" + file.pathHash;
    priority.setAttribute("aria-pressed", String(file.priority));
    priority.setAttribute("aria-label", priority.textContent + ": " + file.name);
    priority.addEventListener("click", () => void setPriority(path, !file.priority));
    actions.append(priority);
  }

  if (file.completed) {
    const url = apiURL(path);
    const download = node("a", "Download", "button secondary");
    download.href = url;
    download.download = file.name;
    download.id = "download-" + file.pathHash;

    if (video) {
      const resume = history && !history.completed;
      const play = node("a", resume ? "Resume" : "Watch", resume ? "button primary" : "button secondary");
      play.href = appURL(torrentURL(torrent.infoHash) + "/watch/" + file.pathHash);
      play.target = "_blank";
      play.rel = "noopener";
      play.id = "watch-" + file.pathHash;
      actions.append(play);
    }
    actions.append(download);
  }
  actionsCell.append(actions);
  return row;
}

function renderDetail(torrent, files, fileCount, setPriority) {
  const name = torrent.name || torrent.infoHash;
  const list = byId("files");
  const focused = list.contains(document.activeElement) ? document.activeElement.id : "";

  document.title = name + " · Torrentor";
  byId("torrent-name").textContent = name;
  byId("files-heading").textContent = "Files (" + fileCount + ")";
  byId("file-table-region").hidden = files.length === 0;
  const emptyFiles = fileCount ? "No files match your search." : "No files found.";
  status(byId("files-empty"), files.length ? "" : emptyFiles);
  byId("pause-torrent").textContent = torrent.paused ? "Resume download" : "Pause download";
  byId("pause-torrent-seeding").textContent = torrent.seedingPaused ? "Resume seeding" : "Pause seeding";

  const download = byId("download-torrent");
  if (torrent.completed) {
    download.href = apiURL(torrentURL(torrent.infoHash) + "/archive");
    download.removeAttribute("aria-disabled");
    download.removeAttribute("title");
  } else {
    download.removeAttribute("href");
    download.setAttribute("aria-disabled", "true");
    download.title = "Available when the torrent finishes downloading";
  }
  renderFacts(torrent);

  const rows = document.createDocumentFragment();
  for (const file of files) rows.append(fileRow(file, torrent, setPriority));
  list.replaceChildren(rows);
  if (focused) byId(focused)?.focus({ preventScroll: true });

  byId("detail-content").hidden = false;
  byId("detail-actions").hidden = false;
  status(byId("detail-status"), "");
}

function startDeleteConfirmation(getTorrent, remove) {
  const dialog = byId("delete-dialog");
  const confirmation = byId("delete-confirmation");
  const confirmButton = byId("confirm-delete");
  confirmation.addEventListener("input", () => { confirmButton.disabled = confirmation.value !== "DELETE"; });
  byId("cancel-delete").addEventListener("click", () => dialog.close("cancel"));

  byId("delete-torrent").addEventListener("click", () => {
    const torrent = getTorrent();
    if (!torrent) return;

    dialog.returnValue = "";
    confirmation.value = "";
    confirmButton.disabled = true;
    byId("delete-name").textContent = torrent.name || torrent.infoHash;
    dialog.showModal();
  });

  dialog.addEventListener("close", () => {
    if (dialog.returnValue === "delete" && confirmation.value === "DELETE") void remove();
  });
}

function startDetail(encodedHash) {
  const detailStatus = byId("detail-status");
  const actionStatus = byId("torrent-action-status");
  const pause = byId("pause-torrent");
  const pauseSeeding = byId("pause-torrent-seeding");
  const deleteButton = byId("delete-torrent");
  const prepareOptions = [...document.querySelectorAll("[data-prepare-option]")];
  const search = byId("file-search");
  let torrent;
  let busy = false;
  let revision = 0;
  const sort = setupTableSort(byId("files").closest("table"), {
    name: (file) => file.name || file.path,
    size: totalSize,
    viewing: (file) => {
      if (!file.mimetype?.startsWith("video/")) return 0;
      const history = torrent.watchProgress?.[file.pathHash];
      return history?.completed ? 3 : history ? 2 : 1;
    },
    progress: (file) => percent(file.progress),
  }, "name", 1, render);

  function render() {
    if (!torrent) return;
    const files = Object.values(torrent.filePathMap ?? {});
    const term = search.value.trim().toLowerCase();
    const matching = files.filter((file) => (file.path || file.name).toLowerCase().includes(term));
    renderDetail(torrent, sort(matching), files.length, setPriority);
    disableActions(busy);
  }

  function disableActions(disabled) {
    pause.disabled = disabled;
    pauseSeeding.disabled = disabled;
    deleteButton.disabled = disabled;
    const prepare = torrent?.prepare ?? {};
    const needsOriginal = Boolean(prepare.reduced || prepare.saver || prepare.mono);
    for (const input of prepareOptions) {
      const required = input.dataset.prepareOption === "original" && needsOriginal;
      if (!disabled) input.checked = required || Boolean(prepare[input.dataset.prepareOption]);
      input.disabled = disabled || required;
    }
    for (const button of byId("files").querySelectorAll("[data-priority]")) button.disabled = disabled;
  }

  async function load() {
    const currentRevision = revision;
    try {
      const response = await request(torrentURL(decodeURIComponent(encodedHash)));
      const next = await response.json();
      if (currentRevision !== revision) return;

      torrent = next;
      render();
    } catch (error) {
      if (currentRevision !== revision) return;
      if (error.status === 404) {
        torrent = undefined;
        byId("detail-content").hidden = true;
        byId("detail-actions").hidden = true;
      }
      status(detailStatus, "Could not load torrent details. " + error.message, true);
    }
  }

  async function change(action, failure, deleting = false) {
    if (!torrent || busy) return;

    busy = true;
    revision += 1;
    disableActions(true);
    status(actionStatus, "");

    try {
      await action();
      if (deleting) {
        location.replace(appURL());
        return;
      }
      await load();
    } catch (error) {
      status(actionStatus, failure + " " + error.message, true);
    } finally {
      busy = false;
      disableActions(false);
    }
  }

  function setPriority(path, priority) {
    return change(() => updateBoolean(path + "/priority", { priority }), "Could not change file priority.");
  }

  for (const input of prepareOptions) {
    input.addEventListener("change", () => {
      if (!torrent) return;
      const options = { ...torrent.prepare, [input.dataset.prepareOption]: input.checked };
      void change(() => updateBoolean(torrentURL(torrent.infoHash) + "/prepare", options),
        "Could not update Prepare settings.");
    });
  }

  search.addEventListener("input", render);
  pause.addEventListener("click", () => void change(
    () => updateBoolean(torrentURL(torrent.infoHash) + "/pause", { paused: !torrent.paused }),
    "Could not change the download pause.",
  ));
  pauseSeeding.addEventListener("click", () => void change(
    () => updateBoolean(torrentURL(torrent.infoHash) + "/upload/pause", { paused: !torrent.seedingPaused }),
    "Could not change the seeding pause.",
  ));
  startDeleteConfirmation(() => torrent, () => change(
    () => request(torrentURL(torrent.infoHash), { method: "DELETE" }), "Could not delete the torrent.", true,
  ));

  const refresh = autoRefresh(async () => { if (!busy) await load(); });
  void refresh();
}

function historyRow(entry) {
  const row = node("tr");
  const title = node("td");
  if (entry.available) {
    const link = node("a", entry.title, "torrent-label");
    link.href = appURL(torrentURL(entry.torrentHash) + "/watch/" + entry.pathHash);
    link.target = "_blank";
    link.rel = "noopener";
    title.append(link);
    if (entry.hasEpisodes) {
      const episodes = node("a", "View episodes →", "episode-link");
      episodes.href = appURL(torrentURL(entry.torrentHash));
      title.append(episodes);
    }
  } else {
    title.append(node("span", entry.title, "file-name"), node("div", "File unavailable", "file-info"));
  }

  const state = node("td");
  state.append(fileWatchBadge(entry));
  if (entry.completed && entry.position + 1 < entry.duration) {
    state.append(node("div", playbackTime(entry.position) + " / " + playbackTime(entry.duration), "progress-details"));
  }

  row.append(title, state, node("td", date(entry.updatedAt)));
  return row;
}

async function startHistory() {
  const list = byId("history-entries");
  const table = list.closest("table");
  const feedback = byId("history-status");
  const filters = byId("history-filter");
  const all = byId("history-all");
  const unfinished = byId("history-unfinished");
  let inProgress = false;
  let entries = [];

  const sort = setupTableSort(table, {
    name: (entry) => entry.title,
    status: (entry) => Number(entry.completed),
    date: (entry) => entry.updatedAt,
  }, "date", -1, render);

  function render() {
    const visible = inProgress ? entries.filter((entry) => !entry.completed) : entries;
    all.setAttribute("aria-pressed", String(!inProgress));
    unfinished.setAttribute("aria-pressed", String(inProgress));
    list.replaceChildren(...sort(visible).map(historyRow));
    table.hidden = visible.length === 0;
    status(feedback, visible.length ? "" : inProgress ? "No videos in progress." : "No videos watched yet.");
  }

  all.addEventListener("click", () => { inProgress = false; render(); });
  unfinished.addEventListener("click", () => { inProgress = true; render(); });

  try {
    const response = await request("/watch-history");
    entries = await response.json();
    all.textContent = "All · " + entries.length;
    unfinished.textContent = "In progress · " + entries.filter((entry) => !entry.completed).length;
    filters.hidden = !entries.length;
    render();
  } catch (error) {
    status(feedback, "Could not load watch history. " + error.message, true);
  }
}

const [page, infoHash] = currentRoute().split("/").filter(Boolean);
if (page === "history") {
  byId("history").hidden = false;
  byId("history-link").setAttribute("aria-current", "page");
  document.title = "Watch history · Torrentor";
  void startHistory();
} else if (infoHash) {
  byId("detail").hidden = false;
  startDetail(infoHash);
} else {
  byId("home").hidden = false;
  byId("library-link").setAttribute("aria-current", "page");
  startHome();
}
