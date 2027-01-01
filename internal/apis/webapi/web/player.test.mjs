import assert from "node:assert/strict";
import { test } from "node:test";
import { playbackTime, setupShortcuts, updateSubtitleSize } from "./player.js";

test("the player and viewing history use the same elapsed time", () => {
  assert.equal(playbackTime(NaN), "0:00");
  assert.equal(playbackTime(634.9), "10:34");
  assert.equal(playbackTime(3723), "1:02:03");
});

test("subtitle scale follows the visible frame, including letterboxing and fullscreen", () => {
  let size;
  const video = {
    videoWidth: 1920, videoHeight: 1080, clientWidth: 1120, clientHeight: 800,
    style: { setProperty(name, value) { size = value; } },
    dataset: { subtitleSize: "largest" },
  };
  updateSubtitleSize(video);
  assert.equal(size, "63px");
  video.clientWidth = 2560;
  video.clientHeight = 1440;
  updateSubtitleSize(video);
  assert.equal(size, "144px");
  video.dataset.subtitleSize = "normal";
  updateSubtitleSize(video);
  assert.equal(size, "79px");
  video.clientWidth = 320;
  updateSubtitleSize(video);
  assert.equal(size, "15px");
});

test("playback keys respect form controls, key repeat and the ends of the video", (t) => {
  const prior = globalThis.window;
  t.after(() => { globalThis.window = prior; });
  globalThis.window = new EventTarget();
  const video = {
    paused: true, controls: false, readyState: 4, dataset: {}, currentTime: 3, duration: 7,
    async play() { this.paused = false; },
    pause() { this.paused = true; },
  };
  setupShortcuts(video, assert.fail);
  function press(code, options = {}) {
    const event = Object.assign(new Event("keydown", { cancelable: true }), { code, ...options });
    globalThis.window.dispatchEvent(event);
    return event.defaultPrevented;
  }

  assert.ok(press("Space"));
  assert.equal(video.paused, false);
  press("Space", { repeat: true });
  assert.equal(video.paused, false);
  press("KeyK");
  assert.equal(video.paused, true);
  press("KeyJ");
  assert.equal(video.currentTime, 0);
  press("KeyL");
  assert.equal(video.currentTime, 5);
  press("KeyL");
  assert.equal(video.currentTime, 7);
  assert.equal(press("KeyJ", { ctrlKey: true }), false);
  video.dataset.room = "room";
  press("KeyJ");
  assert.equal(video.currentTime, 7);
  video.dataset.roomRevision = "0";
  press("KeyJ");
  assert.equal(video.currentTime, 2);
  globalThis.window.closest = (selector) => selector.includes("input");
  assert.equal(press("KeyJ"), false);
  assert.equal(video.currentTime, 2);
});
