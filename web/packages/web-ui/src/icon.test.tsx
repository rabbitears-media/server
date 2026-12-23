import { render } from "@testing-library/react";
import { expect, it } from "vitest";
import { Icon } from "./icon";

it("draws a Lucide icon's elements in the current color", () => {
  const { container } = render(<Icon name="house" />);
  const svg = container.querySelector("svg")!;
  expect(svg.getAttribute("fill")).toBe("none");
  expect(svg.getAttribute("stroke")).toBe("currentColor");
  expect(svg.getAttribute("stroke-width")).toBe("2");
  expect(svg.getAttribute("stroke-linecap")).toBe("round");
  expect(svg.getAttribute("stroke-linejoin")).toBe("round");
  expect([...svg.children].map((e) => [e.tagName, e.getAttribute("d")])).toEqual([
    ["path", "M15 21v-8a1 1 0 0 0-1-1h-4a1 1 0 0 0-1 1v8"],
    [
      "path",
      "M3 10a2 2 0 0 1 .709-1.528l7-6a2 2 0 0 1 2.582 0l7 6A2 2 0 0 1 21 10v9a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z",
    ],
  ]);
});

it("draws a filled icon's closed shapes filled and its open ones stroked", () => {
  const { container } = render(<Icon name="skip-forward-filled" />);
  expect([...container.querySelectorAll("svg > *")].map((e) => e.getAttribute("fill"))).toEqual([
    null,
    "currentColor",
  ]);
});

it("draws the half mark with its left half shaded", () => {
  const { container } = render(<Icon name="contrast-filled-mirrored" />);
  const [ring, half] = [...container.querySelectorAll("svg > *")];
  expect(ring.getAttribute("fill")).toBeNull();
  expect(half.getAttribute("fill")).toBe("currentColor");
  expect(half.getAttribute("transform")).toBe("matrix(-1 0 0 1 24 0)");
});

it("draws text centered on the icon", () => {
  const { container } = render(<Icon name="rotate-cw" text="30" />);
  const text = container.querySelector("text")!;
  expect(text.textContent).toBe("30");
  expect([text.getAttribute("x"), text.getAttribute("text-anchor")]).toEqual(["12", "middle"]);
});

it("draws a checked box as a fill with its tick cut out, each icon with a mask of its own", () => {
  const { container } = render(
    <>
      <Icon name="square-check-filled" />
      <Icon name="square-check-filled" />
    </>,
  );
  const masks = [...container.querySelectorAll("mask")];
  expect(masks).toHaveLength(2);
  expect(masks[0].id).not.toBe(masks[1].id);
  const boxes = [...container.querySelectorAll("svg > rect")];
  expect(boxes.map((b) => b.getAttribute("mask"))).toEqual(masks.map((m) => `url(#${m.id})`));
  expect(boxes[0].getAttribute("fill")).toBe("currentColor");
  expect(masks[0].querySelector("path")!.getAttribute("stroke")).toBe("black");
});
