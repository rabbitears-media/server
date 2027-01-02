import { beforeEach, describe, expect, it } from "vitest";
import { API_BASE, createApi } from "./api";
import { calls, mockFetch, none } from "./test-support";
import { containerState, endShowRun, firstUnwatched, runVerb } from "./runs";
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
