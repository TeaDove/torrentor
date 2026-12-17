import { appURL, currentRoute, goToLogin } from "./paths.js";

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

  const created = node("time", date(torrent.createdAt, false));
  created.dateTime = torrent.createdAt;
  const dateCell = node("td");
  dateCell.append(created);

  const row = node("tr");
  row.append(name, state, node("td", bytes(torrent.size)), dateCell);
  return row;
}

function startList() {
  const list = byId("torrents");
  const table = list.closest("table");
  const search = byId("torrent-search");
  const listStatus = byId("list-status");
  let torrents;
  let loadError = "";

  function render() {
    if (!torrents) return;

    const term = search.value.trim().toLowerCase();
    const visible = torrents.filter((torrent) => (torrent.name || torrent.infoHash).toLowerCase().includes(term));
    const focused = list.contains(document.activeElement) ? document.activeElement.id : "";
    const rows = document.createDocumentFragment();

    for (const torrent of visible) rows.append(torrentRow(torrent));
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
  byId("stat-size").textContent = serviceStats.totalSize;
  status(byId("stat-started"), "Started " + date(serviceStats.startedAt));
  byId("stats").hidden = false;
  status(byId("stats-status"), "");
}

function startGlobalControls(onChange) {
  const pause = byId("pause-all");
  const feedback = byId("pause-all-status");
  let paused;
  let changing = false;
  let revision = 0;

  function renderButton() {
    pause.disabled = changing || paused === undefined;
    pause.textContent = paused ? "Resume all" : "Pause all";
  }

  pause.addEventListener("click", async () => {
    revision += 1;
    changing = true;
    renderButton();
    status(feedback, "");

    try {
      await updateBoolean("/downloads/pause", { paused: !paused });
      paused = !paused;
      onChange();
    } catch (error) {
      status(feedback, "Could not change the download pause. " + error.message, true);
    } finally {
      changing = false;
      renderButton();
    }
  });

  return async () => {
    const currentRevision = revision;
    try {
      const response = await request("/stats");
      const { serviceStats } = await response.json();
      showStats(serviceStats);
      if (!changing && currentRevision === revision) {
        if (paused === undefined) status(feedback, "");
        paused = serviceStats.downloadsPaused;
        renderButton();
      }
    } catch (error) {
      status(byId("stats-status"), "Could not load stats. " + error.message, true);
      if (paused === undefined) status(feedback, "Could not load download controls.", true);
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
  const facts = byId("torrent-info");
  facts.replaceChildren();
  addFact(facts, "Status", torrentStatus(torrent));
  addFact(facts, "Size", bytes(torrent.size));
  const progress = node("div");
  progress.append(progressMeter(torrent.progress, "Torrent download progress"), node("p", progressText(torrent.progress),
    "progress-details"));
  addFact(facts, "Progress", progress, "info-hash");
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

function fileRow(file, torrent, watch, setPriority) {
  const row = node("div", undefined, "file-row");
  const label = node("div", undefined, "file-description");
  const facts = [bytes(file.size)];
  if (file.mimetype) facts.push(file.mimetype);
  if (!file.completed) {
    const waiting = file.queued ? "Waiting for priority files" : "In progress";
    facts.push(torrent.downloadPaused ? "Paused" : waiting);
  }
  label.append(node("span", file.name, "file-name"), node("p", facts.join(" · "), "file-info"));
  label.append(progressMeter(file.progress, file.name + " download progress"));
  label.append(node("p", progressText(file.progress), "progress-details"));
  row.append(label);

  if (!/^[A-Za-z0-9_-]+={0,2}$/.test(file.pathHash ?? "")) return row;

  const path = torrentURL(torrent.infoHash) + "/files/" + file.pathHash;
  const actions = node("div", undefined, "file-actions");
  const priority = node("button", file.priority ? "Remove priority" : "Prioritize", "button secondary");
  priority.type = "button";
  priority.dataset.priority = "";
  priority.id = "priority-" + file.pathHash;
  priority.setAttribute("aria-pressed", String(file.priority));
  priority.setAttribute("aria-label", priority.textContent + ": " + file.name);
  priority.addEventListener("click", () => void setPriority(path, !file.priority));
  actions.append(priority);

  if (file.completed) {
    const url = apiURL(path);
    const download = node("a", "Download", "button secondary");
    download.href = url;
    download.download = file.name;
    download.id = "download-" + file.pathHash;
    actions.append(download);

    if (file.mimetype?.startsWith("video/")) {
      const play = node("button", "Watch", "button primary");
      play.type = "button";
      play.id = "watch-" + file.pathHash;
      play.addEventListener("click", () => watch(file.name, url));
      actions.append(play);
    }
  }
  row.append(actions);
  return row;
}

function directory() {
  return { folders: new Map(), files: [] };
}

function fileTree(files) {
  const root = directory();
  for (const file of files) {
    const parts = file.path.split("/").filter(Boolean);
    const name = parts.pop() || file.name;
    let parent = root;

    for (const part of parts) {
      if (!parent.folders.has(part)) parent.folders.set(part, directory());
      parent = parent.folders.get(part);
    }
    parent.files.push({ ...file, name });
  }
  return root;
}

function renderFileTree(list, tree, controls, parent = "") {
  const folderNames = [...tree.folders.keys()].sort((first, second) => first.localeCompare(second));
  for (const name of folderNames) {
    const item = node("li");
    const folder = node("details");
    const children = node("ul");
    const path = parent + "/" + name;
    folder.dataset.path = path;
    folder.open = !controls.closedFolders.has(path);
    renderFileTree(children, tree.folders.get(name), controls, path);
    folder.append(node("summary", name, "folder-name"), children);
    item.append(folder);
    list.append(item);
  }

  for (const file of tree.files.sort((first, second) => first.name.localeCompare(second.name))) {
    const item = node("li");
    item.append(fileRow(file, controls.torrent, controls.watch, controls.setPriority));
    list.append(item);
  }
}

function videoPlayer() {
  const dialog = byId("player");
  const video = byId("video");
  const videoStatus = byId("video-status");
  const title = byId("video-title");

  video.addEventListener("loadedmetadata", () => {
    if (dialog.open) status(videoStatus, "");
  });
  video.addEventListener("error", () => {
    if (dialog.open) status(videoStatus, "Could not load the video.", true);
  });
  dialog.addEventListener("click", (event) => {
    if (event.target === dialog) dialog.close();
  });
  dialog.addEventListener("close", () => {
    video.pause();
    video.removeAttribute("src");
    video.load();
  });

  return (name, url) => {
    title.textContent = name;
    status(videoStatus, "Loading video…");
    dialog.showModal();
    video.src = url;
  };
}

function renderDetail(torrent, watch, setPriority) {
  const name = torrent.name || torrent.infoHash;
  const files = Object.values(torrent.filePathMap ?? {});
  const list = byId("files");
  const focused = list.contains(document.activeElement) ? document.activeElement : null;
  const activeFolder = focused?.closest("summary")?.parentElement.dataset.path;
  const closedFolders = new Set([...list.querySelectorAll("details:not([open])")].map((folder) => folder.dataset.path));

  document.title = name + " · Torrentor";
  byId("torrent-name").textContent = name;
  byId("files-heading").textContent = "Files (" + files.length + ")";
  byId("files-empty").hidden = files.length > 0;
  byId("pause-torrent").textContent = torrent.paused ? "Resume torrent" : "Pause torrent";
  renderFacts(torrent);

  list.replaceChildren();
  renderFileTree(list, fileTree(files), { torrent, watch, setPriority, closedFolders });
  if (focused?.id) byId(focused.id)?.focus({ preventScroll: true });
  if (activeFolder) {
    const folder = [...list.querySelectorAll("details")].find((item) => item.dataset.path === activeFolder);
    folder?.querySelector("summary")?.focus({ preventScroll: true });
  }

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
  const deleteButton = byId("delete-torrent");
  const watch = videoPlayer();
  let torrent;
  let busy = false;
  let revision = 0;

  function disableActions(disabled) {
    pause.disabled = disabled;
    deleteButton.disabled = disabled;
    for (const button of byId("files").querySelectorAll("[data-priority]")) button.disabled = disabled;
  }

  async function load() {
    const currentRevision = revision;
    try {
      const response = await request(torrentURL(decodeURIComponent(encodedHash)));
      const next = await response.json();
      if (currentRevision !== revision) return;

      torrent = next;
      renderDetail(torrent, watch, setPriority);
      disableActions(busy);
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

  pause.addEventListener("click", () => void change(
    () => updateBoolean(torrentURL(torrent.infoHash) + "/pause", { paused: !torrent.paused }),
    "Could not change the torrent pause.",
  ));
  startDeleteConfirmation(() => torrent, () => change(
    () => request(torrentURL(torrent.infoHash), { method: "DELETE" }), "Could not delete the torrent.", true,
  ));

  const refresh = autoRefresh(async () => { if (!busy) await load(); });
  void refresh();
}

const infoHash = currentRoute().split("/").filter(Boolean)[1];
if (infoHash) {
  byId("detail").hidden = false;
  startDetail(infoHash);
} else {
  byId("home").hidden = false;
  startHome();
}
