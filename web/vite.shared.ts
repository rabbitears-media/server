// What every Vite and Vitest config here shares: workspace packages resolve to their TypeScript
// sources through the "source" export condition, so nothing needs building first.
import { readFileSync } from "node:fs";
import license, { type Dependency } from "rollup-plugin-license";
import {
  defaultClientConditions,
  defaultServerConditions,
  type PluginOption,
  type UserConfig,
} from "vite";

export const sourceConditions: UserConfig = {
  resolve: { conditions: ["source", ...defaultClientConditions] },
  ssr: { resolve: { conditions: ["source", ...defaultServerConditions] } },
};

/** The Go server the dev servers proxy /api to. */
export const apiTarget = process.env.RABBIT_EARS_API ?? "http://localhost:8477";

// The proxy keeps the Host header, so URLs the server builds from it, such as the single
// sign-on callback, point back at the dev server. A server over HTTPS, such as the demo, sits
// behind a proxy of its own that routes by Host, so it is sent its own.
export const apiProxy = {
  "/api": { target: apiTarget, changeOrigin: apiTarget.startsWith("https:") },
};

/**
 * Leaves the ISO 639-2 table out of a build. Core reads it only where Intl.DisplayNames is
 * missing (Hermes), which no browser the web builds target lacks; it is 20 KB of the startup chunk.
 */
export function withoutIsoTable(): PluginOption {
  const stub = "\0iso-639-2-stub";
  return {
    name: "without-iso-table",
    apply: "build",
    enforce: "pre",
    resolveId: (id) => (id === "iso-639-2" ? stub : undefined),
    load: (id) => (id === stub ? "export const iso6392 = [];" : undefined),
  };
}

/**
 * Emits open-source.json beside the bundle: every third-party package the build bundles, and
 * Lucide, whose icons are generated into the source, as [{ name, version, license, text }]
 * ordered by name, which the Credits pane lists. A dev server has no bundle to read, so it
 * answers an empty list, which the pane leaves out.
 */
export function openSourceLicenses(): PluginOption {
  let found: Dependency[] = [];
  return [
    license({
      thirdParty: {
        output: (dependencies) => {
          found = dependencies;
        },
      },
    }),
    {
      name: "open-source-licenses-dev",
      apply: "serve",
      configureServer(server) {
        server.middlewares.use((req, res, next) => {
          if (req.url?.split("?")[0] !== `${server.config.base}open-source.json`) return next();
          res.setHeader("content-type", "application/json");
          res.end("[]");
        });
      },
    },
    {
      name: "open-source-licenses",
      apply: "build",
      generateBundle() {
        const lucide = (file: string) =>
          readFileSync(new URL(`./node_modules/lucide-static/${file}`, import.meta.url), "utf8");
        const packages = [
          ...found
            .filter((d) => !d.name?.startsWith("@rabbit-ears/"))
            .map((d) => ({
              name: d.name ?? "",
              version: d.version ?? "",
              license: d.license ?? "",
              text: d.licenseText ?? "",
            })),
          {
            name: "Lucide",
            version: JSON.parse(lucide("package.json")).version as string,
            license: "ISC",
            text: lucide("LICENSE"),
          },
        ].sort((a, b) => a.name.localeCompare(b.name) || a.version.localeCompare(b.version));
        this.emitFile({
          type: "asset",
          fileName: "open-source.json",
          source: JSON.stringify(packages),
        });
      },
    },
  ];
}
