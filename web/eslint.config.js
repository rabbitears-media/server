import js from "@eslint/js";
import reactHooks from "eslint-plugin-react-hooks";
import tseslint from "typescript-eslint";

// Core runs where there is no DOM and no Node, as React Native: whatever a platform provides
// is injected by the app that uses it.
const platformGlobals = [
  "document",
  "window",
  "localStorage",
  "sessionStorage",
  "navigator",
  "location",
  "history",
  "HTMLElement",
  "Element",
  "Node",
  "Event",
  "CustomEvent",
  "BroadcastChannel",
  "matchMedia",
  "requestAnimationFrame",
  "process",
  "Buffer",
].map((name) => ({ name, message: "Core is platform-free: take it as an injected dependency." }));

// A name's possessive depends on its last letter ("Chris’", "Ada’s"), so it comes from possessive()
// in core/format, never from a template that appends ’s.
const possessive = "Form a name’s possessive with possessive() from @rabbit-ears/core/format.";
const naivePossessives = [
  "TemplateElement[value.raw=/^[’']s\\b/]",
  "JSXExpressionContainer + JSXText[value=/^\\s*[’']s\\b/]",
  "BinaryExpression[operator='+'][right.value=/^[’']s\\b/]",
].map((selector) => ({ selector, message: possessive }));

export default tseslint.config(
  {
    ignores: [
      "**/dist",
      "build",
      "node_modules",
      "test-results",
      "playwright-report",
      "packages/core/src/schema.gen.ts",
      "packages/web-ui/src/lucide-icons.gen.ts",
    ],
  },
  js.configs.recommended,
  ...tseslint.configs.recommended,
  {
    files: ["packages/web-ui/**/*.{ts,tsx}", "apps/**/*.{ts,tsx}"],
    plugins: { "react-hooks": reactHooks },
    rules: reactHooks.configs.recommended.rules,
  },
  {
    files: ["packages/*/src/**/*.{ts,tsx}", "apps/*/{src,e2e}/**/*.{ts,tsx}"],
    ignores: ["**/*.test.{ts,tsx}"],
    rules: { "no-restricted-syntax": ["error", ...naivePossessives] },
  },
  {
    files: ["packages/core/src/**/*.ts"],
    ignores: ["packages/core/src/**/*.test.ts", "packages/core/src/test-support.ts"],
    rules: {
      "no-restricted-globals": ["error", ...platformGlobals],
      "no-restricted-imports": [
        "error",
        {
          patterns: [
            { group: ["react", "react-*", "react/*"], message: "Core is React-free." },
            { group: ["node:*"], message: "Core is platform-free." },
          ],
        },
      ],
    },
  },
);
