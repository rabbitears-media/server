// Windowing for a grid of tiles whose rows differ in height: only the rows near the viewport are
// mounted, and padding the height of the rest keeps the scrollbar and the page's foot where they
// would be with every row drawn. Row heights are measured as rows mount; unmeasured rows count
// as the average of those measured.
import { useCallback, useEffect, useLayoutEffect, useRef, useState, type RefObject } from "react";

/** Lists shorter than this are drawn whole. */
const MIN = 100;
/** Titles mounted before the first measure. */
const FIRST = 40;

/**
 * The rows to mount, first through last exclusive, for a view of height view whose top is top
 * into the grid: those from a screen above to a screen below, and always row keep. before and
 * after are the heights of the rows left out above and below; height(row) includes the gap.
 */
export function windowRows(
  rows: number,
  height: (row: number) => number,
  top: number,
  view: number,
  keep?: number,
) {
  const tops = new Float64Array(rows + 1);
  for (let r = 0; r < rows; r++) tops[r + 1] = tops[r] + height(r);
  let first = 0;
  while (first < rows && tops[first + 1] <= top - view) first++;
  let last = first;
  while (last < rows && tops[last] < top + 2 * view) last++;
  if (keep !== undefined && keep < rows) {
    first = Math.min(first, keep);
    last = Math.max(last, keep + 1);
  }
  return { first, last, before: tops[first], after: tops[rows] - tops[last] };
}

interface Win {
  /** The titles mounted, from through to exclusive; from is a multiple of cols once measured. */
  from: number;
  to: number;
  before: number;
  after: number;
  cols: number;
}

/**
 * Which titles of count the grid in ref mounts, and the padding that stands for the rest.
 * Where nothing can be measured, as with no layout, every title is mounted.
 */
export function useWindowedRows(count: number, ref: RefObject<HTMLElement | null>) {
  const [win, setWin] = useState<Win>({
    from: 0,
    to: Math.min(count, FIRST),
    before: 0,
    after: 0,
    cols: 0,
  });
  const latest = useRef(win);
  const seen = useRef({ key: "", average: 0, rows: new Map<number, number>() });

  const update = useCallback(() => {
    const el = ref.current;
    if (!el || count < MIN) return;
    const move = (next: Win) => {
      const w = latest.current;
      const same =
        next.from === w.from &&
        next.to === w.to &&
        next.cols === w.cols &&
        Math.abs(next.before - w.before) < 0.5 &&
        Math.abs(next.after - w.after) < 0.5;
      if (!same) setWin(next);
    };
    const style = getComputedStyle(el);
    const cols = /^\d/.test(style.gridTemplateColumns)
      ? style.gridTemplateColumns.split(" ").length
      : 0;
    const gap = parseFloat(style.rowGap) || 0;
    const w = latest.current;
    const known = seen.current;
    const key = `${cols}/${el.clientWidth}`;
    if (key !== known.key) {
      known.key = key;
      known.rows.clear();
    }
    // The mounted titles fill rows from the first, which is a row's start when from is.
    if (cols && w.from % cols === 0) {
      const now = new Map<number, number>();
      [...el.children].forEach((tile, i) => {
        const row = Math.floor((w.from + i) / cols);
        const h = (tile as HTMLElement).offsetHeight + gap;
        if (h > gap) now.set(row, Math.max(now.get(row) ?? 0, h));
      });
      now.forEach((h, row) => known.rows.set(row, h));
    }
    if (!known.rows.size) return move({ from: 0, to: count, before: 0, after: 0, cols: 0 });
    known.average = [...known.rows.values()].reduce((a, b) => a + b, 0) / known.rows.size;
    const focused = [...el.children].findIndex((tile) => tile.contains(document.activeElement));
    const r = windowRows(
      Math.ceil(count / cols),
      (row) => known.rows.get(row) ?? known.average,
      Math.max(0, -el.getBoundingClientRect().top),
      window.innerHeight,
      focused < 0 || w.from % cols ? undefined : Math.floor((w.from + focused) / cols),
    );
    move({
      from: r.first * cols,
      to: Math.min(count, r.last * cols),
      before: r.before,
      after: r.after,
      cols,
    });
  }, [count, ref]);

  // Every render measures the rows it mounted, before they are painted.
  useLayoutEffect(() => {
    latest.current = win;
    update();
  });

  useEffect(() => {
    let frame = 0;
    const later = () => {
      cancelAnimationFrame(frame);
      frame = requestAnimationFrame(update);
    };
    window.addEventListener("scroll", later, { passive: true });
    window.addEventListener("resize", later);
    return () => {
      cancelAnimationFrame(frame);
      window.removeEventListener("scroll", later);
      window.removeEventListener("resize", later);
    };
  }, [update]);

  if (count < MIN) return { from: 0, to: count, style: undefined };
  const to = Math.min(win.to, count);
  const style =
    win.before || win.after ? { paddingTop: win.before, paddingBottom: win.after } : undefined;
  return { from: Math.min(win.from, to), to, style };
}
