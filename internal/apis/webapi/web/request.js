import { goToLogin } from "./paths.js";

export function log(event, details, level) {
  globalThis.Torrentor?.log(event, details, level);
}

export function report(message, error) {
  globalThis.Torrentor.report(message, error);
}

function route(path) {
  return new URL(path, document.baseURI).pathname
    .replace(/(\/(?:torrents|files|watch|rooms|subtitles)\/)[^/]+/g, (part, prefix) =>
      part === "/torrents/download" ? part : prefix + ":id");
}

async function problemText(response) {
  const type = response.headers.get("content-type") || "";
  if (type && !/^(?:text\/|application\/(?:[\w.-]+\+)?json)/i.test(type)) return "";
  const reader = response.body?.getReader();
  if (!reader) return "";

  try {
    const decoder = new TextDecoder();
    let text = "";
    while (text.length < 2048) {
      const { done, value } = await reader.read();
      if (done) break;
      text += decoder.decode(value.subarray(0, 2048 - text.length), { stream: true });
    }
    return globalThis.Torrentor.preview(text + decoder.decode());
  } catch {
    return "";
  } finally {
    void reader.cancel().catch(() => {});
  }
}

export async function request(path, options, login = false) {
  const method = options?.method || "GET";
  const operation = method + " " + route(path);
  const started = performance.now();
  log("http.start", { operation }, "debug");
  let response;
  try {
    response = await fetch(path, options);
  } catch (error) {
    log("http.interrupted", { operation, type: error.name, ms: Math.round(performance.now() - started) }, "warn");
    if (error.name === "AbortError") throw error;
    throw Object.assign(new Error("Network request failed."), { detail: "Check your network connection." });
  }

  log("http.finish", { operation, status: response.status, ms: Math.round(performance.now() - started) },
    response.ok ? "info" : "warn");
  if (response.ok) return response;

  const detail = login && response.status === 401 ? "" : await problemText(response);
  const error = Object.assign(new Error("Request failed."), { status: response.status, detail });
  if (response.status === 401 && !login) {
    error.handled = true;
    try {
      sessionStorage.setItem("login-required", "1");
    } catch {
      log("storage.unavailable", {}, "debug");
    }
    goToLogin();
  }
  throw error;
}
