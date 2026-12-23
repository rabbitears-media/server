// The admin's Credits: the services the server uses, each extension's works, and the open-source
// software the admin and the server ship, each opening to its license.
import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { uid } from "@rabbit-ears/core/uid";
import { renderAdmin, shell } from "../test-support";

const sources = [
  { name: "Gravatar", url: "https://gravatar.com", notice: "Profile pictures" },
  { name: "TMDB", url: "https://www.themoviedb.org", notice: "Not endorsed by TMDB." },
];
const extensions = [
  {
    id: uid(5),
    name: "Bridge",
    credits: [
      { name: "Radarr", url: "https://radarr.video", license: "GPL-3.0" },
      { name: "Sonarr", url: "https://sonarr.tv", license: "GPL-3.0", notice: "Used with thanks." },
    ],
  },
  { id: uid(6), name: "Quiet", credits: [] },
];
const packages = [
  { name: "github.com/google/uuid", version: "v1.6.0", license: "BSD-3-Clause", text: "BSD text" },
  { name: "react", version: "19.3.1", license: "MIT", text: "MIT text" },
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

const open = () => renderAdmin("/credits", shell({ "GET /credits": { sources, extensions } }));

describe("credits", () => {
  it("is the Credits link's page, titled Credits", async () => {
    open();
    expect(await screen.findByRole("heading", { level: 1, name: "Credits" })).toBeTruthy();
    const link = within(screen.getByRole("navigation", { name: "Admin" })).getByRole("link", {
      name: "Credits",
    });
    expect(link.getAttribute("href")).toBe("/admin/credits");
    expect(link.getAttribute("aria-current")).toBe("page");
    await vi.waitFor(() => expect(document.title).toBe("Credits - Den Admin"));
  });

  it("lists the server's sources with their notices, as links out", async () => {
    open();
    const link = await screen.findByRole("link", { name: /TMDB/ });
    expect(link.getAttribute("href")).toBe("https://www.themoviedb.org");
    expect(link.getAttribute("target")).toBe("_blank");
    expect(link.textContent).toContain("Not endorsed by TMDB.");
  });

  it("lists each extension's works under its name, with license, link and any notice", async () => {
    open();
    expect(await screen.findByRole("heading", { level: 3, name: "Extensions" })).toBeTruthy();
    expect(screen.getByRole("heading", { level: 4, name: "Bridge" })).toBeTruthy();
    const radarr = screen.getByRole("link", { name: /Radarr/ });
    expect(radarr.getAttribute("href")).toBe("https://radarr.video");
    expect(radarr.getAttribute("target")).toBe("_blank");
    expect(radarr.textContent).toContain("GPL-3.0");
    const sonarr = screen.getByRole("link", { name: /Sonarr/ });
    expect(sonarr.textContent).toContain("Used with thanks.");
    // An extension crediting nothing has no heading to show.
    expect(screen.queryByRole("heading", { name: "Quiet" })).toBeNull();
    const titles = screen.getAllByRole("heading", { level: 3 }).map((h) => h.textContent);
    expect(titles).toEqual(["Data and services", "Extensions", "Open-source software"]);
  });

  it("leaves out Extensions when none credits anything", async () => {
    renderAdmin(
      "/credits",
      shell({ "GET /credits": { sources, extensions: [{ ...extensions[1] }] } }),
    );
    await screen.findByRole("link", { name: /TMDB/ });
    expect(screen.queryByRole("heading", { name: "Extensions" })).toBeNull();
  });

  it("lists the packages with their license ids, and opens one's license", async () => {
    open();
    const first = await screen.findByRole("button", { name: /uuid/ });
    expect(
      screen.getAllByRole("button", { name: /BSD-3-Clause|MIT/ }).map((b) => b.textContent),
    ).toEqual(["github.com/google/uuidBSD-3-Clause", "reactMIT"]);
    await userEvent.click(first);
    expect(
      await screen.findByRole("heading", { level: 1, name: "github.com/google/uuid" }),
    ).toBeTruthy();
    expect(screen.getByText("Version v1.6.0 · BSD-3-Clause")).toBeTruthy();
    expect(screen.getByText("BSD text")).toBeTruthy();
    await userEvent.click(screen.getByRole("button", { name: "Credits" }));
    expect(await screen.findByRole("button", { name: /react/ })).toBeTruthy();
  });

  it("says what failed to load", async () => {
    renderAdmin("/credits", shell());
    expect((await screen.findByRole("alert")).textContent).toBe("no mock GET /credits");
  });
});
