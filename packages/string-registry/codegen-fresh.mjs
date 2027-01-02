import { readFileSync, existsSync } from "node:fs";
import { relative } from "node:path";

const firstDivergentLine = (a, b) => {
  const aLines = a.split("\n");
  const bLines = b.split("\n");
  const len = Math.max(aLines.length, bLines.length);
  for (let i = 0; i < len; i++) {
    if (aLines[i] !== bLines[i]) {
      return {
        lineNumber: i + 1,
        actual: aLines[i] ?? "(missing line)",
        expected: bLines[i] ?? "(missing line)",
      };
    }
  }
  return null;
};

export default function codegenFresh(UI_ROOT, TARGET_PATH, generateContents) {
  return {
    meta: {
      type: "problem",
      docs: {
        description:
          "Ensure src/consts/strings.generated.ts matches what scripts/gen-strings.mjs would produce from src/i18n/locales/en.json.",
      },
      schema: [],
      messages: {
        stale:
          "{{file}} is out of sync with en.json (first divergence at line {{line}}). Run `pnpm strings:gen` and commit the result.\n  expected: {{expected}}\n  actual:   {{actual}}",
      },
    },
    create(context) {
      // Anchor: only emit when linting the generated file itself. Every other
      // file pays a cheap basename check and bails.
      const filename = context.filename;
      if (filename !== TARGET_PATH) {
        return {};
      }

      return {
        Program(node) {
          if (!existsSync(TARGET_PATH)) {
            // The generated file is missing entirely — codegen has never run
            // or the file was deleted. Surface as stale; the message points
            // at the fix command.
            context.report({
              node,
              messageId: "stale",
              data: {
                file: relative(UI_ROOT, TARGET_PATH),
                line: "1",
                expected: "<file should exist>",
                actual: "<missing>",
              },
            });
            return;
          }
          const expected = generateContents();
          const actual = readFileSync(TARGET_PATH, "utf-8");
          if (expected === actual) return;

          const diff = firstDivergentLine(actual, expected) ?? {
            lineNumber: 1,
            actual: "(no line-level divergence found)",
            expected: "(no line-level divergence found)",
          };

          context.report({
            node,
            messageId: "stale",
            data: {
              file: relative(UI_ROOT, TARGET_PATH),
              line: String(diff.lineNumber),
              expected: diff.expected,
              actual: diff.actual,
            },
          });
        },
      };
    },
  };
}
