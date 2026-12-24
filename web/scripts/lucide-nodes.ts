// How an entry of packages/web-ui/lucide-icons.json becomes a generated icon. An entry is a Lucide
// name, optionally followed by :filled, then :mirrored, then :wedge-N; the generated name joins its
// parts with dashes ("play:filled" is "play-filled"). :wedge-N, N from 1 to 99, lays over the
// icon's first circle a filled wedge of the share a watch step of N leaves: the circle cleared
// clockwise from 12 o'clock through N percent of a turn.
export type Element = [tag: string, attrs: Record<string, string>, children?: Element[]];
export type Nodes = Record<string, Element[]>;

/** The elements of a filled icon that stay stroke-only: contrast's circle encloses the half the fill shades. */
const OUTLINED: Record<string, number[]> = { contrast: [0] };

const SPEC = /^([a-z0-9-]+)(:filled)?(:mirrored)?(?::wedge-(\d+))?$/;
const FILLABLE = new Set(["circle", "rect", "ellipse", "polygon"]);

/** Whether every subpath of a path's data ends in z. */
const closed = (d: string) => d.split(/(?=[Mm])/).every((sub) => /[zZ]\s*$/.test(sub));

const split = (spec: string) => {
  const m = SPEC.exec(spec);
  if (!m)
    throw new Error(
      `${spec}: an icon is a Lucide name, then optionally :filled, then :mirrored, then :wedge-N`,
    );
  return {
    base: m[1],
    filled: !!m[2],
    mirrored: !!m[3],
    wedge: m[4] === undefined ? undefined : Number(m[4]),
  };
};

/** A coordinate as Lucide writes one: at most three decimals, no trailing zeros. */
const coord = (n: number) => String(Number(n.toFixed(3)));

/** The wedge of circle c that step percent cleared clockwise from 12 o'clock leaves. */
function wedgeOf(spec: string, step: number, c: Element | undefined): Element {
  if (step < 1 || step > 99) throw new Error(`${spec}: a wedge is 1 to 99`);
  if (!c) throw new Error(`${spec}: a wedge needs a circle to lie over`);
  const [cx, cy, r] = [c[1].cx, c[1].cy, c[1].r].map(Number);
  const a = (2 * Math.PI * step) / 100;
  const [x, y] = [coord(cx + r * Math.sin(a)), coord(cy - r * Math.cos(a))];
  const large = step < 50 ? 1 : 0;
  const d = `M${cx} ${cy} L${x} ${y} A${r} ${r} 0 ${large} 1 ${cx} ${cy - r} Z`;
  return ["path", { d, fill: "currentColor" }];
}

export const iconName = (spec: string) => spec.replaceAll(":", "-");

/** The Lucide icon an entry is drawn from. */
export const baseName = (spec: string) => split(spec).base;

/** Whether a point lies strictly inside a rect or circle, the shapes a cut-out can sit in. */
function encloses([tag, a]: Element, [x, y]: [number, number]) {
  if (tag === "rect") {
    const [left, top] = [Number(a.x ?? 0), Number(a.y ?? 0)];
    return x > left && x < left + Number(a.width) && y > top && y < top + Number(a.height);
  }
  if (tag === "circle") return Math.hypot(x - Number(a.cx), y - Number(a.cy)) < Number(a.r);
  return false;
}

/** Where an open shape's outline starts. */
const startOf = ([tag, a]: Element): [number, number] => {
  if (tag === "line") return [Number(a.x1), Number(a.y1)];
  const [x, y] = (a.d ?? a.points).match(/-?\d*\.?\d+/g)!.map(Number);
  return [x, y];
};

/** The elements of the icon an entry names, drawn from the elements of its Lucide icon. */
export function iconElements(spec: string, elements: Element[]): Element[] {
  const { base, filled, mirrored, wedge } = split(spec);
  if (wedge !== undefined) {
    const drawn = iconElements(spec.replace(/:wedge-\d+$/, ""), elements);
    return [
      ...drawn,
      wedgeOf(
        spec,
        wedge,
        elements.find(([tag]) => tag === "circle"),
      ),
    ];
  }
  const isClosed = ([tag, attrs]: Element) =>
    FILLABLE.has(tag) || (tag === "path" && closed(attrs.d));
  const isShape = (el: Element, i: number) => isClosed(el) && !OUTLINED[base]?.includes(i);
  // An open shape inside a filled one is cut out of its fill, so a tick shows the page through it.
  const holes = new Map<number, Element[]>();
  const cutOut = new Set<number>();
  if (filled) {
    elements.forEach((el, i) => {
      if (isClosed(el)) return;
      const home = elements.findIndex((h, j) => isShape(h, j) && encloses(h, startOf(el)));
      if (home < 0) return;
      cutOut.add(i);
      holes.set(home, [...(holes.get(home) ?? []), [el[0], { ...el[1], stroke: "black" }]]);
    });
  }
  return elements.flatMap((el, i): Element[] => {
    if (cutOut.has(i)) return [];
    const next = { ...el[1] };
    const cuts = holes.get(i);
    if (filled && isShape(el, i)) next.fill = "currentColor";
    if (cuts) next.mask = "url(#knockout)";
    if (mirrored) next.transform = "matrix(-1 0 0 1 24 0)";
    if (!cuts) return [[el[0], next]];
    const mask: Element = [
      "mask",
      { id: "knockout", maskUnits: "userSpaceOnUse", x: "0", y: "0", width: "24", height: "24" },
      [["rect", { width: "24", height: "24", fill: "white", stroke: "none" }], ...cuts],
    ];
    return [mask, [el[0], next]];
  });
}

/** The entries whose icons no source names, quoted, as a string. */
export const unusedIcons = (specs: string[], source: string) =>
  specs.filter((spec) => !source.includes(JSON.stringify(iconName(spec))));
