import { readFileSync } from "node:fs";
import { resolve } from "node:path";
import { expect, it } from "vitest";
import { resolveLibrarySpecifier } from "../../../../packages/react-component-library/tooling/resolve-specifier.mjs";

it("measures and starts icon transitions before the browser can paint", async () => {
  const hook = await resolveLibrarySpecifier("@vrooli/react-component-library/useIconMorph/1", {
    libraryRoot: resolve(process.cwd(), "../library"),
  });
  if (!hook) throw new Error("useIconMorph must resolve through the library catalog");
  const source = readFileSync(hook.sourcePath, "utf8");
  // JSDOM cannot observe a one-frame flash. Keep the scheduling invariant
  // here, while consumer tests exercise the animation and its fallbacks.
  expect(source).toContain('const useBeforePaint = typeof window === "undefined" ? useEffect : useLayoutEffect;');
  expect(source.match(/useBeforePaint\(\(\) => \{/g) ?? []).toHaveLength(2);
  expect(source.match(/useEffect\(/g) ?? []).toHaveLength(1);
  expect(source).toContain("useEffect(() => stop, [stop]);");
});
