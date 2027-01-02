// A run, a profile's place in a show, playlist or collection: the verb its container's button
// says, and what ends it.
import { ok, type Schemas } from "./api";
import type { ViewerCtx } from "./data";
import { CONTINUE, REWATCH, START } from "./copy";
import { continues, type Progress } from "./progress";

export type RunState = Schemas["PlayButtonState"];

const VERB: Record<RunState, string> = {
  active_run: CONTINUE,
  none_watched: START,
  partly_watched: CONTINUE,
  all_watched: REWATCH,
};

/** What a container's button says for its state; none without one, and the caller's Play stands. */
export const runVerb = (state?: RunState) => (state ? VERB[state] : undefined);

/**
 * A playlist's or collection's state: an active run while its progress has not run out, else what
 * is watched of its total rows; none where the server sent no count of the unwatched.
 */
export function containerState(
  progress: Progress | undefined,
  { total, unwatched }: { total: number; unwatched?: number },
): RunState | undefined {
  if (continues(progress)) return "active_run";
  if (unwatched === undefined) return undefined;
  if (unwatched >= total) return "none_watched";
  return unwatched <= 0 ? "all_watched" : "partly_watched";
}

/** The index of the first of ids, a row each time it appears, not in watched; 0 when every one is. */
export const firstUnwatched = (ids: readonly string[], watched: ReadonlySet<string>) =>
  Math.max(
    ids.findIndex((id) => !watched.has(id)),
    0,
  );

/** Ends the profile's run of the show; clearPosition also clears the resume position of its current episode. */
export const endShowRun = (ctx: ViewerCtx, showId: string, clearPosition = false) =>
  ok(
    ctx.api.DELETE("/profiles/{profileId}/shows/{showId}/run", {
      params: {
        path: { profileId: ctx.profile.id, showId },
        query: { clearPosition: clearPosition || undefined },
      },
    }),
  );
