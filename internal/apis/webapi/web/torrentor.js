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

function progress(completed) {
  return completed ? "Completed" : "In progress";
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
  if (!response.ok) throw new Error("Request failed (HTTP " + response.status + ").");
  return response;
}

function confirmDeletion(torrent, onConfirm) {
  const dialog = byId("delete-dialog");
  dialog.returnValue = "";
  byId("delete-name").textContent = torrent.name || torrent.infoHash;
  dialog.addEventListener("close", () => {
    if (dialog.returnValue === "delete") void onConfirm(torrent);
  }, { once: true });
  dialog.showModal();
}

function torrentRow(torrent, pending, remove) {
  const name = torrent.name || torrent.infoHash;
  const link = node("a", name, "torrent-label");
  link.href = appURL(torrentURL(torrent.infoHash));

  const facts = [bytes(torrent.size), "Added " + date(torrent.createdAt, false)];
  const description = node("div", undefined, "torrent-description");
  description.append(link, node("p", facts.join(" · "), "torrent-summary"));

  const badge = node("span", progress(torrent.completed), "badge");
  badge.classList.toggle("completed", torrent.completed);
  const action = node("button", pending ? "Deleting…" : "Delete", "button danger");
  action.type = "button";
  action.disabled = pending;
  action.setAttribute("aria-label", (pending ? "Deleting " : "Delete ") + name);
  action.addEventListener("click", () => confirmDeletion(torrent, remove));

  const actions = node("div", undefined, "torrent-actions");
  actions.append(badge, action);

  const row = node("li", undefined, "torrent-row");
  row.append(description, actions);
  return row;
}

function matchesTorrent(torrent, term, filter) {
  const matchesName = (torrent.name || torrent.infoHash).toLowerCase().includes(term);
  const matchesStatus = filter === "all" || (filter === "complete") === Boolean(torrent.completed);
  return matchesName && matchesStatus;
}

function startList(onChange) {
  const list = byId("torrents");
  const search = byId("torrent-search");
  const filter = byId("torrent-filter");
  const refresh = byId("refresh");
  const listStatus = byId("list-status");
  const deleteStatus = byId("delete-status");
  const removing = new Set();
  let torrents;
  let loadError = "";
  let revision = 0;

  function render() {
    if (!torrents) return;

    const term = search.value.trim().toLowerCase();
    const visible = torrents.filter((torrent) => matchesTorrent(torrent, term, filter.value));
    const rows = document.createDocumentFragment();
    for (const torrent of visible) rows.append(torrentRow(torrent, removing.has(torrent.infoHash), remove));
    list.replaceChildren(rows);

    if (loadError) {
      status(listStatus, loadError, true);
      return;
    }

    let message = "";
    if (!visible.length) {
      message = torrents.length ? "No torrents match your filters." : "No torrents yet.";
    }
    status(listStatus, message);
  }

  async function load() {
    const requestRevision = ++revision;
    refresh.disabled = true;

    try {
      const response = await request("/torrents");
      const next = (await response.json()) ?? [];
      if (requestRevision !== revision) return;
      torrents = next;
      loadError = "";
      render();
    } catch (error) {
      if (requestRevision === revision) {
        loadError = "Could not load torrents. " + error.message;
        status(listStatus, loadError, true);
      }
    } finally {
      if (requestRevision === revision) refresh.disabled = false;
    }
  }

  async function remove(torrent) {
    const hash = torrent.infoHash;
    removing.add(hash);
    render();
    status(deleteStatus, "");

    try {
      await request(torrentURL(hash), { method: "DELETE" });
      torrents = torrents.filter((item) => item.infoHash !== hash);
      render();
      status(deleteStatus, "Deleted " + (torrent.name || hash) + ".");
      onChange();
      await load();
    } catch (error) {
      status(deleteStatus, "Could not delete the torrent. " + error.message, true);
    } finally {
      removing.delete(hash);
      render();
      if (document.activeElement === document.body) refresh.focus({ preventScroll: true });
    }
  }

  search.addEventListener("input", render);
  filter.addEventListener("change", render);
  return load;
}

function startStats() {
  const metrics = byId("stats");
  const statsStatus = byId("stats-status");
  const started = byId("stat-started");
  const formatter = new Intl.NumberFormat();
  let loading = false;

  async function load() {
    if (loading || byId("service-stats").hidden) return;
    loading = true;

    try {
      const response = await request("/stats");
      const { serviceStats } = await response.json();
      byId("stat-torrents").textContent = formatter.format(serviceStats.torrentsCount);
      byId("stat-files").textContent = formatter.format(serviceStats.filesCount);
      byId("stat-size").textContent = serviceStats.totalSize;
      status(started, "Started " + date(serviceStats.startedAt));
      metrics.hidden = false;
      status(statsStatus, "");
    } catch (error) {
      status(statsStatus, "Could not load stats. " + error.message, true);
    } finally {
      loading = false;
    }
  }

  window.setInterval(() => {
    if (!document.hidden) void load();
  }, 10000);

  return load;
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
  const loadStats = startStats();
  const loadTorrents = startList(() => void loadStats());

  function refresh() {
    void loadTorrents();
    void loadStats();
  }

  startMagnetForm(refresh);
  byId("refresh").addEventListener("click", refresh);
  refresh();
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
  addFact(facts, "Status", progress(torrent.completed));
  addFact(facts, "Size", bytes(torrent.size));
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

function fileRow(file, infoHash, watch) {
  const row = node("div", undefined, "file-row");
  const label = node("div", undefined, "file-description");
  const facts = [bytes(file.size)];
  if (file.mimetype) facts.push(file.mimetype);
  if (!file.completed) facts.push("In progress");
  label.append(node("span", file.name, "file-name"), node("p", facts.join(" · "), "file-info"));
  row.append(label);

  if (file.completed && /^[A-Za-z0-9_-]+={0,2}$/.test(file.pathHash ?? "")) {
    const url = apiURL(torrentURL(infoHash) + "/files/" + file.pathHash);
    const actions = node("div", undefined, "file-actions");
    const download = node("a", "Download", "button secondary");
    download.href = url;
    download.download = file.name;
    actions.append(download);

    if (file.mimetype?.startsWith("video/")) {
      const play = node("button", "Watch", "button primary");
      play.type = "button";
      play.addEventListener("click", () => watch(file.name, url));
      actions.append(play);
    }
    row.append(actions);
  }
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

function renderFileTree(list, tree, infoHash, watch) {
  const folderNames = [...tree.folders.keys()].sort((first, second) => first.localeCompare(second));
  for (const name of folderNames) {
    const item = node("li");
    const folder = node("details");
    const children = node("ul");
    folder.open = true;
    renderFileTree(children, tree.folders.get(name), infoHash, watch);
    folder.append(node("summary", name, "folder-name"), children);
    item.append(folder);
    list.append(item);
  }

  for (const file of tree.files.sort((first, second) => first.name.localeCompare(second.name))) {
    const item = node("li");
    item.append(fileRow(file, infoHash, watch));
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

function startDetail(encodedHash) {
  const detailStatus = byId("detail-status");
  const refresh = byId("refresh-detail");
  const watch = videoPlayer();

  async function load() {
    refresh.disabled = true;

    try {
      const infoHash = decodeURIComponent(encodedHash);
      const response = await request(torrentURL(infoHash));
      const torrent = await response.json();
      const files = Object.values(torrent.filePathMap ?? {});
      const name = torrent.name || torrent.infoHash;
      const list = byId("files");

      document.title = name + " · Torrentor";
      byId("torrent-name").textContent = name;
      byId("files-heading").textContent = "Files (" + files.length + ")";
      byId("files-empty").hidden = files.length > 0;
      renderFacts(torrent);
      list.replaceChildren();
      renderFileTree(list, fileTree(files), infoHash, watch);
      byId("detail-content").hidden = false;
      status(detailStatus, "");
    } catch (error) {
      status(detailStatus, "Could not load torrent details. " + error.message, true);
    } finally {
      refresh.disabled = false;
    }
  }

  refresh.addEventListener("click", load);
  void load();
}

const infoHash = currentRoute().split("/").filter(Boolean)[1];
if (infoHash) {
  byId("detail").hidden = false;
  startDetail(infoHash);
} else {
  byId("home").hidden = false;
  startHome();
}
