import { beforeEach, describe, expect, it } from "vitest";
import { API_BASE, createApi } from "./api";
import { calls, mockFetch, none } from "./test-support";
import {
  containerState,
  endShowRun,
  firstUnwatched,
  firstUnwatchedRow,
  runVerb,
  showHref,
} from "./runs";
import type { Progress } from "./progress";

const progress = (status: Progress["status"]): Progress => ({
  collectionId: "c",
  status,
  index: 2,
  count: 5,
  startedAt: "2026-01-01T00:00:00Z",
  changedAt: "2026-01-01T00:00:00Z",
});

describe("runVerb", () => {
  it("words each state as the epic's table does", () => {
    expect(runVerb("active_run")).toBe("Continue");
    expect(runVerb("none_watched")).toBe("Start");
    expect(runVerb("partly_watched")).toBe("Continue");
    expect(runVerb("all_watched")).toBe("Rewatch");
  });

  it("has no verb without a state, which a server that sends none leaves to the caller's Play", () => {
    expect(runVerb(undefined)).toBeUndefined();
  });
});

describe("containerState", () => {
  it("is an active run while progress has not run out, whatever is watched", () => {
    expect(containerState(progress("next"), { total: 5, unwatched: 5 })).toBe("active_run");
    expect(containerState(progress("resuming"), { total: 5, unwatched: 0 })).toBe("active_run");
  });

  it("reads what is watched with no run, or a complete one", () => {
    for (const p of [undefined, progress("complete")]) {
      expect(containerState(p, { total: 5, unwatched: 5 })).toBe("none_watched");
      expect(containerState(p, { total: 5, unwatched: 2 })).toBe("partly_watched");
      expect(containerState(p, { total: 5, unwatched: 0 })).toBe("all_watched");
    }
  });

  it("is none watched for a container with nothing in it, and undefined where the count is unknown", () => {
    expect(containerState(undefined, { total: 0, unwatched: 0 })).toBe("none_watched");
    expect(containerState(undefined, { total: 5 })).toBeUndefined();
    expect(containerState(progress("next"), { total: 5 })).toBe("active_run");
  });
});

describe("showHref", () => {
  it("adds the show to a play href, after an edition if it has one", () => {
    expect(showHref("/play/e1", "s1")).toBe("/play/e1?show=s1");
    expect(showHref("/play/e1?edition=d1", "s1")).toBe("/play/e1?edition=d1&show=s1");
  });
});

describe("firstUnwatched", () => {
  it("is the first row not watched, counting a row each time it appears", () => {
    expect(firstUnwatched(["a", "b", "c", "b"], new Set(["a"]))).toBe(1);
    expect(firstUnwatched(["a", "b", "a"], new Set(["b"]))).toBe(0);
  });

  it("is the first row when every one is watched", () => {
    expect(firstUnwatched(["a", "b"], new Set(["a", "b"]))).toBe(0);
    expect(firstUnwatched([], new Set())).toBe(0);
  });
});

describe("endShowRun", () => {
  const ctx = () => ({
    api: createApi({
      baseUrl: `http://x${API_BASE}`,
      fetch: mockFetch({ "DELETE /profiles/p1/shows/s1/run": none }),
    }),
    profile: { id: "p1" },
  });
  beforeEach(() => void (calls.length = 0));

  it("ends the run, and with clearPosition clears its episode's position", async () => {
    await endShowRun(ctx(), "s1", true);
    await endShowRun(ctx(), "s1");
    expect(calls.map((c) => c.query)).toEqual(["?clearPosition=true", ""]);
  });
});

describe("firstUnwatchedRow", () => {
  const P = "/profiles/p1";
  const row = (itemId: string, extra = {}) => ({
    entryId: `e-${itemId}`,
    itemId,
    kind: "movie",
    ...extra,
  });
  const ctx = (rows: unknown[], states: unknown[]) => ({
    api: createApi({
      baseUrl: `http://x${API_BASE}`,
      fetch: mockFetch({
        [`GET ${P}/playlists/l1/play-order`]: { items: rows },
        [`GET ${P}/watch-state`]: { items: states },
      }),
    }),
    profile: { id: "p1" },
  });

  it("is the first row of the play order whose item is not watched", async () => {
    const rows = [row("a"), row("b"), row("c")];
    const states = [
      { itemId: "a", watched: true },
      { itemId: "b", watched: false, positionMs: 5 },
    ];
    expect(await firstUnwatchedRow(ctx(rows, states), "l1")).toBe(1);
  });

  it("reads a YouTube video's mark from the video, and skips to the next unwatched", async () => {
    const video = (watched: boolean) => ({ video: { watched } });
    const rows = [row("a", video(true)), row("b", video(true)), row("c", video(false))];
    expect(await firstUnwatchedRow(ctx(rows, []), "l1")).toBe(2);
  });
});
