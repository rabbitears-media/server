import { readFileSync } from "node:fs";
import { beforeEach, describe, expect, it } from "vitest";
import { API_BASE, createApi } from "./api";
import type { Item } from "./data";
import { calls, mockFetch, none } from "./test-support";
import {
  containerStep,
  dismissItem,
  offersWatched,
  stepLabel,
  stepsOf,
  titleStep,
  watchIcon,
  watchStatus,
} from "./watched";

// The server's cases, which every client's tests check.
const vectors = JSON.parse(
  readFileSync(new URL("../../../../fixtures/watch-step.json", import.meta.url), "utf8"),
) as {
  titles: {
    name: string;
    watched: boolean;
    positionMs: number;
    durationMs: number | null;
    step: number;
  }[];
  containers: { name: string; total: number; watched: number; started: boolean; step: number }[];
};

describe("titleStep", () => {
  it.each(vectors.titles)("$name is $step", (c) => {
    expect(titleStep(c.watched, c.positionMs, c.durationMs)).toBe(c.step);
  });
});

describe("containerStep", () => {
  it.each(vectors.containers)("$name is $step", (c) => {
    expect(containerStep({ total: c.total, watched: c.watched, started: c.started })).toBe(c.step);
  });

  it("takes counts that disagree, as a playlist's rows of a collection and its unwatched do", () => {
    expect(containerStep({ total: 0, watched: -1, started: true })).toBe(100);
    expect(containerStep({ total: 4, watched: -2, started: true })).toBe(5);
    expect(containerStep({ total: 4, watched: -2, started: false })).toBe(0);
  });
});

describe("watchIcon", () => {
  it("is a full dot unwatched, a wedge of what is left partly, and a ring watched", () => {
    expect(watchIcon(0)).toBe("circle-filled");
    expect(watchIcon(5)).toBe("circle-wedge-5");
    expect(watchIcon(50)).toBe("circle-wedge-50");
    expect(watchIcon(95)).toBe("circle-wedge-95");
    expect(watchIcon(100)).toBe("circle");
  });
  it("has an icon for every step", () => {
    for (let s = 0; s <= 100; s += 5) expect(watchIcon(s)).toBeTruthy();
  });
});

describe("stepLabel", () => {
  it("names the share watched", () => {
    expect(stepLabel(0)).toBe("Unwatched");
    expect(stepLabel(35)).toBe("35% watched");
    expect(stepLabel(100)).toBe("Watched");
  });
});

describe("watchStatus of a single title", () => {
  it("is unwatched with no state, or no position and not watched", () => {
    expect(watchStatus(undefined)).toBe("unwatched");
    expect(watchStatus({ watched: false, positionMs: 0 })).toBe("unwatched");
  });
  it("is partial with a position and not watched", () => {
    expect(watchStatus({ watched: false, positionMs: 5000 })).toBe("partial");
  });
  it("is watched when watched, whatever the position", () => {
    expect(watchStatus({ watched: true, positionMs: 0 })).toBe("watched");
    expect(watchStatus({ watched: true, positionMs: 5000 })).toBe("watched");
  });
});

describe("watchStatus of a container", () => {
  it("is unwatched when no child is watched or in progress", () => {
    expect(watchStatus({ total: 3, watched: 0, started: false })).toBe("unwatched");
  });
  it("is partial with one child in progress and none watched", () => {
    expect(watchStatus({ total: 3, watched: 0, started: true })).toBe("partial");
  });
  it("is partial with some, not all, watched", () => {
    expect(watchStatus({ total: 3, watched: 1, started: false })).toBe("partial");
    expect(watchStatus({ total: 3, watched: 2, started: true })).toBe("partial");
  });
  it("is watched when every child is", () => {
    expect(watchStatus({ total: 3, watched: 3, started: false })).toBe("watched");
    expect(watchStatus({ total: 1, watched: 1, started: true })).toBe("watched");
  });
  it("is unwatched when empty", () => {
    expect(watchStatus({ total: 0, watched: 0, started: false })).toBe("unwatched");
  });
});

describe("stepsOf", () => {
  const P = "/profiles/p1";
  const item = (id: string, kind: Item["kind"]) => ({ id, kind }) as Item;
  const [movie, ep, show, other] = [
    item("m1", "movie"),
    item("e1", "episode"),
    item("s1", "show"),
    item("m2", "movie"),
  ];
  const ctx = (features?: string[]) => ({
    api: createApi({
      baseUrl: `http://x${API_BASE}`,
      fetch: mockFetch({
        [`GET ${P}/watch-state`]: {
          items: [
            { itemId: "m1", watchStep: 100 },
            { itemId: "e1", watchStep: 35 },
          ],
        },
        [`GET ${P}/show-progress`]: { items: [{ showId: "s1", watchStep: 40 }] },
      }),
    }),
    profile: { id: "p1" },
    health: features && { features },
  });
  const sent = () => calls.map((c) => c.key.replace(P, "") + c.query);
  beforeEach(() => void (calls.length = 0));

  it("reads only the states of the items given from a server that takes ids", async () => {
    const step = await stepsOf(ctx(["watch-state-filters"]), [movie, ep, show]);
    expect([step(movie), step(ep), step(show), step(other)]).toEqual([100, 35, 40, 0]);
    expect(sent().sort()).toEqual([
      "GET /show-progress?showIds=s1&limit=200&offset=0",
      "GET /watch-state?itemIds=m1&itemIds=e1&limit=200&offset=0",
    ]);
  });

  it("reads every state from a server that takes no ids", async () => {
    const step = await stepsOf(ctx(), [movie, ep, show]);
    expect([step(movie), step(ep), step(show)]).toEqual([100, 35, 40]);
    expect(sent().sort()).toEqual([
      "GET /show-progress?limit=200&offset=0",
      "GET /watch-state?limit=200&offset=0",
    ]);
  });

  it("reads nothing a kind it is not given needs", async () => {
    await stepsOf(ctx(["watch-state-filters"]), [movie]);
    expect(sent()).toEqual(["GET /watch-state?itemIds=m1&limit=200&offset=0"]);
  });
});

describe("offersWatched", () => {
  it("offers Mark as watched to a title with a resume position, watched before or not", () => {
    expect(offersWatched(100, 5000)).toBe(true);
    expect(offersWatched(40, 5000)).toBe(true);
  });

  it("offers the opposite of the mark to a title with no position", () => {
    expect(offersWatched(0)).toBe(true);
    expect(offersWatched(0, 0)).toBe(true);
    expect(offersWatched(60, 0)).toBe(true);
    expect(offersWatched(100)).toBe(false);
    expect(offersWatched(100, 0)).toBe(false);
  });
});

describe("dismissItem", () => {
  const P = "/profiles/p1";
  const ctx = () => ({
    api: createApi({
      baseUrl: `http://x${API_BASE}`,
      fetch: mockFetch({ [`DELETE ${P}/watch-state/m1/position`]: none }),
    }),
    profile: { id: "p1" },
  });
  beforeEach(() => void (calls.length = 0));

  it("forgets the position, and with endRuns ends the runs at the item", async () => {
    await dismissItem(ctx(), "m1", true);
    await dismissItem(ctx(), "m1");
    expect(calls.map((c) => c.query)).toEqual(["?endRuns=true", ""]);
  });
});
