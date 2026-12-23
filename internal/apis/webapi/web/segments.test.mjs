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

    send(name) { (name === "received" ? receipts : sent).push(name); }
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
  const receipts = [];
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

  return { hls, load, sockets, sent, delivered, http, fragments, media, received, receipts };
}

test("counts chunks on arrival and only delivers a complete segment", async (t) => {
  const { load, sockets, delivered, received, receipts } = player(t);
  load(0);
  sockets[0].onmessage({ data: "3" });
  sockets[0].onmessage({ data: Uint8Array.of(7, 8).buffer });
  sockets[1].complete(4);
  await new Promise(setImmediate);
  assert.deepEqual(received, [2, 1]);
  assert.equal(receipts.length, 1);
  assert.deepEqual(delivered, []);
  sockets[0].complete(9);
  await new Promise(setImmediate);
  assert.deepEqual(received, [2, 1, 1]);
  assert.equal(receipts.length, 2);
  assert.deepEqual(delivered, [7]);
});

test("four connections fetch ahead and deliver out-of-order results in playlist order", async (t) => {
  const { load, sockets, sent, delivered, media } = player(t);
  load(0);
  assert.equal(sockets.length, 4);
  assert.equal(sockets[0].endpoint, new URL("../segments?chunks=1&fair=1", media).href.replace("https:", "wss:"));
  assert.equal(new Set(sent).size, 4);
  sockets[1].complete(1);
  await Promise.resolve();
  assert.deepEqual(delivered, []);
  sockets[0].complete(0);
  await Promise.resolve();
  load(1);
  await Promise.resolve();
  assert.deepEqual(delivered, [0, 1]);
  assert.equal(sockets.length, 4);
  assert.equal(sent.length, 5);
  assert.equal(sent.at(-1), "50/segment-video-000004.m4s");
});

test("seek and destroy discard pending transfers and stop at the end of the playlist", async (t) => {
  const { hls, load, sockets, sent, delivered, http } = player(t);
  const first = load(0);
  sockets[0].complete(0);
  first.abort();
  assert.ok(sockets.every((socket) => socket.readyState === 3));
  const last = load(9);
  assert.equal(sent.length, 5);
  assert.equal(sent.at(-1), "50/segment-video-000009.m4s");
  hls.destroy();
  last.destroy();
  await Promise.resolve();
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
