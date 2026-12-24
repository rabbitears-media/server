import { readFileSync } from "node:fs";
import { describe, expect, it } from "vitest";
import { containerStep, stepLabel, titleStep, watchIcon, watchStatus } from "./watched";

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
