import { expect, it } from "vitest";
import { baseName, iconElements, iconName, unusedIcons, type Element } from "./lucide-nodes.ts";

const padlock: Element[] = [
  ["rect", { width: "18", height: "11", x: "3", y: "11", rx: "2" }],
  ["path", { d: "M7 11V7a5 5 0 0 1 10 0v4" }],
];

it("leaves a plain entry as Lucide draws it", () => {
  expect(iconElements("lock", padlock)).toEqual(padlock);
});

it("fills the closed shapes of a filled entry and leaves open ones to their stroke", () => {
  const elements: Element[] = [
    ...padlock,
    ["path", { d: "M5 5v14l12-7zM20 4v16" }],
    ["path", { d: "M5 5v14l12-7zM20 4v16z" }],
    ["line", { x1: "1", x2: "2", y1: "1", y2: "2" }],
    ["polyline", { points: "1 1 2 2" }],
  ];
  expect(iconElements("lock:filled", elements).map(([, a]) => a.fill)).toEqual([
    "currentColor",
    undefined,
    undefined,
    "currentColor",
    undefined,
    undefined,
  ]);
});

it("mirrors every element of a mirrored entry about x = 12", () => {
  const out = iconElements("lock:mirrored", padlock);
  expect(out.map(([, a]) => a.transform)).toEqual([
    "matrix(-1 0 0 1 24 0)",
    "matrix(-1 0 0 1 24 0)",
  ]);
  expect(out.map(([, a]) => a.fill)).toEqual([undefined, undefined]);
});

it("fills only the half of contrast, mirrored", () => {
  const contrast: Element[] = [
    ["circle", { cx: "12", cy: "12", r: "10" }],
    ["path", { d: "M12 18a6 6 0 0 0 0-12z" }],
  ];
  const [ring, half] = iconElements("contrast:filled:mirrored", contrast);
  expect(ring[1].fill).toBeUndefined();
  expect(half[1].fill).toBe("currentColor");
  expect(half[1].transform).toBe("matrix(-1 0 0 1 24 0)");
});

it("lays over a wedge entry's circle the share a watch step leaves, from 12 o'clock clockwise", () => {
  const circle: Element[] = [["circle", { cx: "12", cy: "12", r: "10" }]];
  const wedge = (step: number) => iconElements(`circle:wedge-${step}`, circle);
  expect(wedge(25)).toEqual([
    ["circle", { cx: "12", cy: "12", r: "10" }],
    ["path", { d: "M12 12 L22 12 A10 10 0 1 1 12 2 Z", fill: "currentColor" }],
  ]);
  expect(wedge(50)[1][1].d).toBe("M12 12 L12 22 A10 10 0 0 1 12 2 Z");
  expect(wedge(75)[1][1].d).toBe("M12 12 L2 12 A10 10 0 0 1 12 2 Z");
  expect(wedge(5)[1][1].d).toBe("M12 12 L15.09 2.489 A10 10 0 1 1 12 2 Z");
  expect(iconName("circle:wedge-5")).toBe("circle-wedge-5");
  expect(baseName("circle:wedge-95")).toBe("circle");
});

it("refuses a wedge outside 1..99 or over an icon without a circle", () => {
  const circle: Element[] = [["circle", { cx: "12", cy: "12", r: "10" }]];
  expect(() => iconElements("circle:wedge-0", circle)).toThrow(/1 to 99/);
  expect(() => iconElements("circle:wedge-100", circle)).toThrow(/1 to 99/);
  expect(() => iconElements("lock:wedge-5", padlock)).toThrow(/circle/);
});

it("names the icon an entry generates and the Lucide icon it draws", () => {
  expect(iconName("contrast:filled:mirrored")).toBe("contrast-filled-mirrored");
  expect(baseName("contrast:filled:mirrored")).toBe("contrast");
  expect(iconName("play")).toBe("play");
});

it("refuses an entry with a modifier out of order or unknown", () => {
  expect(() => iconElements("play:mirrored:filled", [])).toThrow(/:filled/);
  expect(() => iconElements("play:bold", [])).toThrow(/:filled/);
});

it("reports an entry no source names by the name it generates", () => {
  const source = `<Icon name="play-filled" /> <Icon name="star" />`;
  expect(unusedIcons(["play", "play:filled", "star", "star:filled"], source)).toEqual([
    "play",
    "star:filled",
  ]);
});

it("cuts an open shape inside a filled one out of that fill", () => {
  const box: Element[] = [
    ["rect", { width: "18", height: "18", x: "3", y: "3", rx: "2" }],
    ["path", { d: "m16 9-5.5 5.5L8 12" }],
  ];
  expect(iconElements("square-check:filled", box)).toEqual([
    [
      "mask",
      { id: "knockout", maskUnits: "userSpaceOnUse", x: "0", y: "0", width: "24", height: "24" },
      [
        ["rect", { width: "24", height: "24", fill: "white", stroke: "none" }],
        ["path", { d: "m16 9-5.5 5.5L8 12", stroke: "black" }],
      ],
    ],
    ["rect", { ...box[0][1], fill: "currentColor", mask: "url(#knockout)" }],
  ]);
  expect(iconElements("square-check", box)).toEqual(box);
});

it("keeps an open shape outside every filled one stroked", () => {
  const out: Element[] = [
    ["rect", { width: "4", height: "4", x: "10", y: "10" }],
    ["path", { d: "M1 1l3 3" }],
  ];
  expect(iconElements("x:filled", out)).toEqual([
    ["rect", { ...out[0][1], fill: "currentColor" }],
    out[1],
  ]);
});
