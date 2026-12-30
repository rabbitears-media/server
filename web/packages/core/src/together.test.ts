// Watch Together: the sync rule against a fake player, against a mocked API.
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createApi } from "./api";
import { color } from "./data";
import {
  findTogether,
  HOLD_DETAILS,
  listed,
  others,
  Sync,
  type HoldRow,
  type Port,
  type Together,
} from "./together";
import { type Handler, calls, json, mockFetch } from "./test-support";
import { uid } from "./uid";

const until = (f: () => unknown, timeout = 4000) =>
  vi.waitFor(() => expect(f()).toBeTruthy(), { timeout });
const ts = "2026-01-01T00:00:00Z";
const page = (items: unknown[]) => ({ items });
const member = (accountId: number, name: string) => ({
  accountId: uid(accountId),
  name,
  color: color(uid(accountId)),
  role: "guest" as const,
  deviceName: "Apple TV",
  platform: "tvos" as const,
  present: true,
  joinedAt: ts,
});
const HELGA = member(5, "Helga");
const BEA = { ...member(1, "Bea"), thisDevice: true };
const JASON = member(2, "Jason");
const wt = (extra: Partial<Together> = {}): Together => ({
  id: uid(3),
  itemId: uid(10),
  kind: "movie",
  title: "Dune",
  status: "joined",
  started: false,
  members: [HELGA, BEA],
  joinBy: ts,
  joinMsLeft: 252_000,
  playing: false,
  positionMs: 0,
  version: 1,
  serverTime: ts,
  openedAt: ts,
  // On this clock, in effect now at positionMs unless the test says otherwise.
  serverTimeMs: Date.now(),
  effectiveAtMs: Date.now(),
  effectivePositionMs: extra.positionMs ?? 0,
  ...extra,
});
const waiting = (extra: Partial<Together> = {}) =>
  wt({ status: "waiting", members: [HELGA], ...extra });

class FakePort implements Port {
  isPaused = true;
  pos = 0;
  seeks: number[] = [];
  paused = () => this.isPaused;
  ms = () => this.pos;
  play: Port["play"] = () => (this.isPaused = false);
  pause: Port["pause"] = () => (this.isPaused = true);
  seek: Port["seek"] = (ms: number) => (this.pos = ms) && this.seeks.push(ms);
  isTranscoding = false;
  jumps: [number, number][] = [];
  transcoding = () => this.isTranscoding;
  jumped = (ms: number, driftMs: number) => this.jumps.push([ms, driftMs]);
  loaded?: () => "starting" | "buffering" | "ready";
}
/** A player that plays on with the clock; each seek resumes lagMs late, reading its target till then. */
class ClockPort extends FakePort {
  lagMs = 0;
  /** Told of each seek, as a player's seeked event tells Sync.local. */
  seeked?: () => void;
  private since = Date.now();
  ms = () => this.pos + (this.isPaused ? 0 : Math.max(0, Date.now() - this.since));
  play = () => {
    if (this.isPaused) this.since = Date.now();
    this.isPaused = false;
  };
  pause = () => {
    this.pos = this.ms();
    this.isPaused = true;
  };
  seek = (ms: number) => {
    this.pos = ms;
    this.since = Date.now() + this.lagMs;
    this.seeks.push(ms);
    this.seeked?.();
  };
}
const sync = (
  state: Together,
  routes: Record<string, Handler | unknown>,
  port = new FakePort(),
) => {
  const seen: Together[] = [];
  const requests: Request[] = [];
  const answer = mockFetch(routes);
  const api = createApi({
    baseUrl: "http://x/api/v2",
    tokens: { get: () => "t" },
    // As fetch does, an aborted request fails at once.
    fetch: (req) => {
      requests.push(req);
      return new Promise((res, rej) => {
        req.signal.addEventListener("abort", () => rej(req.signal.reason));
        answer(req).then(res, rej);
      });
    },
  });
  return { s: new Sync(api, state, port, (w) => seen.push(w)), port, seen, requests };
};

beforeEach(() => {
  calls.length = 0;
});
afterEach(() => vi.useRealTimers());

describe("Sync", () => {
  const wait = (ms: number) => new Promise((r) => setTimeout(r, ms));

  it("plays and pauses to match the shared state and seeks only when more than 0.5 s off", async () => {
    let shared = wt({ playing: true, positionMs: 1000, version: 2 });
    const { s, port } = sync(wt(), { [`GET /watch-together/${uid(3)}`]: () => shared });
    port.pos = 1200;
    await s.poll();
    expect(port.isPaused).toBe(false);
    expect(port.seeks).toEqual([]);

    port.pos = 1800;
    await s.poll();
    expect(port.seeks.length).toBe(1);
    expect(Math.abs(port.seeks[0] - 1000)).toBeLessThan(200);

    port.pos = 61_500;
    shared = wt({ playing: false, positionMs: 61_500, version: 3 });
    await s.poll();
    expect(port.isPaused).toBe(true);
    expect(port.seeks.length).toBe(1);
  });

  it("allows a transcode 3 s of drift either way, and tells of each jump with how far off it was", async () => {
    const shared = wt({ playing: true, positionMs: 10_000, version: 2 });
    const { s, port } = sync(wt(), { [`GET /watch-together/${uid(3)}`]: () => shared });
    port.isTranscoding = true;
    for (const pos of [7_100, 12_900]) {
      port.pos = pos;
      await s.poll();
    }
    expect(port.seeks).toEqual([]);
    port.pos = 6_000;
    await s.poll();
    expect(port.seeks.length).toBe(1);
    expect(port.jumps.length).toBe(1);
    expect(Math.abs(port.jumps[0][0] - 10_000)).toBeLessThan(200);
    expect(Math.abs(port.jumps[0][1] + 4_000)).toBeLessThan(200);
  });

  it("takes a transcode that lags under 3 s for one catching up, not the viewer's seek", async () => {
    const { s, port } = sync(wt({ playing: true, positionMs: 10_000 }), {});
    port.isPaused = false;
    port.isTranscoding = true;
    port.pos = 7_500;
    s.local();
    await wait(30);
    expect(calls).toEqual([]);
  });

  const HOLD = uid(40);
  const held = (extra: Partial<Together> = {}) =>
    wt({
      positionMs: 60_000,
      version: 2,
      hold: {
        id: HOLD,
        positionMs: 60_000,
        devices: [{ accountId: uid(1), name: "Bea", status: "opening", thisDevice: true }],
      },
      ...extra,
    });

  it("sits paused on a hold's position and tells each change of its status once", async () => {
    vi.useFakeTimers();
    const port = new FakePort();
    let loaded: "starting" | "buffering" | "ready" = "starting";
    port.loaded = () => loaded;
    port.isPaused = false;
    port.pos = 50_000;
    const hold = held();
    const { s } = sync(
      wt({ playing: true, positionMs: 50_000 }),
      {
        [`GET /watch-together/${uid(3)}`]: () => hold,
        [`PUT /watch-together/${uid(3)}/readiness`]: () => hold,
      },
      port,
    );
    await s.poll();
    expect(port.isPaused).toBe(true);
    expect(port.seeks).toEqual([60_000]);
    const told = () =>
      calls.filter((c) => c.key.endsWith("/readiness")).map((c) => c.body as { status: string });
    await until(() => told().length === 1);
    expect(told()[0]).toEqual({ holdId: HOLD, status: "starting" });
    s.ready();
    loaded = "buffering";
    s.ready();
    s.ready();
    loaded = "ready";
    s.ready();
    await until(() => told().length === 3);
    expect(told().map((b) => b.status)).toEqual(["starting", "buffering", "ready"]);
    // Off its frame it is buffering again, and once its last seek settled the hold seeks it back.
    await vi.advanceTimersByTimeAsync(3_000);
    port.pos = 64_000;
    s.ready();
    await until(() => told().length >= 4);
    expect(told()[3].status).toBe("buffering");
    expect(port.pos).toBe(60_000);
  });

  it("catches up on one that plays: waits paused at the shared position until it can play at once, then plays there", async () => {
    const port = new FakePort();
    let loaded: "starting" | "buffering" | "ready" = "buffering";
    port.loaded = () => loaded;
    port.pos = 50_000;
    const { s } = sync(wt({ playing: true, positionMs: 60_000, version: 2 }), {}, port);
    s.follow();
    expect(port.isPaused).toBe(true);
    expect(port.seeks.length).toBe(1);
    expect(Math.abs(port.seeks[0] - 60_000)).toBeLessThan(200);
    s.ready();
    s.follow();
    s.local();
    expect(port.isPaused).toBe(true);
    expect(port.seeks.length).toBe(1);
    await wait(600);
    loaded = "ready";
    s.ready();
    expect(port.isPaused).toBe(false);
    expect(Math.abs(port.pos - 60_600)).toBeLessThan(200);
    expect(calls).toEqual([]);
  });

  it("cancels a hold with a pause for the viewer's play, and holds again for the viewer's seek", async () => {
    const { s, port } = sync(held(), {
      [`PUT /watch-together/${uid(3)}/state`]: () => held({ version: 3 }),
    });
    const sent = () => calls.filter((c) => c.key.endsWith("/state")).map((c) => c.body);
    port.pos = 60_000;
    s.local();
    expect(sent()).toEqual([]);
    port.isPaused = false;
    s.local();
    expect(port.isPaused).toBe(true);
    await until(() => s.wt.version === 3);
    expect(sent()).toEqual([{ playing: false, positionMs: 60_000 }]);
    port.pos = 90_000;
    s.local();
    await until(() => sent().length === 2);
    expect(sent()[1]).toEqual({ playing: true, positionMs: 90_000 });
  });

  it("holds a transcode to the hold's own frame, not its 3 s allowance", async () => {
    const { s, port } = sync(wt(), { [`GET /watch-together/${uid(3)}`]: () => held() });
    port.isTranscoding = true;
    port.pos = 61_500;
    await s.poll();
    expect(port.seeks).toEqual([60_000]);
  });

  describe("correcting drift", () => {
    /** Starts one playing at 10 s now, whose held polls never answer. */
    const playing = (port: FakePort) => {
      const shared = wt({ playing: true, positionMs: 10_000 });
      const r = sync(
        shared,
        {
          [`GET /watch-together/${uid(3)}`]: (_b: unknown, url: URL) =>
            url.search.includes("afterVersion") ? new Promise(() => {}) : shared,
        },
        port,
      );
      void r.s.start();
      return r;
    };

    it("ticks only while the state it applied plays", async () => {
      vi.useFakeTimers();
      let answer: unknown = wt();
      const { s } = sync(wt(), {
        [`GET /watch-together/${uid(3)}`]: (_b: unknown, url: URL) =>
          url.search.includes("afterVersion") ? new Promise(() => {}) : answer,
      });
      void s.start();
      await vi.advanceTimersByTimeAsync(0);
      expect(vi.getTimerCount()).toBe(0);
      answer = wt({ playing: true, version: 2 });
      await s.sample();
      expect(vi.getTimerCount()).toBe(1);
      answer = wt({ positionMs: 5_000, version: 3 });
      await s.sample();
      expect(vi.getTimerCount()).toBe(0);
      answer = wt({ playing: true, positionMs: 5_000, version: 4 });
      await s.sample();
      expect(vi.getTimerCount()).toBe(1);
      answer = json({ code: "not_found", message: "gone" }, 404);
      await s.sample();
      expect(s.stopped).toBe(true);
      expect(vi.getTimerCount()).toBe(0);
    });

    it("leaves a buffering player be until it can play", async () => {
      vi.useFakeTimers();
      const port = new FakePort();
      let loaded: "buffering" | "ready" = "buffering";
      port.loaded = () => loaded;
      port.isPaused = false;
      port.pos = 10_000;
      const { s } = playing(port);
      await vi.advanceTimersByTimeAsync(5_000);
      expect(port.seeks).toEqual([]);
      loaded = "ready";
      await vi.advanceTimersByTimeAsync(1_000);
      expect(port.seeks).toEqual([16_000]);
      s.stop();
    });

    it("aims ahead by the lag its last seek left, so a seek that resumes late is not repeated", async () => {
      vi.useFakeTimers();
      const port = new ClockPort();
      port.lagMs = 1_200;
      port.isPaused = false;
      port.pos = 8_000;
      const { s } = playing(port);
      await vi.advanceTimersByTimeAsync(30_000);
      // At 0 s 2 s behind, at 3 s the 1.2 s the seek left; then in step.
      expect(port.seeks).toEqual([10_000, 14_200]);
      expect(Math.abs(port.ms() - s.expected())).toBeLessThan(10);
      s.stop();
    });

    it("never aims so far ahead that its own seek reads as the viewer's", async () => {
      vi.useFakeTimers();
      const port = new ClockPort();
      port.lagMs = 5_000;
      port.isPaused = false;
      port.pos = 8_000;
      const { s } = playing(port);
      port.seeked = () => s.local();
      await vi.advanceTimersByTimeAsync(12_000);
      expect(port.seeks.length).toBeGreaterThan(2);
      expect(calls.filter((c) => c.key.endsWith("/state"))).toEqual([]);
      s.stop();
    });

    it("leaves a seek to settle on an answer that does not move the shared position", async () => {
      vi.useFakeTimers();
      const port = new FakePort();
      port.isPaused = false;
      port.pos = 50_000;
      // Its seek lands 2.5 s later; until then it reads where it was.
      port.seek = (ms) => port.seeks.push(ms) && setTimeout(() => (port.pos = ms), 2_500);
      const hold = held();
      const { s } = sync(
        wt({ playing: true, positionMs: 50_000 }),
        {
          [`GET /watch-together/${uid(3)}`]: () => hold,
          [`PUT /watch-together/${uid(3)}/readiness`]: () => hold,
        },
        port,
      );
      await s.poll();
      await vi.advanceTimersByTimeAsync(0);
      expect(port.seeks).toEqual([60_000]);
      // While a hold is in progress a held poll answers every 2 s, changed or not.
      await vi.advanceTimersByTimeAsync(2_000);
      await s.poll();
      expect(port.seeks).toEqual([60_000]);
      await vi.advanceTimersByTimeAsync(2_000);
      port.pos = 64_000;
      await s.poll();
      expect(port.seeks).toEqual([60_000, 60_000]);
    });
  });

  it("holds each poll with the version it has", async () => {
    const { s } = sync(wt({ version: 4 }), {
      [`GET /watch-together/${uid(3)}`]: () => wt({ version: 4 }),
    });
    await s.poll();
    expect(calls[0].query).toBe("?afterVersion=4&waits=true");
  });

  it("reports its latest quick round trip on held polls and actions, and nothing before it has one", async () => {
    const { s, port } = sync(wt({ playing: true, positionMs: 5000 }), {
      [`GET /watch-together/${uid(3)}`]: () => wt({ playing: true, positionMs: 5000 }),
      [`PUT /watch-together/${uid(3)}/state`]: () =>
        wt({ playing: false, positionMs: 7000, version: 2 }),
    });
    await s.poll();
    expect(calls[0].query).toBe("?afterVersion=1&waits=true");
    await s.sample();
    expect(calls[1].query).toBe("?waits=true");
    await s.poll();
    expect(calls[2].query).toMatch(/^\?afterVersion=1&rttMs=\d+&waits=true$/);
    await wait(30); // a change still ahead by a few ms is met, not sent over
    port.isPaused = true;
    port.pos = 7000;
    s.local();
    await until(() => s.wt.version === 2);
    expect(calls[3].query).toMatch(/^\?rttMs=\d+&waits=true$/);
  });

  it("asks again at once when a hold ran out", async () => {
    let held = 0;
    const { s } = sync(wt(), {
      [`GET /watch-together/${uid(3)}`]: async (_b: unknown, url: URL) => {
        if (!url.search.includes("afterVersion")) return wt();
        held++;
        if (held === 1) await wait(1100);
        return wt();
      },
    });
    const run = s.start();
    // Three samples, a hold of 1.1 s, then the next hold with no gap.
    await until(() => calls.filter((c) => c.query.includes("afterVersion")).length >= 2, 1800);
    s.stop();
    await run;
    expect(held).toBeGreaterThanOrEqual(2);
  });

  describe("after a failed poll", () => {
    const failure = (status: number, headers: Record<string, string> = {}) =>
      new Response(JSON.stringify({ code: "unavailable", message: "down" }), {
        status,
        headers: { "content-type": "application/json", ...headers },
      });
    /** Starts one whose held polls answer each in turn, the last for the rest; the gaps between them, in ms, after ms. */
    const gaps = async (ms: number, ...answers: (() => unknown)[]) => {
      vi.useFakeTimers();
      const at: number[] = [];
      const { s } = sync(wt(), {
        [`GET /watch-together/${uid(3)}`]: (_b: unknown, url: URL) => {
          if (!url.search.includes("afterVersion")) return wt();
          at.push(Date.now());
          return (answers.length > 1 ? answers.shift()! : answers[0])();
        },
      });
      const run = s.start();
      await vi.advanceTimersByTimeAsync(ms);
      s.stop();
      await vi.advanceTimersByTimeAsync(30_000);
      await run;
      return at.slice(1).map((t, i) => t - at[i]);
    };
    const down = () => failure(503);

    it("waits twice as long after each in a row, up to 30 s, and 1 s again once one answers", async () => {
      const fails = Array<() => unknown>(8).fill(down);
      expect(await gaps(125_000, ...fails, () => wt(), down)).toEqual([
        1_000, 2_000, 4_000, 8_000, 16_000, 30_000, 30_000, 30_000, 1_000, 1_000, 2_000,
      ]);
    });

    it("waits as long as a 429's Retry-After asks", async () => {
      expect(await gaps(22_000, () => failure(429, { "Retry-After": "20" }), down)).toEqual([
        20_000, 2_000,
      ]);
    });
  });

  it("tells of an answer only when its version, status, hold or members changed", async () => {
    const hold = (status: HoldRow["status"]) => ({
      hold: {
        id: HOLD,
        positionMs: 0,
        devices: [{ accountId: uid(1), name: "Bea", status, thisDevice: true }],
      },
    });
    const gone = { ...HELGA, present: false };
    let answer: Together | undefined = wt(hold("opening"));
    const { s, seen } = sync(wt(hold("opening")), {
      [`GET /watch-together/${uid(3)}`]: () =>
        answer ?? json({ code: "not_found", message: "gone" }, 404),
    });
    await s.poll();
    expect(seen).toEqual([]);
    // A hold row turns not_responding, and a member not present, with no new version.
    answer = wt(hold("not_responding"));
    await s.poll();
    answer = wt({ ...hold("not_responding"), members: [gone, BEA] });
    await s.poll();
    await s.poll();
    answer = wt({ ...hold("not_responding"), members: [gone, BEA], version: 2 });
    await s.poll();
    answer = undefined;
    await s.poll();
    expect(
      seen.map((w) => [w.version, w.status, w.hold?.devices[0].status, w.members[0].present]),
    ).toEqual([
      [1, "joined", "not_responding", true],
      [1, "joined", "not_responding", false],
      [2, "joined", "not_responding", false],
      [2, "ended", "not_responding", false],
    ]);
  });

  it("aborts its held poll when it stops", async () => {
    const { s, requests } = sync(wt(), {
      [`GET /watch-together/${uid(3)}`]: () => new Promise(() => {}),
    });
    const polled = s.poll();
    await until(() => requests.length === 1);
    s.stop();
    expect(requests[0].signal.aborted).toBe(true);
    expect(await polled).toBe(false);
  });

  it("applies a change at its instant on the server's clock", async () => {
    const { s, port } = sync(wt(), {
      [`GET /watch-together/${uid(3)}`]: () =>
        wt({
          playing: true,
          positionMs: 30_000,
          effectiveAtMs: Date.now() + 10_000 + 150,
          version: 2,
        }),
    });
    s.offset = 10_000;
    await s.poll();
    expect(port.isPaused).toBe(true);
    await until(() => !port.isPaused);
    expect(port.seeks.length).toBe(1);
    expect(Math.abs(port.seeks[0] - 30_000)).toBeLessThan(100);
  });

  it("estimates the server's clock from the quickest round trip", async () => {
    const { s } = sync(wt(), {
      [`GET /watch-together/${uid(3)}`]: () => wt({ serverTimeMs: Date.now() + 60_000 }),
    });
    await s.sample();
    expect(Math.abs(s.offset - 60_000)).toBeLessThan(100);
  });

  it("sends the viewer's pause with its position, and nothing for a change that follows the shared state", async () => {
    const { s, port } = sync(wt({ playing: true, positionMs: 5000 }), {
      [`PUT /watch-together/${uid(3)}/state`]: () =>
        wt({ playing: false, positionMs: 7000, version: 2 }),
    });
    port.isPaused = false;
    port.pos = 5000;
    s.local();
    expect(calls.length).toBe(0);

    port.isPaused = true;
    port.pos = 7000;
    s.local();
    await until(() => s.wt.version === 2);
    expect(calls.map((c) => c.key)).toEqual([`PUT /watch-together/${uid(3)}/state`]);
    expect(calls[0].body).toEqual({ playing: false, positionMs: 7000 });
  });

  it("holds the viewer's own play for the instant both start at", async () => {
    const { s, port } = sync(wt({ positionMs: 5000 }), {
      [`PUT /watch-together/${uid(3)}/state`]: () =>
        wt({ playing: true, positionMs: 5000, effectiveAtMs: Date.now() + 200, version: 2 }),
    });
    port.isPaused = false;
    port.pos = 5000;
    s.local();
    expect(port.isPaused).toBe(true);
    await until(() => s.wt.version === 2);
    expect(calls[0].body).toEqual({ playing: true, positionMs: 5000 });
    expect(port.isPaused).toBe(true);
    await until(() => !port.isPaused);
  });

  it("sends a seek of more than 2 s while playing", async () => {
    const { s, port } = sync(wt({ playing: true, positionMs: 5000 }), {
      [`PUT /watch-together/${uid(3)}/state`]: () =>
        wt({ playing: true, positionMs: 90_000, version: 2 }),
    });
    port.isPaused = false;
    port.pos = 90_000;
    s.local();
    await until(() => s.wt.version === 2);
    expect(calls[0].body).toEqual({ playing: true, positionMs: 90_000 });
  });

  it("leaves a failed send to the next poll, which sees that it ended", async () => {
    const { s, port, seen } = sync(wt({ playing: true }), {});
    port.isPaused = true;
    s.local();
    await wait(50);
    expect(calls.map((c) => c.key)).toEqual([`PUT /watch-together/${uid(3)}/state`]);
    await s.poll();
    expect(seen.at(-1)!.status).toBe("ended");
  });

  it("ignores an answer older than one it has", async () => {
    const { s, port } = sync(wt({ version: 5, playing: false }), {
      [`GET /watch-together/${uid(3)}`]: () => wt({ version: 4, playing: true }),
    });
    await s.poll();
    expect(port.isPaused).toBe(true);
    expect(s.wt.version).toBe(5);
  });

  it("follows the shared state and sends the viewer's own play while alone in it", async () => {
    const alone = waiting({ members: [BEA], positionMs: 4000 });
    const { s, port } = sync(alone, {
      [`GET /watch-together/${uid(3)}`]: () => ({ ...alone, version: 2 }),
      [`PUT /watch-together/${uid(3)}/state`]: () =>
        waiting({ members: [BEA], version: 3, playing: true, started: true, positionMs: 4000 }),
    });
    port.isPaused = false;
    port.pos = 4000;
    await s.poll();
    expect(port.isPaused).toBe(true);

    port.isPaused = false;
    s.local();
    await until(() => s.wt.version === 3);
    expect(calls.find((c) => c.key.startsWith("PUT"))!.body).toEqual({
      playing: true,
      positionMs: 4000,
    });
    await until(() => !port.isPaused);
  });

  it("ends and stops polling when the server no longer knows it", async () => {
    const { s, seen } = sync(wt(), {});
    await s.poll();
    expect(seen.at(-1)!.status).toBe("ended");
    await s.poll();
    expect(calls.length).toBe(1);
  });

  it("extrapolates the position while playing", () => {
    const { s } = sync(wt({ playing: true, positionMs: 1000 }), {});
    expect(s.expected(Date.now() + 3000)).toBeGreaterThanOrEqual(3990);
  });
});

describe("others", () => {
  it("names the other members, the profile's own other device by its device name", () => {
    expect(others(wt(), uid(1))).toEqual(["Helga"]);
    const here = { ...BEA, deviceName: "Laptop", thisDevice: true };
    const there = { ...BEA, deviceName: "Living Room", thisDevice: false };
    expect(others(wt({ members: [HELGA, here, JASON, there] }), uid(1))).toEqual([
      "Helga",
      "Jason",
      "Living Room",
    ]);
    expect(others(wt({ status: "waiting", members: [here] }), uid(1))).toEqual([]);
  });

  it("lists names as a sentence does", () => {
    expect(listed([])).toBe("");
    expect(listed(["Helga"])).toBe("Helga");
    expect(listed(["Helga", "Jason"])).toBe("Helga and Jason");
    expect(listed(["Helga", "Jason", "Wren"])).toBe("Helga, Jason and Wren");
  });

  it("is not in one that only the profile's other device is in", async () => {
    const there = { ...BEA, deviceName: "Living Room", thisDevice: false };
    const waits = wt({ status: "waiting", members: [there] });
    const api = createApi({
      baseUrl: "http://x/api/v2",
      fetch: mockFetch({ "GET /watch-together": page([waits]) }),
    });
    expect(await findTogether(api, uid(10), uid(1))).toBeUndefined();
  });
});

describe("HOLD_DETAILS", () => {
  it("words every hold status", () => {
    expect(HOLD_DETAILS).toEqual({
      opening: "opening the player",
      starting: "starting the stream",
      buffering: "buffering",
      ready: "ready",
      not_responding: "not responding",
    });
  });
});
