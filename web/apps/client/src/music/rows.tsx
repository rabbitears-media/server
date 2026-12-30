// A song-like row of a track list, and the reordering of rows by drag or by Alt and an arrow.
import {
  useEffect,
  useRef,
  useState,
  useSyncExternalStore,
  type DragEvent,
  type KeyboardEvent,
  type ReactNode,
} from "react";
import { clock } from "@rabbit-ears/core/format";
import { Icon } from "@rabbit-ears/web-ui";

export const time = (ms?: number) => (ms ? clock(ms / 1000) : "");

export interface RowProps {
  /** Marks the row for selection, and keys it to the song. */
  id?: string;
  n?: string;
  art?: ReactNode;
  title: string;
  sub?: string;
  ms?: number;
  /** The row the engine is on. */
  playing?: boolean;
  onPlay: () => void;
  onRemove?: () => void;
  /** Controls after the time, beside the play button so a click on them plays nothing. */
  end?: ReactNode;
  /** Drag and key handlers from useReorder. */
  reorder?: ReturnType<ReturnType<typeof useReorder>["props"]>;
  selection?: Record<string, unknown>;
}

/** One song-like row: a button that plays it, an optional remove, and end controls. */
export function SongRow({
  id,
  n,
  art,
  title,
  sub,
  ms,
  playing,
  onPlay,
  onRemove,
  end,
  reorder,
  selection,
}: RowProps) {
  const over = useIsOver(reorder?.over.store, reorder?.over.i ?? -1);
  return (
    <li
      className={`qrow${over ? " over" : ""}`}
      data-id={id}
      aria-current={playing === undefined ? undefined : playing ? "true" : "false"}
      {...reorder?.li}
      {...selection}
    >
      <button
        type="button"
        className="tr"
        onClick={onPlay}
        aria-keyshortcuts={reorder ? "Alt+ArrowUp Alt+ArrowDown" : undefined}
      >
        {n !== undefined ? <span className="n">{n}</span> : null}
        {art}
        <b>
          {title}
          {sub ? <span className="sub">{sub}</span> : null}
        </b>
        <span className="t">{time(ms)}</span>
      </button>
      {onRemove ? (
        <button
          type="button"
          className="pb"
          aria-label={`Remove ${title}`}
          title="Remove"
          onClick={onRemove}
        >
          <Icon name="x" size={16} />
        </button>
      ) : null}
      {end}
    </li>
  );
}

/**
 * The row a drag is over. It lives outside the list so that only the two rows that gain or lose
 * the mark redraw, not every row.
 */
export function useDragOver() {
  const [store] = useState(() => {
    let at = -1;
    const subs = new Set<() => void>();
    return {
      at: () => at,
      set(i: number) {
        if (i === at) return;
        at = i;
        subs.forEach((f) => f());
      },
      subscribe: (f: () => void) => (subs.add(f), () => void subs.delete(f)),
    };
  });
  return store;
}
export type DragOver = ReturnType<typeof useDragOver>;

const never = () => () => {};
/** Whether row i is the one a drag is over; false without a store. */
export const useIsOver = (store: DragOver | undefined, i: number) =>
  useSyncExternalStore(store ? store.subscribe : never, () => store?.at() === i);

/**
 * Rows that move by drag, or by Alt+Up and Alt+Down; move gets indexes into the rows. The result
 * never changes, so rows given it need not redraw when the list does.
 */
export function useReorder(count: number, move: (from: number, to: number) => void) {
  const latest = useRef({ count, move });
  useEffect(() => void (latest.current = { count, move }));
  const over = useDragOver();
  const [handle] = useState(() => {
    let from = -1;
    const props = (i: number) => ({
      over: { store: over, i },
      li: {
        draggable: true,
        onDragStart: (e: DragEvent) => {
          from = i;
          // Firefox starts a drag only with data set.
          e.dataTransfer?.setData("text/plain", "");
        },
        onDragOver: (e: DragEvent) => (e.preventDefault(), over.set(i)),
        onDragLeave: () => over.at() === i && over.set(-1),
        onDrop: (e: DragEvent) => {
          e.preventDefault();
          over.set(-1);
          if (from >= 0 && from !== i) latest.current.move(from, i);
          from = -1;
        },
        onKeyDown: (e: KeyboardEvent) => {
          const to = !e.altKey
            ? -1
            : e.key === "ArrowUp"
              ? i - 1
              : e.key === "ArrowDown"
                ? i + 1
                : -1;
          if (to < 0 || to >= latest.current.count) return;
          e.preventDefault();
          latest.current.move(i, to);
        },
      },
    });
    return { props };
  });
  return handle;
}
