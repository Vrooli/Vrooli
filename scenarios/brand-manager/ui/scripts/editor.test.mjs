import { readFileSync } from "node:fs";
import { Linter } from "eslint";
import globals from "globals";
import { it, expect } from "vitest";
import scripts from "../src/manual.json";

it("resolves every editor action dependency in the shipped script set", () => {
  const source = scripts
    .map((file) =>
      readFileSync(
        new URL("../public/manual/" + file + ".js", import.meta.url),
        "utf8",
      ),
    )
    .join("\n;\n");
  const issues = new Linter().verify(source, {
    languageOptions: { sourceType: "script", globals: globals.browser },
    rules: {
      "no-undef": "error",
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
