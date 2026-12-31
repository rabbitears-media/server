// The Albums and Artists grids of a large music library: only the rows near the viewport are
// mounted, and picking a tile draws only that tile.
import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { calls, renderApp } from "../test-support";
import { resetMusic } from "./engine";
import { album, artist, base, page, stubBrowser } from "./test-fixtures";
import { AlbumTile, ArtistTile } from "./tiles";

vi.mock("hls.js", () => ({ default: class {} }));
vi.mock("./tiles", async (original) => {
  const m = await original<typeof import("./tiles")>();
  return { ...m, AlbumTile: vi.fn(m.AlbumTile), ArtistTile: vi.fn(m.ArtistTile) };
});

const COLS = 4;
const ROW = 300;
const GAP = 18;
const STRIDE = ROW + GAP;
const COUNT = 500;
const TOP = 100;

let scrolled = 0;
const restore: (() => void)[] = [];
const spy = (obj: object, key: string, value: PropertyDescriptor) => {
  const was = Object.getOwnPropertyDescriptor(obj, key);
  Object.defineProperty(obj, key, { configurable: true, ...value });
  restore.push(() =>
    was ? Object.defineProperty(obj, key, was) : Reflect.deleteProperty(obj, key),
  );
};
const isGrid = (el: unknown) => el instanceof Element && el.classList.contains("grid");
const scrollTo = async (y: number) => {
  scrolled = y;
  await act(async () => {
    window.dispatchEvent(new Event("scroll"));
    await new Promise((r) => setTimeout(r, 50));
  });
};

beforeEach(() => {
  resetMusic();
  calls.length = 0;
  localStorage.clear();
  stubBrowser();
  scrolled = 0;
  // jsdom lays nothing out: four columns of 300px rows with an 18px gap, the grid 100px down.
  const real = window.getComputedStyle.bind(window);
  const style = vi.spyOn(window, "getComputedStyle").mockImplementation((el, pseudo) =>
    isGrid(el)
      ? ({
          display: "grid",
          visibility: "visible",
          gridTemplateColumns: Array(COLS).fill("150px").join(" "),
          rowGap: `${GAP}px`,
        } as unknown as CSSStyleDeclaration)
      : real(el, pseudo),
  );
  restore.push(() => style.mockRestore());
  spy(HTMLElement.prototype, "offsetHeight", {
    get(this: HTMLElement) {
      return this.classList.contains("seltile") ? ROW : 0;
    },
  });
  const rect = Element.prototype.getBoundingClientRect;
  spy(Element.prototype, "getBoundingClientRect", {
    value(this: Element) {
      return isGrid(this) ? { ...rect.call(this), top: TOP - scrolled } : rect.call(this);
    },
  });
});
afterEach(() => restore.splice(0).forEach((undo) => undo()));

const mounted = () => document.querySelectorAll(".grid .seltile").length;
const names = () => [...document.querySelectorAll(".grid b")].map((b) => b.textContent);
const grid = () => document.querySelector<HTMLElement>(".grid")!;
const px = (v: string) => parseFloat(v) || 0;

describe.each([
  {
    view: "albums",
    path: "/music",
    route: "GET /music/albums",
    rows: Array.from({ length: COUNT }, (_, i) =>
      album(i + 1, `Row ${String(i + 1).padStart(3, "0")}:`),
    ),
    tile: AlbumTile,
  },
  {
    view: "artists",
    path: "/music?view=artists",
    route: "GET /music/artists",
    rows: Array.from({ length: COUNT }, (_, i) =>
      artist(i + 1, `Row ${String(i + 1).padStart(3, "0")}:`),
    ),
    tile: ArtistTile,
  },
])("the $view grid of a large library", ({ path, route, rows, tile }) => {
  const open = () => renderApp(path, { ...base(), [route]: page(rows) });
  const first = () => screen.findByRole("link", { name: /^Row 001:/ }, { timeout: 10_000 });

  it("mounts only the rows near the viewport, with padding for the rest", async () => {
    open();
    await first();
    await waitFor(() => expect(mounted()).toBeLessThan(80));
    expect(names()).not.toContain("Row 400:");
    const height = () =>
      px(grid().style.paddingTop) +
      px(grid().style.paddingBottom) +
      (mounted() / COLS) * STRIDE -
      GAP;
    // The whole list's height is kept, so the scrollbar and the page's foot do not move.
    expect(Math.abs(height() - ((COUNT / COLS) * STRIDE - GAP))).toBeLessThan(1);

    await scrollTo(60 * STRIDE);
    expect(names()).toContain("Row 241:");
    expect(names()).not.toContain("Row 001:");
    expect(mounted()).toBeLessThan(80);
    expect(Math.abs(height() - ((COUNT / COLS) * STRIDE - GAP))).toBeLessThan(1);
  });

  it("selects every item with Cmd-A and not only the mounted ones, drawing only the one picked", async () => {
    const user = userEvent.setup();
    open();
    await first();
    await user.click(screen.getByRole("button", { name: "Select" }));
    const bar = screen.getByRole("toolbar", { name: "Selection" });
    await user.keyboard("{Meta>}a{/Meta}");
    await waitFor(() =>
      expect(within(bar).getByRole("status").textContent).toBe(`${COUNT} selected`),
    );
    await user.keyboard("{Escape}");
    await user.click(screen.getByRole("button", { name: "Select" }));
    const drawn = vi.mocked(tile).mock.calls.length;
    await user.click(screen.getByRole("link", { name: /^Row 002:/ }));
    expect(within(bar).getByRole("status").textContent).toBe("1 selected");
    expect(vi.mocked(tile).mock.calls.length).toBe(drawn + 1);
  });
});
