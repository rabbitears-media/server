import { createServer as listen, type Server } from "node:http";
import type { AddressInfo } from "node:net";
import { fileURLToPath } from "node:url";
import type { RollupOutput } from "rollup";
import { afterEach, describe, expect, it } from "vitest";
import { build, createServer, type PluginOption } from "vite";
import { openSourceLicenses, withoutIsoTable } from "./vite.shared.ts";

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

describe("withoutIsoTable", () => {
  /** What a build of core's format module, which holds the language names, bundles. */
  async function bundled(plugins: PluginOption[]) {
    const out = await build({
      configFile: false,
      logLevel: "silent",
      plugins,
      build: {
        write: false,
        minify: false,
        lib: {
          entry: fileURLToPath(new URL("./packages/core/src/format.ts", import.meta.url)),
          formats: ["es"],
        },
      },
    });
    return (Array.isArray(out) ? out[0] : (out as unknown as RollupOutput)).output
      .map((o) => ("code" in o ? o.code : ""))
      .join("");
  }

  it("keeps the ISO table out of a build, leaving the platform to name languages", async () => {
    expect(await bundled([])).toContain("Afrikaans");
    expect(await bundled([withoutIsoTable()])).not.toContain("Afrikaans");
  });
});
