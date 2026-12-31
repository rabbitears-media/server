import { cleanup } from "@testing-library/react";
import { afterEach } from "vitest";

// Testing Library unmounts after each test only where the runner has globals.
afterEach(cleanup);

// jsdom cannot scroll and says so on every scrollTo; the client scrolls each page it reaches.
if (typeof window !== "undefined") window.scrollTo = () => {};
