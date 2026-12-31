import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { uid } from "@rabbit-ears/core/uid";
import { renderWithSession } from "../playlist-test-support";
import { calls, none, page, ts } from "../test-support";
import { FavoriteStar } from "./favorite-star";

vi.mock("@rabbit-ears/web-ui", async (original) => ({
  ...(await original<typeof import("@rabbit-ears/web-ui")>()),
  Icon: vi.fn(() => null),
}));

const P = `/profiles/${uid(1)}`;
const SONGS = 20;

beforeEach(() => {
  calls.length = 0;
});

describe("a list of Favorite stars", () => {
  it("draws only the star that flipped, and builds the favorites Set once", async () => {
    const { Icon } = await import("@rabbit-ears/web-ui");
    const sets = vi.spyOn(globalThis, "Set");
    renderWithSession(
      <ul>
        {Array.from({ length: SONGS }, (_, i) => (
          <li key={i}>
            <FavoriteStar kind="song" id={uid(100 + i)} />
          </li>
        ))}
      </ul>,
      {
        [`GET ${P}/favorites`]: page([{ itemId: uid(100), kind: "song", createdAt: ts }]),
        [`PUT ${P}/favorites/${uid(101)}`]: none,
      },
    );
    const stars = () => screen.getAllByRole("button", { name: "Favorite" });
    await waitFor(() =>
      expect(stars().every((b) => !(b as HTMLButtonElement).disabled)).toBe(true),
    );
    expect(stars()[0].getAttribute("aria-pressed")).toBe("true");
    const built = sets.mock.calls.filter(([from]) => Array.isArray(from) && from[0] === uid(100));
    // The read builds one, and every star shares one more.
    expect(built.length).toBe(2);
    sets.mockRestore();

    const drawn = vi.mocked(Icon).mock.calls.length;
    await userEvent.setup().click(stars()[1]);
    await waitFor(() => expect(stars()[1].getAttribute("aria-pressed")).toBe("true"));
    expect(vi.mocked(Icon).mock.calls.length).toBe(drawn + 1);
  });
});
