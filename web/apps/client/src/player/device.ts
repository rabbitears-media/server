// What the player reads of this browser: its saved volume, whether hls.js can play here, and the
// capability snapshot every playback session starts with.
import type { Quality } from "@rabbit-ears/core/quality";
import { browserEnv, decoder, snapshot, type Env, type Snapshot } from "./capabilities";

/**
 * One browser env and decoder probe per page load; the audio channels are read again only after
 * the output devices change. The rest is read fresh on every call.
 */
let env: Promise<Env> | undefined;
let decoderProbe: Promise<Snapshot["decoder"]> | undefined;

const VOLUME = "rabbit-ears.volume";
// A slider drag changes the volume many times a second; only where it settles is saved.
const SAVE_AFTER_MS = 250;
/** Starts el at the volume this device last chose and keeps whatever it is set to next. */
export function keepVolume(el: HTMLMediaElement) {
  try {
    const v = Number(localStorage.getItem(VOLUME) ?? "1");
    if (v >= 0 && v <= 1) el.volume = v;
  } catch {
    /* storage blocked: full volume */
  }
  // Only a change made here is saved, so another element's newer choice is not overwritten.
  let saved = el.volume;
  let save: ReturnType<typeof setTimeout> | undefined;
  el.addEventListener("volumechange", () => {
    clearTimeout(save);
    save = setTimeout(() => {
      if (el.volume === saved) return;
      saved = el.volume;
      try {
        localStorage.setItem(VOLUME, String(el.volume));
      } catch {
        /* storage blocked: the volume lasts until reload */
      }
    }, SAVE_AFTER_MS);
  });
}

interface Source {
  isTypeSupported?: (type: string) => boolean;
}
interface Buffer {
  prototype?: { appendBuffer?: unknown; remove?: unknown };
}

/**
 * What hls.js's isSupported() returns, without loading the library: the chunk loads only when
 * playback starts. Pinned against the library in hlsSupport.test.ts.
 */
export async function hlsLibrarySupported(): Promise<boolean> {
  const g = globalThis as unknown as Record<string, unknown>;
  const source = (g.ManagedMediaSource || g.MediaSource || g.WebKitMediaSource) as
    Source | undefined;
  if (!source) return false;
  const buffer = (g.SourceBuffer || g.WebKitSourceBuffer) as Buffer | undefined;
  if (
    buffer &&
    !(
      buffer.prototype &&
      typeof buffer.prototype.appendBuffer === "function" &&
      typeof buffer.prototype.remove === "function"
    )
  ) {
    return false;
  }
  const { isTypeSupported } = source;
  if (typeof isTypeSupported !== "function") return false;
  const can = (kind: string, codec: string) =>
    isTypeSupported.call(source, `${kind}/mp4;codecs=${codec}`);
  return (
    ["avc1.42E01E,mp4a.40.2", "av01.0.01M.08", "vp09.00.50.08"].some((c) => can("video", c)) ||
    ["mp4a.40.2", "fLaC"].some((c) => can("audio", c))
  );
}

function pageEnv(lib: boolean): Env {
  const e = browserEnv(lib);
  const read = e.audioChannels;
  let channels: number | undefined;
  e.audioChannels = () => (channels ??= read());
  navigator.mediaDevices?.addEventListener("devicechange", () => (channels = undefined));
  return e;
}

export async function deviceSnapshot(quality?: Quality): Promise<Snapshot> {
  env ??= hlsLibrarySupported().then(pageEnv);
  const e = await env;
  decoderProbe ??= decoder(e);
  return snapshot(e, quality, decoderProbe);
}
