// Artwork loads only from the server's own origin.
import { render } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { Art, Avatar } from "./art";

const ID = "01890000-0000-7000-8000-000000000001";
const OFF_ORIGIN = [
  "https://evil.com/x.jpg",
  "//evil.com/x.jpg",
  "@evil.com/x.jpg",
  "/\\evil.com/x.jpg",
  "api/v2/artwork/a.jpg",
];

const imgOf = (c: HTMLElement) => c.querySelector("img");

describe("Art", () => {
  it("loads a server path from the page's origin", () => {
    const { container } = render(<Art id={ID} src="/api/v2/stations/s/image" cls="p" />);
    expect(imgOf(container)?.getAttribute("src")).toBe(
      `${location.origin}/api/v2/stations/s/image`,
    );
  });

  it("loads the narrowest copy that fills its size class, the data's address kept", () => {
    const src = "/api/v2/artwork/w500/a.jpg";
    const { container } = render(<Art id={ID} src={src} cls="sq round" />);
    expect(imgOf(container)?.getAttribute("src")).toBe(`${location.origin}${src}?width=342`);
    expect(container.querySelector(".art")?.getAttribute("data-art")).toBe(src);
  });

  it("asks for a wider copy on a denser screen, and loads a class it does not know whole", () => {
    const src = "/api/v2/artwork/w500/a.jpg";
    vi.stubGlobal("devicePixelRatio", 2);
    try {
      const { container } = render(<Art id={ID} src={src} cls="p" />);
      expect(imgOf(container)?.getAttribute("src")).toBe(`${location.origin}${src}?width=780`);
      const { container: other } = render(<Art id={ID} src={src} cls="hero" />);
      expect(imgOf(other)?.getAttribute("src")).toBe(`${location.origin}${src}`);
    } finally {
      vi.unstubAllGlobals();
    }
  });

  it.each(OFF_ORIGIN)("shows the placeholder alone for %s", (src) => {
    const { container } = render(<Art id={ID} src={src} kind="movie" cls="p" />);
    expect(imgOf(container)).toBeNull();
    expect(container.querySelector(".artph")).not.toBeNull();
  });
});

describe("Avatar", () => {
  it("loads a server path from the page's origin", () => {
    const { container } = render(
      <Avatar p={{ id: ID, name: "Ann", avatarUrl: `/api/v2/profiles/${ID}/avatar` }} size={36} />,
    );
    expect(imgOf(container)?.getAttribute("src")).toBe(
      `${location.origin}/api/v2/profiles/${ID}/avatar`,
    );
  });

  it.each(OFF_ORIGIN)("shows the initial alone for %s", (avatarUrl) => {
    const { container } = render(<Avatar p={{ id: ID, name: "Ann", avatarUrl }} size={36} />);
    expect(imgOf(container)).toBeNull();
    expect(container.textContent).toBe("A");
  });
});
