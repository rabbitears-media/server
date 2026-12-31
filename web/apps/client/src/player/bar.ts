/**
 * What the seek bar and clock show. The element reads 0 until it has loaded and moved to where
 * the stream was attached, so the pending start stands in until it reports a position.
 */
export function barAt(o: { elementMs: number; pendingMs?: number; durationS: number }) {
  const ms = o.pendingMs !== undefined && o.elementMs === 0 ? o.pendingMs : o.elementMs;
  return { c: ms / 1000, d: o.durationS, ms };
}

export type Bar = ReturnType<typeof barAt>;

/**
 * The bar as the player last painted it. get reads the latest; subscribers hear only of a new
 * whole second or length, which is all the clock shows, and nothing while the page is hidden.
 */
export function playhead(first: Bar) {
  let at = first;
  let told = first;
  const subs = new Set<() => void>();
  return {
    get: () => at,
    subscribe(f: () => void) {
      subs.add(f);
      return () => void subs.delete(f);
    },
    set(b: Bar) {
      at = b;
      if (document.visibilityState === "hidden") return;
      if (Math.floor(b.c) === Math.floor(told.c) && b.d === told.d) return;
      told = b;
      subs.forEach((f) => f());
    },
  };
}

/** What the seek bar shows under the pointer, held outside the player so a hover draws only it. */
export type Hover = {
  card?: { left: number; time: string; chapter: string; ratio?: string };
  seg?: { left: string; width: string };
};

export function hoverStore() {
  let at: Hover = {};
  const subs = new Set<() => void>();
  return {
    get: () => at,
    subscribe(f: () => void) {
      subs.add(f);
      return () => void subs.delete(f);
    },
    set(next: Hover) {
      at = next;
      subs.forEach((f) => f());
    },
  };
}
