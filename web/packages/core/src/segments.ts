// Skip Intro and Skip Credits: what a player does while the playhead is in a file's segment, by
// the profile's introSkip and creditsSkip, as MediaSegment's description has every player do it.
import type { Schemas } from "./api";

export type Segment = Schemas["MediaSegment"];
export type SkipMode = Schemas["SkipMode"];

/** Credits ending this near the file's end end playback when skipped, so Up next follows. */
export const CREDITS_END_MS = 5000;

export const SKIP_LABEL: Record<Segment["kind"], string> = {
  intro: "Skip Intro",
  credits: "Skip Credits",
};

/** The segment at ms: at or past its start and before its end. */
export const segmentAt = (segments: Segment[], ms: number) =>
  segments.find((s) => ms >= s.startMs && ms < s.endMs);

/** The profile's mode for a kind; button for a profile that never chose. */
export const skipMode = (
  profile: { introSkip?: SkipMode; creditsSkip?: SkipMode },
  kind: Segment["kind"],
): SkipMode => (kind === "intro" ? profile.introSkip : profile.creditsSkip) ?? "button";

/** Where skipping s seeks: its end, or the file's end for credits that end within CREDITS_END_MS of it. */
export const skipTo = (s: Segment, durationMs: number) =>
  s.kind === "credits" && durationMs - s.endMs <= CREDITS_END_MS ? durationMs : s.endMs;

/**
 * One playback's segments. Auto skips each at most once, when play starts in it or reaches it; one
 * the viewer seeks into is theirs, and shows its Skip control instead.
 */
export class Skips {
  private done = new Set<string>();

  constructor(
    private segments: Segment[],
    private mode: (kind: Segment["kind"]) => SkipMode,
  ) {}

  /** The viewer moved the playhead to ms. */
  seeked(ms: number) {
    const s = segmentAt(this.segments, ms);
    if (s) this.done.add(s.id);
  }

  /** At ms as it plays: the segment whose Skip control shows, or the one to skip now. */
  at(ms: number): { show?: Segment; skip?: Segment } {
    const s = segmentAt(this.segments, ms);
    const mode = s && this.mode(s.kind);
    if (!s || mode === "off") return {};
    if (mode === "auto" && !this.done.has(s.id)) {
      this.done.add(s.id);
      return { skip: s };
    }
    return { show: s };
  }
}
