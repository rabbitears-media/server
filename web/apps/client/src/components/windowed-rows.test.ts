import { describe, expect, it } from "vitest";
import { windowRows } from "./windowed-rows";

describe("windowRows", () => {
  const flat = () => 100;

  it("takes the rows from a screen above to a screen below, and the heights left out", () => {
    // Rows 10 and 11 fill the view at 1000-1200; a screen of 200 is kept either side.
    expect(windowRows(50, flat, 1000, 200)).toEqual({
      first: 8,
      last: 14,
      before: 800,
      after: 3600,
    });
  });

  it("starts at the first row at the top and ends at the last at the foot", () => {
    expect(windowRows(5, flat, 0, 300)).toEqual({ first: 0, last: 5, before: 0, after: 0 });
    expect(windowRows(50, flat, 4800, 200)).toMatchObject({ last: 50, after: 0 });
  });

  it("measures unequal rows by their own heights", () => {
    const tall = (r: number) => (r < 2 ? 500 : 100);
    // Rows 0 and 1 end at 1000; the view at 1500 reaches back to 1300 and on to 1900.
    expect(windowRows(20, tall, 1500, 200)).toEqual({
      first: 5,
      last: 11,
      before: 1300,
      after: 900,
    });
  });

  it("mounts nothing when the grid is wholly above the view, and keeps a row asked for", () => {
    expect(windowRows(10, flat, 9000, 200)).toEqual({
      first: 10,
      last: 10,
      before: 1000,
      after: 0,
    });
    expect(windowRows(10, flat, 9000, 200, 3)).toEqual({
      first: 3,
      last: 10,
      before: 300,
      after: 0,
    });
    expect(windowRows(50, flat, 0, 200, 40)).toMatchObject({ first: 0, last: 41 });
  });
});
