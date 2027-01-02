(function () {
  "use strict";

  var stack;
  var recent = [];
  var limit = 180;

  function log(event, details, level) {
    var output = window.console;
    if (!output) return;
    var write = output[level || "info"] || output.log;
    if (write) write.call(output, "[Torrentor] " + new Date().toISOString() + " " + event, details || {});
  }

  function operation(method, path) {
    if (!path) return "";
    var url = document.createElement("a");
    url.href = path;
    if (url.protocol !== "http:" && url.protocol !== "https:") return "";
    var route = url.pathname.replace(/(\/(?:torrents|files|watch|rooms|subtitles)\/)[^/]+/g, function (part, prefix) {
      return part === "/torrents/download" ? part : prefix + ":id";
    });
    return method + " " + route;
  }

  function preview(value) {
    if (typeof ArrayBuffer !== "undefined" && value instanceof ArrayBuffer && typeof TextDecoder !== "undefined") {
      value = new TextDecoder().decode(new Uint8Array(value, 0, Math.min(2048, value.byteLength)));
    }
    if (typeof value !== "string") return "";
    var text = value.slice(0, 2048).trim();
    if (/^[{\[]/.test(text)) {
      try {
        var problem = JSON.parse(text);
        text = problem.error || problem.detail || problem.message;
        if (typeof text !== "string") return "";
      } catch (error) {
        var first = /^\{\s*"(?:error|message|detail)"\s*:\s*"([^"\\]{180,})/.exec(text);
        if (!first) return "";
        text = first[1];
      }
    }
    text = text.replace(/<(script|style)\b[^>]*>[\s\S]*?(?:<\/\1>|$)/gi, " ");
    text = text.replace(/<[^>]*>/g, " ").replace(/\s+/g, " ").trim();
    if (/(password|passphrase|authorization|cookie|secret|token|invitation|invite|bearer|session|api[-_ ]?key)\s*["':= ]/i.test(text)) {
      return "";
    }
    text = text.replace(/(?:https?:\/\/|magnet:|[?&#](?:invite|token)=)\S+|[\w=-]{24,}/gi, "[redacted]");
    return text.length > limit ? text.slice(0, limit - 1) + "…" : text;
  }

  function make(tag, name, label) {
    var item = document.createElement(tag);
    item.className = name;
    if (label) item.textContent = label;
    return item;
  }

  function mount() {
    var parent = document.querySelector("dialog[open]") || document.fullscreenElement || document.body;
    if (!stack) stack = make("div", "notice-stack");
    if (parent && stack.parentNode !== parent) parent.appendChild(stack);
    if (stack.showPopover && stack.childElementCount && !stack.matches(":popover-open")) {
      stack.setAttribute("popover", "manual");
      stack.showPopover();
    }
  }

  function dismiss(item) {
    clearTimeout(item.timer);
    if (item.parentNode) item.parentNode.removeChild(item);
    if (stack && !stack.firstChild && stack.parentNode) stack.parentNode.removeChild(stack);
  }

  function show(title, status, endpoint, detail) {
    var signature = title + "|" + status + "|" + endpoint + "|" + detail;
    var now = Date.now();
    recent = recent.filter(function (entry) { return entry.until > now; });
    if (recent.some(function (entry) { return entry.signature === signature; })) return;
    recent.push({ signature: signature, until: now + 12000 });
    if (recent.length > 24) recent.shift();

    mount();
    if (stack.childElementCount >= 3) dismiss(stack.firstChild);
    var item = make("div", "error-notice");
    item.setAttribute("role", "alert");
    var close = make("button", "notice-close", "×");
    close.type = "button";
    close.setAttribute("aria-label", "Dismiss error");
    close.onclick = function () {
      recent = recent.filter(function (entry) { return entry.signature !== signature; });
      dismiss(item);
    };
    item.appendChild(close);
    if (status) item.appendChild(make("span", "notice-code", "HTTP " + status));
    if (endpoint) {
      var request = make("span", "notice-operation");
      endpoint.split("/").forEach(function (part, index) {
        if (index > 1) request.appendChild(document.createElement("wbr"));
        request.appendChild(document.createTextNode((index ? "/" : "") + part));
      });
      item.appendChild(request);
    }
    item.appendChild(make("strong", "notice-title", title));
    if (detail && detail !== title) item.appendChild(make("div", "notice-detail", detail));

    function schedule() {
      clearTimeout(item.timer);
      item.timer = setTimeout(function () { dismiss(item); }, 10000);
    }

    item.onmouseenter = close.onfocus = function () { clearTimeout(item.timer); };
    item.onmouseleave = close.onblur = schedule;
    stack.appendChild(item);
    mount();
    schedule();
  }

  function report(title, error) {
    if (error && (error.handled || error.name === "AbortError")) return;
    var status = error && Number(error.status) || 0;
    var endpoint = error && typeof error.operation === "string" ? error.operation : "";
    var detail = preview(error && error.detail);
    var message = title || "Something went wrong.";
    log(message, { status: status || undefined, operation: endpoint, response: detail, type: error && error.name }, "error");
    show(message, status || "", endpoint, detail);
  }

  function observeVideo(video) {
    function record(event) {
      var buffered = 0;
      for (var i = 0; i < video.buffered.length; i++) {
        if (video.buffered.start(i) <= video.currentTime && video.currentTime <= video.buffered.end(i)) {
          buffered = video.buffered.end(i) - video.currentTime;
        }
      }
      log("video." + event.type, {
        position: Math.round(video.currentTime * 10) / 10, bufferSeconds: Math.round(buffered * 10) / 10,
        readyState: video.readyState, errorCode: video.error && video.error.code
      }, /waiting|stalled|error/.test(event.type) ? "warn" : "info");
    }
    ["loadstart", "loadedmetadata", "playing", "pause", "seeking", "seeked", "waiting", "stalled", "ended", "error"]
      .forEach(function (name) { video.addEventListener(name, record); });
  }

  window.Torrentor = { log: log, report: report, preview: preview, operation: operation };
  window.addEventListener("error", function (event) {
    if (event.error || event.message) report("Unexpected application error.", { name: event.error && event.error.name });
    if (event.target && event.target.tagName === "SCRIPT") report("Could not load an application script.");
  }, true);
  window.addEventListener("unhandledrejection", function (event) {
    report("An operation failed.", event.reason);
  });
  window.addEventListener("offline", function () { report("Network connection lost."); });
  window.addEventListener("online", function () { log("network.online"); });
  document.addEventListener("fullscreenchange", function () { if (stack && stack.firstChild) mount(); });
  document.addEventListener("close", function () { if (stack && stack.firstChild) mount(); }, true);
  document.addEventListener("DOMContentLoaded", function () {
    var video = document.querySelector("video");
    if (video) observeVideo(video);
    var login = document.getElementById("login-status");
    if (login) {
      try {
        var previous = window.sessionStorage.getItem("login-required");
        if (previous) {
          window.sessionStorage.removeItem("login-required");
          report("Sign in to continue.", { status: 401, operation: previous === "1" ? "" : previous });
        }
      } catch (error) {
        log("storage.unavailable", {}, "debug");
      }
    }
    if (login && !login.hidden && login.textContent) {
      report(login.textContent, { operation: operation("POST", document.getElementById("login-form").action) });
      login.hidden = true;
    }
    log("page.ready", { video: !!video, tv: document.documentElement.classList.contains("tv") });
  });
}());
