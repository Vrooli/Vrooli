/**
 * Console output a test expects, so the strict setup contract (any other
 * console.error or console.warn fails the test) stays in force for everything
 * else. Declarations last for one test: the setup file clears them after each
 * test, so a file registers its patterns in a `beforeEach`.
 *
 * A declaration can be `required`: the output must actually appear, so an
 * exemption cannot outlive the behaviour it excuses.
 */
interface Declaration {
  pattern: RegExp;
  required: boolean;
  hits: number;
}

// jsdom's CSS parser rejects the modern `color-mix()` expressions in the
// library stylesheet. The browser receives the stylesheet unchanged; this is
// only the diagnostic emitted while jsdom attaches the style element.
const ALWAYS_EXPECTED: readonly RegExp[] = [/Could not parse CSS stylesheet/];

let declared: Declaration[] = [];

/** Allow console output whose formatted text matches `pattern` for the current test. */
export function expectConsoleOutput(
  pattern: RegExp,
  { required = false }: { required?: boolean } = {},
): void {
  declared.push({ pattern, required, hits: 0 });
}

const textOf = (args: readonly unknown[]) => args.map(String).join(" ");

/** Whether one console call is expected; counts it against each declaration it matches. */
export function isExpectedConsoleOutput(args: readonly unknown[]): boolean {
  const text = textOf(args);
  let expected = ALWAYS_EXPECTED.some((pattern) => pattern.test(text));
  for (const declaration of declared) {
    if (!declaration.pattern.test(text)) continue;
    declaration.hits += 1;
    expected = true;
  }
  return expected;
}

/** Required declarations that matched nothing, as their patterns. */
export function missingRequiredConsoleOutput(): string[] {
  return declared
    .filter((declaration) => declaration.required && declaration.hits === 0)
    .map((declaration) => String(declaration.pattern));
}

export function resetExpectedConsoleOutput(): void {
  declared = [];
}
