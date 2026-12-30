import { act, render } from "@testing-library/react";
import { afterEach, expect, it } from "vitest";
import type { Api } from "@rabbit-ears/core";
import type { Song } from "@rabbit-ears/core/queue";
import { uid } from "@rabbit-ears/core/uid";
import { musicFor, resetMusic, useCurrentSongId } from "./engine";

const song = (id: number) => ({ id: uid(id), title: `S${id}` }) as Song;

afterEach(resetMusic);

it("redraws what reads the current song id only when the song changes", () => {
  const m = musicFor({} as Api, "p");
  m.q.load([song(1), song(2)], 0, "x", "#/");
  const seen: (string | undefined)[] = [];
  function Reader() {
    seen.push(useCurrentSongId());
    return null;
  }
  render(<Reader />);
  expect(seen).toEqual([uid(1)]);
  // Play, pause, regroup and queue edits announce themselves without moving the song.
  act(() => m.changed());
  act(() => m.toggleRepeat());
  expect(seen).toEqual([uid(1)]);
  m.q.next();
  act(() => m.changed());
  expect(seen).toEqual([uid(1), uid(2)]);
});
