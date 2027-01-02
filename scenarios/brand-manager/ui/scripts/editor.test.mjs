import { editorSource } from "./editor-module.mjs";
import { Linter } from "eslint";
import globals from "globals";
import { it, expect } from "vitest";

it("resolves every editor action dependency in the shipped script set", () => {
  const source = editorSource();
  const issues = new Linter().verify(source, {
    languageOptions: { sourceType: "module", globals: globals.browser },
    rules: {
      "no-undef": "error",
      "no-unused-vars": ["error", { args: "none", caughtErrors: "none" }],
      "no-dupe-else-if": "error",
      "no-unreachable-loop": "error",
      "no-async-promise-executor": "error",
      "no-promise-executor-return": "error",
      "no-fallthrough": "error",
      "no-redeclare": "error",
      "no-dupe-keys": "error",
      "no-unreachable": "error",
      "no-const-assign": "error",
    },
  });
  expect(
    issues.map(
      ({ message, line }) => message + " at " + source.split("\n")[line - 1],
    ),
  ).toEqual([]);
});

it("ships each JavaScript feature exactly once", async () => {
  const { readdirSync } = await import("node:fs");
  const { default: manifest } = await import("../src/manual.json");
  const files = readdirSync("src/features", { recursive: true })
    .filter((file) => file.endsWith(".js"))
    .map((file) => file.replaceAll("\\", "/").slice(0, -3));
  expect([...manifest].sort()).toEqual(files.sort());
});
