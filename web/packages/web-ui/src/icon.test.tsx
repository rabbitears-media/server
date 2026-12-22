import { render } from "@testing-library/react";
import { expect, it } from "vitest";
import { Icon } from "./icon";

it("draws a Lucide icon's elements in the current color", () => {
  const { container } = render(<Icon lucide="house" />);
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
