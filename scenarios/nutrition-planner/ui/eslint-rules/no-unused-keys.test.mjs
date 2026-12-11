import assert from "node:assert/strict";
import test from "node:test";
import ts from "typescript";
import { unusedCatalogKeys } from "./no-unused-keys.js";

test("resolves registry leaf types and rejects unused keys near real references", () => {
  const fileName = "/fixture.ts";
  const generatedName = "/strings.generated.ts";
  const generated = ts.createSourceFile(generatedName, `
    export const strings = {
      labels: { add: "labels.add", delete: "labels.delete", hidden: "labels.hidden" },
      totals: { first: "totals.first", last: "totals.last" },
    } as const;
  `, ts.ScriptTarget.ESNext);
  const source = ts.createSourceFile(fileName, `
    import { strings } from "./strings.generated";
    const copy = strings.labels;
    use(copy.add);
    const { delete: remove } = copy;
    use(remove);
    const section = strings.totals;
    declare const key: "first" | "last";
    use(section[key]);
    use("list.count");
    // strings.labels.hidden
    const unrelated = { hidden: "ordinary copy" };
    use(unrelated.hidden);
    declare function use(value: unknown): void;
  `, ts.ScriptTarget.ESNext);
  const options = { noLib: true, noResolve: true };
  const host = ts.createCompilerHost(options);
  host.getSourceFile = (requested) => (requested === fileName ? source : requested === generatedName ? generated : undefined);
  host.resolveModuleNames = () => [{ resolvedFileName: generatedName }];
  const program = ts.createProgram([fileName, generatedName], options, host);

  assert.deepEqual(unusedCatalogKeys(program, [source], {
    labels: { add: "Add", delete: "Delete", hidden: "Hidden" },
    totals: { first: "First", last: "Last" },
    list: { count_one: "{{count}} item", count_other: "{{count}} items" },
    _comment: "Ignored",
  }), ["labels.hidden"]);
});
