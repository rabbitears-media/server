import { describe, expect, it } from "vitest";
import { artAtWidth } from "./artwork";

const sized = { features: ["artwork-width"] };
const poster = "/api/v2/artwork/w500/a.jpg";

describe("artAtWidth", () => {
  it("asks for the narrowest copy at least as wide as the slot", () => {
    expect(artAtWidth(poster, 40, sized)).toBe(`${poster}?width=185`);
    expect(artAtWidth(poster, 185, sized)).toBe(`${poster}?width=185`);
    expect(artAtWidth(poster, 186, sized)).toBe(`${poster}?width=342`);
    expect(artAtWidth(poster, 600, sized)).toBe(`${poster}?width=780`);
  });

  it("keeps the image whole for a wider slot", () => {
    expect(artAtWidth(poster, 781, sized)).toBe(poster);
  });

  it("keeps the image whole for a server that makes no copies", () => {
    expect(artAtWidth(poster, 40, undefined)).toBe(poster);
    expect(artAtWidth(poster, 40, { features: [] })).toBe(poster);
    expect(artAtWidth(poster, 40, {})).toBe(poster);
  });

  it("leaves other images as they are", () => {
    expect(artAtWidth("/api/v2/profiles/p/avatar", 40, sized)).toBe("/api/v2/profiles/p/avatar");
    expect(artAtWidth("/api/v2/stations/s/image?v=1", 40, sized)).toBe(
      "/api/v2/stations/s/image?v=1",
    );
    expect(artAtWidth(undefined, 40, sized)).toBeUndefined();
  });
});
