import { describe, expect, it } from "vitest";
import { playTarget, type Item, type WatchState } from "./data";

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
const target = (eps: Item[], ws: Map<string, WatchState>) => {
  const t = playTarget(eps, ws);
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

  it("has nothing to start with no episodes", () => {
    expect(playTarget([], new Map())).toBeUndefined();
  });
});
