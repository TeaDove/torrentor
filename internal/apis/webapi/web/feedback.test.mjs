import assert from "node:assert/strict";
import { test } from "node:test";

const events = [];
globalThis.document = {
  baseURI: "https://" + crypto.randomUUID() + "/",
  addEventListener() {},
  createElement(tag) {
    assert.equal(tag, "a");
    return {
      set href(path) {
        const url = new URL(path, document.baseURI);
        this.pathname = url.pathname;
        this.protocol = url.protocol;
      },
    };
  },
};
globalThis.window = { addEventListener() {} };
await import("./feedback.js");
const { preview, operation } = window.Torrentor;
globalThis.Torrentor = { preview, operation, log: (...args) => events.push(args) };

const { request } = await import("./request.js");
const { prepareEstimate } = await import("./prepare.js");

test("error previews bound long responses and discard markup and sensitive fields", () => {
  const long = "Please retry. ".repeat(500);
  const clipped = preview(JSON.stringify({ error: long }));
  assert.equal(clipped.length, 180);
  assert.ok(clipped.endsWith("…"));
  assert.equal(preview("<style>hidden</style><h1>Gateway error</h1>"), "Gateway error");
  assert.equal(preview(JSON.stringify({ error: "Busy", other: crypto.randomUUID() })), "Busy");
  assert.equal(preview(JSON.stringify({ password: crypto.randomUUID() })), "");
  assert.equal(preview("Authorization: Bearer " + crypto.randomUUID()), "");
  assert.equal(preview("Bad magnet:?xt=" + crypto.randomUUID()), "Bad [redacted]");
});

test("HTTP failures retain status and a safe detail without logging request data", async (t) => {
  const id = crypto.randomUUID();
  t.mock.method(globalThis, "fetch", async () => Response.json({ error: "Expired" }, { status: 403 }));
  await assert.rejects(request("/rooms/" + id + "/state?invite=" + id, { method: "PUT", body: id }),
    { status: 403, operation: "PUT /rooms/:id/state", detail: "Expired" });
  assert.equal(events.at(-1)[1].operation, "PUT /rooms/:id/state");
  assert.equal(events.at(-1)[1].status, 403);
  assert.ok(!JSON.stringify(events).includes(id));
});

test("login failures do not expose credentials or start another login", async (t) => {
  const id = crypto.randomUUID();
  t.mock.method(globalThis, "fetch", async () => new Response(id, { status: 401 }));
  await assert.rejects(request("/api/login", { method: "POST", body: id }, true), { status: 401, operation: "POST /api/login", detail: "" });
  assert.ok(!JSON.stringify(events).includes(id));
});

test("media endpoints keep the base path and omit host, query, fragment and identifiers", () => {
  const id = crypto.randomUUID();
  const path = "/app/api/torrents/" + id + "/files/" + id + "/playback/media/master.m3u8";
  assert.equal(operation("GET", new URL(path + "?audio=mono#" + id, document.baseURI).href),
    "GET /app/api/torrents/:id/files/:id/playback/media/master.m3u8");
  assert.equal(operation("POST", "/api/torrents/download"), "POST /api/torrents/download");
  assert.equal(operation("GET", undefined), "");
});

test("expired sessions retain only the sanitized endpoint across the login redirect", async (t) => {
  const id = crypto.randomUUID();
  const storage = new Map();
  globalThis.sessionStorage = { setItem: (key, value) => storage.set(key, value) };
  globalThis.location = { pathname: "/", assign() {} };
  t.after(() => { delete globalThis.sessionStorage; delete globalThis.location; });
  t.mock.method(globalThis, "fetch", async () => new Response(null, { status: 401 }));
  await assert.rejects(request("/rooms/" + id + "/access?invite=" + id), { status: 401, handled: true });
  assert.equal(storage.get("login-required"), "GET /rooms/:id/access");
});

test("binary error responses are not read as text", async (t) => {
  t.mock.method(globalThis, "fetch", async () => new Response("binary", {
    status: 500, headers: { "content-type": "application/octet-stream" },
  }));
  await assert.rejects(request("/api/stats"), { status: 500, operation: "GET /api/stats", detail: "" });
});

test("preparation labels show the current subtitle only during extraction", () => {
  assert.equal(prepareEstimate(58, 12, 2, 4), "Subtitles 2/4 · 58% · ~12 s left");
  assert.equal(prepareEstimate(12, undefined, 0, 4), "12%");
  assert.equal(prepareEstimate(undefined, undefined, 1, 2), "Subtitles 1/2");
  assert.equal(prepareEstimate(100), "100%");
});
