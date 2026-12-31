// Artwork: an image the data carries, drawn under a tile's other content and over its color,
// with its kind's placeholder icon until the image has loaded, and for good when it has none.
// Images go by the media cookie, and the browser's HTTP cache keeps them.
import { useState, type CSSProperties, type ReactNode } from "react";
import { serverUrl, type Schemas } from "@rabbit-ears/core";
import { color } from "@rabbit-ears/core/data";
import { artAtWidth, type PlaceholderKind } from "@rabbit-ears/core/artwork";
import { Icon } from "./icon";
import type { LucideIconName } from "./lucide-icons.gen";

/** Addresses loaded since the page loaded, which the browser holds: a tile showing one again needs no placeholder. */
const shown = new Set<string>();

/** The Lucide icon each kind's placeholder draws. */
const PLACEHOLDERS: Record<PlaceholderKind, LucideIconName> = {
  movie: "film",
  show: "tv",
  album: "disc",
  artist: "mic-vocal",
  song: "eighth-note",
  channel: "tv-minimal-play",
  video: "square-play",
  playlist: "list-music",
  station: "radio",
  collection: "layers",
  person: "user",
};

/**
 * The widest each size class shows, in CSS pixels; a class not listed shows its image whole. A
 * fluid grid's column is under twice its minimum.
 */
const SHOWN: Record<string, number> = {
  th: 24,
  sq36: 36,
  sq40: 40,
  mini: 64,
  face: 88,
  thumb: 96,
  poster160: 160,
  avatar160: 160,
  thumb200: 200,
  face200: 200,
  poster220: 220,
  sq240: 240,
  p: 300,
  w: 300,
  sq: 316,
  sq360: 360,
  v: 460,
  still: 480,
  v480: 480,
  st: 520,
};

/** The web client is served by the server it calls, so that server makes the copies it asks for. */
const SAME_SERVER = { features: ["artwork-width"] };

/** path for a tile of size class cls: the narrowest copy that still fills it on this screen. */
const sizedFor = (path: string | undefined, cls: string) => {
  const shown = SHOWN[cls.split(" ")[0]];
  return shown
    ? artAtWidth(path, Math.ceil(shown * (globalThis.devicePixelRatio || 1)), SAME_SERVER)
    : path;
};

const reducedMotion = () =>
  typeof matchMedia === "function" && matchMedia("(prefers-reduced-motion: reduce)").matches;

/** The image and placeholder state of one piece of artwork at path, a server path. */
function useArt(path: string | undefined) {
  // The media cookie goes with every image request, so only the server's own paths load.
  const src = serverUrl(location.origin, path);
  const [loaded, setLoaded] = useState(() => !!src && shown.has(src));
  const [failed, setFailed] = useState(false);
  // Fading out, then gone; reduced motion skips the fade.
  const [ph, setPh] = useState<"in" | "out" | "gone">(() =>
    src && shown.has(src) ? "gone" : "in",
  );
  const img =
    src && !failed ? (
      <img
        className="artimg"
        alt=""
        loading="lazy"
        decoding="async"
        src={src}
        onLoad={() => {
          shown.add(src);
          setLoaded(true);
          if (reducedMotion()) return setPh("gone");
          setPh("out");
          setTimeout(() => setPh("gone"), 400);
        }}
        onError={() => setFailed(true)}
      />
    ) : null;
  return { img, painted: loaded && !failed, ph: failed || !src ? "in" : ph };
}

/**
 * A tile's art: `div.art.<cls>` in its id's color, its image or kind's placeholder, and over
 * them whatever children mark it.
 */
export function Art({
  id,
  src,
  kind,
  cls,
  style,
  exposed,
  children,
}: {
  /** Whose color shows under the image. */
  id: string;
  src?: string;
  kind?: PlaceholderKind;
  /** The art's size class: p, w, thumb, sq36, poster220. */
  cls: string;
  style?: CSSProperties;
  /** Leaves the art in the accessibility tree, as when its children are marks that name something. */
  exposed?: boolean;
  children?: ReactNode;
}) {
  const { img, painted, ph } = useArt(sizedFor(src, cls));
  return (
    <div
      className={`art ${cls}${painted ? " painted" : ""}`}
      aria-hidden={exposed ? undefined : "true"}
      style={{ background: color(id), ...style }}
      data-art={src}
      data-ph={kind}
    >
      {img}
      {kind && ph !== "gone" ? (
        <span className={`artph${ph === "out" ? " out" : ""}`}>
          <Icon name={PLACEHOLDERS[kind]} size={40} />
        </span>
      ) : null}
      {children}
    </div>
  );
}

/**
 * A profile's picture, the one drawn wherever a person appears: its initial on its color (its
 * id's when none is sent, as the server picks it), painted over with its Gravatar when the server
 * has one.
 */
export function Avatar({
  p,
  size,
}: {
  p: Pick<Schemas["Account"], "id" | "name" | "color" | "avatarUrl">;
  size: number;
}) {
  const { img, painted } = useArt(p.avatarUrl);
  return (
    <span
      className={`avatar${painted ? " painted" : ""}`}
      style={{
        width: size,
        height: size,
        background: p.color ?? color(p.id),
        fontSize: size * 0.42,
      }}
      aria-hidden="true"
      data-art={p.avatarUrl}
    >
      {img}
      {p.name.slice(0, 1).toUpperCase()}
    </span>
  );
}
