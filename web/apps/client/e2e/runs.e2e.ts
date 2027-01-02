import { expect, test, type APIRequestContext } from "@playwright/test";
import { api, quiet, seed, seedTV, signIn } from "../../../playwright/support";

test.describe.configure({ mode: "serial" });
test.beforeEach(({ page }) => page.addInitScript(quiet));

/** Signal Hour with its first `watched` episodes watched, and the run at the next, holding a resume position. */
async function running(request: APIRequestContext, watched: number) {
  const headers = await seed(request);
  await seedTV(request, headers);
  const me = await (await request.get(`${api}/me`, { headers })).json();
  const profile = `${api}/profiles/${me.account.id}`;
  const show = (await (await request.get(`${api}/items?kind=show`, { headers })).json()).items.find(
    (s: { parsedTitle: string }) => s.parsedTitle === "Signal Hour",
  );
  const episodes: { id: string; showId?: string; episodeNumber: number }[] = (
    await (await request.get(`${api}/items?kind=episode`, { headers })).json()
  ).items
    .filter((e: { showId?: string }) => e.showId === show.id)
    .sort(
      (a: { episodeNumber: number }, b: { episodeNumber: number }) =>
        a.episodeNumber - b.episodeNumber,
    );
  const reset = async () => {
    await request.delete(`${profile}/shows/${show.id}/run`, { headers });
    for (const e of episodes) await request.delete(`${profile}/watch-state/${e.id}`, { headers });
  };
  await reset();
  for (const e of episodes.slice(0, watched))
    await request.put(`${profile}/watch-state/${e.id}`, {
      headers,
      data: { watched: true, positionMs: 0 },
    });
  const current = episodes[watched];
  await request.put(`${profile}/watch-state/${current.id}`, {
    headers,
    data: { watched: false, positionMs: 6_000 },
  });
  const moved = await request.put(`${profile}/shows/${show.id}/run`, {
    headers,
    data: { episodeId: current.id },
  });
  expect(moved.ok()).toBeTruthy();
  return { show, current, episodes, reset, headers, profile };
}

test("Dismissing Signal Hour from Home takes it out of both rows, and its button says Start again", async ({
  page,
  request,
}) => {
  const { show, reset } = await running(request, 0);
  try {
    await signIn(page);
    const hero = page.locator(".hero-tile");
    await expect(hero.getByRole("heading", { name: "Signal Hour" })).toBeVisible();
    await hero.getByRole("button", { name: "More for Signal Hour" }).click();
    await hero.getByRole("menuitem", { name: "Dismiss" }).click();
    await expect(hero.getByRole("heading", { name: "Signal Hour" })).toHaveCount(0);
    await expect(
      page.getByRole("region", { name: "Next up" }).getByRole("link", { name: /Signal Hour/ }),
    ).toHaveCount(0);

    await page.goto(`/show/${show.id}`);
    await expect(
      page.getByRole("main").getByRole("link", { name: "Start", exact: true }),
    ).toBeVisible();
    await page.getByRole("button", { name: "More" }).click();
    await expect(page.getByRole("menuitem", { name: "Dismiss" })).toHaveCount(0);
  } finally {
    await reset();
  }
});

test("Dismissing a show with an active run from its page ends the run, and its button follows the watched marks", async ({
  page,
  request,
}) => {
  const { show, current, reset, headers, profile } = await running(request, 1);
  try {
    await signIn(page);
    await page.goto(`/show/${show.id}`);
    const play = page.getByRole("main").getByRole("link", { name: "Continue", exact: true });
    await expect(play).toHaveAttribute(
      "href",
      new RegExp(`^/play/${current.id}\\?.*show=${show.id}`),
    );
    await page.getByRole("button", { name: "More" }).click();
    await page.getByRole("menuitem", { name: "Dismiss" }).click();
    // The first episode is still watched, so the button goes on at the second; no run is left.
    await page.getByRole("button", { name: "More" }).click();
    await expect(page.getByRole("menuitem", { name: "Dismiss" })).toHaveCount(0);
    await expect(play).toBeVisible();

    await page.goto("/");
    await expect(
      page.locator(".hero-tile").getByRole("heading", { name: "Signal Hour" }),
    ).toHaveCount(0);
    const state = await request.get(`${profile}/watch-state/${current.id}`, { headers });
    expect((await state.json()).positionMs).toBe(0);
  } finally {
    await reset();
  }
});

test("Rewatching a watched show: marking the episode watched brings up the next, and dismissing that ends it", async ({
  page,
  request,
}) => {
  const { show, current, episodes, reset, headers, profile } = await running(request, 0);
  try {
    for (const e of episodes)
      await request.put(`${profile}/watch-state/${e.id}`, {
        headers,
        data: { watched: true, positionMs: 0 },
      });
    await request.put(`${profile}/watch-state/${current.id}`, {
      headers,
      data: { watched: true, positionMs: 6_000 },
    });
    await request.put(`${profile}/shows/${show.id}/run`, {
      headers,
      data: { episodeId: current.id },
    });
    await signIn(page);
    await expect(
      page.locator(".hero-tile").getByRole("heading", { name: "Signal Hour" }),
    ).toBeVisible();

    await page.goto(`/episode/${current.id}`);
    await page.getByRole("button", { name: "Mark as watched" }).click();
    await expect(page.getByRole("button", { name: "Mark as unwatched" })).toBeVisible();

    await page.goto("/");
    const tile = page
      .getByRole("region", { name: "Next up" })
      .getByRole("link", { name: /Signal Hour, S1 E2/ });
    await expect(tile).toBeVisible();
    await tile.hover();
    await page.getByRole("button", { name: "More for Signal Hour" }).click();
    await page.getByRole("menuitem", { name: "Dismiss" }).click();
    await expect(tile).toHaveCount(0);

    await page.goto(`/show/${show.id}`);
    await expect(
      page.getByRole("main").getByRole("link", { name: "Rewatch", exact: true }),
    ).toBeVisible();
  } finally {
    await reset();
  }
});
