type ConsoleTarget = Pick<Console, "error" | "warn">;
type ErrorFilter = (args: unknown[]) => boolean;

function isJsdomStylesheetParserDiagnostic(args: unknown[]): boolean {
  const diagnostic = args.map(String).join("\n");
  return (
    diagnostic.includes("Could not parse CSS stylesheet") &&
    diagnostic.includes("jsdom/lib/jsdom/living/helpers/stylesheets.js")
  );
}

/** Capture unexpected output without relying on mutable Vitest spy history. */
export function installConsoleGuard(target: ConsoleTarget = console) {
  const originalError = target.error;
  const originalWarn = target.warn;
  const unexpected: string[] = [];
  target.error = (...args: unknown[]) => {
    // Ignore only jsdom's own CSS parser report, not an application error
    // that happens to use the same message.
    if (!isJsdomStylesheetParserDiagnostic(args)) {
      unexpected.push(`console.error: ${args.map(String).join(" ")}`);
    }
  };
  target.warn = (...args: unknown[]) => {
    unexpected.push(`console.warn: ${args.map(String).join(" ")}`);
  };
  return () => {
    target.error = originalError;
    target.warn = originalWarn;
    if (unexpected.length > 0) {
      throw new Error(`Unexpected console output during test:\n${unexpected.join("\n")}`);
    }
  };
}

/** Synchronous, narrowly scoped exception; unmatched errors reach the guard. */
export function withExpectedConsoleErrors<T>(
  expected: ErrorFilter,
  operation: () => T,
  target: ConsoleTarget = console,
): T {
  const original = target.error;
  target.error = (...args: unknown[]) => {
    if (!expected(args)) original.apply(target, args);
  };
  try {
    return operation();
  } finally {
    target.error = original;
  }
}
