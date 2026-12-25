import { ESLint } from "eslint";
import { describe, expect, it } from "vitest";

const eslint = new ESLint({ cwd: import.meta.dirname });

// The no-restricted-syntax findings for code at path, which need not exist.
const findings = async (code: string, path = "apps/client/src/plant.tsx") =>
  (await eslint.lintText(code, { filePath: path }))[0].messages.filter(
    (m) => m.ruleId === "no-restricted-syntax",
  ).length;

// Each lint loads the TypeScript parser, which can take seconds on a busy machine.
describe("naive possessives", { timeout: 60_000 }, () => {
  it.each([
    ["a template", "export const t = (name: string) => `${name}’s household`;"],
    ["a template with ASCII", "export const t = (name: string) => `${name}'s household`;"],
    ["JSX text", "export const T = ({ name }: { name: string }) => <p>Enter {name}’s PIN</p>;"],
    [
      "JSX text on the next line",
      "export const T = ({ name }: { name: string }) => (\n  <p>\n    Enter {name}\n    ’s PIN\n  </p>\n);",
    ],
    ["a concatenation", 'export const t = (name: string) => name + "’s household";'],
  ])("fail lint in %s", async (_, code) => {
    expect(await findings(code)).toBe(1);
    expect(await findings(code, "packages/web-ui/src/plant.tsx")).toBe(1);
    expect(await findings(code, "apps/admin/e2e/plant.e2e.tsx")).toBe(1);
  });

  it("fail lint in core too", async () => {
    const code = "export const t = (name: string) => `${name}’s household`;";
    expect(await findings(code, "packages/core/src/plant.ts")).toBe(1);
  });

  it("pass through possessive(), in tests and in words of their own", async () => {
    expect(
      await findings(
        'import { possessive } from "@rabbit-ears/core/format";\n' +
          "export const t = (name: string) => `${possessive(name)} household, Who’s watching`;",
      ),
    ).toBe(0);
    expect(
      await findings(
        "export const t = (name: string) => `${name}’s`;",
        "apps/client/src/plant.test.tsx",
      ),
    ).toBe(0);
  });
});
