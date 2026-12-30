import { useState } from "react";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { expect, it } from "vitest";
import { Menu, MenuItem } from "./menu";

function Counter() {
  const [n, setN] = useState(0);
  return <MenuItem onSelect={() => setN(n + 1)}>{`Picked ${n}`}</MenuItem>;
}

const view = () =>
  render(
    <MemoryRouter>
      <Menu label="More" trigger={(p) => <button {...p}>Open</button>}>
        <Counter />
        <MenuItem>Other</MenuItem>
      </Menu>
    </MemoryRouter>,
  );

it("mounts no rows until the menu is first opened", async () => {
  view();
  expect(document.querySelector("[role^=menuitem]")).toBeNull();
  await userEvent.click(screen.getByText("Open"));
  expect(screen.getByRole("menuitem", { name: "Picked 0" })).toBeTruthy();
});

it("keeps the rows mounted after a pick, so what a row opened survives", async () => {
  view();
  await userEvent.click(screen.getByText("Open"));
  await userEvent.click(screen.getByRole("menuitem", { name: "Picked 0" }));
  expect(screen.getByRole("menu", { hidden: true }).hidden).toBe(true);
  expect(screen.getByRole("menuitem", { name: "Picked 1", hidden: true })).toBeTruthy();
});

it("moves between the open menu's rows with the arrow keys", async () => {
  view();
  await userEvent.click(screen.getByText("Open"));
  expect(document.activeElement).toBe(screen.getByRole("menuitem", { name: "Picked 0" }));
  await userEvent.keyboard("{ArrowDown}");
  expect(document.activeElement).toBe(screen.getByRole("menuitem", { name: "Other" }));
});
