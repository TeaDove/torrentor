import assert from "node:assert/strict";
import { test } from "node:test";

const events = [];
globalThis.document = { baseURI: "https://" + crypto.randomUUID() + "/", addEventListener() {} };
globalThis.window = { addEventListener() {} };
await import("./feedback.js");
const { preview } = window.Torrentor;
globalThis.Torrentor = { preview, log: (...args) => events.push(args) };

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
    { status: 403, detail: "Expired" });
  assert.equal(events.at(-1)[1].operation, "PUT /rooms/:id/state");
  assert.equal(events.at(-1)[1].status, 403);
  assert.ok(!JSON.stringify(events).includes(id));
});

test("login failures do not expose credentials or start another login", async (t) => {
  const id = crypto.randomUUID();
  t.mock.method(globalThis, "fetch", async () => new Response(id, { status: 401 }));
  await assert.rejects(request("/api/login", { method: "POST", body: id }, true), { status: 401, detail: "" });
  assert.ok(!JSON.stringify(events).includes(id));
});

test("binary error responses are not read as text", async (t) => {
  t.mock.method(globalThis, "fetch", async () => new Response("binary", {
    status: 500, headers: { "content-type": "application/octet-stream" },
  }));
  await assert.rejects(request("/api/stats"), { status: 500, detail: "" });
});

test("preparation labels show the current subtitle only during extraction", () => {
  assert.equal(prepareEstimate(58, 12, 2, 4), "Subtitles 2/4 · 58% · ~12 s left");
  assert.equal(prepareEstimate(12, undefined, 0, 4), "12%");
  assert.equal(prepareEstimate(undefined, undefined, 1, 2), "Subtitles 1/2");
  assert.equal(prepareEstimate(100), "100%");
});
