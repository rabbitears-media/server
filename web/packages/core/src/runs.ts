// A run, a profile's place in a show, playlist or collection: the verb its container's button
// says, and what ends it.
import { ok, paged, type Schemas } from "./api";
import { watchStates, type ViewerCtx } from "./data";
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

/** The play href with the show whose run its Play starts or moves, which the player sends as showId. */
export const showHref = (href: string, showId: string) =>
  `${href}${href.includes("?") ? "&" : "?"}show=${showId}`;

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

/**
 * The index of the first row of the playlist's play order whose item is not watched, 0 when every
 * one is; a YouTube video's mark is the video's own.
 */
export async function firstUnwatchedRow(ctx: ViewerCtx, playlistId: string) {
  const path = { profileId: ctx.profile.id, playlistId };
  const rows = await paged((offset) =>
    ok(
      ctx.api.GET("/profiles/{profileId}/playlists/{playlistId}/play-order", {
        params: { path, query: { limit: 200, offset } },
      }),
    ),
  );
  const states = await watchStates(ctx, {
    itemIds: rows.filter((r) => !r.video).map((r) => r.itemId),
  });
  const watched = new Set(
    rows
      .filter((r) => (r.video ? r.video.watched : states.get(r.itemId)?.watched))
      .map((r) => r.itemId),
  );
  return firstUnwatched(
    rows.map((r) => r.itemId),
    watched,
  );
}
