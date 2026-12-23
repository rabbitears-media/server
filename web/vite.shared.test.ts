import { createServer as listen, type Server } from "node:http";
import type { AddressInfo } from "node:net";
import { afterEach, describe, expect, it } from "vitest";
import { createServer } from "vite";
import { openSourceLicenses } from "./vite.shared.ts";

let closing: (() => Promise<unknown>)[] = [];
afterEach(async () => {
  await Promise.all(closing.map((close) => close()));
  closing = [];
});

/** A real Vite dev server, in middleware mode, listening on a port of its own. */
async function dev(base: string) {
  const vite = await createServer({
    configFile: false,
    base,
    logLevel: "silent",
    appType: "custom",
    server: { middlewareMode: true },
    plugins: [openSourceLicenses()],
  });
  const http: Server = listen(vite.middlewares).listen(0);
  closing.push(
    () => vite.close(),
    () => new Promise((done) => http.close(done)),
  );
  return `http://localhost:${(http.address() as AddressInfo).port}${base}`;
}

describe("openSourceLicenses under the dev server", () => {
  it.each(["/", "/admin/"])(
    "answers an empty list at %s, which only a build fills",
    async (base) => {
      const res = await fetch(`${await dev(base)}open-source.json`);
      expect(res.status).toBe(200);
      expect(res.headers.get("content-type")).toContain("application/json");
      expect(await res.json()).toEqual([]);
    },
  );

  it("leaves other paths to the rest of the server", async () => {
    const res = await fetch(`${await dev("/")}open-source.jsonx`);
    expect(res.status).toBe(404);
  });
});
