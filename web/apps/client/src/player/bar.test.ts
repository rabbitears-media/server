import { afterEach, describe, expect, it, vi } from "vitest";
import { barAt, playhead } from "./bar";

describe("barAt", () => {
  it("shows the pending start while the element still reads 0", () => {
    expect(barAt({ elementMs: 0, pendingMs: 90_000, durationS: 600 })).toEqual({
      c: 90,
      d: 600,
      ms: 90_000,
    });
  });

  it("shows the element once it has moved, whatever start is still pending", () => {
    expect(barAt({ elementMs: 95_500, pendingMs: 90_000, durationS: 600 })).toEqual({
      c: 95.5,
      d: 600,
      ms: 95_500,
    });
  });

  it("shows the element's position when no start is pending", () => {
    expect(barAt({ elementMs: 0, durationS: 600 })).toEqual({ c: 0, d: 600, ms: 0 });
  });
});

describe("playhead", () => {
  const bar = (c: number, d = 600) => ({ c, d, ms: c * 1000 });
  afterEach(() => void Reflect.deleteProperty(document, "visibilityState"));

  it("tells of a new whole second or length only, and always reads the latest", () => {
    const h = playhead(bar(10.1));
    const heard = vi.fn();
    h.subscribe(heard);
    h.set(bar(10.6));
    expect(heard).not.toHaveBeenCalled();
    expect(h.get()).toEqual(bar(10.6));
    h.set(bar(11.2));
    h.set(bar(11.2, 700));
    expect(heard).toHaveBeenCalledTimes(2);
  });

  it("tells nothing while the page is hidden, and what it missed once shown", () => {
    const h = playhead(bar(10));
    const heard = vi.fn();
    h.subscribe(heard);
    Object.defineProperty(document, "visibilityState", { configurable: true, value: "hidden" });
    h.set(bar(30));
    expect(heard).not.toHaveBeenCalled();
    Reflect.deleteProperty(document, "visibilityState");
    h.set(h.get());
    expect(heard).toHaveBeenCalledOnce();
  });

  it("stops telling a subscriber that has left", () => {
    const h = playhead(bar(10));
    const heard = vi.fn();
    h.subscribe(heard)();
    h.set(bar(20));
    expect(heard).not.toHaveBeenCalled();
  });
});
