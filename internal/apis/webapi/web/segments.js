const parallelSegments = 4;
const seekDelay = 180;

class SegmentChannel {
  constructor(endpoint, recordBytes) {
    this.recordBytes = recordBytes;
    this.endpoint = endpoint;
  }

  clear() {
    this.cancel?.();
    this.socket?.close();
    this.socket = null;
    this.name = null;
    this.result = null;
  }

  take() {
    const result = this.result;
    this.result = null;
    this.name = null;
    return result;
  }

  request(name) {
    if (this.name === name) return;
    if (this.cancel) this.clear();

    this.name = name;
    this.result = new Promise((resolve) => {
      const start = performance.now();
      if (this.socket?.readyState !== WebSocket.OPEN) {
        this.socket = new WebSocket(this.endpoint);
        this.socket.binaryType = "arraybuffer";
      }

      const socket = this.socket;
      const finish = (data) => {
        clearTimeout(timer);
        socket.onopen = socket.onmessage = socket.onclose = socket.onerror = null;
        this.cancel = null;
        if (!data) socket.close();
        resolve(data ? { data, start, end: performance.now() } : null);
      };
      this.cancel = () => finish(null);
      let timer = setTimeout(this.cancel, 5000);
      const send = () => {
        clearTimeout(timer);
        timer = setTimeout(this.cancel, 60000);
        socket.send(name);
      };

      socket.onmessage = receiveSegment(finish, this.recordBytes);
      socket.onclose = socket.onerror = this.cancel;
      if (socket.readyState === WebSocket.OPEN) send();
      else socket.onopen = send;
    }).catch(() => null);
  }
}

function receiveSegment(finish, recordBytes) {
  let segment;
  let received = 0;
  return ({ data }) => {
    if (typeof data === "string") {
      const size = Number(data);
      if (segment || !Number.isInteger(size) || size <= 0 || size > 16 * 1024 * 1024) return finish(null);
      segment = new Uint8Array(size);
      return;
    }
    if (!(data instanceof ArrayBuffer) || !data.byteLength) return finish(null);
    recordBytes(data.byteLength);
    if (!segment) return finish(data);
    if (received + data.byteLength > segment.length) return finish(null);
    segment.set(new Uint8Array(data), received);
    received += data.byteLength;
    if (received === segment.length) finish(segment.buffer);
  };
}

function bufferedSeconds(media) {
  if (!media) return 0;
  for (let index = 0; index < media.buffered.length; index++) {
    if (media.buffered.start(index) <= media.currentTime && media.currentTime < media.buffered.end(index)) {
      return media.buffered.end(index) - media.currentTime;
    }
  }
  return 0;
}

export function createHLS(Hls, manifest, recordBytes = () => {}, log = () => {}) {
  const directory = new URL(".", manifest).href;
  const endpoint = new URL("../segments?chunks=1", directory);
  endpoint.protocol = endpoint.protocol === "https:" ? "wss:" : "ws:";
  const channels = Array.from({ length: parallelSegments }, () => new SegmentChannel(endpoint, recordBytes));
  let width = 1;
  let timer;
  const waits = new Set();
  const clear = () => {
    clearTimeout(timer);
    for (const wait of waits) clearTimeout(wait);
    waits.clear();
    width = 1;
    channels.forEach((channel) => channel.clear());
  };
  let disabled = typeof WebSocket === "undefined";

  function prefetchNames(context) {
    const { frag, url } = context;
    if (disabled || frag.type !== "main" || !Number.isInteger(frag.sn)) return;
    const details = hls.levels[frag.level]?.details;
    if (!details || details.live || !details.fragments.length) return;
    const fragments = details.fragments;
    const index = frag.sn - fragments[0].sn;
    if (fragments[index]?.url !== url) return;

    const names = fragments.slice(index, index + parallelSegments).map((part) => {
      if (!part.url.startsWith(directory) || part.byteRange.length) return null;
      const name = part.url.slice(directory.length);
      return /^(?:(?:50|80)\/)?segment-video-\d{6,}\.m4s$/.test(name) ? name : null;
    });
    if (names[0]) return names;
  }

  function schedule(names, duration) {
    for (const channel of channels) {
      if (!channel.name || names.includes(channel.name)) continue;
      if (channel.cancel) channel.clear();
      else channel.take();
    }

    const request = (name) => {
      if (!name) return;
      const channel = channels.find((item) => item.name === name)
        ?? channels.find((item) => !item.name && !item.cancel);
      channel?.request(name);
      return channel;
    };
    const current = request(names[0]);
    if (!current) return;
    const result = current.take();
    if (width > 1 && (hls.media?.seeking || bufferedSeconds(hls.media) >= 20)) {
      width = 1;
      log("hls.parallelism", { width, bufferSeconds: bufferedSeconds(hls.media) });
    }
    for (let index = 1; index < width; index++) request(names[index]);

    if (width < parallelSegments && names[width]) {
      const delay = Math.max(750, (duration || 4) * 600);
      const pending = setTimeout(() => {
        if (bufferedSeconds(hls.media) < 12) {
          request(names[width]);
          width++;
          log("hls.parallelism", { width, bufferSeconds: bufferedSeconds(hls.media) });
        }
      }, delay);
      timer = pending;
      result.then(() => clearTimeout(pending));
    }
    return result;
  }

  class FragmentLoader extends Hls.DefaultConfig.loader {
    load(context, config, callbacks) {
      const names = prefetchNames(context);
      if (!names) return super.load(context, config, callbacks);

      this.context = context;
      this.pending = callbacks;
      this.stats.loading.start = performance.now();
      const start = () => {
        waits.delete(this.wait);
        this.wait = null;
        const request = schedule(names, context.frag.duration);
        if (!request) {
          this.pending = null;
          this.stats.loading.start = 0;
          return super.load(context, config, callbacks);
        }
        request.then(deliver);
      };
      const deliver = (result) => {
        if (!this.pending) return;
        this.pending = null;

        if (!result) {
          log("hls.httpFallback", { segment: context.frag.sn, width }, "warn");
          disabled = true;
          clear();
          this.stats.loading.start = 0;
          super.load(context, config, callbacks);
          return;
        }

        const { data, start, end } = result;
        log("hls.segment", { segment: context.frag.sn, width, bytes: data.byteLength, ms: Math.round(end - start),
          bufferSeconds: Math.round(bufferedSeconds(hls.media)) }, "debug");
        this.stats.loaded = this.stats.total = data.byteLength;
        Object.assign(this.stats.loading, { start, first: end, end });
        callbacks.onProgress?.(this.stats, context, data, null);
        callbacks.onSuccess({ url: context.url, data, code: 200 }, this.stats, context, null);
      };

      if (hls.media?.seeking && !bufferedSeconds(hls.media) && !channels.some((channel) => channel.name === names[0])) {
        this.wait = setTimeout(start, seekDelay);
        waits.add(this.wait);
      } else {
        start();
      }
    }

    cancelRequest() {
      this.pending = null;
      if (this.wait == null) return clear();
      clearTimeout(this.wait);
      waits.delete(this.wait);
      this.wait = null;
    }

    abort() {
      if (!this.pending) return super.abort();
      const callbacks = this.pending;
      this.cancelRequest();
      this.stats.aborted = true;
      callbacks.onAbort?.(this.stats, this.context, null);
    }

    destroy() {
      if (this.pending) this.cancelRequest();
      super.destroy();
    }
  }

  const hls = new Hls({
    fLoader: FragmentLoader,
    xhrSetup(xhr, url) {
      if (!url.startsWith(directory) || !url.endsWith(".m4s")) return;
      let previous = 0;
      xhr.addEventListener("progress", ({ loaded }) => {
        recordBytes(loaded - previous);
        previous = loaded;
      });
    },
  });

  hls.on(Hls.Events.DESTROYING, clear);
  return hls;
}
