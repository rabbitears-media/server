import { defineConfig } from "vitest/config";

export default defineConfig({
  test: {
    projects: [
      "packages/*",
      "apps/*",
      // The Vite plugins every app shares.
      { test: { name: "vite", include: ["vite.shared.test.ts"], environment: "node" } },
      // The lint rules' own checks.
      { test: { name: "eslint", include: ["eslint.config.test.ts"], environment: "node" } },
      // The generator of the icons the apps draw.
      { test: { name: "scripts", include: ["scripts/*.test.ts"], environment: "node" } },
      // The screenshot tooling's own checks.
      { test: { name: "screenshots", include: ["screenshots/*.test.ts"], environment: "node" } },
    ],
  },
});
