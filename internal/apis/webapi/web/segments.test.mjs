import assert from "node:assert/strict";
import { test } from "node:test";
import { createHLS } from "./segments.js";

function player(t) {
  const media = "https://" + crypto.randomUUID() + "/playback/media/";
  const fragments = Array.from({ length: 10 }, (_, index) => ({
    level: 0, sn: 12 + index, type: "main", byteRange: [],
    url: media + "50/segment-video-" + String(index).padStart(6, "0") + ".m4s",
  }));
  const sockets = [];
  const sent = [];
  const delivered = [];
  const http = [];
  const previous = globalThis.WebSocket;
  t.after(() => { globalThis.WebSocket = previous; });

  globalThis.WebSocket = class {
    static OPEN = 1;
    readyState = 1;

    constructor(endpoint) {
      this.endpoint = endpoint.href;
      sockets.push(this);
    }

    send(name) { this.segment = name; sent.push(name); }
    close() { this.readyState = 3; }
    complete(index) { this.onmessage({ data: Uint8Array.of(index).buffer }); }
  };

  class Loader {
    stats = { loading: {} };
    load(context) { http.push(context.url); }
    destroy() {}
  }

  class Player {
    static DefaultConfig = { loader: Loader };
    static Events = { DESTROYING: "destroy" };
    levels = [{ details: { live: false, fragments } }];
    constructor(config) { this.config = config; }
    on(event, handler) { this[event] = handler; }
  }

  const received = [];
  const hls = createHLS(Player, media + "master.m3u8?video=50", (count) => received.push(count));
  t.after(() => hls.destroy());

  function load(index, type = "main") {
    const frag = { ...fragments[index], type };
    const loader = new hls.config.fLoader();
    loader.load({ frag, url: frag.url }, {}, {
      onSuccess: ({ data }) => delivered.push(new Uint8Array(data)[0]),
    });
    return loader;
  }

  return { hls, load, sockets, sent, delivered, http, fragments, media, received };
}

test("counts chunks on arrival and only delivers a complete segment", async (t) => {
  const { load, sockets, delivered, received } = player(t);
  load(0);
  sockets[0].onmessage({ data: "3" });
  sockets[0].onmessage({ data: Uint8Array.of(7, 8).buffer });
  assert.equal(sockets.length, 1);
  await new Promise(setImmediate);
  assert.deepEqual(received, [2]);
  assert.deepEqual(delivered, []);
  sockets[0].complete(9);
  await new Promise(setImmediate);
  assert.deepEqual(received, [2, 1]);
  assert.deepEqual(delivered, [7]);
});

test("fast playback reuses one channel without extra requests", async (t) => {
  const { load, sockets, sent, delivered, media } = player(t);
  for (let i = 0; i < 5; i++) {
    load(i);
    sockets[0].complete(i);
    await new Promise(setImmediate);
  }
  assert.equal(sockets[0].endpoint, new URL("../segments?chunks=1", media).href.replace("https:", "wss:"));
  assert.equal(sockets.length, 1);
  assert.equal(sent.length, 5);
  assert.deepEqual(delivered, [0, 1, 2, 3, 4]);
});

test("slow transfers open one more channel at a time and preserve order", async (t) => {
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const { hls, load, sockets, sent, delivered } = player(t);
  load(0);
  for (let i = 0; i < 3; i++) {
    assert.equal(sockets.length, i + 1);
    t.mock.timers.tick(2500);
    assert.equal(sockets.length, i + 2);
    sockets.find((socket) => socket.segment.endsWith("00000" + i + ".m4s")).complete(i);
    await new Promise(setImmediate);
    load(i + 1);
  }
  sockets.find((socket) => socket.segment.endsWith("000004.m4s")).complete(4);
  await new Promise(setImmediate);
  assert.deepEqual(delivered, [0, 1, 2]);
  sockets.find((socket) => socket.segment.endsWith("000003.m4s")).complete(3);
  await new Promise(setImmediate);
  hls.media = { currentTime: 2, buffered: { length: 1, start: () => 0, end: () => 25 } };
  load(4);
  await new Promise(setImmediate);
  assert.deepEqual(delivered, [0, 1, 2, 3, 4]);
  assert.equal(sent.length, 7);
  assert.equal(new Set(sent).size, 7);
});

test("a slow request with a healthy buffer does not expand the pool", async (t) => {
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const { hls, load, sockets } = player(t);
  hls.media = { currentTime: 90, buffered: { length: 1, start: () => 82, end: () => 114 } };
  load(0);
  t.mock.timers.tick(3000);
  assert.equal(sockets.length, 1);
  sockets[0].complete(0);
  await new Promise(setImmediate);
});

test("seek and destroy discard pending transfers and stop at the end of the playlist", async (t) => {
  const { hls, load, sockets, sent, delivered, http } = player(t);
  const first = load(0);
  sockets[0].complete(0);
  first.abort();
  assert.ok(sockets.every((socket) => socket.readyState === 3));
  const last = load(9);
  assert.equal(sent.length, 2);
  assert.equal(sent.at(-1), "50/segment-video-000009.m4s");
  hls.destroy();
  last.destroy();
  await new Promise(setImmediate);
  assert.deepEqual(delivered, []);
  assert.deepEqual(http, []);
  assert.ok(sockets.every((socket) => socket.readyState === 3));
});

test("audio and byte ranges stay on HTTP and a socket failure retries the requested video over HTTP", async (t) => {
  const { load, sockets, http, fragments } = player(t);
  load(0, "audio");
  fragments[1].byteRange = [0, 128];
  load(1);
  assert.equal(sockets.length, 0);
  load(2);
  sockets[0].onerror();
  await new Promise(setImmediate);
  load(3);
  assert.deepEqual(http, fragments.slice(0, 4).map((frag) => frag.url));
  assert.ok(sockets.every((socket) => socket.readyState === 3));
});

test("repeated cold seeks send just the final segment on the warm connection", async (t) => {
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const { hls, load, sockets, sent, delivered, http } = player(t);
  load(0);
  sockets[0].complete(0);
  await new Promise(setImmediate);
  hls.media = { seeking: true, buffered: { length: 0 } };
  for (let index = 1; index < 8; index++) {
    const loader = load(index);
    t.mock.timers.tick(130);
    loader.abort();
    loader.destroy();
  }
  load(8);
  assert.equal(sent.length, 1);
  t.mock.timers.tick(200);
  assert.equal(sockets.length, 1);
  assert.equal(sent.length, 2);
  assert.ok(sent.at(-1).endsWith("000008.m4s"));
  sockets[0].complete(8);
  await new Promise(setImmediate);
  assert.deepEqual(delivered, [0, 8]);
  assert.deepEqual(http, []);
});

test("seeking inside a buffer or to a prefetched segment adds no delay", async (t) => {
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const { hls, load, sent, sockets, delivered } = player(t);
  load(0);
  t.mock.timers.tick(2500);
  sockets[0].complete(0);
  sockets[1].complete(1);
  await new Promise(setImmediate);
  hls.media = { seeking: true, currentTime: 0, buffered: { length: 0 } };
  load(1);
  await new Promise(setImmediate);
  assert.deepEqual(delivered, [0, 1]);
  hls.media.buffered = { length: 1, start: () => 0, end: () => 4 };
  load(2);
  assert.equal(sent.length, 3);
});

test("leaving the player cancels delayed work without starting a socket or HTTP request", (t) => {
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const { hls, load, sockets, http } = player(t);
  hls.media = { seeking: true, buffered: { length: 0 } };
  load(2).destroy();
  load(3);
  hls.destroy();
  t.mock.timers.tick(5000);
  assert.equal(sockets.length, 0);
  assert.deepEqual(http, []);
});
