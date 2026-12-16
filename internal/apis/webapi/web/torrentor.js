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

function date(value) {
  const timestamp = new Date(value);
  return Number.isNaN(timestamp.getTime()) ? "Unknown date" : timestamp.toLocaleString();
}

function progress(completed) {
  return completed ? "Completed" : "In progress";
}

function torrentURL(infoHash) {
  return "/torrents/" + encodeURIComponent(infoHash);
}

async function request(path, options) {
  const response = await fetch("/api" + path, options);
  if (!response.ok) throw new Error("Request failed (HTTP " + response.status + ").");
  return response;
}

function startHome() {
  const form = document.getElementById("magnet-form");
  const input = document.getElementById("magnet");
  const addButton = document.getElementById("add");
  const refreshButton = document.getElementById("refresh");
  const list = document.getElementById("torrents");
  const addStatus = document.getElementById("add-status");
  const listStatus = document.getElementById("list-status");
  const deleteStatus = document.getElementById("delete-status");
  const stats = document.getElementById("stats");
  const removing = new Set();
  const deleteButtons = new Map();
  let refreshRevision = 0;

  async function removeTorrent(torrent) {
    const hash = torrent.infoHash;
    removing.add(hash);
    configureDeleteButton(hash);
    status(deleteStatus, "");

    try {
      await request(torrentURL(hash), { method: "DELETE" });
      deleteButtons.get(hash)?.closest("li").remove();
      if (!list.childElementCount) status(listStatus, "No torrents found.");
      await loadTorrents();
    } catch (error) {
      status(deleteStatus, "Could not delete the torrent. " + error.message, true);
    } finally {
      removing.delete(hash);
      configureDeleteButton(hash);
    }
  }

  function configureDeleteButton(hash) {
    const button = deleteButtons.get(hash);
    if (!button) return;

    button.disabled = removing.has(hash);
    button.textContent = button.disabled ? "Deleting…" : "Delete";
  }

  function torrentRow(torrent) {
    const name = torrent.name || torrent.infoHash;
    const link = node("a", name, "torrent-label");
    link.href = torrentURL(torrent.infoHash);

    const facts = [progress(torrent.completed), bytes(torrent.size), "Added " + date(torrent.createdAt)];
    if (torrent.meta) {
      facts.push(torrent.meta.pieces + " pieces", bytes(torrent.meta.piecesLength) + " per piece");
    }
    const label = node("div");
    label.append(link, node("p", facts.join(" · "), "torrent-summary"));

    const action = node("button", undefined, "delete");
    action.type = "button";
    action.setAttribute("aria-label", "Delete " + name);
    action.addEventListener("click", () => void removeTorrent(torrent));
    deleteButtons.set(torrent.infoHash, action);
    configureDeleteButton(torrent.infoHash);

    const row = node("li", undefined, "torrent-row");
    row.append(label, action);
    return row;
  }

  async function loadTorrents() {
    const revision = ++refreshRevision;
    refreshButton.disabled = true;

    try {
      const response = await request("/torrents");
      const torrents = (await response.json()) ?? [];
      if (revision !== refreshRevision) return;

      deleteButtons.clear();
      const items = document.createDocumentFragment();
      for (const torrent of torrents) items.append(torrentRow(torrent));
      list.replaceChildren(items);
      status(listStatus, torrents.length ? "" : "No torrents found.");
    } catch (error) {
      if (revision === refreshRevision) {
        status(listStatus, "Could not load torrents. " + error.message, true);
      }
    } finally {
      if (revision === refreshRevision) refreshButton.disabled = false;
    }
  }

  async function loadStats() {
    try {
      const response = await request("/stats");
      status(stats, JSON.stringify(await response.json(), null, 2));
    } catch (error) {
      status(stats, "Could not load stats. " + error.message, true);
    } finally {
      window.setTimeout(loadStats, 10000);
    }
  }

  function updateAddButton(pending) {
    input.disabled = pending;
    addButton.disabled = pending || !input.value.trim();
    addButton.textContent = pending ? "Adding…" : "Add";
  }

  async function addTorrent(event) {
    event.preventDefault();
    const magnet = input.value.trim();
    if (!magnet || input.disabled) return;

    updateAddButton(true);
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
      await loadTorrents();
    } catch (error) {
      status(addStatus, "Could not add the torrent. " + error.message, true);
    } finally {
      updateAddButton(false);
    }
  }

  input.addEventListener("input", () => updateAddButton(false));
  form.addEventListener("submit", addTorrent);
  refreshButton.addEventListener("click", loadTorrents);
  updateAddButton(false);
  void loadTorrents();
  void loadStats();
}

function addFact(facts, label, value) {
  const item = node("div");
  const description = node("dd");
  description.append(value);
  item.append(node("dt", label), description);
  facts.append(item);
}

function renderFacts(torrent) {
  const facts = document.getElementById("torrent-info");
  addFact(facts, "Status", progress(torrent.completed));
  addFact(facts, "Size", bytes(torrent.size));
  addFact(facts, "Added", date(torrent.createdAt));
  addFact(facts, "Info hash", torrent.infoHash);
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
  const label = node("div");
  const facts = [bytes(file.size)];
  if (file.mimetype) facts.push(file.mimetype);
  if (!file.completed) facts.push("In progress");
  label.append(node("span", file.name, "file-name"), node("p", facts.join(" · "), "file-info"));
  row.append(label);

  if (file.completed && /^[A-Za-z0-9_-]+={0,2}$/.test(file.pathHash ?? "")) {
    const url = "/api" + torrentURL(infoHash) + "/files/" + file.pathHash;
    const actions = node("div", undefined, "file-actions");
    const download = node("a", "Download", "download");
    download.href = url;
    download.download = file.name;
    actions.append(download);

    if (file.mimetype?.startsWith("video/")) {
      const play = node("button", "Watch");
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
    const children = node("ul");
    renderFileTree(children, tree.folders.get(name), infoHash, watch);
    item.append(node("span", name, "folder-name"), children);
    list.append(item);
  }

  for (const file of tree.files.sort((first, second) => first.name.localeCompare(second.name))) {
    const item = node("li");
    item.append(fileRow(file, infoHash, watch));
    list.append(item);
  }
}

function videoPlayer() {
  const dialog = document.getElementById("player");
  const video = document.getElementById("video");
  const videoStatus = document.getElementById("video-status");
  const title = document.getElementById("video-title");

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

async function startDetail(encodedHash) {
  const detailStatus = document.getElementById("detail-status");

  try {
    const infoHash = decodeURIComponent(encodedHash);
    const response = await request(torrentURL(infoHash));
    const torrent = await response.json();
    const files = Object.values(torrent.filePathMap ?? {});
    const name = torrent.name || torrent.infoHash;

    document.title = name + " · Torrentor";
    document.getElementById("torrent-name").textContent = name;
    document.getElementById("files-heading").textContent = "Files (" + files.length + ")";
    document.getElementById("files-empty").hidden = files.length > 0;
    renderFacts(torrent);
    renderFileTree(document.getElementById("files"), fileTree(files), infoHash, videoPlayer());
    document.getElementById("detail-content").hidden = false;
    status(detailStatus, "");
  } catch (error) {
    status(detailStatus, "Could not load torrent details. " + error.message, true);
  }
}

const infoHash = location.pathname.split("/").filter(Boolean)[1];
if (infoHash) {
  document.getElementById("detail").hidden = false;
  void startDetail(infoHash);
} else {
  document.getElementById("home").hidden = false;
  startHome();
}
