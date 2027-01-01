// Requests: the rows and search, a title's page with Request, and the caller's own requests.
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it } from "vitest";
import { uid } from "@rabbit-ears/core/uid";
import { calls, json, me, none, page, renderApp, shell, ts, until } from "../test-support";

const title = (n: number, kind = "movie", extra = {}) => ({
  kind,
  tmdbId: n,
  title: `Title ${n}`,
  releaseDate: "2026-11-21",
  ...extra,
});

const FEEDS = [
  ["trending", "Trending"],
  ["popular_movies", "Popular movies"],
  ["popular_shows", "Popular shows"],
  ["upcoming_movies", "Upcoming movies"],
  ["upcoming_shows", "Upcoming shows"],
] as const;

/** The five rows, each holding the titles given for its feed id (a plain movie when none). */
const rows = (by: Record<string, object[]> = {}) => ({
  rows: FEEDS.map(([id], i) => ({ id, titles: by[id] ?? [title(100 + i)] })),
});

const request = (extra = {}) => ({
  id: uid(70),
  kind: "movie",
  tmdbId: 1,
  title: "Title 1",
  releaseDate: "2026-11-21",
  status: "pending",
  seasons: [],
  mine: true,
  createdAt: ts,
  modifiedAt: ts,
  ...extra,
});

const open = (path: string, extra = {}, asKid = false) =>
  renderApp(
    path,
    shell({
      "GET /me": asKid ? me(2) : me(1, { requests: true }),
      [`GET /profiles/${uid(1)}/home`]: { rows: [] },
      ...extra,
    }),
  );

const details = (n: number, kind = "movie", extra = {}) => ({
  ...title(n, kind),
  overview: "A lighthouse keeper's daughter returns.",
  runtimeMinutes: 124,
  genres: ["Drama", "Mystery"],
  seasons: [],
  ...extra,
});

const season = (number: number, extra = {}) => ({
  number,
  name: `Season ${number}`,
  episodes: 8,
  airDate: `${2020 + number}-01-01`,
  available: false,
  requested: false,
  ...extra,
});

const err = (code: string, message: string, status: number) => () =>
  json({ code, message }, status);

beforeEach(() => {
  calls.length = 0;
  localStorage.clear();
});

describe("Requests access", () => {
  it("offers Requests in the profile menu while requests are on", async () => {
    open("/");
    const u = userEvent.setup();
    await u.click(await screen.findByRole("button", { name: /Helga/ }));
    const items = screen.getAllByRole("menuitem").map((m) => m.textContent);
    expect(items).toEqual(["Switch profile", "Settings", "Requests", "Admin", "Sign out"]);
    expect(screen.getByRole("menuitem", { name: "Requests" }).getAttribute("href")).toBe(
      "/requests",
    );
  });

  it("does not offer it when requests are off", async () => {
    renderApp("/", shell({ [`GET /profiles/${uid(1)}/home`]: { rows: [] } }));
    const u = userEvent.setup();
    await u.click(await screen.findByRole("button", { name: /Helga/ }));
    expect(screen.queryByRole("menuitem", { name: "Requests" })).toBeNull();
  });

  it.each(["/requests", "/requests/mine", "/requests/movie/1", "/requests/show/1"])(
    "sends %s to Home while requests are off",
    async (path) => {
      renderApp(path, shell({ [`GET /profiles/${uid(1)}/home`]: { rows: [] } }));
      await until(() => location.pathname === "/" && calls.some((c) => /\/home$/.test(c.key)));
      expect(calls.some((c) => c.key.startsWith("GET /discover"))).toBe(false);
    },
  );

  it("sends a kid to Home", async () => {
    open("/requests", { [`GET /profiles/${uid(2)}/home`]: { rows: [] } }, true);
    await until(() => location.pathname === "/");
  });

  it.each([
    ["/discover", "/requests"],
    ["/discover/requests", "/requests/mine"],
    ["/discover/movie/1", "/requests/movie/1"],
    ["/discover/show/5", "/requests/show/5"],
  ])("moves %s to %s", async (from, to) => {
    open(from, { "GET /discover": rows(), "GET /requests": page([]) });
    await until(() => location.pathname === to);
  });
});

describe("Requests rows", () => {
  it("shows the five rows, each under its title, with view tabs", async () => {
    open("/requests", { "GET /discover": rows() });
    await screen.findByRole("region", { name: "Trending" });
    expect(screen.getAllByRole("heading", { level: 2 }).map((h) => h.textContent)).toEqual(
      FEEDS.map(([, label]) => label),
    );
    const tabs = screen.getByRole("navigation", { name: "View" });
    expect(within(tabs).getByRole("link", { name: "Browse" }).getAttribute("aria-current")).toBe(
      "page",
    );
    expect(within(tabs).getByRole("link", { name: "My requests" }).getAttribute("href")).toBe(
      "/requests/mine",
    );
  });

  it("links a title to its page, and one in the library to the library's, reading Available", async () => {
    open("/requests", {
      "GET /discover": rows({
        trending: [
          title(1, "movie"),
          title(2, "show", { itemId: uid(20) }),
          title(3, "movie", { itemId: uid(30) }),
        ],
      }),
    });
    const row = await screen.findByRole("region", { name: "Trending" });
    const href = (name: RegExp) => within(row).getByRole("link", { name }).getAttribute("href");
    expect(href(/Title 1/)).toBe("/requests/movie/1");
    expect(href(/Title 2/)).toBe(`/show/${uid(20)}`);
    expect(href(/Title 3/)).toBe(`/movie/${uid(30)}`);
    expect(within(row).getByRole("link", { name: /Title 3/ }).textContent).toContain("Available");
    expect(within(row).getByRole("link", { name: /Title 1/ }).textContent).not.toMatch(
      /Available|Requested/,
    );
    expect(screen.queryByText(/In library/i)).toBeNull();
  });

  it("marks a requested title with its status label", async () => {
    const asked = (status: string, n: number) =>
      title(n, "movie", { request: { id: uid(70 + n), status, mine: true } });
    open("/requests", {
      "GET /discover": rows({
        trending: [
          asked("pending", 1),
          asked("approved", 2),
          asked("processing", 3),
          asked("failed", 4),
          asked("declined", 5),
          asked("available", 6),
        ],
      }),
    });
    const row = await screen.findByRole("region", { name: "Trending" });
    const label = (n: number) =>
      within(row).getByRole("link", { name: new RegExp(`Title ${n}`) }).textContent;
    expect(label(1)).toContain("Requested");
    expect(label(2)).toContain("Approved");
    expect(label(3)).toContain("Processing");
    expect(label(4)).toContain("Failed");
    expect(label(5)).toContain("Declined");
    expect(label(6)).toContain("Available");
  });

  it("shows no TMDB attribution and does not read it", async () => {
    open("/requests", { "GET /discover": rows() });
    await screen.findByRole("region", { name: "Trending" });
    expect(document.body.textContent).not.toContain("endorsed");
    expect(calls.some((c) => c.key === "GET /attribution")).toBe(false);
  });
});

describe("Requests search", () => {
  const found = (...titles: object[]) => ({ titles, page: 1, pages: 1 });

  it("searches after the debounce, keeps the query in ?q=, and never goes to /search", async () => {
    const user = userEvent.setup();
    open("/requests", {
      "GET /discover": rows(),
      "GET /discover/search": found(title(1, "movie"), title(2, "show", { itemId: uid(20) })),
    });
    const box = await screen.findByRole("searchbox", { name: "Search Requests" });
    await user.type(box, "lan");
    await screen.findByRole("region", { name: "Movies" }, { timeout: 2000 });
    expect(calls.filter((c) => c.key === "GET /discover/search").map((c) => c.query)).toEqual([
      "?q=lan",
    ]);
    expect(location.pathname).toBe("/requests");
    expect(location.search).toBe("?q=lan");
    expect(calls.some((c) => c.key === "GET /search")).toBe(false);
    // Results replace the rows; movies and TV are grouped.
    expect(screen.queryByRole("region", { name: "Trending" })).toBeNull();
    expect(
      within(screen.getByRole("region", { name: "TV" }))
        .getByRole("link", { name: /Title 2/ })
        .getAttribute("href"),
    ).toBe(`/show/${uid(20)}`);
    // The box keeps its focus and text.
    expect(document.activeElement).toBe(box);
    expect((box as HTMLInputElement).value).toBe("lan");
  });

  it("searches for the query in the address", async () => {
    open("/requests?q=lantern", { "GET /discover/search": found() });
    expect(await screen.findByText("Nothing matches “lantern”.")).toBeTruthy();
    expect(
      (screen.getByRole("searchbox", { name: "Search Requests" }) as HTMLInputElement).value,
    ).toBe("lantern");
    expect(calls.some((c) => c.key === "GET /discover")).toBe(false);
  });

  it("shows a failed search's error and keeps the box working", async () => {
    const user = userEvent.setup();
    let fail = true;
    open("/requests?q=lantern", {
      "GET /discover/search": () =>
        fail
          ? json({ code: "upstream_unavailable", message: "TMDB cannot be asked" }, 503)
          : found(title(1)),
    });
    expect((await screen.findByRole("alert")).textContent).toBe(
      "Search is unavailable right now. Try again in a moment.",
    );
    fail = false;
    const box = screen.getByRole("searchbox", { name: "Search Requests" });
    await user.type(box, "s");
    await screen.findByRole("link", { name: /Title 1/ }, { timeout: 2000 });
    expect(screen.queryByRole("alert")).toBeNull();
    expect(calls.filter((c) => c.key === "GET /discover/search").pop()!.query).toBe("?q=lanterns");
  });

  it("returns to the rows when the box is cleared", async () => {
    const user = userEvent.setup();
    open("/requests?q=lantern", {
      "GET /discover": rows(),
      "GET /discover/search": found(title(1)),
    });
    const box = await screen.findByRole("searchbox", { name: "Search Requests" });
    await screen.findByRole("region", { name: "Movies" });
    await user.clear(box);
    await screen.findByRole("region", { name: "Trending" }, { timeout: 2000 });
    expect(location.search).toBe("");
  });
});

describe("Requests movie page", () => {
  const route = "GET /discover/movies/1";

  it("asks for the movie, and replaces Request with Requested", async () => {
    const user = userEvent.setup();
    open("/requests/movie/1", {
      [route]: details(1),
      "POST /requests": request(),
    });
    expect(await screen.findByRole("heading", { name: "Title 1 (2026)" })).toBeTruthy();
    expect(screen.getByText("2h 4m")).toBeTruthy();
    expect(screen.getByText("Drama, Mystery")).toBeTruthy();
    expect(screen.getByRole("link", { name: /Requests/ }).getAttribute("href")).toBe("/requests");
    await user.click(screen.getByRole("button", { name: "Request" }));
    await screen.findByText("Requested");
    expect(screen.queryByRole("button", { name: "Request" })).toBeNull();
    expect(calls.find((c) => c.key === "POST /requests")!.body).toEqual({
      kind: "movie",
      tmdbId: 1,
    });
  });

  it("shows the status of a request, with its reason", async () => {
    open("/requests/movie/1", {
      [route]: details(1, "movie", { request: { id: uid(70), status: "declined", mine: false } }),
      [`GET /requests/${uid(70)}`]: request({ status: "declined", reason: "Better edition soon." }),
    });
    expect(await screen.findByText("Declined")).toBeTruthy();
    expect(await screen.findByText("Better edition soon.")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Request" })).toBeNull();
  });

  it("links a title in the library to its page, reading Available", async () => {
    open("/requests/movie/1", { [route]: details(1, "movie", { itemId: uid(10) }) });
    const link = await screen.findByRole("link", { name: /Available/ });
    expect(link.getAttribute("href")).toBe(`/movie/${uid(10)}`);
    expect(screen.queryByRole("button", { name: "Request" })).toBeNull();
  });

  it("asks again for a movie that has left the library", async () => {
    open("/requests/movie/1", {
      [route]: details(1, "movie", { request: { id: uid(70), status: "available", mine: true } }),
    });
    expect(await screen.findByRole("button", { name: "Request" })).toBeTruthy();
  });

  it.each([
    ["available", "This title is already in the library."],
    ["request_declined", "This title’s request was declined."],
  ])("says what a 409 %s means", async (code, message) => {
    const user = userEvent.setup();
    open("/requests/movie/1", {
      [route]: details(1),
      "POST /requests": err(code, "conflict", 409),
    });
    await user.click(await screen.findByRole("button", { name: "Request" }));
    expect((await screen.findByRole("alert")).textContent).toBe(message);
    expect(screen.getByRole("button", { name: "Request" })).toBeTruthy();
  });

  it("shows no attribution", async () => {
    open("/requests/movie/1", { [route]: details(1) });
    await screen.findByRole("heading", { name: "Title 1 (2026)" });
    expect(document.body.textContent).not.toContain("endorsed");
  });

  it("shows no collection for a movie in none", async () => {
    open("/requests/movie/1", { [route]: details(1) });
    await screen.findByRole("heading", { name: "Title 1 (2026)" });
    expect(screen.getAllByRole("button", { name: "Request" })).toHaveLength(1);
    expect(screen.queryByRole("button", { name: "All" })).toBeNull();
    expect(screen.queryByRole("checkbox")).toBeNull();
  });
});

describe("Requests movie collection", () => {
  const route = "GET /discover/movies/1";
  const part = (n: number, extra = {}) =>
    title(n, "movie", { releaseDate: `${2000 + n}-05-01`, ...extra });
  const saga = (parts = [part(1), part(2), part(3, { itemId: uid(10) }), part(4)]) =>
    details(1, "movie", { collection: { id: 900, name: "Lantern Collection", parts } });
  const made = (n: number) => request({ id: uid(70 + n), tmdbId: n, title: `Title ${n}` });
  const region = () => within(screen.getByRole("region", { name: "Lantern Collection" }));
  const box = (n: number) =>
    region()
      .getAllByRole<HTMLInputElement>("checkbox")
      .find((c) => c.closest("label")!.querySelector("b")!.textContent === `Title ${n}`)!;
  const go = () => region().getByRole<HTMLButtonElement>("button", { name: "Request" });

  it("lists the collection's movies under its name, this one tagged, nothing picked", async () => {
    open("/requests/movie/1", { [route]: saga() });
    expect(await screen.findByRole("heading", { name: "Lantern Collection" })).toBeTruthy();
    const names = region()
      .getAllByRole("checkbox")
      .map((c) => c.closest("label")!.querySelector("b")!.textContent);
    expect(names).toEqual(["Title 1", "Title 2", "Title 3", "Title 4"]);
    expect(box(1).closest("label")!.textContent).toContain("This movie");
    expect(box(2).closest("label")!.textContent).not.toContain("This movie");
    expect(box(2).closest("label")!.textContent).toContain("2002");
    expect([box(3).checked, box(3).disabled]).toEqual([true, true]);
    expect(box(3).closest("label")!.textContent).toContain("Available");
    for (const n of [1, 2, 4]) expect([box(n).checked, box(n).disabled]).toEqual([false, false]);
    expect(go().disabled).toBe(true);
    expect(region().getByText("Nothing selected")).toBeTruthy();
  });

  it("selects every open movie with All and none with None, leaving held ones alone", async () => {
    const user = userEvent.setup();
    open("/requests/movie/1", { [route]: saga() });
    await screen.findByRole("heading", { name: "Lantern Collection" });
    const all = region().getByRole<HTMLButtonElement>("button", { name: "All" });
    const none = region().getByRole<HTMLButtonElement>("button", { name: "None" });
    expect([all.disabled, none.disabled]).toEqual([false, true]);
    await user.click(all);
    for (const n of [1, 2, 4]) expect(box(n).checked).toBe(true);
    expect([box(3).checked, box(3).disabled]).toEqual([true, true]);
    expect([all.disabled, none.disabled]).toEqual([true, false]);
    expect(region().getByText("3 movies selected")).toBeTruthy();
    await user.click(none);
    for (const n of [1, 2, 4]) expect(box(n).checked).toBe(false);
    expect(box(3).checked).toBe(true);
    expect([all.disabled, none.disabled]).toEqual([false, true]);
  });

  it("requests each picked movie on its own and locks its row", async () => {
    const user = userEvent.setup();
    open("/requests/movie/1", {
      [route]: saga(),
      "POST /requests": (b: unknown) => made((b as { tmdbId: number }).tmdbId),
    });
    await screen.findByRole("heading", { name: "Lantern Collection" });
    await user.click(box(2));
    await user.click(box(4));
    expect(region().getByText("2 movies selected")).toBeTruthy();
    await user.click(go());
    await waitFor(() => expect(box(4).disabled).toBe(true));
    expect(calls.filter((c) => c.key === "POST /requests").map((c) => c.body)).toEqual([
      { kind: "movie", tmdbId: 2 },
      { kind: "movie", tmdbId: 4 },
    ]);
    expect([box(2).checked, box(2).disabled]).toEqual([true, true]);
    expect(box(2).closest("label")!.textContent).toContain("Requested");
    expect(box(1).disabled).toBe(false);
    expect(region().getByText("Nothing selected")).toBeTruthy();
    // This movie's own Request still stands.
    expect(screen.getAllByRole("button", { name: "Request" })).toHaveLength(2);
  });

  it("keeps the lead Request for this movie alone, and locks its row once asked", async () => {
    const user = userEvent.setup();
    open("/requests/movie/1", { [route]: saga(), "POST /requests": made(1) });
    await screen.findByRole("heading", { name: "Lantern Collection" });
    const lead = screen.getAllByRole("button", { name: "Request" }).find((b) => b !== go())!;
    await user.click(lead);
    await waitFor(() => expect(box(1).disabled).toBe(true));
    expect(calls.filter((c) => c.key === "POST /requests").map((c) => c.body)).toEqual([
      { kind: "movie", tmdbId: 1 },
    ]);
    expect(box(1).checked).toBe(true);
    expect(box(2).checked).toBe(false);
    expect(screen.getAllByRole("button", { name: "Request" })).toEqual([go()]);
  });

  it("says the first refusal after trying the rest", async () => {
    const user = userEvent.setup();
    open("/requests/movie/1", {
      [route]: saga(),
      "POST /requests": (b: unknown) => {
        const id = (b as { tmdbId: number }).tmdbId;
        return id === 2 ? json({ code: "request_declined", message: "no" }, 409) : made(id);
      },
    });
    await screen.findByRole("heading", { name: "Lantern Collection" });
    await user.click(box(2));
    await user.click(box(4));
    await user.click(go());
    expect((await region().findByRole("alert")).textContent).toBe(
      "This title’s request was declined.",
    );
    expect(calls.filter((c) => c.key === "POST /requests")).toHaveLength(2);
  });
});

describe("Requests show page", () => {
  const route = "GET /discover/shows/5";
  const show = (extra = {}) =>
    details(5, "show", {
      seasons: [
        season(1, { available: true }),
        season(2, { requested: true }),
        season(3),
        season(4),
      ],
      ...extra,
    });

  it("locks seasons the library has or a request holds, and sends only the new ones", async () => {
    const user = userEvent.setup();
    open("/requests/show/5", {
      [route]: show({ request: { id: uid(70), status: "pending", mine: true } }),
      "POST /requests": request({
        kind: "show",
        tmdbId: 5,
        seasons: [
          { number: 2, available: false },
          { number: 3, available: false },
          { number: 4, available: false },
        ],
      }),
    });
    const box = async (n: number) =>
      (await screen.findByRole("checkbox", {
        name: new RegExp(`Season ${n}`),
      })) as HTMLInputElement;
    for (const n of [1, 2]) {
      const c = await box(n);
      expect([c.checked, c.disabled]).toEqual([true, true]);
    }
    for (const n of [3, 4]) {
      const c = await box(n);
      expect([c.checked, c.disabled]).toEqual([false, false]);
    }
    const seasons = screen.getByRole("region", { name: "Seasons" });
    expect(within(seasons).getByText("Available")).toBeTruthy();
    expect(within(seasons).getByText("Requested")).toBeTruthy();
    const go = screen.getByRole("button", { name: "Request" }) as HTMLButtonElement;
    expect(go.disabled).toBe(true);
    await user.click(await box(4));
    await user.click(await box(3));
    expect(go.disabled).toBe(false);
    await user.click(go);
    await waitFor(() => expect(calls.some((c) => c.key === "POST /requests")).toBe(true));
    expect(calls.find((c) => c.key === "POST /requests")!.body).toEqual({
      kind: "show",
      tmdbId: 5,
      seasons: [3, 4],
    });
    // The requested seasons lock, and nothing is left to ask for.
    await waitFor(async () => expect((await box(4)).disabled).toBe(true));
    expect((screen.getByRole("button", { name: "Request" }) as HTMLButtonElement).disabled).toBe(
      true,
    );
  });

  it("selects every open season with All and none with None, leaving held ones alone", async () => {
    const user = userEvent.setup();
    open("/requests/show/5", {
      [route]: show({ request: { id: uid(70), status: "pending", mine: true } }),
    });
    const box = (n: number) =>
      screen.getByRole<HTMLInputElement>("checkbox", { name: new RegExp(`Season ${n}`) });
    const seasons = within(await screen.findByRole("region", { name: "Seasons" }));
    const all = seasons.getByRole<HTMLButtonElement>("button", { name: "All" });
    const none = seasons.getByRole<HTMLButtonElement>("button", { name: "None" });
    expect([all.disabled, none.disabled]).toEqual([false, true]);
    await user.click(box(3));
    expect([all.disabled, none.disabled]).toEqual([false, false]);
    await user.click(all);
    expect([1, 2, 3, 4].map((n) => box(n).checked)).toEqual([true, true, true, true]);
    expect([box(1).disabled, box(2).disabled]).toEqual([true, true]);
    expect([all.disabled, none.disabled]).toEqual([true, false]);
    expect(seasons.getByText("2 seasons selected")).toBeTruthy();
    await user.click(none);
    expect([1, 2, 3, 4].map((n) => box(n).checked)).toEqual([true, true, false, false]);
    expect([all.disabled, none.disabled]).toEqual([false, true]);
  });

  it("hides Select when the request was declined", async () => {
    open("/requests/show/5", {
      [route]: show({ request: { id: uid(70), status: "declined", mine: true } }),
      [`GET /requests/${uid(70)}`]: request({ status: "declined" }),
    });
    await screen.findByRole("region", { name: "Seasons" });
    expect(screen.queryByRole("button", { name: "All" })).toBeNull();
    expect(screen.queryByRole("button", { name: "None" })).toBeNull();
  });

  it("says what a 409 request_declined means", async () => {
    const user = userEvent.setup();
    open("/requests/show/5", {
      [route]: show(),
      "POST /requests": err("request_declined", "conflict", 409),
    });
    await user.click(await screen.findByRole("checkbox", { name: /Season 3/ }));
    await user.click(screen.getByRole("button", { name: "Request" }));
    expect((await screen.findByRole("alert")).textContent).toBe(
      "This title’s request was declined.",
    );
  });
});

describe("My requests", () => {
  const mine = [
    request({
      id: uid(71),
      title: "Salt Harbor",
      kind: "show",
      tmdbId: 5,
      status: "processing",
      seasons: [
        { number: 1, available: true },
        { number: 2, available: false },
        { number: 3, available: false },
      ],
    }),
    request({
      id: uid(72),
      title: "Nine Winters",
      tmdbId: 6,
      status: "declined",
      reason: "Better edition soon.",
    }),
    request({ id: uid(73), title: "Quiet Machines", tmdbId: 7, status: "pending" }),
  ];

  it("lists the caller's requests with status, reason and seasons available", async () => {
    open("/requests/mine", { "GET /requests": page(mine) });
    const rowOf = async (name: string) =>
      (await screen.findByRole("link", { name })).closest("li") as HTMLElement;
    const shown = await rowOf("Salt Harbor");
    expect(shown.textContent).toContain("Processing");
    expect(shown.textContent).toContain("1 of 3 seasons available");
    expect(within(shown).getByRole("link", { name: "Salt Harbor" }).getAttribute("href")).toBe(
      "/requests/show/5",
    );
    const declined = await rowOf("Nine Winters");
    expect(declined.textContent).toContain("Declined");
    expect(declined.textContent).toContain("Better edition soon.");
    expect((await rowOf("Quiet Machines")).textContent).toContain("Requested");
    expect(calls.find((c) => c.key === "GET /requests")!.query).toBe("?mine=true");
    const tabs = screen.getByRole("navigation", { name: "View" });
    expect(
      within(tabs).getByRole("link", { name: "My requests" }).getAttribute("aria-current"),
    ).toBe("page");
    expect(screen.getAllByRole("button", { name: "Withdraw" })).toHaveLength(3);
    expect(document.body.textContent).not.toContain("endorsed");
  });

  it("withdraws a request and removes its row", async () => {
    const user = userEvent.setup();
    open("/requests/mine", {
      "GET /requests": page(mine),
      [`DELETE /requests/${uid(73)}`]: none,
    });
    const row = (await screen.findByRole("link", { name: "Quiet Machines" })).closest("li")!;
    await user.click(within(row).getByRole("button", { name: "Withdraw" }));
    await waitFor(() => expect(screen.queryByRole("link", { name: "Quiet Machines" })).toBeNull());
    expect(calls.find((c) => c.key === `DELETE /requests/${uid(73)}`)!.query).toBe(
      "?withdraw=true",
    );
    expect(screen.getByRole("link", { name: "Nine Winters" })).toBeTruthy();
  });

  it("opens the library's page for an available title", async () => {
    const r = request({
      id: uid(74),
      title: "Dune",
      tmdbId: 8,
      status: "available",
      itemId: uid(9),
    });
    open("/requests/mine", { "GET /requests": page([r]) });
    const link = await screen.findByRole("link", { name: "Dune" });
    expect(link.getAttribute("href")).toBe(`/movie/${uid(9)}`);
  });

  it("says when there are none", async () => {
    open("/requests/mine", { "GET /requests": page([]) });
    expect(await screen.findByText("You have not requested anything yet.")).toBeTruthy();
  });

  it("reads the list again when one of its requests changes", async () => {
    let status = "pending";
    let tell: (b: unknown) => void = () => {};
    open("/requests/mine", {
      "GET /requests": () => page([request({ id: uid(73), title: "Quiet Machines", status })]),
      "GET /events": (_: unknown, u: URL) =>
        u.searchParams.has("after")
          ? new Promise((r) => (tell = r))
          : { cursor: "c", resync: false, events: [] },
    });
    const row = (await screen.findByRole("link", { name: "Quiet Machines" })).closest("li")!;
    expect(row.textContent).toContain("Requested");
    await until(() => calls.some((c) => new URLSearchParams(c.query).has("after")));
    const asked = new URLSearchParams(calls.find((c) => c.key === "GET /events")!.query);
    expect(asked.getAll("kinds")).toContain("request");
    status = "approved";
    tell({
      cursor: "d",
      resync: false,
      events: [{ kind: "request", change: "approved", requestId: uid(73) }],
    });
    await waitFor(() => expect(row.textContent).toContain("Approved"));
    expect(calls.filter((c) => c.key === "GET /requests")).toHaveLength(2);
  });
});
