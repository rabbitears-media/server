// What the viewer knows about the library, read through the API as the active
// profile. The server filters by the profile's ceilings; nothing here does.
import { ApiError, ok, type Api, type paths, type Schemas } from "./api";
import { tint } from "./uid";

export type Item = Schemas["Item"];
export type Me = Schemas["Me"];
export type WatchState = Schemas["WatchState"];

/** What reads as the active profile need: the API and that profile, and what the server has. */
export interface ViewerCtx {
  api: Api;
  profile: { id: string };
  /** The server's /health; without it, reads use nothing listed in its features. */
  health?: Pick<Schemas["Health"], "features">;
}

/** Whether the server takes listWatchStates' itemIds and kind and listShowProgress' showIds. */
const filters = (ctx: ViewerCtx) => !!ctx.health?.features?.includes("watch-state-filters");

/** The most ids one itemIds or showIds takes. */
const MAX_IDS = 100;

const PAGE = 200;

/**
 * Every row of a listing. The listing carries no total, so after the first
 * page the rest are asked for several at a time, in order, until one is the
 * last; at most a few past the end come back empty.
 */
async function inWaves<T>(
  at: (offset: number) => Promise<{ items: T[]; nextOffset?: number }>,
): Promise<T[]> {
  let page = await at(0);
  const out = [...page.items];
  while (page.nextOffset !== undefined) {
    const from = page.nextOffset;
    const wave = await Promise.all([0, 1, 2, 3].map((i) => at(from + i * PAGE)));
    for (page of wave) {
      out.push(...page.items);
      if (page.nextOffset === undefined) break;
    }
  }
  return out;
}

/**
 * The rows read answers for ids, MAX_IDS to a request, all at once; read once with none when
 * ids is undefined or the server takes no ids, and nothing for no ids.
 */
async function byIds<T>(
  ctx: ViewerCtx,
  ids: string[] | undefined,
  read: (ids?: string[]) => Promise<T[]>,
): Promise<T[]> {
  if (ids?.length === 0) return [];
  if (!ids || !filters(ctx)) return read();
  ids = [...new Set(ids)];
  const chunks = Array.from({ length: Math.ceil(ids.length / MAX_IDS) }, (_, i) =>
    ids.slice(i * MAX_IDS, (i + 1) * MAX_IDS),
  );
  return (await Promise.all(chunks.map(read))).flat();
}

/** Every item of a listing. */
export async function items(
  api: Api,
  query: NonNullable<paths["/items"]["get"]["parameters"]["query"]>,
): Promise<Item[]> {
  return inWaves((offset) =>
    ok(api.GET("/items", { params: { query: { ...query, limit: PAGE, offset } } })),
  );
}

type WatchStateQuery = Omit<
  NonNullable<paths["/profiles/{profileId}/watch-state"]["get"]["parameters"]["query"]>,
  "limit" | "offset"
>;

/**
 * The profile's watch states: those under the show or season a string names, or those query
 * keeps. A server without watch-state-filters takes no itemIds or kind and answers more, which
 * a caller reads by id.
 */
export async function watchStates(
  ctx: ViewerCtx,
  query: string | WatchStateQuery = {},
): Promise<Map<string, WatchState>> {
  const { itemIds, kind, parentId } = typeof query === "string" ? { parentId: query } : query;
  const all = await byIds(ctx, itemIds, (ids) =>
    inWaves((offset) =>
      ok(
        ctx.api.GET("/profiles/{profileId}/watch-state", {
          params: {
            path: { profileId: ctx.profile.id },
            query: {
              parentId,
              itemIds: ids,
              kind: filters(ctx) ? kind : undefined,
              limit: PAGE,
              offset,
            },
          },
        }),
      ),
    ),
  );
  return new Map(all.map((w) => [w.itemId, w]));
}

/** One item's state; undefined when the profile has none, which the API answers with a 404. */
export async function watchState(ctx: ViewerCtx, itemId: string): Promise<WatchState | undefined> {
  try {
    return await ok(
      ctx.api.GET("/profiles/{profileId}/watch-state/{itemId}", {
        params: { path: { profileId: ctx.profile.id, itemId } },
      }),
    );
  } catch (e) {
    if (e instanceof ApiError && e.status === 404) return undefined;
    throw e;
  }
}

/**
 * The profile's progress through each show it sees, or through showIds alone, by show. A server
 * without watch-state-filters takes no showIds and answers every show, which a caller reads by id.
 */
export async function showProgress(
  ctx: ViewerCtx,
  { showIds }: { showIds?: string[] } = {},
): Promise<Map<string, Schemas["ShowProgress"]>> {
  const all = await byIds(ctx, showIds, (ids) =>
    inWaves((offset) =>
      ok(
        ctx.api.GET("/profiles/{profileId}/show-progress", {
          params: {
            path: { profileId: ctx.profile.id },
            query: { showIds: ids, limit: PAGE, offset },
          },
        }),
      ),
    ),
  );
  return new Map(all.map((p) => [p.showId, p]));
}

/** The profile's progress through one show, with each season's (seasonProgress). */
export const oneShowProgress = (ctx: ViewerCtx, showId: string) =>
  ok(
    ctx.api.GET("/profiles/{profileId}/show-progress/{showId}", {
      params: { path: { profileId: ctx.profile.id, showId } },
    }),
  );

/** A season's step in its show's progress; a season the progress omits has nothing to watch. */
export const seasonStep = (p: Schemas["ShowProgress"], seasonId: string) =>
  p.seasonProgress?.find((s) => s.seasonId === seasonId)?.watchStep ?? 100;

/** The movie, show, season or episode id names; undefined for one the profile cannot see or of another kind. */
export const findItem = (ctx: ViewerCtx, id: string): Promise<Item | undefined> =>
  getItem(ctx, id).catch((e) => {
    if (e instanceof ApiError && e.status === 404) return undefined;
    throw e;
  });

/** The item id names when it is of kind, else the error "<Kind> not found". */
export async function itemOf(ctx: ViewerCtx, id: string, kind: Item["kind"]): Promise<Item> {
  const i = await findItem(ctx, id);
  if (i?.kind !== kind) throw new Error(`${kind[0].toUpperCase()}${kind.slice(1)} not found`);
  return i;
}

/** A season's episodes in play order: by number, none first, then by id, as the server plays them. */
export const episodesOf = async (ctx: ViewerCtx, seasonId: string) =>
  (await items(ctx.api, { kind: "episode", parentId: seasonId })).sort(
    (a, b) => ascending(a.episodeNumber, b.episodeNumber) || byId(a, b),
  );

/** A show's seasons in play order, specials last, without their episodes. */
export const showSeasons = async (ctx: ViewerCtx, showId: string) =>
  (await items(ctx.api, { kind: "season", parentId: showId })).sort(specialsLast);

/** A show's seasons, specials last, and each one's episodes. */
export async function seasonsOf(ctx: ViewerCtx, showId: string) {
  const seasons = await showSeasons(ctx, showId);
  const eps = await Promise.all(seasons.map((s) => episodesOf(ctx, s.id)));
  return { seasons, episodes: new Map(seasons.map((s, i) => [s.id, eps[i]])) };
}

// Numbers as SQLite orders them, none first.
const ascending = (a?: number | null, b?: number | null) =>
  a == null ? (b == null ? 0 : -1) : b == null ? 1 : a - b;
// Ids as the server orders them: their bytes, which lowercase text keeps.
const byId = (a: Item, b: Item) => (a.id < b.id ? -1 : a.id > b.id ? 1 : 0);
// Seasons in the server's play order: by number, specials (season 0 or none) last, then by id.
const specialsLast = (a: Item, b: Item) =>
  Number(!a.seasonNumber) - Number(!b.seasonNumber) ||
  ascending(a.seasonNumber, b.seasonNumber) ||
  byId(a, b);

const getItem = (ctx: ViewerCtx, itemId: string) =>
  ok(ctx.api.GET("/items/{itemId}", { params: { path: { itemId } } }));

/** An episode's show, read through its season. */
export async function showOf(ctx: ViewerCtx, ep: Item): Promise<Item> {
  return getItem(ctx, (await getItem(ctx, ep.parentId!)).parentId!);
}

/**
 * What the server plays when itemId ends, from row index of the playlist or in the collection if
 * either; undefined for nothing.
 */
export async function upNext(
  ctx: ViewerCtx,
  itemId: string,
  from: { playlistId?: string; index?: number; collectionId?: string } = {},
) {
  const r = await ctx.api.GET("/profiles/{profileId}/up-next/{itemId}", {
    params: {
      path: { profileId: ctx.profile.id, itemId },
      query: from.playlistId
        ? { playlistId: from.playlistId, index: from.index }
        : from.collectionId
          ? { collectionId: from.collectionId }
          : {},
    },
  });
  return r.response.status === 204 ? undefined : ok(Promise.resolve(r));
}

/** Turns the active profile's autoplay on or off, which every device then follows; answers the saved value. */
export async function setAutoplay(ctx: ViewerCtx, autoplay: boolean) {
  return (
    await ok(
      ctx.api.PUT("/profiles/{profileId}/preferences", {
        params: { path: { profileId: ctx.profile.id } },
        body: { autoplay },
      }),
    )
  ).autoplay;
}

/** The calendar date on this device, which is what decides what is in season. */
export const today = () => {
  const d = new Date();
  return [d.getFullYear(), d.getMonth() + 1, d.getDate()]
    .map((n) => String(n).padStart(2, "0"))
    .join("-");
};

export const title = (i: Item) => i.metadata?.title || i.parsedTitle;
/** An episode's title, or "" when the server filled it in with the episode's own code (S01E05). */
export const epTitle = (i: Item) => {
  const t = title(i);
  const n = (x?: number) => String(x ?? 0).padStart(2, "0");
  return t.toLowerCase() === `s${n(i.seasonNumber)}e${n(i.episodeNumber)}` ? "" : t;
};
export const epCode = (i: Item) => `S${i.seasonNumber ?? 0} E${i.episodeNumber ?? 0}`;
export const inProgress = (w?: WatchState) => !!w && w.positionMs > 0;

/**
 * How far into durationMs a play resumes, 0 to 1; undefined when it would start from the
 * beginning or the duration is unknown.
 */
export const resumeFraction = (w: { positionMs: number } | undefined, durationMs = 0) =>
  w && w.positionMs > 0 && durationMs > 0 ? Math.min(1, w.positionMs / durationMs) : undefined;

/** resumeFraction of a movie or episode i, the only kinds a progress bar marks; never a container. */
export const playFraction = (i: Item, ws: Map<string, WatchState>) =>
  resumeFraction(ws.get(i.id), (i.metadata?.runtimeMinutes ?? 0) * 60000);

/**
 * What a show's or season's Play starts, given its episodes in play order, as the server's
 * ShowProgress.nextEpisodeId picks it but for the first when every one is watched. Specials
 * (season 0 or none, by the episode's season among seasons, else its own seasonNumber) count only
 * when there is nothing else. Of those: the one in progress played last; else the one right after
 * the latest played watched one, watched or not; else the first unwatched; else the first.
 * `resume` says it continues a position.
 */
export function playTarget(all: Item[], ws: Map<string, WatchState>, seasons: Item[] = []) {
  const seasonNumber = (e: Item) => (seasons.find((s) => s.id === e.parentId) ?? e).seasonNumber;
  const regular = all.filter((e) => seasonNumber(e));
  const eps = regular.length ? regular : all;
  // Never played counts as the epoch, last; a stable sort keeps the earliest in play order on a tie.
  const at = (e: Item) => Date.parse(ws.get(e.id)!.lastPlayedAt ?? "") || 0;
  const latest = (f: (w?: WatchState) => boolean) =>
    eps.filter((e) => f(ws.get(e.id))).sort((a, b) => at(b) - at(a))[0];
  const resuming = latest(inProgress);
  if (resuming) return { episode: resuming, resume: true };
  const watched = latest((w) => !!w?.watched);
  const episode =
    (watched && eps[eps.indexOf(watched) + 1]) ?? eps.find((e) => !ws.get(e.id)?.watched) ?? eps[0];
  return episode && { episode, resume: false };
}

/** The server's eight profile colors, by name; placeholders take them too. */
export const PALETTE: [hex: string, name: string][] = [
  ["#3C4170", "Indigo"],
  ["#2E6B5B", "Teal"],
  ["#6B3A2E", "Rust"],
  ["#5B4A8A", "Violet"],
  ["#8A5A2B", "Ochre"],
  ["#2E5B8A", "Blue"],
  ["#6B2E5A", "Plum"],
  ["#4A6B2E", "Olive"],
];
/** A placeholder's color; a profile's is its own Account.color. */
export const color = (id: string) => PALETTE[tint(id, PALETTE.length)][0];
