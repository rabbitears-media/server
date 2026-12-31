import { beforeEach, describe, expect, it } from "vitest";
import { API_BASE, createApi } from "./api";
import {
  episodesOf,
  playTarget,
  seasonsOf,
  showProgress,
  showSeasons,
  watchStates,
  type Item,
  type WatchState,
} from "./data";
import { calls, mockFetch } from "./test-support";

const ep = (id: string, seasonNumber: number, episodeNumber: number) =>
  ({ id, kind: "episode", seasonNumber, episodeNumber }) as Item;
const [e1, e2, e3, e4] = [1, 2, 3, 4].map((n) => ep(`e${n}`, 1, n));
const special = ep("s1", 0, 1);
const state = (itemId: string, day: number, positionMs = 0): WatchState =>
  ({
    itemId,
    watched: positionMs === 0,
    positionMs,
    lastPlayedAt: `2026-05-0${day}T00:00:00Z`,
  }) as WatchState;
const states = (...ws: WatchState[]) => new Map(ws.map((w) => [w.itemId, w]));
const target = (eps: Item[], ws: Map<string, WatchState>, seasons?: Item[]) => {
  const t = playTarget(eps, ws, seasons);
  return t && [t.episode.id, t.resume];
};

describe("playTarget", () => {
  it("starts the episode right after the latest watched, though that one is watched", () => {
    const ws = states(state("e2", 1), state("e3", 2), state("e1", 3));
    expect(target([e1, e2, e3, e4], ws)).toEqual(["e2", false]);
  });

  it("starts the first unwatched when the latest watched is the last", () => {
    const ws = states(state("e1", 1), state("e4", 2));
    expect(target([e1, e2, e3, e4], ws)).toEqual(["e2", false]);
  });

  it("starts over at the first when every episode is watched and the last played last", () => {
    const ws = states(state("e1", 1), state("e2", 2), state("e3", 3), state("e4", 4));
    expect(target([e1, e2, e3, e4], ws)).toEqual(["e1", false]);
  });

  it("resumes the episode in progress played last before any watched one", () => {
    const ws = states(state("e3", 1, 5000), state("e2", 2, 9000), state("e4", 3));
    expect(target([e1, e2, e3, e4], ws)).toEqual(["e2", true]);
  });

  it("starts the first with nothing played", () => {
    expect(target([e1, e2], new Map())).toEqual(["e1", false]);
  });

  it("leaves specials out unless there is nothing else", () => {
    const ws = states(state("e2", 1), state("s1", 2, 5000));
    expect(target([e1, e2, special], ws)).toEqual(["e1", false]);
    expect(target([special], ws)).toEqual(["s1", true]);
  });

  it("orders play times as instants, though their text trims trailing zeros", () => {
    const at = (itemId: string, lastPlayedAt: string) =>
      ({ itemId, watched: true, positionMs: 0, lastPlayedAt }) as WatchState;
    let ws = states(at("e1", "2026-05-01T00:00:22.13Z"), at("e3", "2026-05-01T00:00:22.131Z"));
    expect(target([e1, e2, e3, e4], ws)).toEqual(["e4", false]);
    ws = states(at("e1", "2026-05-01T00:00:22Z"), at("e3", "2026-05-01T00:00:22.5Z"));
    expect(target([e1, e2, e3, e4], ws)).toEqual(["e4", false]);
  });

  it("takes specials by their season's number when given the seasons", () => {
    const season = (id: string, seasonNumber?: number) =>
      ({ id, kind: "season", seasonNumber }) as Item;
    const inSeason = (id: string, parentId: string, seasonNumber?: number) =>
      ({ id, kind: "episode", parentId, seasonNumber, episodeNumber: 1 }) as Item;
    const plain = inSeason("p1", "se1");
    const odd = inSeason("x1", "se0", 2);
    const seasons = [season("se1", 1), season("se0", 0)];
    expect(target([plain, odd], states(state("x1", 1, 5000)), seasons)).toEqual(["p1", false]);
    expect(target([odd], states(state("x1", 1, 5000)), seasons)).toEqual(["x1", true]);
  });

  it("has nothing to start with no episodes", () => {
    expect(playTarget([], new Map())).toBeUndefined();
  });
});

describe("watchStates and showProgress", () => {
  const P = "/profiles/p1";
  const ctx = (features?: string[]) => ({
    api: createApi({
      baseUrl: `http://x${API_BASE}`,
      fetch: mockFetch({
        [`GET ${P}/watch-state`]: (_: unknown, url: URL) => rows(url, 3, (n) => ({ itemId: n })),
        [`GET ${P}/show-progress`]: (_: unknown, url: URL) => rows(url, 3, (n) => ({ showId: n })),
      }),
    }),
    profile: { id: "p1" },
    health: features && { features },
  });
  // A listing of total rows, each with the id "r<n>", paged as the server pages it.
  const rows = (url: URL, total: number, row: (id: string) => object) => {
    const offset = Number(url.searchParams.get("offset"));
    const limit = Number(url.searchParams.get("limit"));
    const end = Math.min(total, offset + limit);
    const items = Array.from({ length: Math.max(0, end - offset) }, (_, i) =>
      row(`r${offset + i}`),
    );
    return end < total ? { items, nextOffset: end } : { items };
  };
  const queries = (path: string) =>
    calls.filter((c) => c.key === `GET ${P}${path}`).map((c) => new URLSearchParams(c.query));
  beforeEach(() => void (calls.length = 0));

  it("reads the pages after the first several at a time", async () => {
    let inFlight = 0;
    let most = 0;
    const api = createApi({
      baseUrl: `http://x${API_BASE}`,
      fetch: mockFetch({
        [`GET ${P}/watch-state`]: async (_: unknown, url: URL) => {
          most = Math.max(most, ++inFlight);
          await new Promise((r) => setTimeout(r, 5));
          inFlight--;
          return rows(url, 1100, (n) => ({ itemId: n }));
        },
      }),
    });
    const ws = await watchStates({ api, profile: { id: "p1" } });
    expect(ws.size).toBe(1100);
    expect(ws.has("r1099")).toBe(true);
    expect(most).toBe(4);
    expect(queries("/watch-state").map((q) => Number(q.get("offset")))).toEqual([
      0, 200, 400, 600, 800, 1000, 1200, 1400, 1600,
    ]);
  });

  it("asks for the ids and kind named, 100 at a time, of a server that takes them", async () => {
    const ids = Array.from({ length: 150 }, (_, i) => `i${i}`);
    await watchStates(ctx(["watch-state-filters"]), { itemIds: ids, kind: "movie" });
    const [a, b] = queries("/watch-state");
    expect(a.getAll("itemIds")).toEqual(ids.slice(0, 100));
    expect(b.getAll("itemIds")).toEqual(ids.slice(100));
    expect([a.get("kind"), b.get("kind")]).toEqual(["movie", "movie"]);
    await showProgress(ctx(["watch-state-filters"]), { showIds: ["s1", "s2"] });
    expect(queries("/show-progress")[0].getAll("showIds")).toEqual(["s1", "s2"]);
  });

  it("reads everything once from a server that takes no ids or kind", async () => {
    const ws = await watchStates(ctx(), { itemIds: ["a", "b"], kind: "movie" });
    expect(ws.size).toBe(3);
    await showProgress(ctx(["diagnostic-report"]), { showIds: ["s1"] });
    expect([...queries("/watch-state"), ...queries("/show-progress")].map(String)).toEqual([
      "limit=200&offset=0",
      "limit=200&offset=0",
    ]);
  });

  it("reads nothing for no ids, and under a parent by its id", async () => {
    expect((await watchStates(ctx(["watch-state-filters"]), { itemIds: [] })).size).toBe(0);
    expect((await showProgress(ctx(), { showIds: [] })).size).toBe(0);
    expect(calls).toEqual([]);
    await watchStates(ctx(), "s1");
    expect(queries("/watch-state")[0].get("parentId")).toBe("s1");
  });
});

describe("showSeasons, seasonsOf and episodesOf", () => {
  const listing = (rows: object[]) => ({ items: rows });
  const ctx = (seasons: object[], eps: object[]) => ({
    api: createApi({
      baseUrl: `http://x${API_BASE}`,
      fetch: mockFetch({
        "GET /items": (_: unknown, url: URL) =>
          listing(url.searchParams.get("kind") === "season" ? seasons : eps),
      }),
    }),
    profile: { id: "p1" },
  });

  it("orders seasons as the server plays them: by number, specials last, then by id", async () => {
    const seasons = [
      { id: "b2", seasonNumber: 2 },
      { id: "z0", seasonNumber: 0 },
      { id: "c100", seasonNumber: 100 },
      { id: "a2", seasonNumber: 2 },
      { id: "n" },
      { id: "d99", seasonNumber: 99 },
      { id: "e1", seasonNumber: 1 },
    ];
    const order = ["e1", "a2", "b2", "d99", "c100", "n", "z0"];
    const { seasons: got } = await seasonsOf(ctx(seasons, []), "show");
    expect(got.map((s) => s.id)).toEqual(order);
    expect((await showSeasons(ctx(seasons, []), "show")).map((s) => s.id)).toEqual(order);
  });

  it("orders episodes by number, none first, then by id", async () => {
    const eps = [
      { id: "c", episodeNumber: 2 },
      { id: "b", episodeNumber: 1 },
      { id: "x" },
      { id: "a", episodeNumber: 1 },
      { id: "d", episodeNumber: 10 },
    ];
    const got = await episodesOf(ctx([], eps), "season");
    expect(got.map((e) => e.id)).toEqual(["x", "a", "b", "c", "d"]);
  });
});
