// A title's or container's watch step, as the mark on its tile and the toggle on its page show it,
// and the three-state status it supersedes.
import { ok } from "./api";
import { showProgress, watchStates, type Item, type ViewerCtx } from "./data";

/**
 * How much is watched: 0 unwatched, 5 to 95 by fives partly, 100 watched. The API sends it
 * (Schemas["WatchStep"]); a client that counts from local data computes it with titleStep and
 * containerStep. The server's fixtures/watch-step.json holds the cases every client checks.
 */
export type WatchStep = number;

/** n's share of of as a percent rounded up to a multiple of 5, held to 5..95. */
const partly = (n: number, of: number) => Math.min(95, Math.max(5, Math.ceil((n * 20) / of) * 5));

/**
 * A movie's, episode's or video's step: 100 once watched, a rewatch included; 0 with no resume
 * position; else the position's share of durationMs, or 5 when that is unknown or 0.
 */
export function titleStep(watched: boolean, positionMs: number, durationMs?: number | null) {
  if (watched) return 100;
  if (positionMs <= 0) return 0;
  return durationMs && durationMs > 0 ? partly(positionMs, durationMs) : 5;
}

/**
 * A container's step over the titles the profile may see: 100 when empty or all are watched, 0
 * when none is watched or started, else the watched share.
 */
export function containerStep({ total, watched, started }: Counts): WatchStep {
  if (total <= 0 || watched >= total) return 100;
  if (watched <= 0 && !started) return 0;
  return partly(Math.max(watched, 0), total);
}

/**
 * Whether the watched toggle of a title marks it watched: always while it has a resume position,
 * watched before or not, else while it is not watched. It offers the opposite otherwise.
 */
export const offersWatched = (step: WatchStep, positionMs = 0) => positionMs > 0 || step < 100;

const WATCH_ICONS = {
  0: "circle-filled",
  5: "circle-wedge-5",
  10: "circle-wedge-10",
  15: "circle-wedge-15",
  20: "circle-wedge-20",
  25: "circle-wedge-25",
  30: "circle-wedge-30",
  35: "circle-wedge-35",
  40: "circle-wedge-40",
  45: "circle-wedge-45",
  50: "circle-wedge-50",
  55: "circle-wedge-55",
  60: "circle-wedge-60",
  65: "circle-wedge-65",
  70: "circle-wedge-70",
  75: "circle-wedge-75",
  80: "circle-wedge-80",
  85: "circle-wedge-85",
  90: "circle-wedge-90",
  95: "circle-wedge-95",
  100: "circle",
} as const;

export type WatchIconName = (typeof WATCH_ICONS)[keyof typeof WATCH_ICONS];

/**
 * The icon of a step: a full dot at 0, the ring with a wedge of what is left from 5 to 95, the
 * empty ring at 100. A step off the grid of fives takes the next one up.
 */
export const watchIcon = (step: WatchStep): WatchIconName =>
  WATCH_ICONS[Math.min(100, Math.max(0, Math.ceil(step / 5) * 5)) as keyof typeof WATCH_ICONS];

/** What assistive tech reads for a step's mark. */
export const stepLabel = (step: WatchStep) =>
  step <= 0 ? "Unwatched" : step >= 100 ? "Watched" : `${step}% watched`;

/** The three states the watch step supersedes, for a client that still draws them. */
export type WatchStatus = "unwatched" | "partial" | "watched";
type Single = { watched?: boolean; positionMs?: number } | undefined;
/** What a container's children add up to; started is whether any child has a resume position. */
export type Counts = { total: number; watched: number; started: boolean };

/**
 * A single title is watched, else partial with a resume position. A container is watched when
 * every child is, partial when any is watched or in progress, else unwatched; an empty one is
 * unwatched.
 */
export function watchStatus(of: Single | Counts): WatchStatus {
  if (of && "total" in of) {
    if (of.total > 0 && of.watched >= of.total) return "watched";
    return of.watched > 0 || of.started ? "partial" : "unwatched";
  }
  if (of?.watched) return "watched";
  return (of?.positionMs ?? 0) > 0 ? "partial" : "unwatched";
}

/** The counts of a container's children eps, by their watch states ws. */
export const countsOf = (
  eps: { id: string }[],
  ws: Map<string, { watched?: boolean; positionMs?: number }>,
): Counts => ({
  total: eps.length,
  watched: eps.filter((e) => ws.get(e.id)?.watched).length,
  started: eps.some((e) => (ws.get(e.id)?.positionMs ?? 0) > 0),
});

/**
 * The step of each of items, reading only their states (every state from a server without
 * watch-state-filters): a title with no state is 0, and a show the progress omits, as a kid's an
 * adult hides, is 100 (unmarked).
 */
export async function stepsOf(
  ctx: ViewerCtx,
  items: Pick<Item, "id" | "kind">[],
): Promise<(i: Item) => WatchStep> {
  const titles = items.filter((i) => i.kind !== "show").map((i) => i.id);
  const shows = items.filter((i) => i.kind === "show").map((i) => i.id);
  const [ws, progress] = await Promise.all([
    titles.length ? watchStates(ctx, { itemIds: titles }) : undefined,
    shows.length ? showProgress(ctx, { showIds: shows }) : undefined,
  ]);
  return (i) =>
    i.kind === "show" ? (progress?.get(i.id)?.watchStep ?? 100) : (ws?.get(i.id)?.watchStep ?? 0);
}

/** A show or season id marks every episode the profile may see; a collection or playlist, each of its items. */
export const markWatched = (ctx: ViewerCtx, itemIds: string[], watched: boolean) =>
  ok(
    ctx.api.PUT("/profiles/{profileId}/watch-state/batch", {
      params: { path: { profileId: ctx.profile.id } },
      body: { itemIds, watched },
    }),
  );

/**
 * Forgets an item's resume position, keeping its watched mark. endRuns also ends every run
 * whose current item it is, a server that lists show-runs in Health.features taking it.
 */
export const dismissItem = (ctx: ViewerCtx, itemId: string, endRuns = false) =>
  ok(
    ctx.api.DELETE("/profiles/{profileId}/watch-state/{itemId}/position", {
      params: {
        path: { profileId: ctx.profile.id, itemId },
        query: { endRuns: endRuns || undefined },
      },
    }),
  );
