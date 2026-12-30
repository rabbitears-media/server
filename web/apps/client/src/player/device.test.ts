import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

const fresh = async () => {
  vi.resetModules();
  return import("./device");
};

describe("deviceSnapshot", () => {
  let decodingInfo: ReturnType<typeof vi.fn>;
  let contexts = 0;
  let channels = 2;
  let devices: EventTarget;
  beforeEach(() => {
    decodingInfo = vi.fn(async () => ({ supported: false, powerEfficient: false, smooth: false }));
    contexts = 0;
    channels = 2;
    devices = new EventTarget();
    Object.defineProperty(navigator, "mediaCapabilities", {
      configurable: true,
      value: { decodingInfo },
    });
    Object.defineProperty(navigator, "mediaDevices", { configurable: true, value: devices });
    vi.stubGlobal("matchMedia", () => ({ matches: false }));
    vi.stubGlobal(
      "AudioContext",
      class {
        destination = { maxChannelCount: channels };
        constructor() {
          contexts++;
        }
        close = async () => {};
      },
    );
  });
  afterEach(() => {
    vi.unstubAllGlobals();
    Reflect.deleteProperty(navigator, "mediaDevices");
  });

  it("probes the decoder once, however many callers ask before the first probe ends", async () => {
    await (await fresh()).deviceSnapshot();
    const once = decodingInfo.mock.calls.length;
    expect(once).toBeGreaterThan(0);
    decodingInfo.mockClear();
    const { deviceSnapshot } = await fresh();
    await Promise.all([deviceSnapshot(), deviceSnapshot()]);
    await deviceSnapshot();
    expect(decodingInfo.mock.calls.length).toBe(once);
  });

  it("reads the audio route once, and again only after the output devices change", async () => {
    const { deviceSnapshot } = await fresh();
    expect((await deviceSnapshot()).audioRoute.channels).toBe(2);
    channels = 6;
    expect((await deviceSnapshot()).audioRoute.channels).toBe(2);
    expect(contexts).toBe(1);
    devices.dispatchEvent(new Event("devicechange"));
    expect((await deviceSnapshot()).audioRoute.channels).toBe(6);
    expect(contexts).toBe(2);
  });

  it("reads the display and network on every call", async () => {
    const { deviceSnapshot } = await fresh();
    vi.stubGlobal("screen", { width: 1512, height: 982 });
    vi.stubGlobal("devicePixelRatio", 2);
    expect((await deviceSnapshot()).display).toMatchObject({ width: 3024, height: 1964 });
    vi.stubGlobal("screen", { width: 3840, height: 2160 });
    vi.stubGlobal("devicePixelRatio", 1);
    const s = await deviceSnapshot({ maxBitrate: 4_000_000 });
    expect(s.display).toMatchObject({ width: 3840, height: 2160 });
    expect(s.network).toMatchObject({ auto: false, maxBitrate: 4_000_000 });
  });
});

describe("keepVolume", () => {
  afterEach(() => {
    vi.useRealTimers();
    vi.restoreAllMocks();
    localStorage.clear();
  });

  it("starts at the saved volume and saves a new one once, after the changes settle", async () => {
    const { keepVolume } = await fresh();
    vi.useFakeTimers();
    localStorage.setItem("rabbit-ears.volume", "0.3");
    const el = document.createElement("video");
    keepVolume(el);
    expect(el.volume).toBe(0.3);
    const saved = vi.spyOn(Storage.prototype, "setItem");
    for (const v of [0.4, 0.5, 0.6]) {
      el.volume = v;
      el.dispatchEvent(new Event("volumechange"));
      vi.advanceTimersByTime(100);
    }
    expect(saved).not.toHaveBeenCalled();
    vi.runAllTimers();
    expect(saved.mock.calls).toEqual([["rabbit-ears.volume", "0.6"]]);
  });
});
