import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { uid } from "@rabbit-ears/core/uid";
import { acct, calls, health, me, none, page, renderApp, shell } from "../test-support";

const rows = [
  { kind: "next_up", enabled: true },
  { kind: "on_now", enabled: true },
  { kind: "occasion", enabled: true },
  { kind: "recently_added", enabled: true },
  { kind: "new_videos", enabled: true },
];

/** Helga's /me, or as another of its profiles, with her own preferences. */
const mine = (extra = {}, active = 1, top = {}) => {
  const base = me(active, top);
  const helga = { ...base.account, ...extra };
  return {
    ...base,
    account: helga,
    profiles: [helga, ...base.profiles.slice(1)],
  };
};

const open = (
  path = "/settings",
  {
    account = {},
    active = 1,
    gravatar = false,
    skipSegments = false,
    ...routes
  }: {
    account?: object;
    active?: number;
    gravatar?: boolean;
    skipSegments?: boolean;
  } & Record<string, unknown> = {},
) => {
  const m = mine(account, active, { gravatar, skipSegments });
  return renderApp(
    path,
    shell({
      "GET /me": () => m,
      "GET /friend-requests": { incoming: [], outgoing: [] },
      "GET /friends": page([]),
      "GET /track-languages": { audio: ["eng", "jpn"], subtitle: ["eng"] },
      ...routes,
    }),
  );
};

// The page is lazy; under a full parallel run its first import can outlast findBy's 1s default.
const nav = async () =>
  within(await screen.findByRole("navigation", { name: "Settings sections" }, { timeout: 4000 }));
/** The nav's links by the group each sits in, which a rule sets apart from the next. */
const groups = () =>
  [...document.querySelectorAll(".prefs > nav .grp")].map((g) =>
    [...g.querySelectorAll("a")].map((a) => a.textContent),
  );
const saved = (key: string) => calls.filter((c) => c.key === key).map((c) => c.body);

beforeEach(() => {
  calls.length = 0;
  localStorage.clear();
});

describe("settings sections", () => {
  it("lists the sections in rule-separated groups beside the header, Browsing unpicked", async () => {
    open();
    const n = await nav();
    expect(n.getByRole("heading", { level: 1, name: "Settings" })).toBeTruthy();
    expect(n.queryByText("Helga")).toBeNull();
    expect(n.queryByRole("radiogroup")).toBeNull();
    expect(groups()).toEqual([
      ["Browsing", "Playback"],
      ["Account", "Friends", "Household", "This device"],
      ["Credits", "Troubleshooting", "What’s new"],
    ]);
    expect(document.querySelectorAll(".prefs > nav hr")).toHaveLength(2);
    expect(n.getByRole("link", { name: "Browsing" }).getAttribute("aria-current")).toBe("page");
    expect(screen.getByRole("heading", { level: 2, name: "Browsing" })).toBeTruthy();
    expect(document.querySelector(".prefs.picked")).toBeNull();
  });

  it("picks the section an address names, and moves focus to its heading", async () => {
    open("/settings/playback");
    const n = await nav();
    expect(n.getByRole("link", { name: "Playback" }).getAttribute("aria-current")).toBe("page");
    expect(document.querySelector(".prefs.picked")).toBeTruthy();
    await waitFor(() =>
      expect(document.activeElement).toBe(
        screen.getByRole("heading", { level: 2, name: "Playback" }),
      ),
    );
  });

  it("moves focus to the heading of the section a link in the list chose", async () => {
    open();
    await userEvent.click((await nav()).getByRole("link", { name: "Playback" }));
    const h = await screen.findByRole("heading", { level: 2, name: "Playback" });
    await waitFor(() => expect(document.activeElement).toBe(h));
  });

  it("shows Browsing for an unknown section", async () => {
    open("/settings/nonsense");
    expect(await screen.findByRole("heading", { level: 2, name: "Browsing" })).toBeTruthy();
    expect(document.querySelector(".prefs.picked")).toBeNull();
  });

  it("offers a way back to the list from a picked section, none from a page of one", async () => {
    open("/settings/this-browser");
    await nav();
    expect(screen.getByRole("link", { name: "Settings", description: "" })).toBeTruthy();
    expect(document.querySelector("a.up")).toBeTruthy();
  });

  it("colors each group's icons alike, a kid's Account keeping its group's", async () => {
    open("/settings", { active: 2 });
    await nav();
    expect([...document.querySelectorAll(".prefs > nav .grp")].map((g) => g.className)).toEqual([
      "grp g1",
      "grp g2",
      "grp g3",
    ]);
  });

  it("gives a kid Browsing, Playback, Account, Troubleshooting and What’s new", async () => {
    open("/settings", { active: 2 });
    await nav();
    expect(groups()).toEqual([
      ["Browsing", "Playback"],
      ["Account"],
      ["Credits", "Troubleshooting", "What’s new"],
    ]);
    expect(document.querySelectorAll(".prefs > nav hr")).toHaveLength(2);
    expect(screen.getByRole("heading", { level: 2, name: "Browsing" })).toBeTruthy();
    expect(calls.map((c) => c.key)).not.toContain("GET /friend-requests");
  });

  it.each(["account", "credits", "whats-new", "troubleshooting"])("opens a kid's %s", async (s) => {
    open(`/settings/${s}`, { active: 2 });
    await nav();
    expect(location.pathname).toBe(`/settings/${s}`);
    expect(document.querySelector(".prefs.picked")).toBeTruthy();
  });

  it.each(["friends", "household/add-kid", "account/pin", "this-browser", "playback/x"])(
    "sends a kid's /settings/%s to the list",
    async (path) => {
      open(`/settings/${path}`, { active: 2 });
      expect(await screen.findByRole("heading", { level: 2, name: "Browsing" })).toBeTruthy();
      expect(location.pathname).toBe("/settings");
      expect(document.querySelector(".prefs.picked")).toBeNull();
    },
  );

  it.each([
    ["/preferences", "/settings"],
    ["/preferences/playback", "/settings/playback"],
    ["/preferences/account/password", "/settings/account/password"],
    ["/friends", "/settings/friends"],
    ["/household/add-kid", "/settings/household/add-kid"],
  ])("sends the old %s to %s", async (old, now) => {
    open(old);
    await nav();
    expect(location.pathname).toBe(now);
  });

  it("is in a kid's profile menu", async () => {
    open("/settings/playback", { active: 2 });
    await nav();
    await userEvent.click(screen.getByRole("button", { name: /Jason/ }));
    await userEvent.click(screen.getByRole("menuitem", { name: "Settings" }));
    expect(location.pathname).toBe("/settings");
  });

  it("badges Friends with the requests received", async () => {
    open("/settings", {
      "GET /friend-requests": {
        incoming: [{ id: uid(9), fromProfileId: uid(5), fromName: "Wren" }],
        outgoing: [],
      },
    });
    const link = await screen.findByRole("link", { name: "Friends, 1 request" });
    expect(link.querySelector(".n")!.textContent).toBe("1");
  });

  it("does not badge Friends without requests", async () => {
    open();
    const link = (await nav()).getByRole("link", { name: "Friends" });
    expect(link.getAttribute("aria-label")).toBeNull();
    expect(link.querySelector(".n")!.hasAttribute("hidden")).toBe(true);
  });
});

describe("browsing", () => {
  it("saves Hide kids’ content at once, then reads /me again", async () => {
    open("/settings/browsing", { [`PUT /profiles/${uid(1)}/preferences`]: {} });
    await userEvent.click(await screen.findByRole("switch", { name: "Hide kids’ content" }));
    await waitFor(() =>
      expect(saved(`PUT /profiles/${uid(1)}/preferences`)).toEqual([{ hideKidsContent: true }]),
    );
    await waitFor(() => expect(calls.filter((c) => c.key === "GET /me").length).toBe(2));
  });

  it("gives a kid Home's rows without Hide kids’ content", async () => {
    open("/settings/browsing", { active: 2 });
    expect(await screen.findByRole("list", { name: "Home rows" })).toBeTruthy();
    expect(screen.queryByRole("switch", { name: "Hide kids’ content" })).toBeNull();
    expect(screen.queryByText("Hide kids’ content")).toBeNull();
  });

  it("shows the failure of a save in the pane", async () => {
    open("/settings/browsing", {
      [`PUT /profiles/${uid(1)}/preferences`]: () =>
        new Response(JSON.stringify({ code: "bad", message: "Nope." }), {
          status: 400,
          headers: { "content-type": "application/json" },
        }),
    });
    await userEvent.click(await screen.findByRole("switch", { name: "Hide kids’ content" }));
    expect((await screen.findByRole("alert")).textContent).toBe("Nope.");
  });

  it("reads only Home again after a Home row is saved", async () => {
    open("/settings/browsing", {
      account: { homeRows: rows },
      [`PUT /profiles/${uid(1)}/preferences`]: (b: { homeRows: typeof rows }) => ({
        homeRows: b.homeRows,
      }),
    });
    const shown = await screen.findByRole("switch", { name: "On now" });
    const reads = () => calls.filter((c) => c.key === "GET /libraries").length;
    const before = reads();
    await userEvent.click(shown);
    await waitFor(() => expect((shown as HTMLInputElement).checked).toBe(false));
    await waitFor(() =>
      expect(saved(`PUT /profiles/${uid(1)}/preferences`).length).toBeGreaterThan(0),
    );
    // A query refetches on the next tick after its invalidation.
    await new Promise((r) => setTimeout(r, 50));
    expect(reads()).toBe(before);
  });

  it("lists Home's rows after Resume and saves a hide and a move, keeping focus", async () => {
    const put = {
      [`PUT /profiles/${uid(1)}/preferences`]: (b: { homeRows: typeof rows }) => ({
        homeRows: b.homeRows,
      }),
    };
    open("/settings/browsing", { account: { homeRows: rows }, ...put });
    const list = await screen.findByRole("list", { name: "Home rows" });
    const names = () =>
      within(list)
        .getAllByRole("listitem")
        .map((l) => l.textContent);
    expect(names()).toEqual([
      "Next up",
      "On now",
      "Occasions",
      "Recently added",
      "New from your channels",
    ]);
    const first = within(list).getByRole("button", {
      name: "Move Next up up",
    }) as HTMLButtonElement;
    expect(first.disabled).toBe(true);

    const up = within(list).getByRole("button", { name: "Move Recently added up" });
    up.focus();
    await userEvent.keyboard("{Enter}");
    await waitFor(() => expect(names()[2]).toBe("Recently added"));
    expect(document.activeElement).toBe(up);
    await userEvent.keyboard("{Enter}");
    await waitFor(() => expect(names()[1]).toBe("Recently added"));

    // The last row's down move is disabled, so focus lands on its up move.
    const last = within(list).getByRole("button", { name: "Move New from your channels down" });
    expect((last as HTMLButtonElement).disabled).toBe(true);
    const down = within(list).getByRole("button", { name: "Move Occasions down" });
    down.focus();
    await userEvent.keyboard("{Enter}");
    await waitFor(() => expect(names()[4]).toBe("Occasions"));
    expect(document.activeElement).toBe(
      within(list).getByRole("button", { name: "Move Occasions up" }),
    );

    const shown = within(list).getByRole("switch", { name: "Recently added" });
    shown.focus();
    await userEvent.keyboard(" ");
    await waitFor(() => expect((shown as HTMLInputElement).checked).toBe(false));
    expect(document.activeElement).toBe(shown);
    const bodies = saved(`PUT /profiles/${uid(1)}/preferences`) as { homeRows: typeof rows }[];
    expect(bodies.at(-1)!.homeRows.find((r) => r.kind === "recently_added")!.enabled).toBe(false);
    expect(bodies.at(-1)!.homeRows.map((r) => r.kind)).toEqual([
      "next_up",
      "recently_added",
      "on_now",
      "new_videos",
      "occasion",
    ]);
  });

  it("has the profile's new rows in /me, and Home read again on its next visit", async () => {
    const put = {
      [`PUT /profiles/${uid(1)}/preferences`]: (b: { homeRows: typeof rows }) => ({
        homeRows: b.homeRows,
      }),
    };
    const { client } = open("/settings/browsing", { account: { homeRows: rows }, ...put });
    const list = await screen.findByRole("list", { name: "Home rows" });
    client.setQueryData(["home", "stand-in"], { rows: [] });
    await userEvent.click(within(list).getByRole("button", { name: "Move On now up" }));
    await waitFor(() =>
      expect(client.getQueryState(["home", "stand-in"])?.isInvalidated).toBe(true),
    );
    const me = client.getQueryData<{ profiles: { id: string; homeRows?: typeof rows }[] }>(["me"])!;
    expect(me.profiles.find((p) => p.id === uid(1))!.homeRows!.map((r) => r.kind)).toEqual([
      "on_now",
      "next_up",
      "occasion",
      "recently_added",
      "new_videos",
    ]);
  });

  it("puts a row back and says why when it cannot be saved", async () => {
    open("/settings/browsing", {
      account: { homeRows: rows },
      [`PUT /profiles/${uid(1)}/preferences`]: () =>
        new Response(JSON.stringify({ code: "bad", message: "Not saved." }), {
          status: 500,
          headers: { "content-type": "application/json" },
        }),
    });
    const list = await screen.findByRole("list", { name: "Home rows" });
    await userEvent.click(within(list).getByRole("button", { name: "Move On now down" }));
    expect((await screen.findByRole("alert")).textContent).toBe("Not saved.");
    await waitFor(() =>
      expect(within(list).getAllByRole("listitem")[1].textContent).toBe("On now"),
    );
  });
});

describe("playback", () => {
  const put = { [`PUT /profiles/${uid(1)}/preferences`]: {} };

  it("saves Autoplay, and each skip on its own", async () => {
    open("/settings/playback", put);
    const auto = (await screen.findByRole("switch", { name: "Autoplay" })) as HTMLInputElement;
    expect(auto.checked).toBe(true);
    await userEvent.click(auto);
    await waitFor(() =>
      expect(saved(`PUT /profiles/${uid(1)}/preferences`)).toEqual([{ autoplay: false }]),
    );
    calls.length = 0;
    await userEvent.selectOptions(await screen.findByLabelText("Skip forward"), "30");
    await waitFor(() =>
      expect(saved(`PUT /profiles/${uid(1)}/preferences`)).toEqual([{ skipForwardSeconds: 30 }]),
    );
    calls.length = 0;
    await userEvent.selectOptions(await screen.findByLabelText("Skip back"), "20");
    await waitFor(() =>
      expect(saved(`PUT /profiles/${uid(1)}/preferences`)).toEqual([{ skipBackSeconds: 20 }]),
    );
  });

  it("reads /me again after a save without resetting the other queries", async () => {
    const { client } = open("/settings/playback", put);
    client.setQueryData(["home", "stand-in"], { rows: [] });
    await userEvent.click(await screen.findByRole("switch", { name: "Autoplay" }));
    await waitFor(() => expect(calls.filter((c) => c.key === "GET /me").length).toBe(2));
    await new Promise((r) => setTimeout(r, 50));
    expect(client.getQueryData(["home", "stand-in"])).toEqual({ rows: [] });
  });

  it("puts a switch and a select back when their save fails", async () => {
    const refuse = () =>
      new Response(JSON.stringify({ code: "bad", message: "Nope." }), {
        status: 403,
        headers: { "content-type": "application/json" },
      });
    open("/settings/playback", {
      [`PUT /profiles/${uid(1)}/preferences`]: refuse,
    });
    const auto = (await screen.findByRole("switch", { name: "Autoplay" })) as HTMLInputElement;
    await userEvent.click(auto);
    expect((await screen.findByRole("alert")).textContent).toBe("Nope.");
    await waitFor(() => expect(auto.checked).toBe(true));
    const skip = screen.getByLabelText("Skip forward") as HTMLSelectElement;
    await userEvent.selectOptions(skip, "30");
    await waitFor(() => expect(skip.value).toBe("10"));
    const audio = screen.getByLabelText("Audio language") as HTMLSelectElement;
    await waitFor(() => expect(audio.options.length).toBe(3));
    await userEvent.selectOptions(audio, "jpn");
    await waitFor(() => expect(audio.value).toBe(""));
  });

  it("offers intros and credits only while the server finds them", async () => {
    open("/settings/playback");
    expect(await screen.findByLabelText("Skip back")).toBeTruthy();
    expect(screen.queryByLabelText("Intros")).toBeNull();
    expect(screen.queryByLabelText("Credits")).toBeNull();
  });

  it("offers no intros and credits from a server too old to say", async () => {
    const old = mine();
    expect("skipSegments" in old).toBe(false);
    open("/settings/playback", { "GET /me": () => old });
    expect(await screen.findByLabelText("Skip back")).toBeTruthy();
    expect(screen.queryByLabelText("Intros")).toBeNull();
  });

  it("saves what intros and credits do, each on its own, a kid's for the kid", async () => {
    open("/settings/playback", {
      active: 2,
      skipSegments: true,
      [`PUT /profiles/${uid(2)}/preferences`]: {},
    });
    const intros = (await screen.findByLabelText("Intros")) as HTMLSelectElement;
    expect([...intros.options].map((o) => o.textContent)).toEqual([
      "Show Skip Intro",
      "Skip automatically",
      "Off",
    ]);
    expect(intros.value).toBe("button");
    await userEvent.selectOptions(intros, "auto");
    await waitFor(() =>
      expect(saved(`PUT /profiles/${uid(2)}/preferences`)).toEqual([{ introSkip: "auto" }]),
    );
    calls.length = 0;
    await userEvent.selectOptions(screen.getByLabelText("Credits"), "off");
    await waitFor(() =>
      expect(saved(`PUT /profiles/${uid(2)}/preferences`)).toEqual([{ creditsSkip: "off" }]),
    );
  });

  it("starts intros and credits from the profile's own", async () => {
    open("/settings/playback", {
      account: { introSkip: "off", creditsSkip: "auto" },
      skipSegments: true,
    });
    expect(((await screen.findByLabelText("Intros")) as HTMLSelectElement).value).toBe("off");
    expect((screen.getByLabelText("Credits") as HTMLSelectElement).value).toBe("auto");
  });

  it("starts the skips from the profile's own", async () => {
    open("/settings/playback", { account: { skipForwardSeconds: 60, skipBackSeconds: 20 } });
    expect(((await screen.findByLabelText("Skip forward")) as HTMLSelectElement).value).toBe("60");
    expect((screen.getByLabelText("Skip back") as HTMLSelectElement).value).toBe("20");
  });

  it("picks the audio and subtitle languages from the library's, keeping the profile's own", async () => {
    open("/settings/playback", { account: { subtitleLanguage: "fra" }, ...put });
    const audio = (await screen.findByLabelText("Audio language")) as HTMLSelectElement;
    await waitFor(() =>
      expect([...audio.options].map((o) => o.textContent)).toEqual([
        "File’s default",
        "English",
        "Japanese",
      ]),
    );
    const subs = screen.getByLabelText("Subtitle language") as HTMLSelectElement;
    await waitFor(() =>
      expect([...subs.options].map((o) => o.textContent)).toEqual([
        "Same as audio",
        "English",
        "French",
      ]),
    );
    expect(subs.value).toBe("fra");
    await userEvent.selectOptions(audio, "jpn");
    await waitFor(() =>
      expect(saved(`PUT /profiles/${uid(1)}/preferences`)).toEqual([{ audioLanguage: "jpn" }]),
    );
  });

  it("picks when to show subtitles, as labels alone, from the profile's own", async () => {
    open("/settings/playback", { account: { subtitleMode: "never" }, ...put });
    const mode = (await screen.findByLabelText("Show subtitles")) as HTMLSelectElement;
    expect([...mode.options].map((o) => o.textContent)).toEqual([
      "Always",
      "For foreign speech",
      "Never",
    ]);
    expect(mode.value).toBe("never");
    expect(mode.closest(".row")!.querySelector(".sub")).toBeNull();
    const order = [...document.querySelectorAll(".row b")].map((b) => b.textContent);
    expect(order.indexOf("Show subtitles")).toBe(order.indexOf("Subtitle language") + 1);
    await userEvent.selectOptions(mode, "always");
    await waitFor(() =>
      expect(saved(`PUT /profiles/${uid(1)}/preferences`)).toEqual([{ subtitleMode: "always" }]),
    );
  });

  it("shows subtitles for foreign speech until the profile says otherwise", async () => {
    open("/settings/playback", put);
    expect(((await screen.findByLabelText("Show subtitles")) as HTMLSelectElement).value).toBe(
      "foreign",
    );
  });

  it("leaves out Show subtitles on a server that cannot set it", async () => {
    open("/settings/playback", { "GET /health": { ...health, features: [] }, ...put });
    await screen.findByLabelText("Subtitle language");
    expect(screen.queryByLabelText("Show subtitles")).toBeNull();
  });

  it("still lets the profile's own language show when the library's cannot be read", async () => {
    open("/settings/playback", {
      account: { audioLanguage: "deu" },
      "GET /track-languages": () => new Response("x", { status: 500 }),
    });
    const audio = (await screen.findByLabelText("Audio language")) as HTMLSelectElement;
    expect(audio.value).toBe("deu");
  });
});

describe("this browser", () => {
  it("keeps Remember profile and Skip PIN on this browser, never on the server", async () => {
    open("/settings/this-browser");
    const keep = (await screen.findByRole("switch", {
      name: "Remember profile",
    })) as HTMLInputElement;
    const skip = screen.getByRole("switch", { name: "Skip PIN" }) as HTMLInputElement;
    expect(keep.checked && skip.checked).toBe(true);
    expect(screen.getByText("On this browser, for Helga’s sign-in.")).toBeTruthy();
    await userEvent.click(skip);
    expect(JSON.parse(localStorage.getItem(`rabbit-ears.remember.${uid(1)}`)!)).toEqual({
      profile: true,
      skipPin: false,
    });
    await userEvent.click(keep);
    expect(JSON.parse(localStorage.getItem(`rabbit-ears.remember.${uid(1)}`)!)).toEqual({
      profile: false,
      skipPin: false,
    });
    expect(screen.queryByRole("switch", { name: "Skip PIN" })).toBeNull();
    expect(calls.filter((c) => c.key.startsWith("PUT"))).toEqual([]);
  });
});

describe("what's new", () => {
  it("lists the web app's changes by day", async () => {
    open("/settings/whats-new");
    expect(await screen.findByRole("heading", { level: 2, name: "What’s new" })).toBeTruthy();
    expect(document.querySelectorAll(".log").length).toBeGreaterThan(0);
  });
});

describe("credits", () => {
  const packages = [
    { name: "hls.js", version: "1.6.15", license: "Apache-2.0", text: "Apache License text" },
    { name: "react", version: "19.3.1", license: "MIT", text: "MIT License text" },
  ];
  beforeEach(() => {
    const real = globalThis.fetch;
    vi.spyOn(globalThis, "fetch").mockImplementation((input, init) =>
      String(input).endsWith("/open-source.json")
        ? Promise.resolve(new Response(JSON.stringify(packages)))
        : real(input, init),
    );
  });
  afterEach(() => vi.restoreAllMocks());

  const sources = [
    { name: "Gravatar", url: "https://gravatar.com", notice: "Profile pictures" },
    { name: "TMDB", url: "https://www.themoviedb.org", notice: "Not endorsed by TMDB." },
  ];

  it("lists the server's sources with their notices, as links out", async () => {
    open("/settings/credits", { "GET /credits": { sources, extensions: [] } });
    const link = await screen.findByRole("link", { name: /TMDB/ });
    expect(link.getAttribute("href")).toBe("https://www.themoviedb.org");
    expect(link.getAttribute("target")).toBe("_blank");
    expect(link.textContent).toContain("Not endorsed by TMDB.");
    expect(screen.getByRole("heading", { level: 3, name: "Data and services" })).toBeTruthy();
  });

  it("lists the bundled packages with their license ids, and opens one’s license", async () => {
    open("/settings/credits", { "GET /credits": { sources, extensions: [] } });
    const first = await screen.findByRole("button", { name: /hls\.js/ });
    expect(
      screen.getAllByRole("button", { name: /Apache-2.0|MIT/ }).map((b) => b.textContent),
    ).toEqual(["hls.jsApache-2.0", "reactMIT"]);
    await userEvent.click(first);
    const h = await screen.findByRole("heading", { level: 2, name: "hls.js" });
    await waitFor(() => expect(document.activeElement).toBe(h));
    expect(screen.getByText("Version 1.6.15 · Apache-2.0")).toBeTruthy();
    expect(screen.getByText("Apache License text")).toBeTruthy();
    await userEvent.click(screen.getByRole("button", { name: "Credits" }));
    expect(await screen.findByRole("heading", { level: 2, name: "Credits" })).toBeTruthy();
    expect(screen.getByRole("button", { name: /react/ })).toBeTruthy();
  });

  it("shows a kid the same", async () => {
    open("/settings/credits", { active: 2, "GET /credits": { sources, extensions: [] } });
    expect(await screen.findByRole("link", { name: /Gravatar/ })).toBeTruthy();
    expect(await screen.findByRole("button", { name: /react/ })).toBeTruthy();
  });

  it("shows why the list did not load", async () => {
    open("/settings/credits", {
      "GET /credits": () =>
        new Response(JSON.stringify({ code: "bad", message: "No credits." }), {
          status: 500,
          headers: { "content-type": "application/json" },
        }),
    });
    expect((await screen.findByRole("alert")).textContent).toBe("No credits.");
  });
});

describe("account", () => {
  const prefs = `PUT /profiles/${uid(1)}/preferences`;
  const switchOf = () => screen.queryByRole("switch", { name: "Use Gravatar" });
  const picker = () => screen.queryByRole("radiogroup", { name: "Monogram color" });

  it.each([
    { server: true, use: undefined, kid: false, switchOn: true, colors: false },
    { server: true, use: true, kid: false, switchOn: true, colors: false },
    { server: true, use: false, kid: false, switchOn: false, colors: true },
    { server: false, use: undefined, kid: false, switchOn: undefined, colors: true },
    { server: false, use: true, kid: false, switchOn: undefined, colors: true },
    { server: true, use: undefined, kid: true, switchOn: undefined, colors: true },
    { server: false, use: undefined, kid: true, switchOn: undefined, colors: true },
  ])(
    "shows the Use Gravatar switch and Monogram color picker: $server $use kid $kid",
    async ({ server, use, kid, switchOn, colors }) => {
      open("/settings/account", {
        active: kid ? 2 : 1,
        gravatar: server,
        account: { useGravatar: use },
      });
      expect(await screen.findByRole("heading", { level: 2, name: "Account" })).toBeTruthy();
      expect(document.querySelector(".pane .ident b")!.textContent).toBe(kid ? "Jason" : "Helga");
      const sw = switchOf();
      expect(sw === null).toBe(switchOn === undefined);
      if (sw) expect((sw as HTMLInputElement).checked).toBe(switchOn);
      expect(picker() !== null).toBe(colors);
      expect(screen.queryByText("Shows the picture linked", { exact: false })).toBeNull();
    },
  );

  it("saves Use Gravatar at once", async () => {
    open("/settings/account", { gravatar: true, [prefs]: {} });
    await userEvent.click(await screen.findByRole("switch", { name: "Use Gravatar" }));
    await waitFor(() => expect(saved(prefs)).toEqual([{ useGravatar: false }]));
  });

  it("saves the color at once", async () => {
    open("/settings/account", { [prefs]: {} });
    await userEvent.click(await screen.findByRole("radio", { name: "Teal" }));
    await waitFor(() => expect(saved(prefs)).toEqual([{ color: "#2E6B5B" }]));
  });

  it("saves a kid's own color, and gives a kid nothing else", async () => {
    const kidPrefs = `PUT /profiles/${uid(2)}/preferences`;
    open("/settings/account", { active: 2, [kidPrefs]: {} });
    await userEvent.click(await screen.findByRole("radio", { name: "Plum" }));
    await waitFor(() => expect(saved(kidPrefs)).toEqual([{ color: "#6B2E5A" }]));
    for (const name of ["Password", "PIN", "Admin"]) {
      expect(screen.queryByRole("link", { name: new RegExp(`^${name}`) })).toBeNull();
    }
    expect(screen.queryByRole("button", { name: "Delete account…" })).toBeNull();
  });

  it("offers Password, PIN and Delete account, and Admin only to an admin", async () => {
    open("/settings/account");
    expect(await screen.findByRole("link", { name: "Password" })).toBeTruthy();
    expect(screen.getByRole("link", { name: /^PIN/ }).getAttribute("href")).toBe(
      "/settings/account/pin",
    );
    expect(screen.getByRole("link", { name: "Admin" }).getAttribute("href")).toBe("/admin/");
    expect(screen.getByRole("button", { name: "Delete account…" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Leave this household…" })).toBeNull();
  });

  it("offers Admin to no one else", async () => {
    open("/settings/account", { account: { isAdmin: false } });
    await screen.findByRole("link", { name: "Password" });
    expect(screen.queryByRole("link", { name: "Admin" })).toBeNull();
  });

  it("changes the password, after the same checks as a join link", async () => {
    open("/settings/account/password", { "PUT /me/password": none });
    expect(await screen.findByRole("heading", { level: 2, name: "Change password" })).toBeTruthy();
    expect(document.querySelector("a.back")!.getAttribute("href")).toBe("/settings/account");
    const type = (label: string, v: string) => userEvent.type(screen.getByLabelText(label), v);
    await type("Current password", "old one here!");
    await type("New password", "short");
    await type("Confirm new password", "short");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect((await screen.findByRole("alert")).textContent).toBe("Use at least 12 characters.");
    await userEvent.clear(screen.getByLabelText("New password"));
    await type("New password", "a long enough one");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect((await screen.findByRole("alert")).textContent).toBe("The new passwords do not match.");
    await userEvent.clear(screen.getByLabelText("Confirm new password"));
    await type("Confirm new password", "a long enough one");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect((await screen.findByRole("status")).textContent).toBe("Password changed.");
    expect(saved("PUT /me/password")).toEqual([
      { currentPassword: "old one here!", newPassword: "a long enough one" },
    ]);
    expect((screen.getByLabelText("Current password") as HTMLInputElement).value).toBe("");
  });

  it("sends one change for a double click on Save", async () => {
    open("/settings/account/password", {
      "PUT /me/password": async () => {
        await new Promise((r) => setTimeout(r, 50));
        return none();
      },
    });
    const type = async (label: string, v: string) =>
      userEvent.type(await screen.findByLabelText(label), v);
    await type("Current password", "old one here!");
    await type("New password", "a long enough one");
    await type("Confirm new password", "a long enough one");
    await userEvent.dblClick(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(screen.getByRole("status").textContent).toBe("Password changed."));
    expect(saved("PUT /me/password")).toHaveLength(1);
  });

  it("says a wrong current password is wrong", async () => {
    open("/settings/account/password", {
      "PUT /me/password": () =>
        new Response(JSON.stringify({ code: "forbidden", message: "Forbidden." }), {
          status: 403,
          headers: { "content-type": "application/json" },
        }),
    });
    const type = async (label: string, v: string) =>
      userEvent.type(await screen.findByLabelText(label), v);
    await type("Current password", "wrong");
    await type("New password", "a long enough one");
    await type("Confirm new password", "a long enough one");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect((await screen.findByRole("alert")).textContent).toBe("The current password is wrong.");
  });

  it("sets the PIN on its page, then returns to Account", async () => {
    open("/settings/account/pin", { [`PUT /profiles/${uid(1)}/pin`]: none });
    expect(await screen.findByRole("heading", { level: 2, name: "Set a PIN" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Remove PIN" })).toBeNull();
    await userEvent.type(screen.getByLabelText("PIN"), "2468");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(saved(`PUT /profiles/${uid(1)}/pin`)).toEqual([{ pin: "2468" }]));
    expect(await screen.findByRole("heading", { level: 2, name: "Account" })).toBeTruthy();
    expect(location.pathname).toBe("/settings/account");
  });

  it("changes and removes a PIN that is set", async () => {
    open("/settings/account/pin", {
      account: { hasPin: true },
      [`DELETE /profiles/${uid(1)}/pin`]: none,
    });
    expect(await screen.findByRole("heading", { level: 2, name: "Change your PIN" })).toBeTruthy();
    await userEvent.click(screen.getByRole("button", { name: "Remove PIN" }));
    expect(await screen.findByRole("heading", { level: 2, name: "Account" })).toBeTruthy();
    expect(calls.map((c) => c.key)).toContain(`DELETE /profiles/${uid(1)}/pin`);
  });

  describe("a visiting adult", () => {
    const visiting = (path: string, extra = {}) =>
      renderApp(
        path,
        shell({
          "GET /me": () => {
            const m = me(1);
            const v = acct(1, "Helga", "adult", { present: true, isAdmin: true });
            return { ...m, account: v, profiles: [v, ...m.profiles.slice(1)] };
          },
          "GET /friend-requests": { incoming: [], outgoing: [] },
          ...extra,
        }),
      );

    it("leaves this household in place of setting a PIN", async () => {
      visiting("/settings/account", {
        [`DELETE /profiles/${uid(1)}`]: none,
      });
      expect(await screen.findByRole("link", { name: "Password" })).toBeTruthy();
      expect(screen.queryByRole("link", { name: /^PIN/ })).toBeNull();
      await userEvent.click(screen.getByRole("button", { name: "Leave this household…" }));
      const d = await screen.findByRole("dialog", { name: "Leave this household?" });
      expect(d.textContent).toContain(
        "You stay in your own household. Nothing of yours is deleted.",
      );
      await userEvent.click(within(d).getByRole("button", { name: "Leave" }));
      await waitFor(() => expect(calls.map((c) => c.key)).toContain(`DELETE /profiles/${uid(1)}`));
      await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    });

    it("shows Account, not the PIN page, to one who types its address", async () => {
      visiting("/settings/account/pin");
      expect(await screen.findByRole("heading", { level: 2, name: "Account" })).toBeTruthy();
      expect(screen.queryByRole("button", { name: "Remove PIN" })).toBeNull();
    });

    it("keeps its password page", async () => {
      visiting("/settings/account/password");
      expect(
        await screen.findByRole("heading", { level: 2, name: "Change password" }),
      ).toBeTruthy();
    });
  });
});

describe("delete account", () => {
  const plan = (p: object) => ({ "GET /me/deletion": p });

  it("asks for the password after saying what goes, deletes, then signs out", async () => {
    open("/settings/account", {
      ...plan({ outcome: "household", kidNames: ["Jason"] }),
      "POST /me/deletion": () => ({}),
      "POST /auth/sign-out": none,
    });
    await userEvent.click(await screen.findByRole("button", { name: "Delete account…" }));
    const d = await screen.findByRole("dialog", { name: "Delete your account?" });
    expect(d.textContent).toContain(
      "You are the household’s only adult, so the household goes too, with Jason and everything of theirs.",
    );
    await userEvent.type(within(d).getByLabelText("Password"), "hunter2 hunter2");
    await userEvent.click(within(d).getByRole("button", { name: "Delete account" }));
    await waitFor(() =>
      expect(saved("POST /me/deletion")).toEqual([{ password: "hunter2 hunter2" }]),
    );
    await waitFor(() => expect(calls.map((c) => c.key)).toContain("POST /auth/sign-out"));
  });

  it("says a wrong password is wrong, and a lockout is a lockout", async () => {
    let status = 403;
    open("/settings/account", {
      ...plan({ outcome: "none", kidNames: [] }),
      "POST /me/deletion": () =>
        new Response(JSON.stringify({ code: "x", message: "Server says." }), {
          status,
          headers: { "content-type": "application/json" },
        }),
    });
    await userEvent.click(await screen.findByRole("button", { name: "Delete account…" }));
    const d = await screen.findByRole("dialog", { name: "Delete your account?" });
    await userEvent.type(within(d).getByLabelText("Password"), "nope");
    await userEvent.click(within(d).getByRole("button", { name: "Delete account" }));
    expect((await within(d).findByRole("alert")).textContent).toBe("The password is wrong.");
    status = 429;
    await userEvent.click(within(d).getByRole("button", { name: "Delete account" }));
    await waitFor(() =>
      expect(within(d).getByRole("alert").textContent).toBe(
        "Too many tries. Wait a few minutes and try again.",
      ),
    );
  });

  it("tells the server’s only admin why their account stays, with nothing to submit", async () => {
    open("/settings/account", plan({ outcome: "refused", kidNames: [] }));
    await userEvent.click(await screen.findByRole("button", { name: "Delete account…" }));
    const d = await screen.findByRole("dialog", { name: "Delete your account?" });
    expect(d.textContent).toContain("You are the server’s only admin");
    expect(within(d).queryByLabelText("Password")).toBeNull();
    await userEvent.click(within(d).getByRole("button", { name: "OK" }));
    expect(screen.queryByRole("dialog")).toBeNull();
    expect(calls.map((c) => c.key)).not.toContain("POST /me/deletion");
  });
});
