// The pieces most viewer pages are built of: a title's poster tile with its watched dot, a
// back link, and a labeled section.
import type { ComponentProps, ReactNode } from "react";
import { Link } from "react-router";
import type { Schemas } from "@rabbit-ears/core";
import { artKey, placeholderKind } from "@rabbit-ears/core/artwork";
import { title } from "@rabbit-ears/core/data";
import { episodeSubOut, movieSub, showSub } from "@rabbit-ears/core/format";
import { stepLabel, watchIcon, type WatchStep } from "@rabbit-ears/core/watched";
import { Art, Icon } from "@rabbit-ears/web-ui";

type Item = Schemas["Item"];

/**
 * The subline of an item as a tile out of context shows it: a movie's, a show's, an episode's
 * with its show's name. seasons gives a show's season count when known.
 */
export const captionOf = (i: Item, seasons?: number) =>
  i.kind === "movie"
    ? movieSub(i)
    : i.kind === "episode"
      ? episodeSubOut(i, i.showTitle)
      : showSub(i, seasons);

/** A step's mark: a full dot at 0, a ring with a wedge of what is left partly, a ring at 100. */
export const WatchIcon = ({ step, size = 16 }: { step: WatchStep; size?: number }) => (
  <Icon name={watchIcon(step)} size={size} />
);

/** The mark on a tile's art, named by how much is watched; none once watched. */
export function WatchDot({ step }: { step: WatchStep }) {
  if (step >= 100) return null;
  return (
    <span className="dot" role="img" aria-label={stepLabel(step)}>
      <WatchIcon step={step} size={10} />
    </span>
  );
}

/** The bar along an art's foot for a resume at fraction of the runtime, named for assistive tech. */
export function WatchedBar({ fraction }: { fraction: number }) {
  const pct = Math.min(100, Math.max(0, fraction * 100));
  return (
    <div className="bar" role="img" aria-label={`${Math.round(fraction * 100)} percent watched`}>
      <div style={{ width: `${pct}%` }} />
    </div>
  );
}

/**
 * A poster linking to the item's details, title and caption beneath; mark is drawn over its
 * art, and a fraction adds the bar of a resume. link adds to the anchor, as selection does.
 */
export function Tile({
  item,
  caption,
  mark,
  fraction,
  link,
}: {
  item: Item;
  caption: string;
  mark?: ReactNode;
  fraction?: number;
  link?: Omit<ComponentProps<typeof Link>, "to" | "className">;
}) {
  return (
    <Link className="poster" to={`/${item.kind}/${item.id}`} data-id={item.id} {...link}>
      <Art
        id={item.id}
        src={artKey(item)}
        kind={placeholderKind(item.kind)}
        cls="p"
        exposed={fraction !== undefined}
      >
        {mark}
        {fraction === undefined ? null : <WatchedBar fraction={fraction} />}
      </Art>
      <b>{title(item)}</b>
      <span className="sub">{caption}</span>
    </Link>
  );
}

export function BackLink({ to, children }: { to: string; children: ReactNode }) {
  return (
    <Link className="back" to={to}>
      <Icon name="chevron-left" size={16} />
      {children}
    </Link>
  );
}

export function Section({ label, children }: { label: string; children: ReactNode }) {
  return <section aria-label={label}>{children}</section>;
}
