import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { uid } from "@rabbit-ears/core/uid";
import { calls, json, none, page, renderAdmin, shell, ts, until } from "../test-support";

const key = (id: number, name: string, extra = {}) => ({
  id: uid(id),
  name,
  access: "read",
  accountId: uid(1),
  accountName: "Ada",
  createdAt: ts,
  modifiedAt: ts,
  ...extra,
});

const extension = {
  id: uid(70),
  slug: "sorter",
  name: "Sorter",
  version: "1.0.0",
  baseUrl: "http://sorter.local",
  serverUrl: "http://den.local",
  nav: [],
  apiKeyId: uid(71),
  webhookId: uid(72),
  operations: [],
  events: [],
  createdAt: ts,
  modifiedAt: ts,
};

const openWith = (extra = {}) =>
  renderAdmin(
    "/integrations",
    shell({
      "GET /api-keys": page([]),
      "GET /webhooks": page([]),
      "GET /extensions": page([extension]),
      ...extra,
    }),
  );
const open = (keys: unknown[]) => openWith({ "GET /api-keys": page(keys) });
const region = () => screen.findByRole("region", { name: "API keys" });
const rowOf = (name: string) =>
  within(screen.getByRole("region", { name: "API keys" })).getByRole("row", {
    name: new RegExp(name),
  });
const sheet = () => document.querySelector<HTMLElement>(".dialog.sheet")!;
const card = () => within(screen.getByRole("region", { name: "API keys" }));
const dialogBox = () => [...document.querySelectorAll<HTMLElement>(".dialog")].at(-1)!;
const asked = () => within(screen.getByRole("dialog", { name: "Are you sure?" }));
const answer = (t: "Yes" | "No") => userEvent.click(asked().getByRole("button", { name: t }));
const refusal = (message: string) => json({ code: "bad_request", message }, 400);
const buttons = (el: HTMLElement) =>
  within(el)
    .getAllByRole("button")
    .map((b) => b.textContent);
const edit = (name: string) =>
  userEvent.click(within(rowOf(name)).getByRole("button", { name: "Edit" }));
const live = key(11, "Home Assistant", {
  lastUsedAt: new Date(Date.now() - 4 * 60_000).toISOString(),
});
const lapsed = key(12, "Old importer", { expiresAt: "2020-11-01T12:00:00Z" });

beforeEach(() => {
  calls.length = 0;
  localStorage.clear();
});

describe("API keys card", () => {
  it("shows a scoped key as Scoped with its operation count", async () => {
    open([key(1, "Hook", { access: "scoped", operations: ["listLibraries", "listStations"] })]);
    await region();
    expect(rowOf("Hook").textContent).toContain("Scoped (2 operations)");
    await userEvent.click(within(rowOf("Hook")).getByRole("button", { name: "Edit" }));
    expect(sheet().textContent).toContain("Scoped (2 operations)");
    expect(within(sheet()).getByRole("button", { name: "Revoke" })).toBeTruthy();
  });

  it("says 1 operation, not 1 operations", async () => {
    open([key(3, "One", { access: "scoped", operations: ["listStations"] })]);
    await region();
    expect(rowOf("One").textContent).toContain("Scoped (1 operation)");
  });

  it("tags a managed key with its extension and offers no rotate or delete", async () => {
    open([
      key(2, "Sorter key", { access: "scoped", operations: ["listStations"], managedBy: uid(70) }),
    ]);
    await region();
    expect(rowOf("Sorter key").textContent).toContain("Managed by Sorter");
    await userEvent.click(within(rowOf("Sorter key")).getByRole("button", { name: "Edit" }));
    expect(sheet().textContent).toContain("Managed by Sorter");
    expect(sheet().querySelector(".dangers")).toBeNull();
    expect(within(sheet()).queryByRole("button", { name: /Rotate|Revoke|Delete/ })).toBeNull();
  });

  it("lists keys with their access and who made them, an expired one greyed, each with Edit only", async () => {
    openWith({
      "GET /api-keys": page([live, key(13, "Provisioning", { access: "admin" }), lapsed]),
    });
    await region();
    const cells = within(rowOf("Home Assistant"))
      .getAllByRole("cell")
      .map((c) => c.textContent);
    expect(cells.slice(0, 5)).toEqual(["Home Assistant", "Read only", "Ada", "Never", "4m ago"]);
    expect(rowOf("Home Assistant").querySelector("time")?.title).toBeTruthy();
    expect(buttons(rowOf("Home Assistant"))).toEqual(["Edit"]);
    expect(within(rowOf("Provisioning")).getByText("Admin").classList).toContain("warn");
    expect(rowOf("Old importer").classList).toContain("expired");
    expect(rowOf("Home Assistant").classList).not.toContain("expired");
    expect(rowOf("Old importer").textContent).toContain("Expired ");
    expect(buttons(rowOf("Old importer"))).toEqual(["Edit"]);
    expect(card().getByRole("heading").textContent).toBe("API keys3New API Key");
  });

  it("sorts by a clicked header, dates chronologically and never-expiring last", async () => {
    openWith({
      "GET /api-keys": page([
        key(21, "Bravo", {
          expiresAt: "2099-02-01T00:00:00Z",
          lastUsedAt: "2026-03-01T00:00:00Z",
        }),
        key(22, "Alpha"),
        key(23, "Charlie", {
          expiresAt: "2099-01-01T00:00:00Z",
          lastUsedAt: "2026-02-01T00:00:00Z",
        }),
      ]),
    });
    await region();
    const order = () =>
      card()
        .getAllByRole("row")
        .slice(1)
        .map((r) => within(r).getAllByRole("cell")[0].textContent);
    const sortBy = (n: string) => userEvent.click(card().getByRole("button", { name: n }));
    await sortBy("Name");
    expect(order()).toEqual(["Alpha", "Bravo", "Charlie"]);
    await sortBy("Expires");
    expect(order()).toEqual(["Charlie", "Bravo", "Alpha"]);
    await sortBy("Last used");
    expect(order()).toEqual(["Alpha", "Charlie", "Bravo"]);
  });

  it("opens a side sheet titled for the key, showing its details and closing without changes", async () => {
    openWith({ "GET /api-keys": page([live]) });
    await region();
    await edit("Home Assistant");
    expect(sheet().querySelector("h1")?.textContent).toBe("Edit Home Assistant");
    expect(sheet().textContent).toContain("Read only");
    expect(sheet().textContent).toContain("Ada");
    expect(buttons(sheet())).toEqual(expect.arrayContaining(["Rotate", "Revoke"]));
    expect(sheet().querySelector(".dangers")).not.toBeNull();
    await userEvent.click(within(sheet()).getByRole("button", { name: "Close" }));
    expect(document.querySelector(".dialog")).toBeNull();
  });

  it("offers an expired key only Delete", async () => {
    openWith({ "GET /api-keys": page([lapsed]) });
    await region();
    await edit("Old importer");
    expect(sheet().querySelector("h1")?.textContent).toBe("Edit Old importer");
    expect(buttons(sheet().querySelector<HTMLElement>(".dangers")!)).toEqual(["Delete"]);
  });

  it("creates a key from the dialog and shows its secret once", async () => {
    const writeText = vi.fn(() => Promise.resolve());
    Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
    let listed: unknown[] = [];
    openWith({
      "GET /api-keys": () => page(listed),
      "POST /api-keys": (b: unknown) => {
        listed = [key(14, "Backup", b as object)];
        return { apiKey: listed[0], secret: "re_secret" };
      },
    });
    await region();
    await userEvent.click(card().getByRole("button", { name: "New API Key" }));
    expect(dialogBox().querySelector("h1")?.textContent).toBe("New API Key");
    expect(dialogBox().textContent).toContain("No key can change passwords or PINs");
    const d = within(dialogBox());
    await userEvent.type(d.getByLabelText("Name"), "Backup");
    await userEvent.click(d.getByRole("radio", { name: /Read and write/ }));
    const expires = d.getByLabelText("Expires");
    expect([...(expires as HTMLSelectElement).options].map((o) => o.text)).toEqual([
      "Never",
      "In 30 days",
      "In 90 days",
      "In 1 year",
    ]);
    await userEvent.selectOptions(expires, "30");
    await userEvent.click(d.getByRole("button", { name: "Create Key" }));
    await screen.findByRole("dialog", { name: "Copy your key now" });
    const sent = calls.find((c) => c.key === "POST /api-keys")!.body as Record<string, string>;
    expect(sent.name).toBe("Backup");
    expect(sent.access).toBe("write");
    const days = (Date.parse(sent.expiresAt) - Date.now()) / 86_400_000;
    expect(days).toBeGreaterThan(29.9);
    expect(days).toBeLessThanOrEqual(30);
    expect(dialogBox().textContent).toContain("re_secret");
    await userEvent.click(within(dialogBox()).getByRole("button", { name: "Copy" }));
    expect(writeText).toHaveBeenCalledWith("re_secret");
    await userEvent.click(within(dialogBox()).getByRole("button", { name: "Done" }));
    expect(document.querySelector(".dialog")).toBeNull();
    await within(card().getByRole("table")).findByText("Read and write");
  });

  it("sends no expiry for a key that never expires, and shows the server's refusal", async () => {
    let refuse = true;
    openWith({
      "POST /api-keys": (b: unknown) =>
        refuse
          ? refusal("name is taken")
          : { apiKey: key(15, "Forever", b as object), secret: "re_x" },
    });
    await region();
    await userEvent.click(card().getByRole("button", { name: "New API Key" }));
    await userEvent.type(within(dialogBox()).getByLabelText("Name"), "Forever");
    await userEvent.click(within(dialogBox()).getByRole("button", { name: "Create Key" }));
    await within(dialogBox()).findByText("name is taken");
    refuse = false;
    await userEvent.click(within(dialogBox()).getByRole("button", { name: "Create Key" }));
    await screen.findByRole("dialog", { name: "Copy your key now" });
    expect(calls.filter((c) => c.key === "POST /api-keys").at(-1)?.body).toEqual({
      name: "Forever",
      access: "read",
    });
  });

  it("sends one request for a double click on Create Key", async () => {
    openWith({
      "POST /api-keys": async (b: unknown) => {
        await new Promise((r) => setTimeout(r, 50));
        return { apiKey: key(16, "Once", b as object), secret: "re_once" };
      },
    });
    await region();
    await userEvent.click(card().getByRole("button", { name: "New API Key" }));
    await userEvent.type(within(dialogBox()).getByLabelText("Name"), "Once");
    await userEvent.dblClick(within(dialogBox()).getByRole("button", { name: "Create Key" }));
    await screen.findByRole("dialog", { name: "Copy your key now" });
    expect(calls.filter((c) => c.key === "POST /api-keys")).toHaveLength(1);
  });

  it("rotates only after asking, then shows the new secret", async () => {
    openWith({
      "GET /api-keys": page([live]),
      [`POST /api-keys/${uid(11)}/rotate`]: { apiKey: live, secret: "re_rotated" },
    });
    await region();
    await edit("Home Assistant");
    await userEvent.click(within(sheet()).getByRole("button", { name: "Rotate" }));
    expect(
      asked().getByText(/^Home Assistant gets a new key and the current one stops/),
    ).toBeTruthy();
    await answer("No");
    expect(calls.find((c) => c.key.endsWith("/rotate"))).toBeUndefined();
    await userEvent.click(within(sheet()).getByRole("button", { name: "Rotate" }));
    await answer("Yes");
    await screen.findByRole("dialog", { name: "Copy your key now" });
    expect(dialogBox().textContent).toContain("re_rotated");
    expect(document.querySelector(".dialog.sheet")).toBeNull();
  });

  it("revokes a live key and deletes an expired one after asking", async () => {
    let listed = [live, lapsed];
    openWith({
      "GET /api-keys": () => page(listed),
      [`DELETE /api-keys/${uid(11)}`]: () => {
        listed = [lapsed];
        return none();
      },
      [`DELETE /api-keys/${uid(12)}`]: () => {
        listed = [];
        return none();
      },
    });
    await region();
    await edit("Home Assistant");
    await userEvent.click(within(sheet()).getByRole("button", { name: "Revoke" }));
    expect(
      asked().getByText("Revoke Home Assistant? Anything using it stops working at once."),
    ).toBeTruthy();
    await answer("No");
    expect(calls.find((c) => c.key.startsWith("DELETE /api-keys"))).toBeUndefined();
    await userEvent.click(within(sheet()).getByRole("button", { name: "Revoke" }));
    await answer("Yes");
    await until(() => !screen.queryByRole("row", { name: /Home Assistant/ }));
    await edit("Old importer");
    await userEvent.click(within(sheet()).getByRole("button", { name: "Delete" }));
    expect(asked().getByText("Delete Old importer?")).toBeTruthy();
    await answer("Yes");
    await card().findByText("No API keys yet.");
  });
});
