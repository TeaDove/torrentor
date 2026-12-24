import assert from "node:assert/strict";
import { test } from "node:test";
import { mediaRates, requiredRate, transferMeter } from "./speeds.js";

const movie = {
  sourceBytes: 1200000, duration: 10, sourceAudioBytesPerSecond: 30000,
  media: { audio: [{ id: "1" }, { id: "2", default: true }] },
  trackBytes: {
    video: 900000, "50/video": 460000, "audio-1": 210000, "audio-2": 200000, "mono/audio-2": 80000,
  },
};

test("direct playback counts embedded sound exactly once", () => {
  const { total, audio } = mediaRates(movie, true, "", "", "1");
  assert.equal(requiredRate(total), "120 KB/s");
  assert.equal(requiredRate(audio), "30 KB/s");
});

test("HLS rates follow the chosen video, language and sound profile", () => {
  assert.equal(mediaRates(movie, false, "", "", "1").total, 111000);
  assert.equal(mediaRates(movie, true, "50", "", "").total, 66000);
  assert.equal(mediaRates(movie, true, "50", "mono", "2").total, 54000);
  assert.equal(mediaRates(movie, true, "", "mono", "2").total, 98000);
  const reduced = mediaRates(movie, true, "50", "mono", "2");
  assert.equal(requiredRate(reduced.total), "54 KB/s");
  assert.equal(requiredRate(reduced.audio), "8 KB/s");
});

test("unmeasured video and audio tracks do not show guessed rates", () => {
  const missingVideo = mediaRates(movie, false, "80", "", "2");
  assert.equal(requiredRate(missingVideo.total), "");
  assert.equal(requiredRate(missingVideo.audio), "20 KB/s");
  const missingAudio = mediaRates(movie, false, "50", "mono", "1");
  assert.equal(requiredRate(missingAudio.total), "");
  assert.equal(requiredRate(missingAudio.audio), "");
  const silent = mediaRates({ ...movie, media: { audio: [] } }, false, "50", "", "");
  assert.equal(requiredRate(silent.total), "46 KB/s");
});

test("throughput adds parallel bytes once and expires idle transfers", () => {
  const meter = transferMeter(0);
  meter.add(40000, 1000);
  meter.add(30000, 1000);
  meter.add(50000, 2000);
  assert.equal(meter.rate(4000), 30000);
  assert.equal(meter.rate(6000), 10000);
  assert.equal(meter.rate(7100), 0);
});
