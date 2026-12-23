// How an entry of packages/web-ui/lucide-icons.json becomes a generated icon. An entry is a Lucide
// name, optionally followed by :filled and then :mirrored; the generated name joins its parts
// with dashes ("play:filled" is "play-filled").
export type Element = [tag: string, attrs: Record<string, string>];
export type Nodes = Record<string, Element[]>;

/** The elements of a filled icon that stay stroke-only: contrast's circle encloses the half the fill shades. */
const OUTLINED: Record<string, number[]> = { contrast: [0] };

const SPEC = /^([a-z0-9-]+)(:filled)?(:mirrored)?$/;
const FILLABLE = new Set(["circle", "rect", "ellipse", "polygon"]);

/** Whether every subpath of a path's data ends in z. */
const closed = (d: string) => d.split(/(?=[Mm])/).every((sub) => /[zZ]\s*$/.test(sub));

const split = (spec: string) => {
  const m = SPEC.exec(spec);
  if (!m)
    throw new Error(`${spec}: an icon is a Lucide name, then optionally :filled, then :mirrored`);
  return { base: m[1], filled: !!m[2], mirrored: !!m[3] };
};

export const iconName = (spec: string) => spec.replaceAll(":", "-");

/** The Lucide icon an entry is drawn from. */
export const baseName = (spec: string) => split(spec).base;

/** The elements of the icon an entry names, drawn from the elements of its Lucide icon. */
export function iconElements(spec: string, elements: Element[]): Element[] {
  const { base, filled, mirrored } = split(spec);
  return elements.map(([tag, attrs], i) => {
    const next = { ...attrs };
    const shape = FILLABLE.has(tag) || (tag === "path" && closed(attrs.d));
    if (filled && shape && !OUTLINED[base]?.includes(i)) next.fill = "currentColor";
    if (mirrored) next.transform = "matrix(-1 0 0 1 24 0)";
    return [tag, next];
  });
}

/** The entries whose icons no source names, quoted, as a string. */
export const unusedIcons = (specs: string[], source: string) =>
  specs.filter((spec) => !source.includes(JSON.stringify(iconName(spec))));
