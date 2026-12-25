// Skip Intro and Skip Credits: what a player does while the playhead is in a file's segment, by
// the profile's introSkip and creditsSkip, as MediaSegment's description has every player do it.
import type { Schemas } from "./api";

export type Segment = Schemas["MediaSegment"];
export type SkipMode = Schemas["SkipMode"];

/** Credits ending this near the file's end end playback when skipped, so Up next follows. */
export const CREDITS_END_MS = 5000;
/**
 * How far short of the file's end such a skip lands in a Watch together: a seek to the very end
 * ends this player before the others hear of it, where this way each reaches its end itself.
 */
export const TOGETHER_END_MS = 1000;

export const SKIP_LABEL: Record<Segment["kind"], string> = {
  intro: "Skip Intro",
  credits: "Skip Credits",
};

/** The segment at ms: at or past its start and before its end, or the file's when that comes first. */
export const segmentAt = (segments: Segment[], ms: number, durationMs = Infinity) =>
  segments.find((s) => ms >= s.startMs && ms < Math.min(s.endMs, durationMs));

/** The profile's mode for a kind; button for a profile that never chose. */
export const skipMode = (
  profile: { introSkip?: SkipMode; creditsSkip?: SkipMode },
  kind: Segment["kind"],
): SkipMode => (kind === "intro" ? profile.introSkip : profile.creditsSkip) ?? "button";

/** Where skipping s seeks: its end, or the file's end for credits that end within CREDITS_END_MS of it. */
export const skipTo = (s: Segment, durationMs: number, together = false) =>
  s.kind === "credits" && durationMs - s.endMs <= CREDITS_END_MS
    ? durationMs - (together ? TOGETHER_END_MS : 0)
    : s.endMs;

/**
 * One playback's segments. Auto skips each at most once, when play starts in it or reaches it; one
 * the viewer seeks into is theirs, and shows its Skip control instead, as one does in a Watch
 * together, where one member's auto must not move everyone unasked.
 */
export class Skips {
  private done = new Set<string>();

  constructor(
    private segments: Segment[],
    private mode: (kind: Segment["kind"]) => SkipMode,
    private together: () => boolean,
  ) {}

  /** The viewer moved the playhead to ms. */
  seeked(ms: number) {
    const s = segmentAt(this.segments, ms);
    if (s) this.done.add(s.id);
  }

  /** At ms as it plays: the segment whose Skip control shows, or the one to skip now. */
  at(ms: number, durationMs?: number): { show?: Segment; skip?: Segment } {
    const s = segmentAt(this.segments, ms, durationMs);
    const mode = s && this.mode(s.kind);
    if (!s || mode === "off") return {};
    if (mode === "auto" && !this.done.has(s.id)) {
      this.done.add(s.id);
      if (!this.together()) return { skip: s };
    }
    return { show: s };
  }
}
