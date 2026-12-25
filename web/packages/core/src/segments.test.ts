// Skip Intro and Skip Credits: where a segment is, where a skip lands, and when auto skips.
import { describe, expect, it } from "vitest";
import { segmentAt, skipMode, Skips, skipTo, type Segment, type SkipMode } from "./segments";

const seg = (id: string, kind: Segment["kind"], startMs: number, endMs: number): Segment => ({
  id,
  kind,
  startMs,
  endMs,
  source: "audio",
});
// A 1000 s file: its intro from 5 s to 60 s, its credits from 900 s to 940 s.
const intro = seg("i", "intro", 5_000, 60_000);
const credits = seg("c", "credits", 900_000, 940_000);

describe("segmentAt", () => {
  it("holds from the start up to but not including the end", () => {
    expect(segmentAt([intro, credits], 4_999)).toBeUndefined();
    expect(segmentAt([intro, credits], 5_000)).toBe(intro);
    expect(segmentAt([intro, credits], 59_999)).toBe(intro);
    expect(segmentAt([intro, credits], 60_000)).toBeUndefined();
    expect(segmentAt([intro, credits], 920_000)).toBe(credits);
  });

  it("ends at the file's end where that comes first", () => {
    const toEnd = seg("c", "credits", 900_000, 1_000_000);
    expect(segmentAt([toEnd], 999_980, 999_990)).toBe(toEnd);
    expect(segmentAt([toEnd], 999_990, 999_990)).toBeUndefined();
  });
});

describe("skipMode", () => {
  it("reads each kind's own mode, button when the profile has none", () => {
    expect(skipMode({ introSkip: "auto", creditsSkip: "off" }, "intro")).toBe("auto");
    expect(skipMode({ introSkip: "auto", creditsSkip: "off" }, "credits")).toBe("off");
    expect(skipMode({}, "intro")).toBe("button");
  });
});

describe("skipTo", () => {
  it("lands at the end, but at the file's end for credits ending within 5 s of it", () => {
    expect(skipTo(intro, 1_000_000)).toBe(60_000);
    expect(skipTo(credits, 1_000_000)).toBe(940_000);
    expect(skipTo(seg("c", "credits", 900_000, 995_000), 1_000_000)).toBe(1_000_000);
    expect(skipTo(seg("c", "credits", 900_000, 994_999), 1_000_000)).toBe(994_999);
    expect(skipTo(seg("i", "intro", 900_000, 999_000), 1_000_000)).toBe(999_000);
  });

  it("lands short of the file's end in a Watch together, so the seek reaches everyone", () => {
    expect(skipTo(seg("c", "credits", 900_000, 998_000), 1_000_000, true)).toBe(999_000);
    expect(skipTo(intro, 1_000_000, true)).toBe(60_000);
  });
});

describe("Skips", () => {
  const skips = (intro: SkipMode, credits: SkipMode = "button", together = () => false) =>
    new Skips(
      [seg("i", "intro", 5_000, 60_000), seg("c", "credits", 900_000, 940_000)],
      (k) => (k === "intro" ? intro : credits),
      together,
    );

  it("shows the control inside a segment by button, and nothing outside or by off", () => {
    const s = skips("off");
    expect(s.at(4_000)).toEqual({});
    expect(s.at(10_000)).toEqual({});
    expect(s.at(910_000).show?.id).toBe("c");
  });

  it("skips by auto once, then shows the control", () => {
    const s = skips("auto");
    expect(s.at(5_200).skip?.id).toBe("i");
    expect(s.at(5_400)).toEqual({ show: expect.objectContaining({ id: "i" }) });
    expect(s.at(910_000).skip).toBeUndefined();
  });

  it("shows the control by auto in a segment the viewer seeked into", () => {
    const s = skips("auto");
    s.seeked(30_000);
    s.seeked(200_000);
    expect(s.at(30_000)).toEqual({ show: expect.objectContaining({ id: "i" }) });
  });

  it("shows the control by auto in a Watch together, and never skips one it showed after", () => {
    let together = true;
    const s = skips("auto", "auto", () => together);
    expect(s.at(10_000)).toEqual({ show: expect.objectContaining({ id: "i" }) });
    together = false;
    expect(s.at(10_250)).toEqual({ show: expect.objectContaining({ id: "i" }) });
    expect(s.at(900_250).skip?.id).toBe("c");
  });
});
