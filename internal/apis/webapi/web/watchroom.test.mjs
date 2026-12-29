import assert from "node:assert/strict";
import { test } from "node:test";

globalThis.document = { baseURI: "https://" + crypto.randomUUID() + "/" };
const { roomPlayback } = await import("./watchroom.js");

function player(t) {
  let now = 0;
  t.mock.method(performance, "now", () => now);
  const video = Object.assign(new EventTarget(), {
    currentTime: 0, duration: 240, readyState: 4, paused: true, playbackRate: 1, dataset: {},
    buffered: { length: 1, start: () => 0, end: () => 120 },
    async play() { this.paused = false; this.dispatchEvent(new Event("play")); },
    pause() { this.paused = true; this.dispatchEvent(new Event("pause")); },
  });
  const button = Object.assign(new EventTarget(), { hidden: true });
  const status = {};
  const actions = [];
  const receive = roomPlayback(video, status, button, () => actions.push(video.currentTime), () => false);
  function send(time, position, changes = {}) {
    now = time * 1000;
    receive({ revision: 1, position, rate: 1, playing: true, ...changes });
  }
  return { video, button, status, actions, send, receive };
}

for (const trigger of ["button", "play"]) {
  test("a denied start freezes the frame until a local " + trigger + " joins the current position", async (t) => {
    const { video, button, status, actions, send } = player(t);
    const play = t.mock.method(video, "play", async () => { throw new DOMException("", "NotAllowedError"); });
    send(0, 0);
    await new Promise(setImmediate);
    send(2, 2);
    send(4, 4);
    assert.equal(button.hidden, false);
    assert.equal(video.currentTime, 0);
    assert.equal(play.mock.callCount(), 1);
    play.mock.restore();
    if (trigger === "button") button.dispatchEvent(new Event("click"));
    else await video.play();
    assert.equal(video.currentTime, 4);
    assert.equal(button.hidden, true);
    assert.equal(status.textContent, "");
    assert.equal(video.paused, false);
    video.dispatchEvent(new Event("seeked"));
    assert.deepEqual(actions, []);
    video.pause();
    assert.deepEqual(actions, [4]);
  });
}

test("a delayed denial from the previous source cannot block a newer start", async (t) => {
  const { video, button, actions, send } = player(t);
  const started = Promise.withResolvers();
  const play = t.mock.method(video, "play", () => started.promise);
  send(0, 0);
  play.mock.restore();
  video.dispatchEvent(new Event("watch-source-changed"));
  started.reject(new DOMException("", "NotAllowedError"));
  await new Promise(setImmediate);
  assert.equal(button.hidden, true);
  assert.equal(video.paused, false);
  assert.deepEqual(actions, []);
});

test("late heartbeats preserve the running clock but a new revision can seek backward", (t) => {
  const { video, actions, send } = player(t);
  send(0, 0, { rate: 1.5 });
  video.currentTime = 8.025;
  send(5.35, 6, { rate: 1.5 });
  assert.equal(video.currentTime, 8.025);
  video.currentTime = 9;
  send(6, 9, { rate: 1.5 });
  assert.equal(video.currentTime, 9);
  send(7, 2, { revision: 2, playing: false });
  assert.equal(video.currentTime, 2);
  assert.equal(video.paused, true);
  video.dispatchEvent(new Event("seeked"));
  assert.deepEqual(actions, []);
});

test("background sync waits for playable media but remote commands do not", (t) => {
  const { video, actions, send } = player(t);
  send(0, 0);
  video.readyState = 2;
  send(3, 3);
  assert.equal(video.currentTime, 0);
  video.readyState = 3;
  video.buffered.end = () => 4;
  send(5, 5);
  assert.equal(video.currentTime, 0);
  video.buffered.end = () => 10;
  send(7, 7);
  assert.equal(video.currentTime, 7);
  video.dispatchEvent(new Event("seeked"));
  video.readyState = 2;
  video.seeking = true;
  send(8, 42, { revision: 2 });
  assert.equal(video.currentTime, 42);
  video.dispatchEvent(new Event("seeked"));
  assert.deepEqual(actions, []);
});

test("a recovered connection can rejoin after the room has moved beyond the whole buffer", (t) => {
  const { video, send } = player(t);
  send(0, 0);
  video.buffered.end = () => 3;
  send(40, 40);
  assert.equal(video.currentTime, 0);
  video.buffered.end = () => 14;
  send(42, 42);
  assert.equal(video.currentTime, 42);
});

test("a pause cancels the gesture prompt and a new connection starts at its own position", async (t) => {
  const { video, button, send, receive } = player(t);
  const play = t.mock.method(video, "play", async () => { throw new DOMException("", "NotAllowedError"); });
  send(0, 0);
  await new Promise(setImmediate);
  assert.equal(button.hidden, false);
  send(4, 4, { revision: 2, playing: false });
  assert.equal(button.hidden, true);
  assert.equal(video.currentTime, 4);
  receive();
  play.mock.restore();
  send(7, 1, { revision: 2 });
  assert.equal(video.currentTime, 1);
  assert.equal(video.paused, false);
});

test("a local HLS recovery seek does not move the room or suppress the next user seek", (t) => {
  const { video, actions, send } = player(t);
  send(0, 0);
  video.currentTime = 0.1;
  video.dispatchEvent(new Event("watch-recovery-seek"));
  video.dispatchEvent(new Event("seeked"));
  assert.deepEqual(actions, []);
  video.currentTime = 42;
  video.dispatchEvent(new Event("seeked"));
  assert.deepEqual(actions, [42]);
});
