import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it } from "vitest";
import { Credits } from "./credits";

const sources = [{ name: "TMDB", url: "https://tmdb.example", notice: "A notice." }];
const packages = [
  { name: "a-lib", version: "1.0.0", license: "MIT", text: "MIT text" },
  { name: "b-lib", version: "2.0.0", license: "ISC", text: "ISC text" },
];

describe("Credits", () => {
  it("draws the extensions between the services and the packages", () => {
    render(<Credits sources={sources} packages={packages} extensions={<h3>Extensions</h3>} />);
    expect(screen.getAllByRole("heading", { level: 3 }).map((h) => h.textContent)).toEqual([
      "Data and services",
      "Extensions",
      "Open-source software",
    ]);
  });

  it("leaves out a section with no rows", () => {
    render(<Credits sources={[]} packages={[]} />);
    expect(screen.queryByRole("heading", { level: 3 })).toBeNull();
    expect(screen.getByRole("heading", { level: 2, name: "Credits" })).toBeTruthy();
  });

  it("opens a package to its version, license and text, and goes back", async () => {
    render(<Credits sources={sources} packages={packages} />);
    await userEvent.click(screen.getByRole("button", { name: /b-lib/ }));
    expect(screen.getByRole("heading", { level: 2, name: "b-lib" })).toBeTruthy();
    expect(screen.getByText("Version 2.0.0 · ISC")).toBeTruthy();
    expect(screen.getByText("ISC text")).toBeTruthy();
    await userEvent.click(screen.getByRole("button", { name: "Credits" }));
    expect(screen.getByRole("button", { name: /a-lib/ })).toBeTruthy();
  });
});
