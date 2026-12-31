// Where the window lands as pages are reached: back where it was on Back once the page's data is
// drawn, at the top on any other arrival.
import { use, useEffect } from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter, Route, Routes, useNavigate, type NavigateFunction } from "react-router";
import { beforeEach, expect, it, vi } from "vitest";
import { PageBoundary } from "./page-boundary";

/** The window as the tests scroll it: scrollTo stops at the bottom of a page height tall. */
let scrollY = 0;
let height = 10_000;
const scrollTo = vi.fn((_: number, y: number) => void (scrollY = Math.min(y, height)));

/** What page A waits on before it draws. */
let data: Promise<string> = Promise.resolve("A");
let release = () => {};
const pending = () => {
  data = new Promise((r) => (release = () => r("A")));
};

function A() {
  return <p>{use(data)}</p>;
}

let navigate: NavigateFunction;
function Nav() {
  const to = useNavigate();
  useEffect(() => void (navigate = to));
  return null;
}

const app = async () => {
  // A page that suspends on use() draws only within an awaited act.
  await act(
    async () =>
      void render(
        <MemoryRouter initialEntries={["/a"]}>
          <Nav />
          <PageBoundary>
            <Routes>
              <Route path="/a" element={<A />} />
              <Route path="/b" element={<p>B</p>} />
            </Routes>
          </PageBoundary>
        </MemoryRouter>,
      ),
  );
  await screen.findByText("A");
};
const go = (to: string | number) => act(async () => void navigate(to as string));

beforeEach(() => {
  [scrollY, height] = [0, 10_000];
  scrollTo.mockClear();
  window.scrollTo = scrollTo as never;
  Object.defineProperty(window, "scrollY", { configurable: true, get: () => scrollY });
  data = Promise.resolve("A");
});

it("leaves a first arrival where the browser put it", async () => {
  await app();
  expect(scrollTo).not.toHaveBeenCalled();
});

it("starts a new page at the top, and on Back waits for the page's data to scroll back", async () => {
  await app();
  scrollY = 700;
  await go("/b");
  await screen.findByText("B");
  expect(scrollY).toBe(0);
  pending();
  await go(-1);
  await screen.findByText("Loading");
  expect(scrollY).toBe(0);
  await act(async () => release());
  await screen.findByText("A");
  expect(scrollY).toBe(700);
});

it("records where a page was left before its content leaves the document", async () => {
  await app();
  // As a browser does, the window clamps to the top once the page it was down on is gone.
  Object.defineProperty(window, "scrollY", {
    configurable: true,
    get: () => (screen.queryByText("A") ? scrollY : 0),
  });
  scrollY = 700;
  await go("/b");
  await screen.findByText("B");
  await go(-1);
  await screen.findByText("A");
  expect(scrollY).toBe(700);
});

it("follows a page that grows after it draws, until the user scrolls", async () => {
  await app();
  scrollY = 700;
  await go("/b");
  height = 300;
  await go(-1);
  await screen.findByText("A");
  expect(scrollY).toBe(300);
  height = 10_000;
  await waitFor(() => expect(scrollY).toBe(700));

  await go("/b");
  height = 300;
  await go(-1);
  await screen.findByText("A");
  fireEvent.wheel(window);
  height = 10_000;
  await new Promise((r) => setTimeout(r, 100));
  expect(scrollY).toBe(300);
});
