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
  assert.equal(requiredRate(total), "156 KB/s");
  assert.equal(requiredRate(audio), "39 KB/s");
});

test("HLS estimates follow the chosen video, language and sound profile", () => {
  assert.equal(mediaRates(movie, false, "", "", "1").total, 111000);
  assert.equal(mediaRates(movie, true, "50", "", "").total, 66000);
  assert.equal(mediaRates(movie, true, "50", "mono", "2").total, 54000);
  assert.equal(mediaRates(movie, true, "", "mono", "2").total, 98000);
  const reduced = mediaRates(movie, false, "80", "", "2");
  assert.equal(reduced.total, 92000);
  assert.equal(reduced.estimated, true);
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
