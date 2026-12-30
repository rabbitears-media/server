// Now playing's Up next queue: a window of the songs, drawn once per song, whatever the queue holds.
import { act, fireEvent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import type { Api } from "@rabbit-ears/core";
import { uid } from "@rabbit-ears/core/uid";
import { calls, renderApp } from "../test-support";
import { music, musicFor, resetMusic } from "../music/engine";
import { base, song, stubBrowser } from "../music/test-fixtures";

// Songs' art drawn in rows, which is what a row drawing again would redraw.
const rowArt = vi.hoisted(() => ({ drawn: 0 }));
vi.mock("../music/tiles", async (real) => {
  const m = await real<typeof import("../music/tiles")>();
  return {
    ...m,
    AlbumArt: (p: Parameters<typeof m.AlbumArt>[0]) => {
      if (p.cls === "sq36") rowArt.drawn++;
      return <m.AlbumArt {...p} />;
    },
  };
});

const QUEUE = 250;
const queued = Array.from({ length: QUEUE }, (_, i) => song(1000 + i, `Song ${i}`));

beforeEach(() => {
  resetMusic();
  calls.length = 0;
  rowArt.drawn = 0;
  localStorage.clear();
  stubBrowser();
});

/** Opens Now playing on song 0 of a queue of QUEUE songs. */
async function open() {
  const m = musicFor({} as Api, uid(1));
  m.q.load(queued, 0, "Songs", "/music?view=songs");
  vi.spyOn(m, "jump").mockImplementation((i) => (m.q.jump(i), m.changed(), Promise.resolve()));
  renderApp("/now-playing", base());
  await screen.findByRole("heading", { name: "Song 0" });
  return m;
}
const rows = () => [
  ...document.querySelectorAll<HTMLElement>("section[aria-label='Next up'] .qrow"),
];
const more = () => screen.queryByRole("button", { name: /^Show more/ });

describe("Up next", () => {
  it("draws the next 100 songs, and 100 more each time Show more is pressed", async () => {
    await open();
    expect(rows()).toHaveLength(100);
    expect(rows()[0].textContent).toContain("Song 1");
    expect(document.querySelector(".qhead .sub")!.textContent).toContain("249 songs");
    const u = userEvent.setup();
    await u.click(more()!);
    expect(rows()).toHaveLength(200);
    await u.click(more()!);
    expect(rows()).toHaveLength(QUEUE - 1);
    expect(more()).toBeNull();
    expect(rows().at(-1)!.textContent).toContain(`Song ${QUEUE - 1}`);
  });

  it("draws no Show more for a queue that fits", async () => {
    const m = await open();
    act(() => {
      m.q.songs.length = 51;
      m.changed();
    });
    await waitFor(() => expect(rows()).toHaveLength(50));
    expect(more()).toBeNull();
  });

  it("jumps to, removes and moves a song beyond the first window once it is drawn", async () => {
    const m = await open();
    const u = userEvent.setup();
    await u.click(more()!);
    // Row 150 of the window is the queue's song 151.
    await u.click(rows()[150].querySelector(".tr")!);
    expect(m.q.current!.title).toBe("Song 151");
    await waitFor(() => expect(rows()[0].textContent).toContain("Song 152"));
    await u.click(screen.getByRole("button", { name: "Remove Song 160" }));
    expect(m.q.songs.some((s) => s.title === "Song 160")).toBe(false);
    const from = rows().findIndex((r) => r.textContent!.includes("Song 170"));
    fireEvent.dragStart(rows()[from]);
    fireEvent.drop(rows()[2]);
    await waitFor(() => expect(m.q.upNext[2].title).toBe("Song 170"));
  });

  it("keeps the focus on a song moved down past the end of the window", async () => {
    const m = await open();
    const last = rows()[99].querySelector<HTMLElement>(".tr")!;
    last.focus();
    fireEvent.keyDown(last, { key: "ArrowDown", altKey: true });
    await waitFor(() => expect(rows()).toHaveLength(101));
    expect(m.q.upNext[100].title).toBe("Song 100");
    await waitFor(() => expect(document.activeElement!.textContent).toContain("Song 100"));
  });

  it("draws no row again for a drag across rows, nor for play, pause or a queue edit elsewhere", async () => {
    const m = await open();
    const before = rowArt.drawn;
    fireEvent.dragStart(rows()[3]);
    fireEvent.dragOver(rows()[4]);
    fireEvent.dragOver(rows()[5]);
    fireEvent.dragLeave(rows()[5]);
    expect(rows()[4].className).not.toContain("over");
    act(() => m.changed());
    act(() => m.toggleRepeat());
    expect(rowArt.drawn).toBe(before);
    fireEvent.dragOver(rows()[6]);
    expect(rows()[6].className).toContain("over");
    expect(music()).toBe(m);
  });
});
